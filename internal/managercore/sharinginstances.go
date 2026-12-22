package managercore

// sharinginstances.go — 实例读面(api.SharingInstancesSurface 的生产实现;
// naslo-ipkw7.4 影响面预检 + naslo-6gtip 登记清单,接口见
// internal/api/sharing_instances.go)。
//
// 语义来源(architecture.md §4.1):naslo 在管理实例前必须先说明「这次动
// 作会碰到哪些资源」,由操作方确认;本实现只读、零副作用,资源清单按
// Provider 分派到本装配已接线的面。清单来源必须是真实渲染输入(所以
// 「换一份配置会改掉哪些 share / 监听 / 账号」是事实而不是估计)。登记
// 清单(§3.2)是同一只读面的另一半:实例由本 NAS 装配时自动铸造登记,
// 产品面如实列出本机登记行,不做外部实例发现。
//
// 诚实边界:
//   - 未知实例 UID → 登记面 typed NOT_FOUND 逐字透传;动作词表外 → typed
//     SCHEMA_INVALID(词汇单点在 providers/instance)。
//   - 面未接线或渲染输入当前不可构造时,清单只陈述已知的静态面并附一句
//     说明——不猜内部形状、不编造条数。整份配置类动作的清单永不为空
//     (instance.Impact.Validate 的硬要求:空清单不诚实)。
//   - 不申报授权(角色门在 API 面逐请求检查);不影响身份连续性判定。

import (
	"context"
	"fmt"
	"os"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/gerbera"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/nfs"
	"naslo/internal/providers/s3gateway"
	"naslo/internal/providers/smb"
	"naslo/internal/sqlite"
)

// managerSharingInstances 是实例读面的装配事实:库 + 本装配已接线的协议
// 面(nil 成员 = 该协议面未接线,清单按类别词如实说明)。
type managerSharingInstances struct {
	db *sqlite.DB
	s  *sharingWiring
}

// 编译期钉:本层满足 api 的消费者侧接口。
var _ api.SharingInstancesSurface = managerSharingInstances{}

// List 投影本装配登记的全部实例行(naslo-6gtip;纯读,零派生)。行序由
// 登记查询单点钉死(ListInstanceRegistrations 的 ORDER BY provider, id,
// TEXT 默认 BINARY 字节序);空库如实 [](make 空切片,wire 上是 [] 不是
// null)。清单是本机登记行,不是发现结果——外部/未登记实例如实不在列。
func (m managerSharingInstances) List(ctx context.Context) ([]api.SharingInstanceListView, error) {
	recs, err := instance.List(ctx, m.db)
	if err != nil {
		return nil, err
	}
	views := make([]api.SharingInstanceListView, 0, len(recs))
	for _, rec := range recs {
		views = append(views, api.SharingInstanceListView{
			InstanceUID:    rec.UID,
			Provider:       rec.Provider,
			Creation:       string(rec.Creation),
			IdentityState:  string(rec.IdentityState),
			CreationMarker: rec.CreationMarker,
			CreatedAt:      jsonx.FormatTime(rec.CreatedAt),
			UpdatedAt:      jsonx.FormatTime(rec.UpdatedAt),
		})
	}
	return views, nil
}

// InstanceImpact 预检一次实例动作的影响资源(纯读)。
func (m managerSharingInstances) InstanceImpact(ctx context.Context, instanceUID, action string) (api.SharingInstanceImpactView, error) {
	rec, err := instance.Resolve(ctx, m.db, instanceUID)
	if err != nil {
		return api.SharingInstanceImpactView{}, err
	}
	a := instance.Action(action)
	if !instance.KnownAction(a) {
		return api.SharingInstanceImpactView{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("instance action %q is not in the vocabulary (config.apply, users.write, process.start, process.stop)", action),
			"field", "action")
	}
	imp := instance.Impact{
		InstanceUID: rec.UID,
		Provider:    rec.Provider,
		Action:      a,
		Affected:    m.affectedFor(ctx, rec, a),
		Reason:      impactReason(rec.Provider, a),
	}
	if err := imp.Validate(); err != nil {
		return api.SharingInstanceImpactView{}, err
	}
	return api.SharingInstanceImpactView{
		InstanceUID: imp.InstanceUID,
		Provider:    imp.Provider,
		Action:      action,
		Affected:    imp.Affected,
		Reason:      imp.Reason,
	}, nil
}

