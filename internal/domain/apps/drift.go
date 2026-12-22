package apps

// drift.go — compose 外部变化检测(naslo-6xx.2 验收第一条:"导入已有
// compose 后 CLI 改动 → 外部变化检测")。§7:"Generic/Custom Compose
// 保留原文件和外部修改";§9 冲突表:"外部变化可生效,局部冲突才阻止
// 写入,写后重新观察;无 desired-state 自动回写"。
//
// 模型与 storage_spaces 的双 revision 同款(§3.2:变化是呈现的事实,不落
// 库成第三状态):compose_fingerprint 是安装/导入/确认时的基线;观测时
// 现算指纹(事务外 I/O)与基线比对,得 Clean|Changed|Missing 三词——
// Missing 是"文件被外部删了"的诚实事实,绝不折算成 Changed 或NotFound
// 假装文件还在。基线重置(AcknowledgeCompose)是显式的用户动作:接受
// 当前内容为新基线,天然是"写后重新观察"的收口。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 漂移词汇(呈现用,不落库)。
const (
	// DriftClean:现算指纹与基线一致。
	DriftClean = "Clean"
	// DriftChanged:文件存在但内容与基线不同(外部修改生效,呈现,不回写)。
	DriftChanged = "Changed"
	// DriftMissing:文件已被外部删除(诚实呈现,不折算)。
	DriftMissing = "Missing"
)

// Drift is one observation of the compose surface against its baseline.
type Drift struct {
	AppUID string
	State  string // Clean | Changed | Missing
	// Baseline 是记录的基线指纹(空=从未记录);Current 是现算指纹
	// (Missing 时为空)。
	Baseline string
	Current  string
}

// composeSurface loads one app row and requires a recorded compose surface
// (Official apps and seed rows without one are typed NOT_FOUND — the
// compose drift plane does not exist for them).
func (s *Service) composeSurface(ctx context.Context, uid string) (App, error) {
	var a App
	if err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		a, err = getApp(ctx, q, uid)
		return err
	}); err != nil {
		return App{}, err
	}
	if a.ComposePath == "" {
		return App{}, errs.E(errs.CodeNotFound,
			"no compose file is recorded for this app", "uid", uid, "kind", a.Kind)
	}
	return a, nil
}

// ObserveCompose hashes the recorded compose file (outside any transaction)
// and compares against the baseline. 任何状态的应用都可观测:外部文件
// 不因卸载而消失,卸载后的漂移同样是事实。
func (s *Service) ObserveCompose(ctx context.Context, uid string) (Drift, error) {
	a, err := s.composeSurface(ctx, uid)
	if err != nil {
		return Drift{}, err
	}
	current, err := hashFile(a.ComposePath)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return Drift{AppUID: uid, State: DriftMissing, Baseline: a.ComposeFingerprint}, nil
		}
		return Drift{}, err // unreadable evidence: fail closed, never guess
	}
	d := Drift{AppUID: uid, Baseline: a.ComposeFingerprint, Current: current, State: DriftClean}
	if current != a.ComposeFingerprint {
		d.State = DriftChanged
	}
	return d, nil
}

