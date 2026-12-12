// Package services 承载跨仓储的用例逻辑。
//
// 这里不放 HTTP、不放 SQL：只把「仓储 + 领域规则」串起来，
// 便于单测，也让 handler 保持薄。
package services

import (
	"context"
	"fmt"

	"invoice/server/internal/domain/completeness"
	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
	"invoice/server/internal/storage"
)

// StatusService 按材料完整性推导记录状态。
type StatusService struct {
	Materials repositories.MaterialRepo
	Files     *storage.Store
}

// NewStatusService 构造状态服务。
func NewStatusService(m repositories.MaterialRepo, f *storage.Store) *StatusService {
	return &StatusService{Materials: m, Files: f}
}

// Derive 依据 design-v1.5 §1.2 计算记录「现在应该」处于哪个状态。
//
//   - inv_type=2（已报销）是终态，不再判定；
//   - inv_type=3（待修订）是流程态，不参与判定；
//   - 其余按必需材料是否齐全，落回 1（已处理）或 0（未处理）。
//
// 「已提供」= 材料行存在、文件可读、大小大于 0，由 FileStore 判定，
// 仓储本身不碰文件系统（这是评审那条分层的直接落实）。
func (s *StatusService) Derive(ctx context.Context, inv models.Invoice) (models.InvType, error) {
	if !completeness.NeedsEvaluation(inv.InvType) {
		return inv.InvType, nil
	}
	return s.Evaluate(ctx, inv)
}

// Evaluate 无视记录当前状态，只看材料给出 0（未处理）或 1（已处理）。
//
// 「提交」（待修订 → 未处理/已处理）要用这个方法：待修订按设计不参与判定，
// 但提交时必须强行按材料重新算一次，否则会把 3 当结果写回去。
func (s *StatusService) Evaluate(ctx context.Context, inv models.Invoice) (models.InvType, error) {
	materials, err := s.Materials.ListByInvoice(ctx, inv.ID)
	if err != nil {
		return models.InvUnprocessed, fmt.Errorf("services: 读取材料失败: %w", err)
	}

	readable := make(map[models.MaterialType]bool, len(materials))
	for _, m := range materials {
		if m.Type == "" {
			continue
		}
		if s.Files.Exists(m.Path) {
			readable[m.Type] = true
		}
	}

	if completeness.Evaluate(inv.ExpenseType, readable).Complete {
		return models.InvProcessed, nil
	}
	return models.InvUnprocessed, nil
}

// Issues 返回「每个必需项」的可读状态，供详情页展示。
//
// 未要求的材料返回 not_required，避免前端把「不需要」显示成「缺失」。
func (s *StatusService) Issues(ctx context.Context, inv models.Invoice) ([]Issue, error) {
	materials, err := s.Materials.ListByInvoice(ctx, inv.ID)
	if err != nil {
		return nil, fmt.Errorf("services: 读取材料失败: %w", err)
	}
	have := make(map[models.MaterialType]bool, len(materials))
	for _, m := range materials {
		if m.Type == "" {
			continue
		}
		if s.Files.Exists(m.Path) {
			have[m.Type] = true
		}
	}

	required := completeness.Required(inv.ExpenseType)
	requiredSet := make(map[models.MaterialType]bool, len(required))
	for _, k := range required {
		requiredSet[k] = true
	}

	out := make([]Issue, 0, len(models.AllMaterialTypes))
	for _, k := range models.AllMaterialTypes {
		switch {
		case !requiredSet[k]:
			out = append(out, Issue{MaterialType: k, Status: IssueNotRequired})
		case have[k]:
			out = append(out, Issue{MaterialType: k, Status: IssueProvided})
		default:
			out = append(out, Issue{MaterialType: k, Status: IssueMissing})
		}
	}
	return out, nil
}

// IssueStatus 对应 openapi 的 IssueStatus。
type IssueStatus string

const (
	IssueProvided    IssueStatus = "provided"
	IssueMissing     IssueStatus = "missing"
	IssueNotRequired IssueStatus = "not_required"
)

// Issue 对应 openapi 的 Issue。
type Issue struct {
	MaterialType models.MaterialType `json:"material_type"`
	Status       IssueStatus         `json:"status"`
}