// affectedFor 按 Provider 分派受影响资源清单。渲染输入当前不可构造时
// (证据通道失效、外部漂移等)不猜条数:清单保留静态面并附一句成因,让
// 操作方知道「这次预检没看到完整清单」——预检是只读呈现,不因派生失败
// 拒绝(拒绝会让实例级动作在漂移期完全无法预检,而预检正是处理漂移前
// 要看的第一个面)。
func (m managerSharingInstances) affectedFor(ctx context.Context, rec instance.Record, a instance.Action) []string {
	switch {
	case rec.Provider == smb.ProviderKind:
		return m.smbAffected(ctx, a)
	case rec.Provider == ftpsftp.ProviderKind:
		return m.sftpAffected(ctx, a)
	case rec.Provider == nfs.ProviderKind:
		return m.nfsAffected(ctx, a)
	case rec.Provider == gerbera.ProviderKind:
		return m.gerberaAffected(ctx, a)
	case rec.Provider == s3gateway.ProviderKind:
		return m.s3GatewayAffected(ctx, a)
	default:
		return []string{fmt.Sprintf("the %s instance's shared management state (this assembly wires no instance face for provider %q)", rec.Provider, rec.Provider)}
	}
}

func (m managerSharingInstances) smbAffected(ctx context.Context, a instance.Action) []string {
	switch a {
	case instance.ActionConfigApply:
		affected := []string{"[global] baseline (protocol floor, guest off, listener pin)"}
		if m.s.smb != nil {
			if in, err := m.s.renderInputSMB(ctx); err == nil {
				for _, sh := range in.Shares {
					affected = append(affected, "share "+sh.Name)
				}
			} else {
				affected = append(affected, fmt.Sprintf("the share list could not be derived right now (%v); the checklist above is the static face only", err))
			}
		}
		return affected
	case instance.ActionUsersWrite:
		return []string{"the shared user/directory mapping face (smb accounts)"}
	default:
		return []string{"the registered smb instance process (smbd on the NAS-managed config)"}
	}
}

func (m managerSharingInstances) sftpAffected(ctx context.Context, a instance.Action) []string {
	switch a {
	case instance.ActionConfigApply:
		affected := []string{
			"sftpgo.json (shared protocol face: httpd off, data provider wiring)",
			"users dump (shared accounts and directory mappings across protocols)",
		}
		if m.s.sftp != nil {
			if fold, err := m.s.sftp.foldAccounts(ctx); err == nil {
				if fold.sftpUsed {
					affected = append(affected, fmt.Sprintf("sftp listener %s:%d", m.s.sftp.sftpListener.Address, m.s.sftp.sftpListener.Port))
				}
				if fold.ftpUsed && m.s.sftp.ftpListener != nil {
					affected = append(affected, fmt.Sprintf("ftp listener %s:%d (%s)", m.s.sftp.ftpListener.Address, m.s.sftp.ftpListener.Port, m.s.sftp.ftpListener.TLSMode))
				}
				for _, g := range fold.granted {
					affected = append(affected, "account "+g.Username+" ("+string(g.Access)+")")
				}
			} else {
				affected = append(affected, fmt.Sprintf("the listener/account list could not be derived right now (%v); the checklist above is the static face only", err))
			}
		}
		return affected
	case instance.ActionUsersWrite:
		return []string{"the shared account face (sftpgo accounts: credential supply and directory mappings across protocols)"}
	default:
		return []string{"the registered sftpgo instance process (a foreground serve owned by the host supervisor; this assembly has no process verb)"}
	}
}

func (m managerSharingInstances) nfsAffected(ctx context.Context, a instance.Action) []string {
	switch a {
	case instance.ActionConfigApply:
		affected := []string{"managed exports fragment baseline (NAS-owned fragment, pinned reserved-port options)"}
		if in, err := m.s.renderInput(ctx); err == nil {
			for _, e := range in.Exports {
				affected = append(affected, "export "+e.Path)
			}
		} else {
			affected = append(affected, fmt.Sprintf("the export list could not be derived right now (%v); the checklist above is the static face only", err))
		}
		return affected
	case instance.ActionUsersWrite:
		return []string{"the nfs export face carries no NAS account mapping (client IP/CIDR rules only, §5.2); this assembly has no shared user face for nfs"}
	default:
		return []string{"the registered nfs instance has no process verb in this assembly (the host kernel nfsd lifecycle is the host service management domain)"}
	}
}

