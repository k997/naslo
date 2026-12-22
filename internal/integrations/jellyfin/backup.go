// backup.go — §5.11 Jellyfin 备份与恢复(控制面;管理 key 专用)。
//
// 实测钉死(12.1.0):
//   - POST /Backup/Create {} → 200,响应 = {ServerVersion,BackupEngine
//     Version,DateCreated,Path,Options{Metadata,Trickplay,Subtitles,
//     Database}};与库扫描互斥——扫描运行中上游 500,消息逐字含
//     "Cannot create a backup while a library scan is running"(诚实
//     瞬态:先观察 ScanStatus 再创建,不盲重试,原则 4/6);
//   - 备份还有盘面硬前提(naslo-ji7 取证实钉,2026-10-06):备份目录
//     /config/data/backups 所在文件系统须 ≥5GiB 空闲,否则 500
//     InvalidOperationException("...does not have at least '5GiB' free
//     space");该 500 响应体是泛化 "Error processing request",真实原因
//     只在服务器日志——盘面前提属部署事实,消费方须先观测容量再创建;
//   - GET /Backup → 清单数组(形状同上);
//   - GET /Backup/Manifest?path= → 清单;
//   - POST /Backup/Restore {ArchiveFileName} → 接受后服务端重启
//     (§5.11:恢复后必须重新验证实例身份/版本/管理 key ——见
//     service.go VerifyAfterRestore)。
//
// README §5.11/§11.6:Jellyfin application backup ≠ 电影/音乐原始文件
// 备份;Naslo 恢复点把"应用备份 + 集成元数据/凭据引用 + Shared Folder
// 原始数据的独立保护状态"视为不同组成(编排层职责,本面只提供应用备
// 份事实)。
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"naslo/internal/errs"
)

// BackupEntry 是一个备份的实测投影。
type BackupEntry struct {
	ServerVersion       string `json:"serverVersion"`
	BackupEngineVersion string `json:"backupEngineVersion"`
	DateCreated         string `json:"dateCreated"`
	// Path 是备份压缩包的容器内路径(GET /Backup/Manifest 的入参)。
	Path    string `json:"path"`
	Options struct {
		Metadata  bool `json:"metadata"`
		Trickplay bool `json:"trickplay"`
		Subtitles bool `json:"subtitles"`
		Database  bool `json:"database"`
	} `json:"options"`
}

// errScanRunning 是上游互斥事实的可辨识子串(实测 WRN/500 消息逐字)。
const errScanRunning = "Cannot create a backup while a library scan is running"

// CreateBackup 创建一次应用级备份。扫描运行中返回 typed DEPENDENCY_
// BLOCKED 的可行动词(先等扫描结束;调用方决定重试)。分诊事实源是上游
// 500 的响应体逐字句,但它不进客户端信封(naslo-9n2z0 腿②:响应体不进
// wire 细节)——体片段经 upstreamBodyFragmentOf 的非 wire 载体读取,原
// 始体词已由 upstreamError 落服务端日志;上游逐字句不再随 details 上屏。
func (e endpoint) CreateBackup(ctx context.Context) (BackupEntry, error) {
	// 实测:POST 必须携带 JSON 体与 Content-Type(空体 → 上游 415)。
	var out BackupEntry
	if err := e.call(ctx, http.MethodPost, "/Backup/Create", nil, []byte("{}"), &out); err != nil {
		if fragment, ok := upstreamBodyFragmentOf(err); ok && strings.Contains(fragment, errScanRunning) {
			return BackupEntry{}, errs.E(errs.CodeDependencyBlocked,
				"jellyfin cannot create a backup while a library scan is running; observe ScanStatus and retry once it is idle")
		}
		return BackupEntry{}, err
	}
	if out.Path == "" {
		return BackupEntry{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			"jellyfin backup creation answered without the archive path")
	}
	return out, nil
}

// ListBackups 列出应用级备份。
func (e endpoint) ListBackups(ctx context.Context) ([]BackupEntry, error) {
	raw, err := e.callBody(ctx, http.MethodGet, "/Backup")
	if err != nil {
		return nil, err
	}
	var out []BackupEntry
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin backup list is not the pinned contract JSON: %v", err))
	}
	return out, nil
}

// BackupManifest 读回一个备份的清单(§5.11 恢复前的身份核对事实)。
func (e endpoint) BackupManifest(ctx context.Context, path string) (BackupEntry, error) {
	raw, err := e.callBody(ctx, http.MethodGet, "/Backup/Manifest", "path", path)
	if err != nil {
		return BackupEntry{}, err
	}
	var out BackupEntry
	if err := json.Unmarshal(raw, &out); err != nil {
		return BackupEntry{}, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin backup manifest is not the pinned contract JSON: %v", err))
	}
	return out, nil
}

// RestoreBackup 触发应用级恢复(ArchiveFileName 是备份包文件名;上游
// 接受后服务端重启)。返回值只证明"上游接受了恢复请求"——恢复结局的
// 证据是恢复后的实例重验(service.go VerifyAfterRestore),不是这里的
// 响应码。
func (e endpoint) RestoreBackup(ctx context.Context, archiveFileName string) error {
	body := []byte(fmt.Sprintf(`{"ArchiveFileName":%q}`, archiveFileName))
	return e.call(ctx, http.MethodPost, "/Backup/Restore", nil, body, nil)
}
