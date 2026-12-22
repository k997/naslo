package sync

// 端点注册域面(naslo-v6y):一台远端 NAS 的 SFTP 连接事实的持久化与
// 形状门。这是 syncsftp.Registry 的持久化权威——API 管理面(api 侧消费
// 者小接口)与装配注册表(cmd/nasd 快照)都经本面落库/读回;域不 import
// providers(archtest (a)),连接事实的协议消费在组合根投影。
//
// 凭据卫生:明文只过 Seal/Open 调用帧——本面只持有密封引用
// (credential_ref),记录/错误/日志永不携带材料(secret_store.go 同
// 裁决)。指纹是 TOFU 的落库事实:登记即操作员首连观察的钉扎,域层只
// 钉词形与可解码性;连接期的宿主钥不匹配由 transport typed
// SFTP_HOST_KEY_MISMATCH 拒绝,行内指纹绝不因连接改写。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 端点凭据的密封用途词(绑进密封信封 AD;其他用途一律拒绝开封)。
const PurposeSFTPCredential = "sync/sftp/credential"

// 端点认证方式词汇(落库 CHECK 与域校验同源)。
const (
	EndpointAuthPassword   = "PASSWORD"
	EndpointAuthPrivateKey = "PRIVATE_KEY"
)

// CredentialSealer 是端点凭据密封的消费侧端口(cmd/nasd 以 identity
// secret store 闭合,jfSealer/externalSealer 同构;域不 import identity
// ——archtest (a))。明文只过调用帧,实现方不得落行/日志。
type CredentialSealer interface {
	// Seal 把明文密封在 ref 名下(purpose 由实现方绑定);重复 ref 是
	// 重封(upsert),首封由调用方铸造新 ref。
	Seal(ctx context.Context, ref, purpose string, plaintext []byte) error
	// Open 在同一 purpose 下开封;任何失败(缺 ref/错 purpose/坏信封)
	// fail-closed typed 拒绝。
	Open(ctx context.Context, ref, purpose string) ([]byte, error)
}

// EndpointRecord 是一行 sync_endpoints:远端端点的注册事实。没有凭据
// 材料——只有密封引用。
type EndpointRecord struct {
	UID                string
	Name               string
	Host               string
	Port               int
	Username           string
	AuthMethod         string // PASSWORD | PRIVATE_KEY
	CredentialRef      string
	HostKeyFingerprint string // SHA256:<base64>(规范化形态)
	Root               string
	CreatedAt          string
	UpdatedAt          string
}

// EndpointSpec 是登记请求的域形状(唯一凭据材料字段二选一;两者只在本
// 结构体内存,落库前必须已被密封并替换为 CredentialRef)。
type EndpointSpec struct {
	Name               string
	Host               string
	Port               int
	Username           string
	AuthMethod         string
	Password           string // PASSWORD 必携
	PrivateKeyPEM      []byte // PRIVATE_KEY 必携
	KeyPassphrase      string // 可选,仅 PRIVATE_KEY
	HostKeyFingerprint string
	Root               string
}

// keyMaterialSeparator 划开 PRIVATE_KEY 密封材料里的 PEM 与口令:PEM
// 是 NUL-free ASCII,分隔符无歧义(naslo-jp03)。
const keyMaterialSeparator byte = 0x00

// credentialMaterial 返回登记请求里的凭据明文(密封入参;调用方用毕
// 即弃,本包不留存)。PRIVATE_KEY 携带口令时材料 = PEM + NUL + 口令——
// 口令不进材料就是登记成功、拨号必败的静默丢弃(naslo-jp03)。
func (s EndpointSpec) credentialMaterial() []byte {
	if s.AuthMethod == EndpointAuthPrivateKey {
		if s.KeyPassphrase == "" {
			return s.PrivateKeyPEM
		}
		out := make([]byte, 0, len(s.PrivateKeyPEM)+1+len(s.KeyPassphrase))
		out = append(out, s.PrivateKeyPEM...)
		out = append(out, keyMaterialSeparator)
		return append(out, s.KeyPassphrase...)
	}
	return []byte(s.Password)
}

