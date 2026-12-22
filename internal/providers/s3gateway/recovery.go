package s3gateway

// recovery.go — 换代失败后旧服务代的安全恢复(naslo-1toy.1)。裁决语境
// (naslo-1toy DESIGN):恢复旧 plan 不等于恢复服务;重启旧服务是独立动
// 词,必须先独立证明新代已退出、端点可安全接管,并重新验证旧配置;恢复
// 后重验身份/协议可用性/受影响访问效果;证据不足时保留现场如实报告待验
// 证,绝不盲目启动或覆盖(诚实降级,不 fail-open)。
//
// 旧配置来源 = <PlanPath>.bak(naslo-1toy 主票已裁决的备份方向:Apply 写
// 入前保存旧 plan,与 smb/ftpsftp/gerbera/nfs 的 <path>.bak 备份腿同族;备
// 份字节永不回填参数,缺席/读失败 fail-closed)。
//
// 门序(每一步都在下一步之前;确定性反面与输入错误 typed 拒绝零触碰,
// 不可判定才落 StateUnknown——三态纪律:可观察的反面不是「不明」):
//
//	1. 形状/装配缝(root 凭据对、plan 锚、调用方基线)——typed 422;
//	2. 验证旧 plan 重落盘与子进程启动的全部影响资源；管理入口要求 NAS Admin；
//	3. 旧配置自洽重验(②):旧 RenderInput 现渲染 digest ≡ 备份字节
//	   digest——声明与既有工件互证;渲染词汇升级或输入漂移 = 旧配置已
//	   不在当前词汇内,typed RESOURCE_VERSION_CONFLICT(复活一个不再能
//	   从事实重推导的配置就是伪造);
//	4. 磁盘基线重验(②/④):当前落盘 plan digest ≡ 调用方基线(失败
//	   换代的产物 digest,§4.3 重验版本)——外部漂移 typed 拒绝零触碰,
//	   读失败 fail-closed;
//	5. 新代退场证明(①):进程内句柄存活 = 确定性反面,typed 拒绝(先
//	   显式停新代,恢复动词绝不顺手换替换代);句柄退出 = 直接内部证据;
//	   无句柄(Apply 启动失败/跨进程) = 只能由端点证据承担;
//	6. 端点接管证明(①):真拨号旧代端点——refused = 正面负证据(无监
//	   听者,可接管);serving/不可判定 = 归属不可证(第三方或失控新代)
//	   → StateUnknown 回执,端口证据与诊断如实保留,不覆盖不启动;
//	7. 旧 plan 重落盘(临时文件 + rename + 读回 byte 全等,写后必观察)
//	   ——恢复的是文件事实;读回不等 = 不对未证基线启动;
//	8. 启动旧代(注入缝)→ 就绪等待窗 → 授权收敛腿(与 Apply 同一接线:
//	   versitygw 重启后 bucket policy 是否存活是后端事实,收敛 + 观察是
//	   通往声明态的同一配方)→ 三链观察(③:身份 = L3 重落盘 plan 重发
//	   射全等 + 在册代际 digest;协议可用性与受影响访问效果 = L2 真
//	   SigV4 逐 bucket 探测与策略字节比对)→ 三态结算(镜像 Apply)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// RecoverReceipt 是 RecoverPreviousGeneration 的三值回执。State=unknown ⇔
// 至少一个证明不可判定(调用方只重观察,绝不重发动词,SH-19);Err 非 nil
// ⇔ 存在已观察的确定性失败腿。
type RecoverReceipt struct {
	State ControlState `json:"state"`
	// Addr 是恢复后网关 S3 端点 base URL(未启动时空串)。
	Addr string `json:"addr,omitempty"`
	// Port 是端点接管证明的证据(refused = 正面负证据;证据在 unknown
	// 回执上也如实保留,④诊断证据纪律)。
	Port PortProbe `json:"port,omitempty"`
	// RestoredPlan:旧 plan 已重落盘且读回 byte 全等(文件事实;恢复文件
	// ≠ 恢复服务,1toy 裁决逐字)。
	RestoredPlan bool `json:"restoredPlan"`
	// Observation 是恢复后的三链观察(③;仅在启动尝试之后非空)。
	Observation Observation `json:"observation,omitempty"`
	Err         error       `json:"-"`
	Detail      string      `json:"detail,omitempty"`
}

