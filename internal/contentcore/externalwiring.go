package contentcore

// externalwiring.go — 外部仓库登记面的生产适配器(naslo-dpt.4 持久化
// 补齐:登记簿落 control DB,装配按 EnableExternalRepos 的整体接线纪律
// 把引擎开口、密封面与登记簿一次注入)。形状来源与 resticengine.go 同
// 款:internal/domain/protection/external_vertical_test.go 的
// externalResticAdapter(真 restic 0.19.1 登记→浏览→恢复全链竖切钉住
// 的装配形状)上移到组合根;密封面与 media_wiring.go 的 jfSealer 同构
// ——identity secret store(SealSecret/OpenSecret,purpose 绑进信封
// AD)之上的零逻辑转调,ref 由调用方铸造(ids.NewUID("sec-"),jellyfin
// service.go 同词)。领域永不 import Provider 包(architecture.md §2),
// 类型投影在本组合根闭合。
//
// 错误翻译纪律(竖切 translateResticErr 逐字):观察到的 restic 非零
// 退出(如 `cat config` exit 12 的错误口令)→ typed
// DEPENDENCY_BLOCKED——"仓库拒绝打开或读"是依赖的既成事实,不是重试
// 项;kill/启动拒绝保持 executil typing 原样透传(可证明零副作用)。
// 竖切对该翻译做过实机钉死(错误口令登记被拒,DEPENDENCY_BLOCKED)。

import (
	"context"
	"database/sql"
	"strings"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/protection"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/ids"
	"naslo/internal/providers/restic"
	"naslo/internal/sqlite"
)

// 编译期钉:两个适配器各自满足域端口;接口改形编译即红,不静默漂移。
var (
	_ protection.ExternalRepoEngine        = externalResticEngine{}
	_ protection.SecretSealer              = externalSealer{}
	_ protection.ExternalRepoAuditAppender = externalRepoAuditAdapter{}
)

type externalRepoAuditAdapter struct{}

func (externalRepoAuditAdapter) AppendExternalRepoAuditTx(ctx context.Context, tx *sql.Tx, event protection.ExternalRepoAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source:  audit.Source(event.Source),
		ActorID: event.ActorID,
		Action:  audit.Action(event.Action),
		Target:  event.Target,
		Result:  audit.Result(event.Result),
		Details: event.Details,
	})
}

// externalResticEngine opens one read-only external session per
// (location, password); the certified-series lock rides the open
// (qualification leg, 竖切同形). The session's four verbs are reads and
// extraction into a caller-owned staging dir — 登记≠接管 rides the port,
// the adapter has nothing to police.
type externalResticEngine struct{}

func (externalResticEngine) OpenExternalSession(ctx context.Context, location string, credentials protection.ExternalRepoCredentials) (protection.ExternalRepoSession, error) {
	cfg := restic.Config{Location: location, Password: credentials.Password}
	if strings.HasPrefix(location, "s3:") {
		facts, err := restic.ParseS3Location(location)
		if err != nil {
			return nil, translateExternalResticErr(err)
		}
		s3 := &restic.S3Session{
			Endpoint:  facts.Endpoint,
			Bucket:    facts.Bucket,
			Prefix:    facts.Prefix,
			AccessKey: credentials.S3AccessKeyID,
			SecretKey: credentials.S3SecretKey,
			UseTLS:    facts.UseTLS,
		}
		cfg.Location = s3.Location()
		cfg.S3 = s3
	}
	repo, err := restic.New(cfg)
	if err != nil {
		return nil, translateExternalResticErr(err)
	}
	v, err := repo.LockVersion(ctx)
	if err != nil {
		return nil, translateExternalResticErr(err)
	}
	return externalResticSession{repo: repo, version: v}, nil
}

// externalResticSession adapts one opened restic.Repo to the read-only
// external session port (cat config + snapshots + ls + restore, 竖切同形).
type externalResticSession struct {
	repo    *restic.Repo
	version restic.Version
}

func (s externalResticSession) Verify(ctx context.Context) (protection.ExternalRepoFacts, error) {
	cfg, err := s.repo.Config(ctx)
	if err != nil {
		return protection.ExternalRepoFacts{}, translateExternalResticErr(err)
	}
	snaps, err := s.repo.Snapshots(ctx, nil)
	if err != nil {
		return protection.ExternalRepoFacts{}, translateExternalResticErr(err)
	}
	return protection.ExternalRepoFacts{
		RepoID:        cfg.ID,
		FormatVersion: cfg.Version,
		EngineSeries:  s.version.Series(),
		EngineVersion: s.version.String(),
		SnapshotCount: len(snaps),
	}, nil
}

func (s externalResticSession) ListSnapshots(ctx context.Context) ([]protection.ExternalSnapshot, error) {
	snaps, err := s.repo.Snapshots(ctx, nil)
	if err != nil {
		return nil, translateExternalResticErr(err)
	}
	out := make([]protection.ExternalSnapshot, 0, len(snaps))
	for _, sn := range snaps {
		out = append(out, protection.ExternalSnapshot{
			ID: sn.ID, ShortID: sn.ShortID, Time: sn.Time,
			Paths: sn.Paths, Tags: sn.Tags, Hostname: sn.Hostname, Username: sn.Username,
		})
	}
	return out, nil
}

func (s externalResticSession) Inventory(ctx context.Context, snapshotID string) ([]protection.ExternalNode, error) {
	entries, err := s.repo.Ls(ctx, snapshotID)
	if err != nil {
		return nil, translateExternalResticErr(err)
	}
	out := make([]protection.ExternalNode, 0, len(entries))
	for _, e := range entries {
		out = append(out, protection.ExternalNode{Path: e.Path, Type: e.Type, Size: e.Size, Mode: e.Mode})
	}
	return out, nil
}

func (s externalResticSession) Dump(ctx context.Context, snapshotID, name string) (protection.DumpStream, error) {
	stream, err := s.repo.Dump(ctx, snapshotID, name)
	if err != nil {
		return nil, translateExternalResticErr(err)
	}
	return externalDumpStream{stream: stream}, nil
}

type externalDumpStream struct{ stream *executil.Stream }

func (s externalDumpStream) Read(p []byte) (int, error) { return s.stream.Stdout.Read(p) }
func (s externalDumpStream) Close() error               { return s.stream.Stdout.Close() }
func (s externalDumpStream) Wait() error {
	_, err := s.stream.Wait()
	return translateExternalResticErr(err)
}

// translateExternalResticErr renders an observed restic exit as the
// domain's typed dependency refusal (竖切 translateResticErr 的组合根
// 副本;kill/启动拒绝原样透传).
func translateExternalResticErr(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := restic.AsExitError(err); ok {
		return errs.E(errs.CodeDependencyBlocked, "the repository refuses to open or read: "+err.Error())
	}
	return err
}

// externalSealer realizes protection.SecretSealer over the identity
// secret store: Seal mints a fresh "sec-" ref and lands the sealed blob
// (purpose binds into the envelope AD), Open retrieves under the same
// purpose. The material crosses only these call frames and never enters a
// registration row, error, or log (凭据卫生 canary 在域面钉死).
type externalSealer struct {
	db *sqlite.DB
	mk *identity.MasterKey
}

func (s externalSealer) Seal(ctx context.Context, purpose string, plaintext []byte) (string, error) {
	ref := ids.NewUID("sec-")
	if _, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext); err != nil {
		return "", err
	}
	return ref, nil
}

func (s externalSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}