// SplitPrivateKeyMaterial 拆开 PRIVATE_KEY 密封材料:首个 NUL 之前是
// PEM,之后是口令;无 NUL 的材料是裸 PEM(口令空)——修复前落库的
// 既有密封 blob 天然兼容。
func SplitPrivateKeyMaterial(material []byte) (pem []byte, passphrase string) {
	if i := bytes.IndexByte(material, keyMaterialSeparator); i >= 0 {
		return material[:i], string(material[i+1:])
	}
	return material, ""
}

// endpointFingerprint 域层的宿主钥指纹词形门:接受 "SHA256:<base64>"
// (标准或无 padding),返回规范化形态。行为锚是 providers/syncsftp 的
// normalizeFingerprint(真容器竖切逐字钉死);域不 import providers
// (archtest),两份实现的一致性由竖切与 API e2e 的真服务器腿持续钉住。
func endpointFingerprint(fp string) (string, error) {
	s := strings.TrimSpace(fp)
	if s == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"sync endpoint registration must pin a host key fingerprint (SHA256:...)",
			"field", "hostKeyFingerprint")
	}
	if !strings.HasPrefix(s, "SHA256:") {
		return "", errs.E(errs.CodeSchemaInvalid,
			"sync host key fingerprint must use the SHA256: form",
			"field", "hostKeyFingerprint")
	}
	trimmed := strings.TrimSuffix(strings.TrimPrefix(s, "SHA256:"), "=")
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(trimmed)
		if err != nil {
			return "", errs.E(errs.CodeSchemaInvalid,
				"sync host key fingerprint is not decodable base64",
				"field", "hostKeyFingerprint")
		}
	}
	if len(raw) != sha256.Size {
		return "", errs.E(errs.CodeSchemaInvalid,
			"sync host key fingerprint must be a SHA-256 digest",
			"field", "hostKeyFingerprint")
	}
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(raw), nil
}

// maxRootBytes 是 Root 存储词的字节预算(PATH_MAX 同源;与 vocab.go 的
// maxScopeBytes 同数值但语义独立——scope 是空间内相对词,Root 是远端
// 绝对路径注册事实)。
const maxRootBytes = 4096

// endpointRootRefusal 校验 Root 存储词的准入形状:空串是合法缺席
// ("" = 服务端默认目录,transport.go 头注钉死的语义);非空时必须绝对
// 路径、无 ".." 段、无 NUL、≤maxRootBytes。生产消费点
// (providers/syncsftp transport.scopePath)只 TrimSpace 后把 Root 整体
// 拼进远端路径——域词表在登记面收口,相对/可遍历/可携带 NUL 的根不
// 落库(archtest:域不 import providers,门在这里)。
func endpointRootRefusal(root string) (string, string) {
	switch {
	case root == "":
		return "", ""
	case !strings.HasPrefix(root, "/"):
		return "root", "sync endpoint root must be an absolute path or empty (the server default directory)"
	}
	for _, seg := range strings.Split(root, "/") {
		if seg == ".." {
			return "root", `sync endpoint root must not contain ".." segments`
		}
	}
	if strings.ContainsRune(root, 0) {
		return "root", "sync endpoint root must not contain NUL"
	}
	if len(root) > maxRootBytes {
		return "root", fmt.Sprintf("sync endpoint root exceeds %d bytes", maxRootBytes)
	}
	return "", ""
}

