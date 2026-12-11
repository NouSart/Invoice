// Package exporter 负责把一批记录打成 ZIP。
//
// 只读仓储与文件，不碰 HTTP：输入是「记录 + 材料」，输出写到调用方给的 writer。
package exporter

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"invoice/server/internal/models"
	"invoice/server/internal/storage"
)

// Record 是一条记录及其材料。
type Record struct {
	Invoice   models.Invoice
	Materials []models.Material
}

// Build 把记录写成 zip 流。
//
// 目录结构：<记录ID>/<材料类型>_<原始文件名>
// 同一记录同一类型有多份时，文件名前会加材料 id 前 8 位，避免覆盖。
// 另外写一份 manifest.csv，说明每条记录的金额与状态，方便财务核对。
func Build(ctx context.Context, files *storage.Store, recs []Record, w io.Writer) error {
	zw := zip.NewWriter(w)

	manifest, err := zw.Create("manifest.csv")
	if err != nil {
		return fmt.Errorf("exporter: 创建 manifest 失败: %w", err)
	}
	if _, err := io.WriteString(manifest, "\ufeff记录ID,开票日期,销售方,金额(分),状态,材料数\n"); err != nil {
		return fmt.Errorf("exporter: 写 manifest 失败: %w", err)
	}

	for _, rec := range recs {
		if err := ctx.Err(); err != nil {
			return err
		}

		line := fmt.Sprintf("%s,%s,%s,%d,%d,%d\n",
			rec.Invoice.ID, rec.Invoice.IssueDate, csvSafe(rec.Invoice.Seller),
			rec.Invoice.Amount, int(rec.Invoice.InvType), len(rec.Materials))
		if _, err := io.WriteString(manifest, line); err != nil {
			return fmt.Errorf("exporter: 写 manifest 失败: %w", err)
		}

		seen := map[string]int{}
		for _, m := range rec.Materials {
			name := entryName(rec.Invoice.ID, m, seen)
			dst, err := zw.Create(name)
			if err != nil {
				return fmt.Errorf("exporter: 创建 %s 失败: %w", name, err)
			}
			src, err := files.Open(m.Path)
			if err != nil {
				// 文件丢了不该让整包失败：写一个说明文件占位，财务能看到缺什么。
				if _, werr := io.WriteString(dst, "材料文件缺失："+m.Path); werr != nil {
					return fmt.Errorf("exporter: 写缺失说明失败: %w", werr)
				}
				continue
			}
			if _, err := io.Copy(dst, src); err != nil {
				_ = src.Close()
				return fmt.Errorf("exporter: 写 %s 失败: %w", name, err)
			}
			_ = src.Close()
		}
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("exporter: 关闭 zip 失败: %w", err)
	}
	return nil
}

// entryName 生成 zip 内的条目名。
func entryName(invoiceID string, m models.Material, seen map[string]int) string {
	base := fmt.Sprintf("%s/%s_%s", invoiceID, m.Type, safeName(m.Filename))
	seen[base]++
	if n := seen[base]; n > 1 {
		base = fmt.Sprintf("%s/%s_%s_%d_%s", invoiceID, m.Type, m.ID[:8], n, safeName(m.Filename))
	}
	return base
}

// safeName 去掉路径分隔符，防止 zip 里出现目录穿越条目。
func safeName(s string) string {
	s = strings.ReplaceAll(s, "\\", "_")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.TrimSpace(s)
	if s == "" {
		return "unnamed"
	}
	return s
}

// csvSafe 把可能包含逗号/引号的字段包一层引号。
func csvSafe(s string) string {
	if strings.ContainsAny(s, ",\"\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// FileName 生成导出产物名：export-<日期>-<序号>.zip。
func FileName(at time.Time, seq int) string {
	return fmt.Sprintf("export-%s-%04d.zip", at.Format("20060102"), seq)
}
