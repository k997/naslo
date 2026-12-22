package immich

// backup.go — §6.14 Immich 备份面客户端(管理面:x-api-key)。固定版本
// OpenAPI(v3.2.4):
//
//	POST /api/jobs                        → 204(JobCreateDto{name};
//	    ManualJobName 词表含 "backup-database")
//	GET  /api/admin/database-backups      → DatabaseBackupListResponseDto
//	GET  /api/admin/database-backups/{filename} → 备份文件字节流
//
// 事实源(immich.md §6.14 逐字):数据库备份不含照片/视频原始文件;一个
// 可恢复的 Photos 恢复点 = 数据库备份 + Managed Library 原始数据 + 版本/
// 配置 + Naslo 集成元数据/凭据引用 + External Library 引用关系。备份编
// 排是恢复点域的职责(VM/恢复票),本包只提供上游原语;矩阵 #16/17 的
// 真栈腿按 apps 契约矩阵头注的既定裁决落 VM/后续轮。

import (
	"context"
	"net/http"
	"net/url"

	"naslo/internal/errs"
)

// BackupDatabaseJobName 是 §6.14 数据库备份作业的上游词(ManualJobName
// 枚举逐字)。
const BackupDatabaseJobName = "backup-database"

// CreateDatabaseBackup 入队一次数据库备份(§6.14;204 = 已入队,完成与
// 否以下一轮 ListDatabaseBackups 的盘面为准——写后必观察,原则 1)。
func CreateDatabaseBackup(ctx context.Context, client *http.Client, baseURL, apiKey string) error {
	if apiKey == "" {
		return errs.E(errs.CodeSchemaInvalid, "database backup requires the management key", "field", "apiKey")
	}
	return apiKeyDoJSON(ctx, client, baseURL, http.MethodPost, "/api/jobs", apiKey,
		struct {
			Name string `json:"name"`
		}{BackupDatabaseJobName}, exact(http.StatusNoContent), nil)
}

// DatabaseBackup 是一个备份文件的最小观测(DatabaseBackupDto 逐字)。
type DatabaseBackup struct {
	Filename string `json:"filename"`
	Filesize int64  `json:"filesize"`
	Timezone string `json:"timezone"`
}

// ListDatabaseBackups 列出实例的数据库备份(§6.14;空表 = 尚无备份,
// 诚实缺席)。
func ListDatabaseBackups(ctx context.Context, client *http.Client, baseURL, apiKey string) ([]DatabaseBackup, error) {
	if apiKey == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "database backup listing requires the management key", "field", "apiKey")
	}
	var out struct {
		Backups []DatabaseBackup `json:"backups"`
	}
	if err := apiKeyDoJSON(ctx, client, baseURL, http.MethodGet, "/api/admin/database-backups", apiKey, nil, ok2xx, &out); err != nil {
		return nil, err
	}
	return out.Backups, nil
}

// DownloadDatabaseBackupPath 拼一个备份文件的下载路径(§6.14;filename
// 经查询转义进路径段;文件字节流走 StreamAssetFile,§11.4 不整文件缓冲)。
func DownloadDatabaseBackupPath(filename string) string {
	return "/api/admin/database-backups/" + url.PathEscape(filename)
}