// endpointSpecRefusal 校验登记请求的域形状;"" = 合法。单一权威:API 面
// 零复制,装配投影零复制。
func endpointSpecRefusal(spec EndpointSpec) (string, string) {
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return "name", "sync endpoint requires a name"
	}
	if len(name) > 200 {
		return "name", "sync endpoint name must be at most 200 bytes"
	}
	host := strings.TrimSpace(spec.Host)
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " \t\r\n/") {
		return "host", "sync endpoint host must be a hostname or IP without whitespace"
	}
	if spec.Port < 1 || spec.Port > 65535 {
		return "port", "sync endpoint port must be within 1..65535"
	}
	user := strings.TrimSpace(spec.Username)
	if user == "" || len(user) > 128 {
		return "username", "sync endpoint requires a username of at most 128 bytes"
	}
	switch spec.AuthMethod {
	case EndpointAuthPassword:
		if spec.Password == "" {
			return "password", "PASSWORD auth requires a password"
		}
		if spec.PrivateKeyPEM != nil || spec.KeyPassphrase != "" {
			return "authMethod", "PASSWORD auth must not carry key material"
		}
	case EndpointAuthPrivateKey:
		if len(spec.PrivateKeyPEM) == 0 {
			return "privateKeyPem", "PRIVATE_KEY auth requires a PEM private key"
		}
		if spec.Password != "" {
			return "authMethod", "PRIVATE_KEY auth must not carry a password"
		}
	default:
		return "authMethod", "sync endpoint auth method must be PASSWORD or PRIVATE_KEY"
	}
	if _, err := endpointFingerprint(spec.HostKeyFingerprint); err != nil {
		return "hostKeyFingerprint", "sync endpoint registration must pin a decodable SHA256: host key fingerprint"
	}
	if field, msg := endpointRootRefusal(spec.Root); field != "" {
		return field, msg
	}
	return "", ""
}

// EndpointStore 是 sync_endpoints 的受理/读回面(生产 *sqlite.DB;域
// store.go 的 DB 端口同款)。方法并发安全(写走单写入口)。
type EndpointStore struct {
	db DB
}

// NewEndpointStore 包装一个已打开的控制库。
func NewEndpointStore(db DB) *EndpointStore { return &EndpointStore{db: db} }

// CreateEndpoint 密封并登记一个端点:凭据明文经 sealer 密封(ref 服务端
// 铸造),行落库后按「写后必观察」重读实际行返回。uid 由服务端铸造。
func (s *EndpointStore) CreateEndpoint(ctx context.Context, sealer CredentialSealer, spec EndpointSpec, audit ...AuditContext) (EndpointRecord, error) {
	if field, msg := endpointSpecRefusal(spec); field != "" {
		return EndpointRecord{}, errs.E(errs.CodeSchemaInvalid, "sync: "+msg, "field", field)
	}
	fp, err := endpointFingerprint(spec.HostKeyFingerprint)
	if err != nil {
		return EndpointRecord{}, err
	}
	if sealer == nil {
		return EndpointRecord{}, errInternal("sync: endpoint registration requires a credential sealer")
	}
	uid := ids.NewUID("sep-")
	ref := ids.NewUID("sec-")
	if err := sealer.Seal(ctx, ref, PurposeSFTPCredential, spec.credentialMaterial()); err != nil {
		return EndpointRecord{}, err
	}
	rec := EndpointRecord{
		UID:                uid,
		Name:               strings.TrimSpace(spec.Name),
		Host:               strings.TrimSpace(spec.Host),
		Port:               spec.Port,
		Username:           strings.TrimSpace(spec.Username),
		AuthMethod:         spec.AuthMethod,
		CredentialRef:      ref,
		HostKeyFingerprint: fp,
		Root:               spec.Root,
	}
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := insertEndpointTx(ctx, tx, rec, time.Now().UTC()); err != nil {
			return err
		}
		return appendSyncAuditTx(ctx, tx, syncAuditContext(audit), auditActionSyncEndpointRegister, uid, auditResultOK,
			map[string]string{
				"endpoint_kind":    "SFTP",
				"host":             rec.Host,
				"port":             fmt.Sprintf("%d", rec.Port),
				"host_fingerprint": fp,
			})
	})
	if err != nil {
		// 行落账失败时回收已铸的密封信封(naslo-waux6):Seal 先于 Mutate,
		// 失败直接上抛会留下不可寻址的凭据材料残留在 secret_blobs,超出
		// 目的存续期且无回收面——与 DeleteEndpoint 腿「行与信封同生共死」
		// (naslo-ggo4,DeleteSecret 同一写面)对称。best-effort:回收失败
		// 只记日志,不掩盖原始落账失败(失败路径的残留由下一轮同 ref
		// 覆写或人工处置)。
		if derr := s.db.Mutate(ctx, func(tx *sql.Tx) error {
			return opdb.New(tx).DeleteSecret(ctx, ref)
		}); derr != nil {
			log.Printf("sync: endpoint registration failed and its sealed envelope %s could not be reclaimed: %v", ref, derr)
		}
		return EndpointRecord{}, err
	}
	// 写后必观察:重读实际行,密封引用与钉扎指纹以库内事实为准。
	var out EndpointRecord
	err = s.db.Read(ctx, func(q sqlite.Querier) error {
		out, err = getEndpointTx(ctx, q, uid)
		return err
	})
	if err != nil {
		return EndpointRecord{}, err
	}
	if out.CredentialRef != ref || out.HostKeyFingerprint != fp || out.UID != uid {
		return EndpointRecord{}, errInternal("sync: endpoint re-read after registration does not match the written fact")
	}
	return out, nil
}

