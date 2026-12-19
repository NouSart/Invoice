package handlers

import (
	"time"

	"invoice/server/internal/models"
)

// dbTimeLayout 是数据库时间列的格式（14 位）。
const dbTimeLayout = "20060102150405"

// toRFC3339 把库里的 14 位时间转成 API 的 RFC3339；空串保持空。
func toRFC3339(s string) string {
	if s == "" {
		return ""
	}
	t, err := time.ParseInLocation(dbTimeLayout, s, time.Local)
	if err != nil {
		return ""
	}
	return t.Format(time.RFC3339)
}

// nowStamp 返回库格式的当前时间（14 位）。
func nowStamp() string { return time.Now().Format(dbTimeLayout) }

// permissions 对应 openapi 的 Permissions schema。
type permissions struct {
	AcCmt    bool `json:"ac_cmt"`
	AcCheck  bool `json:"ac_check"`
	AcExport bool `json:"ac_export"`
	AcSet    bool `json:"ac_set"`
	AcList   bool `json:"ac_list"`
}

// userResp 对应 openapi 的 User schema。
//
// 不输出 pass_hash：它是库里的列，不该出现在任何响应里。
type userResp struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Status      int         `json:"status"`
	Permissions permissions `json:"permissions"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
	LastLoginAt *string     `json:"last_login_at"`
}

// toUserResp 把库行映射成响应体。
func toUserResp(u models.User) userResp {
	out := userResp{
		ID:     u.ID,
		Name:   u.Name,
		Status: u.Status,
		Permissions: permissions{
			AcCmt:    u.AcCmt,
			AcCheck:  u.AcCheck,
			AcExport: u.AcExport,
			AcSet:    u.AcSet,
			AcList:   u.AcList,
		},
		CreatedAt: toRFC3339(u.CreatedAt),
		UpdatedAt: toRFC3339(u.UpdatedAt),
	}
	if u.LastLoginAt != "" {
		v := toRFC3339(u.LastLoginAt)
		out.LastLoginAt = &v
	}
	return out
}
