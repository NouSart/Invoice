// Command server 是发票系统的后端入口。
//
// 启动顺序：打开三库（含迁移）→ 建路由 → 监听 → 收到信号后优雅退出。
// 配置全部来自环境变量，便于容器化（C0-T4）。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"invoice/server/internal/db"
	"invoice/server/internal/handlers"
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

	if h, herr := database.Health(ctx); herr != nil {
		return fmt.Errorf("启动自检失败: %w", herr)
	} else {
		logger.Info("三库就绪", "status", h.Status, "migration", h.Version, "dir", cfg.Dir)
	}

	srv := &http.Server{
		Addr:              env("ADDR", ":8080"),
		Handler:           handlers.NewRouter(handlers.Deps{DB: database, Log: logger}),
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
	logger.Info("已退出")
	return nil
}

// env 读环境变量，缺省时用 fallback。
func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