// AcknowledgeCompose 接受 compose 文件的当前内容为新基线(外部修改被
// 记录地接受,§7"保留外部修改")。文件缺失时拒绝:没有可接受之物
// (typed NOT_FOUND,如实报告缺席;观测面同窗口呈现为 Missing)。哈希在
// 事务外;事务内只做一次 CAS 重置(entity_version 前进)。expectedVersion
// 是调用方读到的版本;零行退出按版本冲突归因。
// acceptSecurityDeviations 是安全姿态豁免开关(naslo-41uf1):被接受的
// 基线可能已被外部改成 privileged/敏感 bind 等姿态——基线重置是把新声明
// 立为已确认事实,姿态门必须与安装同门重过,否则外部改写+确认就能把
// 高危姿态洗成基线(安装预检只跑一次)。ownRoots = compose 目录与数据
// 目录(与安装分支同一豁免语义)。
func (s *Service) AcknowledgeCompose(ctx context.Context, uid string, expectedVersion int64, acceptSecurityDeviations bool, callers ...AuditContext) (App, error) {
	unlock := s.verbs.lock(uid)
	defer unlock()
	caller := appsAuditCaller(callers)
	refuse := func(cause error) (App, error) {
		// 拒绝审计(naslo-w4rzk):豁免轴/网络轴的 428 与形态拒绝都是
		// preflight DENIED 事实——操作员「尝试洗白被拒」与「成功洗白」
		// 同在取证面。
		if aerr := s.recordAppsPreflight(ctx, caller, auditActionAppComposeAcknowledge, uid, cause, nil); aerr != nil {
			return App{}, aerr
		}
		return App{}, cause
	}
	a, err := s.composeSurface(ctx, uid)
	if err != nil {
		return App{}, err
	}
	// 插值词典与安装预检同源(naslo-r5mr):Generic 的安装参数已落成
	// compose 同目录 .env,引擎子进程按项目目录(= compose 文件目录)读它
	// ——基线重置的解析同样喂它,否则带 ${VAR:?required} 的声明在这里
	// 拒得起不来(Immich 钉测实证)。外部导入无本面 .env(参数只属于
	// Generic),缺席/读败 = 纯声明默认,与导入预检同一残余边界。
	env, envErr := readSiblingDotEnv(a.ComposePath)
	if envErr != nil {
		return App{}, envErr
	}
	// 单轮稳定性纪律(naslo-lnquz 腿1):门解析的字节与入基线的指纹必须
	// 同源——parse 前后各哈希一次,不等即 typed RESOURCE_VERSION_CONFLICT
	// (Replan:重新观察再确认)。修前形状是 T1 解析、T2 哈希两次独立读,
	// 窗口内被换的内容从未过姿态/网络门却成为基线。残余 ABA(攻击者在
	// parse 窗口内换入再原样换回)需要与解析同步竞速的主动写者,由票注
	// 登记;完全收口需 composeparse 支持 fd 锚定的 Content 解析(相对
	// include 解析与真实路径绑定,不能简单换 Content 形态)。
	model, current, perr := s.parseAndHashStable(ctx, a.ComposePath, env)
	if perr != nil {
		return App{}, perr
	}
	ownRoots := []string{filepath.Dir(a.ComposePath)}
	if a.DataDir != "" {
		ownRoots = append(ownRoots, a.DataDir)
	}
	deviations, gerr := refuseUnadmittedSecurityPosture(model, ownRoots, acceptSecurityDeviations)
	if gerr != nil {
		return refuse(gerr)
	}
	// 网络边界门(naslo-0v295):与安装(composecheck)/导入(app)/接管
	//(takeover)三路径同门——基线重置是把新声明立为已确认事实,外部改写
	// 成 host/external 网络的姿态不能经确认路径洗白(41uf1 的豁免只覆盖
	// 安全姿态轴,网络边界门不豁免)。
	if nerr := refuseCrossBoundaryNetworks(model); nerr != nil {
		return refuse(nerr)
	}

	now := time.Now()
	var updated App
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).AcknowledgeAppComposeCAS(ctx, opdb.AcknowledgeAppComposeCASParams{
			ComposeFingerprint: current, UpdatedAt: jsonx.FormatTime(now),
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: acknowledge compose affected %d rows, want 1", n))
			}
			return classifyAppVersionConflict(ctx, tx, uid, expectedVersion)
		}
		expected := a
		expected.ComposeFingerprint = current
		expected.EntityVersion = a.EntityVersion + 1
		expected.UpdatedAt = now
		observed, err := observeAppWrite(ctx, tx, expected, "acknowledge compose")
		if err != nil {
			return err
		}
		updated = observed
		// 确认审计骑同一事务(naslo-w4rzk):豁免高危姿态入基线必须有留痕
		//——details 携带确认前后指纹与被豁免清单(41uf1『调用方据此落
		// 审计』的履行;deviations 为空时省略该键,与 install 投影同款)。
		details := map[string]string{
			"phase":             "completed",
			"prior_fingerprint": a.ComposeFingerprint,
			"fingerprint":       current,
		}
		if len(deviations) > 0 {
			details["security_deviations"] = strings.Join(deviations, ";")
		}
		return appendAppsAuditTx(ctx, tx, caller, auditActionAppComposeAcknowledge, uid, auditResultOK, details)
	})
	if err != nil {
		return App{}, err
	}
	return updated, nil
}

