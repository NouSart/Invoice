// Command server 是发票系统的后端入口。
//
// 启动顺序：读配置 → 打开三库（含迁移）→ 建仓储/签名器 → 可选 seed 管理员
// → 建路由 → 监听 → 收到信号后优雅退出。配置全部来自环境变量，便于容器化。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"invoice/server/internal/auth"
	"invoice/server/internal/db"
	"invoice/server/internal/handlers"
	"invoice/server/internal/repositories"
	"invoice/server/internal/services"
	"invoice/server/internal/storage"
)

// version 由构建时注入；未注入时为 dev。
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("服务启动失败", "err", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := db.Config{
		Dir:           env("DATA_DIR", "./var"),
		MigrationsDir: env("MIGRATIONS_DIR", "./migrations"),
		BusyTimeout:   5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg)
	if err != nil {
		return fmt.Errorf("打开三库失败: %w", err)
	}
	defer func() {
		if cerr := database.Close(); cerr != nil {
			logger.Error("关闭数据库失败", "err", cerr)
		}
	}()

	health, err := database.Health(ctx)
	if err != nil {
		return fmt.Errorf("启动自检失败: %w", err)
	}
	logger.Info("三库就绪", "status", health.Status, "migration", health.Version, "dir", cfg.Dir)

	if err := seedAdmin(ctx, database, logger); err != nil {
		return err
	}

	signer, err := newSigner(logger)
	if err != nil {
		return err
	}

	files, err := storage.New(env("FILES_DIR", "./var/files"))
	if err != nil {
		return fmt.Errorf("初始化文件存储失败: %w", err)
	}

	exportFiles, err := storage.New(env("EXPORTS_DIR", "./var/exports"))
	if err != nil {
		return fmt.Errorf("初始化导出目录失败: %w", err)
	}

	// 后台导出任务会登记到这个 WaitGroup，退出前等它们跑完再关库。
	wg := &sync.WaitGroup{}

	deps := buildDeps(database, logger, signer, files, exportFiles, wg)

	srv := &http.Server{
		Addr:              env("ADDR", ":8080"),
		Handler:           handlers.NewRouter(deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		logger.Info("开始监听", "addr", srv.Addr, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()

	select {
	case err := <-errc:
		return fmt.Errorf("监听失败: %w", err)
	case <-ctx.Done():
		logger.Info("收到退出信号，准备关闭")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("优雅关闭失败: %w", err)
	}

	// 等后台导出任务结束（最多 30 秒），再关库，避免导出写到一半数据库没了。
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		logger.Warn("等待后台导出任务超时，继续关闭")
	}
	logger.Info("已退出")
	return nil
}

// buildDeps 组装 handler 需要的全部依赖。
//
// 抽成函数是为了让「启动装配」这一层能被测试覆盖：漏装某个依赖（比如
// Exports / ExportFiles）时，对应端点会在运行期 nil panic，而 handlers
// 包自己的测试因为另造了 Deps，发现不了这种漏装。
func buildDeps(
	database *db.DB,
	logger *slog.Logger,
	signer *auth.Signer,
	files, exportFiles *storage.Store,
	wg *sync.WaitGroup,
) handlers.Deps {
	h := database.SQL()
	materials := repositories.NewMaterialStore(h)

	return handlers.Deps{
		WG:          wg,
		DB:          database,
		Log:         logger,
		Users:       repositories.NewUserStore(h),
		Invoices:    repositories.NewInvoiceStore(h),
		Logs:        repositories.NewCmtLogStore(h),
		Materials:   materials,
		Exports:     repositories.NewExportStore(h),
		ExportFiles: exportFiles,
		Status:      services.NewStatusService(materials, files),
		Files:       files,
		Signer:      signer,
		Limiter:     handlers.NewLoginLimiter(5, 15*time.Minute),
	}
}

// newSigner 用 SESSION_KEY 构造会话签名器。
//
// 生产环境必须显式提供（至少 32 字节）；未提供时随机生成一把，
// 并明确告警：进程重启后所有会话失效。密钥本身不进日志。
func newSigner(logger *slog.Logger) (*auth.Signer, error) {
	if key := os.Getenv("SESSION_KEY"); key != "" {
		s, err := auth.NewSigner([]byte(key))
		if err != nil {
			return nil, fmt.Errorf("SESSION_KEY 不可用: %w", err)
		}
		return s, nil
	}

	key, err := auth.RandomKey(32)
	if err != nil {
		return nil, fmt.Errorf("生成临时会话密钥失败: %w", err)
	}
	logger.Warn("未设置 SESSION_KEY，已生成临时密钥；进程重启后所有会话失效")
	return auth.NewSigner(key)
}

// seedAdmin 在设置了 ADMIN_ID 与 ADMIN_PASSWORD 且库中还没有用户时创建管理员。
//
// 不设默认密码：宁可让运维显式给一次，也不留一个众所周知的初始口令。
func seedAdmin(ctx context.Context, database *db.DB, logger *slog.Logger) error {
	id := os.Getenv("ADMIN_ID")
	pwd := os.Getenv("ADMIN_PASSWORD")
	if id == "" || pwd == "" {
		logger.Info("未设置 ADMIN_ID / ADMIN_PASSWORD，跳过管理员 seed")
		return nil
	}

	hash, err := auth.HashPassword(pwd)
	if err != nil {
		return fmt.Errorf("生成管理员密码哈希失败: %w", err)
	}
	created, err := database.SeedAdmin(ctx, id, env("ADMIN_NAME", "管理员"), hash)
	if err != nil {
		return fmt.Errorf("创建管理员失败: %w", err)
	}
	if created {
		logger.Info("已创建管理员账号", "id", id)
	} else {
		logger.Info("用户表非空，跳过管理员 seed")
	}
	return nil
}

// env 读环境变量，缺省时用 fallback。
func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