// RecoverPreviousGeneration 在换代失败后把旧服务代恢复到服务态:门序见文
// 件头。old 是旧代的声明(RenderInput——装配从登记面/控制库事实重建,不
// 从记忆);creds 是旧代凭据;expectedCurrentPlanDigest 是调用方最后确认
// 的落盘 plan 基线(失败换代写入的新代产物 digest;恢复以旧 plan 覆盖盘
// 面,没有已确认基线的覆盖正是 §4.3 拒绝的形状)。确定性反面 typed 拒绝
// 零触碰;不可判定落 StateUnknown 回执并保留端口/摘要诊断。
func (c *Control) RecoverPreviousGeneration(ctx context.Context, old RenderInput, creds GatewayCredentials, expectedCurrentPlanDigest string) (RecoverReceipt, error) {
	files := c.planFiles()
	// 1. 形状/装配缝(typed,宿主零触碰)。
	if c.PlanPath == "" {
		return RecoverReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"s3gateway recovery requires the plan artifact path (the baseline anchor; assembly-injected)")
	}
	if creds.RootAccessKey == "" || creds.RootSecretKey == "" {
		return RecoverReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"s3gateway recovery requires the gateway root credential pair (an unadministrable gateway is not a launchable shape)")
	}
	if expectedCurrentPlanDigest == "" {
		return RecoverReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"s3gateway recovery requires the caller's baseline digest of the persisted plan (recovery overwrites the failed swap's artifact; an unconfirmed overwrite is the shape the baseline gate exists to refuse)")
	}

	// 2. 影响面验证(先于任何读改写;旧 plan 重落盘 + 子进程启动,全部影响
	// 一次申报,影响面如实列全)。
	if err := c.validateRecoveryImpact(old); err != nil {
		return RecoverReceipt{}, err
	}

	// 3. 旧配置自洽重验:备份字节必须仍是旧声明的现渲染产物(互证)。
	art, err := Render(old)
	if err != nil {
		return RecoverReceipt{}, err
	}
	backup, berr := files.readFile(c.PlanPath + ".bak")
	if errors.Is(berr, fs.ErrNotExist) {
		return RecoverReceipt{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("s3gateway recovery: no backed-up plan at %q; the old configuration has no recoverable artifact (the backup face keeps <path>.bak)", c.PlanPath+".bak"),
			"path", c.PlanPath+".bak")
	}
	if berr != nil {
		return RecoverReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("s3gateway recovery: the backed-up plan at %q is unreadable (fail closed): %v", c.PlanPath+".bak", berr))
	}
	if digestOfBytes(backup) != art.Digest {
		return RecoverReceipt{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("s3gateway recovery: the backed-up plan does not match a fresh render of the old configuration (backup %q, render %q); the old configuration is outside the current vocabulary — re-register and re-apply instead of reviving it", digestOfBytes(backup), art.Digest),
			"backupDigest", digestOfBytes(backup))
	}

	// 4. 磁盘基线重验(§4.3):先于任何覆盖——漂移拒绝零触碰。
	prior, perr := files.readFile(c.PlanPath)
	switch {
	case perr == nil:
		observed := digestOfBytes(prior)
		if observed != expectedCurrentPlanDigest {
			return RecoverReceipt{}, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("s3gateway recovery: the persisted plan at %q changed outside this recovery (expected baseline %q, observed %q); the stale recovery is refused — re-observe and resubmit", c.PlanPath, expectedCurrentPlanDigest, observed),
				"path", c.PlanPath, "observedDigest", observed)
		}
	case errors.Is(perr, fs.ErrNotExist):
		return RecoverReceipt{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("s3gateway recovery: the persisted plan at %q is gone since the caller's baseline %q; the stale recovery is refused — re-observe and resubmit", c.PlanPath, expectedCurrentPlanDigest),
			"path", c.PlanPath, "observedDigest", "")
	default:
		return RecoverReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("s3gateway recovery: the persisted plan at %q is unreadable (fail closed): %v", c.PlanPath, perr))
	}

	// 5. 新代退场证明(①):句柄存活是确定性反面——先显式停新代;恢复
	// 动词绝不顺手做换代。
	c.mu.Lock()
	live := c.live
	c.mu.Unlock()
	if live != nil && live.Alive() {
		return RecoverReceipt{}, errs.E(errs.CodePreconditionRequired,
			"s3gateway recovery: the new generation is still running (direct evidence); the old generation may only be started after the new one has provably exited — stop it explicitly first",
			"addr", live.Endpoint())
	}

	// 6. 端点接管证明(①):真拨号旧代端点。refused = 无监听者(正面负
	// 证据);其余 = 接管安全性不可证——不启动不覆盖,StateUnknown + 证据。
	port := c.probePort(ctx, hostPortOf(baseURLOf(old)))
	if port.Outcome != PortRefused {
		receipt := RecoverReceipt{State: StateUnknown, Port: port,
			Detail: joinDetail(
				"the old generation was not started: the endpoint takeover could not be proven safe ("+port.Detail+")",
				"the persisted plan is untouched and the new generation's exit is "+newGenExitWord(live)+"; re-observe, never re-launch")}
		return receipt, nil
	}

	// 7. 旧 plan 重落盘(临时文件 + rename + 读回 byte 全等):文件事实
	// 的恢复;读回不等 = 确证失败,不对未证基线启动。
	if werr := files.writeFile(c.PlanPath, []byte(art.Body), 0o640); werr != nil {
		return RecoverReceipt{State: StateProvablyDead, Port: port,
			Err:    errs.E(errs.CodeInternal, fmt.Sprintf("s3gateway recovery: persist restored plan: %v", werr)),
			Detail: "the old plan could not be re-landed; the service was not started",
		}, nil
	}
	readBack, rerr := files.readFile(c.PlanPath)
	if rerr != nil {
		return RecoverReceipt{State: StateProvablyDead, Port: port, RestoredPlan: false,
			Err:    rerr,
			Detail: "the old plan was published but could not be read back; refusing to launch against an unverified baseline",
		}, nil
	}
	if string(readBack) != art.Body {
		return RecoverReceipt{State: StateProvablyDead, Port: port, RestoredPlan: false,
			Err:    errs.E(errs.CodeInternal, "s3gateway recovery: plan read-back differs from the backed-up bytes"),
			Detail: "the restored plan does not match the backup; refusing to launch against an unverified baseline",
		}, nil
	}

	// 最新凭据随恢复进入观察面(与 Apply 同一语义:探测凭据随动词轮换)。
	c.mu.Lock()
	c.probe = creds.Probe
	c.mu.Unlock()

	// 8. 启动旧代。
	gen, serr := c.start(ctx, c.PlanPath, art, old, creds)
	if serr != nil {
		return RecoverReceipt{State: StateProvablyDead, Port: port, RestoredPlan: true,
			Err:    serr,
			Detail: "the old gateway generation failed to start; the restored plan stays on disk (the file recovery is real even when the service is not)",
		}, nil
	}
	c.mu.Lock()
	c.live = gen
	c.mu.Unlock()

	// 就绪等待窗(镜像 Apply:子进程中途退出 = 直接确证失败;窗口耗尽 =
	// 结局未证,重观察绝不重启)。
	ready := c.awaitReady(ctx, gen)
	if !gen.Alive() {
		return RecoverReceipt{State: StateProvablyDead, Port: port, RestoredPlan: true,
			Addr:   gen.baseURL,
			Err:    fmt.Errorf("s3gateway recovery: the restored gateway child exited during the readiness window: %v", gen.ExitErr()),
			Detail: "the restored child died before answering",
		}, nil
	}
	if !ready {
		return RecoverReceipt{State: StateUnknown, Port: port, RestoredPlan: true,
			Addr:   gen.baseURL,
			Detail: "the restored gateway did not answer within the readiness window; the recovery outcome stays unproven — re-observe, never re-launch",
		}, nil
	}

	// 授权收敛腿(装配接线;就绪之后、最终观察之前,镜像 Apply):交付
	// ACK 不是证据,结局由紧随其后的观察裁决。
	convNote := ""
	if c.converge != nil {
		c.mu.Lock()
		probe, probeBase := c.probe, c.probeBase
		c.mu.Unlock()
		base := probeBase
		if base == "" {
			base = gen.baseURL
		}
		client := NewClient(base, probe.AccessKey, probe.SecretKey, old.Region, probe.TLSInsecure)
		if cerr := c.converge(ctx, old, client); cerr != nil {
			convNote = "authorization convergence delivery failed (" + cerr.Error() + "); the outcome is decided by the re-observation, never by the delivery ack"
		}
	}

	// ③恢复后验证:三链观察(身份 = L3 重落盘旧 plan 重发射全等;协议
	// 可用性与受影响访问效果 = L2 真 SigV4)。观察失败 = 结局未证,不冒
	// 充 serving。
	obs, oerr := c.Observe(ctx, old)
	if oerr != nil {
		return RecoverReceipt{State: StateUnknown, Port: port, RestoredPlan: true, Addr: gen.baseURL,
			Detail: joinDetail("post-recovery observation failed; the recovery outcome stays unproven", convNote),
			Err:    oerr,
		}, nil
	}
	r := RecoverReceipt{Port: port, RestoredPlan: true, Addr: gen.baseURL, Observation: obs}
	r.Detail = joinDetail("generation recovery: the backed-up plan was re-landed and the old generation is anchored on it", convNote)
	switch obs.Availability {
	case storage.AvailabilityAvailable:
		r.State = StateServing
		r.Detail = joinDetail(r.Detail, "the recovered generation answers with the old plan's buckets and grants")
	case storage.AvailabilityUnavailable:
		r.State = StateProvablyDead
	default:
		r.State = StateUnknown
	}
	return r, nil
}

func (c *Control) validateRecoveryImpact(old RenderInput) error {
	affected := make([]string, 0, len(old.Buckets)+3)
	for _, b := range old.Buckets {
		affected = append(affected, "bucket "+b.Name)
	}
	affected = append(affected,
		fmt.Sprintf("the backed-up serving plan re-landed at %s", c.PlanPath),
		"the gateway child started from the restored plan",
		"shared fields (TLS, metadata mode, readonly, bucketlinks) as declared by the old plan")
	return (instance.Impact{
		InstanceUID: old.InstanceUID,
		Provider:    ProviderKind,
		Action:      instance.ActionConfigApply,
		Affected:    affected,
		Reason:      "one recovery re-lands the backed-up plan over the failed swap's artifact and starts the old gateway generation",
	}).Validate()
}

// newGenExitWord 是诊断文案里的新代退场事实词(句柄缺席 = 进程内无直接
// 证据,退场由端点证据承担——如实分词,不冒充已证明)。
func newGenExitWord(live *generation) string {
	if live == nil {
		return "not directly evidenced in this process (no live handle; the endpoint proof carried the takeover decision)"
	}
	return "directly evidenced (the child exited)"
}