// maxSiblingDotEnvBytes 是 sibling .env 的读入预算(参数值常含口令,
// 与安装参数预算同量级;超出 = 声明不可解析,typed 拒绝不猜)。
const maxSiblingDotEnvBytes = 64 << 10

// readSiblingDotEnv 读 compose 文件同目录的 .env 为显式插值词典(引擎
// 子进程的同名读法:KEY=VALUE 行,跳过注释与空行;首键胜——compose 的
// .env 语义是先到先得,不重叠的安装参数使其恒无重键)。文件缺席返回
// nil(纯声明默认);读败/越界 typed 上抛(证据不可得不是"没有参数")。
// 形状纪律:行内无 NUL;KEY 非空且不含 '=';VALUE 原样(compose 原生
// 插值处理引号与转义,本层不改写——与安装侧 buildEnvFile 的写出形状
// 互为镜像)。
func readSiblingDotEnv(composePath string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(composePath), envFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("apps: read compose .env: %w", err)
	}
	if len(raw) > maxSiblingDotEnvBytes {
		return nil, errs.E(errs.CodePayloadTooLarge,
			fmt.Sprintf("apps: compose .env exceeds the %d-byte budget", maxSiblingDotEnvBytes))
	}
	out := make(map[string]string)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || strings.ContainsAny(key, "\x00") {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"apps: compose .env carries a line that is not KEY=VALUE")
		}
		// compose 原生 .env 语义:成对的首尾引号是定界符不是值(buildEnvFile
		// 的写出形状:单引号定界 + \' 转义);剥离定界与转义,喂给插值的
		// 是与引擎子进程一致的裸值。
		value = stripDotEnvQuotes(value)
		if _, dup := out[key]; !dup {
			out[key] = value
		}
	}
	return out, nil
}

// stripDotEnvQuotes 剥离 .env 值的成对首尾引号与转义(compose 原生语义,
// 与 buildEnvFile 的写出形状互为镜像:单/双引号定界,\" 与 \' 转义为
// 字面引号)。非引号开头原样返回。
func stripDotEnvQuotes(value string) string {
	if len(value) < 2 {
		return value
	}
	var quote byte
	switch {
	case value[0] == '\'' && value[len(value)-1] == '\'':
		quote = '\''
	case value[0] == '"' && value[len(value)-1] == '"':
		quote = '"'
	default:
		return value
	}
	inner := value[1 : len(value)-1]
	escape := string(quote)
	return strings.ReplaceAll(inner, "\\"+escape, escape)
}

// parseAndHashStable 在同一次调用内完成「读→门解析→再读」的稳定性纪律
// (naslo-lnquz 腿1):两次哈希相等时,门解析(Precheck 按真实路径,保留
// 相对 include 解析)与基线指纹消费的是同一份稳定字节;不等即文件在
// 确认过程中被外部改写——typed RESOURCE_VERSION_CONFLICT(Replan 类:
// 重新观察再确认,不盲重试)。相比修前的「T1 解析、T2 哈希」两次独立
// 读,窗口内换入的内容不再可能未过门而入基线;残余 ABA(换入再原样
// 换回)见 AcknowledgeCompose 头注。
func (s *Service) parseAndHashStable(ctx context.Context, path string, env map[string]string) (ComposeModel, string, error) {
	before, err := hashFile(path)
	if err != nil {
		return ComposeModel{}, "", err
	}
	model, perr := s.precheck().Precheck(ctx, ComposeInput{Path: path, Env: env})
	if perr != nil {
		return ComposeModel{}, "", perr
	}
	after, err := hashFile(path)
	if err != nil {
		return ComposeModel{}, "", err
	}
	if before != after {
		return ComposeModel{}, "", errs.E(errs.CodeVersionConflict,
			"the compose declaration changed while being gated for acknowledgment; re-observe the drift and confirm the new content",
			"path", path)
	}
	return model, after, nil
}