func (m managerSharingInstances) gerberaAffected(ctx context.Context, a instance.Action) []string {
	switch a {
	case instance.ActionConfigApply:
		affected := []string{"serving plan (friendly name, port, interface binding, digest-pinned image)", "config.xml (read-only mount into the container)"}
		if m.s.gerbera != nil {
			if raw, err := os.ReadFile(m.s.gerbera.paths.PlanPath); err == nil {
				if in, perr := gerbera.PlanInputOf(string(raw)); perr == nil {
					for _, src := range in.Sources {
						affected = append(affected, "content source /naslo/"+src.Name+" (ro)")
					}
				}
			} else if !os.IsNotExist(err) {
				affected = append(affected, fmt.Sprintf("the content-source list could not be read right now (%v); the checklist above is the static face only", err))
			}
		}
		return affected
	case instance.ActionUsersWrite:
		return []string{"DLNA has no per-user account face: access is bounded by which shared folders are exposed as content sources, so there is no account row to write"}
	default:
		return []string{"the Gerbera container (deploy rebuilds it from the persisted plan; stop removes it — plan/config files stay)"}
	}
}

func (m managerSharingInstances) s3GatewayAffected(ctx context.Context, a instance.Action) []string {
	switch a {
	case instance.ActionConfigApply:
		affected := []string{
			"serving plan (endpoint, root, region, TLS, metadata mode, readonly, bucketlinks)",
			"the running gateway child (the generation swap restarts it)",
		}
		if m.s.s3gateway != nil {
			if raw, err := os.ReadFile(m.s.s3gateway.planPath); err == nil {
				if in, perr := s3gateway.PlanInputOf(string(raw)); perr == nil {
					for _, b := range in.Buckets {
						affected = append(affected, "bucket "+b.Name)
					}
				}
			} else if !os.IsNotExist(err) {
				affected = append(affected, fmt.Sprintf("the bucket list could not be read right now (%v); the checklist above is the static face only", err))
			}
		}
		return affected
	case instance.ActionUsersWrite:
		return []string{"the gateway access-key account face (IAM users; discovery-only in this assembly — the tool's argv-secret channel has no create verb)"}
	default:
		return []string{"the registered s3gateway instance process (the versitygw child on the NAS-managed serving plan)"}
	}
}

// impactReason 是「为什么这是实例级动作」的一句话(按 Provider 分派;
// 无热加载/无进程动词等诚实事实逐字,不软化)。
func impactReason(provider string, a instance.Action) string {
	shared := func() string {
		switch a {
		case instance.ActionConfigApply:
			return "one apply rewrites the whole managed configuration fragment (every share/listener section and the shared users dump where the provider writes both in one pipeline)"
		case instance.ActionUsersWrite:
			return "the shared account face is written per instance, not per binding"
		default:
			return "start/stop reaches the instance process every binding shares"
		}
	}
	switch provider {
	case nfs.ProviderKind:
		switch a {
		case instance.ActionConfigApply:
			return "one apply rewrites the whole managed exports fragment (every export entry and the pinned client-restriction baseline)"
		case instance.ActionUsersWrite:
			return "the nfs export face has no per-user authorization to write (client IP/CIDR rules only)"
		default:
			return "this assembly has no nfs process verb to start or stop (the host kernel nfsd is the host service management domain)"
		}
	case ftpsftp.ProviderKind:
		switch a {
		case instance.ActionConfigApply:
			return "one apply rewrites the whole sftpgo.json (all protocol listeners and shared fields) and the shared users dump; the backend has no config hot reload, so a running instance keeps serving the previous generation until the host supervisor restarts it"
		case instance.ActionUsersWrite:
			return "one account write changes the shared credential/directory face for every protocol the instance serves (SFTP, FTP and FTPS share one users dump)"
		default:
			return "this assembly has no sftpgo process verb (the daemon lifecycle belongs to the host supervisor)"
		}
	case gerbera.ProviderKind:
		switch a {
		case instance.ActionConfigApply:
			return "one plan write swaps the whole DLNA serving generation (friendly name, port, image and the full content-source set)"
		case instance.ActionUsersWrite:
			return "DLNA is an anonymous LAN face: there is no per-user account to write — exposure is bounded by the content-source set"
		default:
			return "the container is the unit of effect: deploy rebuilds it from the persisted plan, stop removes it (the plan/config files stay)"
		}
	case s3gateway.ProviderKind:
		switch a {
		case instance.ActionConfigApply:
			return "the plan apply IS the lifecycle: its generation swap restarts the gateway child and re-serves every declared bucket"
		case instance.ActionUsersWrite:
			return "the gateway account face is the IAM's access keys, discovered rather than created by this assembly"
		default:
			return "the gateway child is restarted by the plan apply itself; there is no separate start/stop verb on this face"
		}
	default:
		return shared()
	}
}