// ListEndpoints 返回全部端点行(登记簿是部署级事实,无分页需求;行数
// 是操作员手动登记量级)。空表如实答空切片。
func (s *EndpointStore) ListEndpoints(ctx context.Context) ([]EndpointRecord, error) {
	var out []EndpointRecord
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSyncEndpoints(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			out = append(out, mapEndpointRecord(row.Uid, row.Name, row.Host, row.Port,
				row.Username, row.AuthMethod, row.CredentialRef, row.HostKeyFingerprint,
				row.Root, row.CreatedAt, row.UpdatedAt))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []EndpointRecord{}
	}
	return out, nil
}

// GetEndpoint 按 UID 读一行;未知 UID typed NOT_FOUND。
func (s *EndpointStore) GetEndpoint(ctx context.Context, uid string) (EndpointRecord, error) {
	var out EndpointRecord
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getEndpointTx(ctx, q, uid)
		return err
	})
	return out, err
}

// DeleteEndpoint 移除一行(CAS 语义:未知 UID typed NOT_FOUND,调用方
// 视图已过期不静默成功),并在同一写事务内销毁该行的密封凭据信封
// (naslo-ggo4:行与信封同生共死)。v1 裁决「行删除不回删密封 blob、
// 材料以孤儿信封永存」由本票收回——同事务销毁使「端点已删、材料还在」
// 这个状态在库内不可表示,不需要第二套垃圾账本,也不留待管理面回收。
// 销毁后按写后必观察重读信封:仍读得到 = typed INTERNAL(销毁未发生,
// 绝不冒充成功)。信封销毁不影响本动词的 CAS 语义与审计事实;审计
// details 不携带密封凭据引用(§12 白名单禁列)。历史遗留的孤儿信封
// (本票生效前删除的端点所留)不再新增,既有残留只能靠库外清理——
// 不为此发明回收面(无已确认需求,工程纪律 10)。
func (s *EndpointStore) DeleteEndpoint(ctx context.Context, uid string, audit ...AuditContext) error {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		rec, err := getEndpointTx(ctx, tx, uid)
		if err != nil {
			return err
		}
		// 引用核查(naslo-19a4n):行与凭据在本事务内同生共死且不可逆
		// ——仍以本端点(端点 UID 即注册键,job 的 EndpointRef.StorageUID
		// 对它寻址)为 Source/Destination 的 job 会在此后每轮 run 于
		// endpointFor 处 SCHEMA_INVALID「no registration」永不自愈。删除
		// 资源 ≠ 删除数据:job 行/基线/run 史照旧保留,但可用性面必须
		// 诚实拒绝并列出引用,不静默废掉 N 个任务。
		rows, rerr := tx.QueryContext(ctx,
			`SELECT uid FROM sync_jobs WHERE source_storage = ? OR destination_storage = ?`, uid, uid)
		if rerr != nil {
			return rerr
		}
		var refs []string
		for rows.Next() {
			var jobUID string
			if err := rows.Scan(&jobUID); err != nil {
				rows.Close()
				return err
			}
			refs = append(refs, jobUID)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(refs) > 0 {
			sort.Strings(refs)
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("sync: endpoint %s is still referenced by %d sync job(s): %s; delete or re-target the job(s) first (the endpoint row and its sealed credential are destroyed irreversibly together)", uid, len(refs), strings.Join(refs, ", ")),
				"uid", uid, "referencedBy", strings.Join(refs, ","))
		}
		n, err := opdb.New(tx).DeleteSyncEndpoint(ctx, uid)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.E(errs.CodeNotFound, "sync: no such endpoint", "uid", uid)
		}
		if n != 1 {
			return errInternal(fmt.Sprintf("sync: endpoint delete affected %d rows, want 1", n))
		}
		_, err = opdb.New(sqlite.ReadOnly{Querier: tx}).GetSyncEndpoint(ctx, uid)
		if !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeInternal, "sync: deleted endpoint remains on transactional readback", "uid", uid)
		}
		if err := opdb.New(tx).DeleteSecret(ctx, rec.CredentialRef); err != nil {
			return fmt.Errorf("sync: destroy sealed credential %s of endpoint %s: %w", rec.CredentialRef, uid, err)
		}
		if _, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSecret(ctx, rec.CredentialRef); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeInternal,
				"sync: the sealed credential of a deleted endpoint survived its destruction readback",
				"uid", uid)
		}
		return appendSyncAuditTx(ctx, tx, syncAuditContext(audit), auditActionSyncEndpointRemove, uid, auditResultOK,
			map[string]string{
				"endpoint_kind":    "SFTP",
				"host":             rec.Host,
				"port":             fmt.Sprintf("%d", rec.Port),
				"host_fingerprint": rec.HostKeyFingerprint,
			})
	})
	return err
}

// insertEndpointTx 在调用方事务内落一行(RowsAffected 两段式)。
func insertEndpointTx(ctx context.Context, tx *sql.Tx, rec EndpointRecord, now time.Time) error {
	stamp := jsonx.FormatTime(now)
	n, err := opdb.New(tx).InsertSyncEndpoint(ctx, opdb.InsertSyncEndpointParams{
		Uid: rec.UID, Name: rec.Name, Host: rec.Host, Port: int64(rec.Port),
		Username: rec.Username, AuthMethod: rec.AuthMethod, CredentialRef: rec.CredentialRef,
		HostKeyFingerprint: rec.HostKeyFingerprint, Root: rec.Root, CreatedAt: stamp, UpdatedAt: stamp,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errInternal("sync: endpoint insert affected %d rows, want 1")
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSyncEndpoint(ctx, rec.UID)
	if err != nil {
		return err
	}
	if stored.Uid != rec.UID || stored.Name != rec.Name || stored.Host != rec.Host ||
		stored.Port != int64(rec.Port) || stored.Username != rec.Username ||
		stored.AuthMethod != rec.AuthMethod || stored.CredentialRef != rec.CredentialRef ||
		stored.HostKeyFingerprint != rec.HostKeyFingerprint || stored.Root != rec.Root ||
		stored.CreatedAt != stamp || stored.UpdatedAt != stamp {
		return errs.E(errs.CodeInternal, "sync: inserted endpoint differs from its transactional readback", "uid", rec.UID)
	}
	return nil
}

// getEndpointTx 按 UID 读一行;未知 UID typed NOT_FOUND。
func getEndpointTx(ctx context.Context, q sqlite.Querier, uid string) (EndpointRecord, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSyncEndpoint(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return EndpointRecord{}, errs.E(errs.CodeNotFound, "sync: no such endpoint", "uid", uid)
	}
	if err != nil {
		return EndpointRecord{}, err
	}
	return mapEndpointRecord(row.Uid, row.Name, row.Host, row.Port, row.Username,
		row.AuthMethod, row.CredentialRef, row.HostKeyFingerprint, row.Root,
		row.CreatedAt, row.UpdatedAt), nil
}

// mapEndpointRecord transfers each selected column into the domain record.
func mapEndpointRecord(uid, name, host string, port int64, username, authMethod,
	credentialRef, hostKeyFingerprint, root, createdAt, updatedAt string) EndpointRecord {
	return EndpointRecord{
		UID: uid, Name: name, Host: host, Port: int(port), Username: username,
		AuthMethod: authMethod, CredentialRef: credentialRef,
		HostKeyFingerprint: hostKeyFingerprint, Root: root,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
}
