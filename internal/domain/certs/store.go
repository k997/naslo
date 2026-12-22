package certs

// store.go — 证书代际存储：自签铸造、导入准入、代际晋升（单步原子指针
// 切换）、回滚与只读观察。锚纪律与诚实边界见 doc.go（包注释）。
//
// 崩溃安全：代际目录完整写入（文件 O_EXCL + fsync，目录 fsync）之后，
// 切换只有一步——指针文件经 rename 原子替换。任何时点崩溃，锚要么仍是
// 旧身份，要么已指完整新代际；未晋升的孤儿代际被清除，不需要愈合。

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
)

// 盘上布局常量。目录 0700、私钥 0600、其余 0644——私钥是凭据
// （identity master key 0600 先例，82f2b8b）。
const (
	initialCertName = "cert.pem"
	initialKeyName  = "key.pem"
	pointerName     = "active"
	generationsName = "gens"
	genCertName     = "cert.pem"
	genKeyName      = "key.pem"
	originName      = "origin"

	// TargetInitial 是 Rollback 的保留目标词：撤掉指针、回到初始自签对。
	TargetInitial = "initial"

	// SourceSelfSigned / SourceImported 是代际来源（origin 文件内容）。
	SourceSelfSigned Source = "self-signed"
	SourceImported   Source = "imported"

	// maxTargetLen 是回滚目标的形态上限（代际 id 或保留词），schema 边界
	// 拒绝超长输入，不惊动盘面。
	maxTargetLen = 128
)

// Source 是一份代际材料的来源。
type Source string

// Identity 是一次可服务的证书身份：操作者可核验的事实（指纹、主体、
// SAN、有效期）加来源与代次。私钥永不入本结构。
type Identity struct {
	// Fingerprint 是叶子 DER 的 SHA-256（"sha256:<hex>"），操作者与带外
	// 通道（启动 banner/控制台）比对的锚。
	Fingerprint string
	Subject     string
	DNSNames    []string
	IPAddresses []string
	NotBefore   time.Time
	NotAfter    time.Time
	// SelfSigned 是叶子级事实：RawSubject==RawIssuer 且自签名可验证。
	SelfSigned bool
	// Source 是代际来源（铸造或导入），来自晋升时落盘的 origin 记录，
	// 不凭猜测补报。
	Source Source
	// Generation 是代际 id；空串 = 初始对（从未轮换过的实例）。
	Generation string
}

// Expired 报告该身份在 now 是否已过 NotAfter。
func (i Identity) Expired(now time.Time) bool {
	return now.After(i.NotAfter)
}

// GenerationInfo 是 retained 代际列表的一行。Problem 非空 = 该代际不可
// 加载（列表诚实列出，不静默隐藏也不中断整表）。
type GenerationInfo struct {
	ID          string
	Fingerprint string
	NotAfter    time.Time
	Problem     string
}

// State 是一次只读观察（Inspect）的结果。Present=false = 实例尚无任何
// 证书材料（合法缺席，不是错误）；ACTIVE 代际损坏是 typed 拒绝，绝不
// 折叠成 Present=false。
type State struct {
	Present bool
	Active  *Identity
	// ViaPointer 区分锚形态：true = 指针命名的代际；false = 初始对。
	ViaPointer bool
	Retained   []GenerationInfo
}

// Store 是实例目录上的证书代际存储。并发安全边界：单次 promote 内部
// 顺序执行；并发调用方的指针暂存名各不相同（含 gen id），rename 原子，
// 终态是其中之一的完整代际。
type Store struct {
	dir string
	now func() time.Time
}

// syncDir 是目录 fsync 的测试缝（identity secret_material.go 同姿势：
// seam 记录调用，真实 fsync 照常执行）。
var syncDir = func(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}

// NewStore 构建以 dir 为根的证书存储。dir 为空是装配错误（typed
// INTERNAL），不默认任何路径（fail-open 禁止）。now 为 nil 时用 time.Now。
func NewStore(dir string, now func() time.Time) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errs.E(errs.CodeInternal, "certs: store requires a directory")
	}
	if now == nil {
		now = time.Now
	}
	return &Store{dir: dir, now: now}, nil
}

// Ensure 是引导面：返回当前 serving 锚，尚无任何材料时铸造初始自签对。
// 指针存在 → 命明代际（损坏即 CERT_ANCHOR_DAMAGED，不回退不重铸）；
// 指针缺席 → 初始对（半 present 即 CERT_ANCHOR_DAMAGED）；两者皆无 →
// 铸造并落盘（0600/0644，fsync）。指纹跨重启恒定：操作者一次核对长期
// 有效（每次 boot 重铸会让指纹锚不可核验）。
func (s *Store) Ensure() (Identity, error) {
	gen, present, err := readPointer(s.dir)
	if err != nil {
		return Identity{}, err
	}
	if present {
		return loadGeneration(s.dir, gen)
	}
	certPath := filepath.Join(s.dir, initialCertName)
	keyPath := filepath.Join(s.dir, initialKeyName)
	certPEM, cerr := os.ReadFile(certPath)
	keyPEM, kerr := os.ReadFile(keyPath)
	switch {
	case cerr == nil && kerr == nil:
		return loadInitialPair(certPEM, keyPEM)
	case errors.Is(cerr, os.ErrNotExist) && errors.Is(kerr, os.ErrNotExist):
		return s.mintInitial(certPath, keyPath)
	case errors.Is(cerr, os.ErrNotExist) || errors.Is(kerr, os.ErrNotExist):
		return Identity{}, anchorDamaged(fmt.Sprintf("certs: initial TLS material half-present (%s / %s): refusing to silently re-mint a fingerprint anchor", certPath, keyPath))
	default:
		return Identity{}, anchorDamaged(fmt.Sprintf("certs: read initial TLS material: %v", errors.Join(cerr, kerr)))
	}
}

// Inspect 是只读观察面：绝不铸造、绝不晋升。retained 含 ACTIVE 代际
// （它在 gens 目录里，列表诚实呈现全量；回滚对"已是 ACTIVE"的代际另行
// 拒绝）。
func (s *Store) Inspect() (State, error) {
	st := State{Retained: []GenerationInfo{}}
	gen, present, err := readPointer(s.dir)
	if err != nil {
		return State{}, err
	}
	if present {
		id, err := loadGeneration(s.dir, gen)
		if err != nil {
			return State{}, err
		}
		st.Present = true
		st.Active = &id
		st.ViaPointer = true
	} else {
		certPEM, cerr := os.ReadFile(filepath.Join(s.dir, initialCertName))
		keyPEM, kerr := os.ReadFile(filepath.Join(s.dir, initialKeyName))
		switch {
		case cerr == nil && kerr == nil:
			id, err := loadInitialPair(certPEM, keyPEM)
			if err != nil {
				return State{}, err
			}
			st.Present = true
			st.Active = &id
		case errors.Is(cerr, os.ErrNotExist) && errors.Is(kerr, os.ErrNotExist):
			// 合法缺席：实例从未有过材料。半 present 不是缺席，落下拒绝。
		case errors.Is(cerr, os.ErrNotExist) || errors.Is(kerr, os.ErrNotExist):
			return State{}, anchorDamaged(fmt.Sprintf("certs: initial TLS material half-present (%s / %s): the fingerprint anchor is damaged, never re-mint it silently", filepath.Join(s.dir, initialCertName), filepath.Join(s.dir, initialKeyName)))
		default:
			return State{}, anchorDamaged(fmt.Sprintf("certs: read initial TLS material: %v", errors.Join(cerr, kerr)))
		}
	}
	st.Retained = s.listGenerations()
	return st, nil
}

// RotateSelfSigned 铸一把新自签对并以新代际晋升（指针切过去）。铸造
// 失败或落盘失败时指针不动，旧身份继续有效（fail-closed：新代未就绪
// 不切）。新代要过与导入相同的准入（自己铸的材料也不豁免校验）。
func (s *Store) RotateSelfSigned() (Identity, error) {
	certPEM, keyPEM, err := mintSelfSigned(s.now)
	if err != nil {
		return Identity{}, err
	}
	return s.promote(certPEM, keyPEM, SourceSelfSigned)
}

// Import 校验候选材料（叶子级准入，doc.go 诚实边界）并以新代际晋升。
// 任何准入拒绝都是零副作用的：指针不动，旧身份继续 serve。
func (s *Store) Import(certPEM, keyPEM []byte) (Identity, error) {
	if err := s.admitImport(certPEM, keyPEM); err != nil {
		return Identity{}, err
	}
	return s.promote(certPEM, keyPEM, SourceImported)
}

// admitImport 是导入的零副作用准入（pair 匹配 + 叶子级准入，doc.go 诚实
// 边界）。Import 与审计发射点共用同一判定单点（audit.go 的预检不复制
// 准入语义，drift 即同处红）。准许是纯函数级事实：同一份材料重判结果
// 恒定，除有效期窗口边界的一瞬外。
func (s *Store) admitImport(certPEM, keyPEM []byte) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return materialInvalid("certs: candidate rejected: certificate and key do not form a matching pair: " + err.Error())
	}
	return admitCandidate(pair.Leaf, s.now())
}

// prepareRollbackTarget 规整并校验回滚目标形态（Rollback 与审计预检共用，
// 拒绝文本单点）。
func prepareRollbackTarget(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" || len(target) > maxTargetLen || strings.ContainsAny(target, "/\\") || target == "." || target == ".." {
		return "", errs.E(errs.CodeSchemaInvalid,
			"certs: rollback target must be \"initial\" or a retained generation id",
			"field", "target")
	}
	return target, nil
}

// Rollback 把锚显式指回保留材料。target 是 TargetInitial 或 retained
// 代际 id。与轮换准入不同，回滚不重判有效期与用途——目标材料在晋升时
// 已过准入，恢复到保留身份是操作者的显式带外决定（事实面携带有效期）。
// 目标材料加载失败一律拒绝：绝不把锚指进损坏状态。
func (s *Store) Rollback(target string) (Identity, error) {
	target, err := prepareRollbackTarget(target)
	if err != nil {
		return Identity{}, err
	}
	if target == TargetInitial {
		return s.rollbackInitial()
	}
	return s.rollbackGeneration(target)
}

// admitRollbackInitial 是回撤指针回初始对的零副作用前置（指针在位、初始
// 对可加载）。rollbackInitial 与审计发射点的预检共用同一判定（audit.go
// 不复制回滚准入语义）。
func (s *Store) admitRollbackInitial() error {
	_, present, err := readPointer(s.dir)
	if err != nil {
		return err
	}
	if !present {
		return errs.E(errs.CodeSchemaInvalid, "certs: no active generation pointer exists; the initial pair is already the serving anchor")
	}
	certPEM, cerr := os.ReadFile(filepath.Join(s.dir, initialCertName))
	keyPEM, kerr := os.ReadFile(filepath.Join(s.dir, initialKeyName))
	if cerr != nil || kerr != nil {
		return materialInvalid(fmt.Sprintf("certs: initial TLS pair is unreadable (%v); there is no intact initial identity to roll back to", errors.Join(cerr, kerr)))
	}
	if _, err := loadInitialPair(certPEM, keyPEM); err != nil {
		return materialInvalid("certs: initial TLS pair does not load: " + err.Error())
	}
	return nil
}

// admitRollbackGeneration 是指针改指保留代际的零副作用前置：目标在
// retained 列表、指针在位且不指向目标、目标材料可加载。返回加载好的
// 目标身份（rollbackGeneration 的切换后比对复用）。
func (s *Store) admitRollbackGeneration(target string) (Identity, error) {
	known := false
	for _, gen := range s.listGenerations() {
		if gen.ID == target {
			known = true
			break
		}
	}
	if !known {
		return Identity{}, errs.E(errs.CodeNotFound,
			"certs: rollback target is not a retained generation of this instance",
			"target", target)
	}
	cur, present, err := readPointer(s.dir)
	if err != nil {
		return Identity{}, err
	}
	if !present {
		return Identity{}, errs.E(errs.CodeSchemaInvalid, "certs: no active generation pointer exists (the initial pair is the anchor); adopting a generation is rotation/import, not rollback")
	}
	if cur == target {
		return Identity{}, errs.E(errs.CodeSchemaInvalid, "certs: generation "+target+" is already the ACTIVE identity; a rollback must name different retained material")
	}
	next, err := loadGeneration(s.dir, target)
	if err != nil {
		return Identity{}, materialInvalid("certs: rollback target does not load: " + err.Error())
	}
	return next, nil
}

// --- 晋升与回滚内核 -------------------------------------------------------

// switchedError 标记"发生在 active 指针切换之后"的失败：锚变更已经进入
// 世界（rename 成功/指针已撤），失败的是其持久性或一致性的证明。审计
// 发射点（audit.go）据此把这类失败记 UNCERTAIN 而非 FAILED——效果已进入
// 执行而无法证明，绝不伪装成确定失败。错误链与 typed 码经 Unwrap 原样
// 保留（响应面的逐字透传不受包装影响）。
type switchedError struct {
	err error
	// generation 是切换所指向的代际词（代际 id 或 TargetInitial）：切换
	// 动作本身可证明，指向哪个身份是已发生的事实。
	generation string
}

func (e *switchedError) Error() string { return e.err.Error() }
func (e *switchedError) Unwrap() error { return e.err }

// switched 为切换后失败打上 switchedError 标记（generation = 切换指向的
// 代际词）。
func switched(err error, generation string) error {
	if err == nil {
		return nil
	}
	return &switchedError{err: err, generation: generation}
}

// switchedGeneration 返回错误链上切换后标记携带的代际词（无标记 = 空串）。
func switchedGeneration(err error) string {
	var se *switchedError
	if errors.As(err, &se) {
		return se.generation
	}
	return ""
}

// isSwitched 报告该失败是否发生在指针切换之后（标记或锚损坏码——后者的
// 写内核出现位置只在切换后，读路径的锚损坏不经过发射点）。
func isSwitched(err error) bool {
	if switchedGeneration(err) != "" {
		return true
	}
	return errs.Is(err, CodeCertAnchorDamaged)
}

// promote 把已过准入的材料写成新代际，单步 rename 晋升，晋升后重读验证
// （写后必观察：应答里的身份是盘上重读回的实际状态，不是内存里的副本）。
// 切换（rename 成功）之后的任何失败经 switched 打标：效果已发生。
func (s *Store) promote(certPEM, keyPEM []byte, src Source) (Identity, error) {
	if err := os.MkdirAll(filepath.Join(s.dir, generationsName), 0o700); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: create generations directory: "+err.Error())
	}
	genID, err := newGenerationID()
	if err != nil {
		return Identity{}, err
	}
	genDir := filepath.Join(s.dir, generationsName, genID)
	if err := os.MkdirAll(genDir, 0o700); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: create generation directory: "+err.Error())
	}
	// 以下任一步失败：孤儿代际清除（从未被指过，ACTIVE 不受影响）。
	promoted := false
	defer func() {
		if !promoted {
			_ = os.RemoveAll(genDir)
		}
	}()
	if err := writeNewFile(filepath.Join(genDir, genKeyName), keyPEM, 0o600); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: write generation key: "+err.Error())
	}
	if err := writeNewFile(filepath.Join(genDir, genCertName), certPEM, 0o644); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: write generation certificate: "+err.Error())
	}
	if err := writeNewFile(filepath.Join(genDir, originName), []byte(string(src)+"\n"), 0o644); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: write generation origin: "+err.Error())
	}
	if err := syncDir(genDir); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: sync generation directory: "+err.Error())
	}

	// 单步原子切换：暂存指针（唯一名，O_EXCL）→ fsync → rename。崩溃在
	// rename 前 = 旧身份仍 ACTIVE；rename 后 = 新代际是任何一次加载唯一
	// 会命中的身份。
	staging := filepath.Join(s.dir, pointerName+".new-"+genID)
	if err := writeNewFile(staging, []byte(genID+"\n"), 0o644); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: stage active pointer: "+err.Error())
	}
	if err := os.Rename(staging, filepath.Join(s.dir, pointerName)); err != nil {
		_ = os.Remove(staging)
		return Identity{}, errs.E(errs.CodeInternal, "certs: promote active pointer: "+err.Error())
	}
	if err := syncDir(s.dir); err != nil {
		return Identity{}, switched(errs.E(errs.CodeInternal, "certs: sync store directory: "+err.Error()), genID)
	}
	promoted = true

	// 写后必观察：从盘上重读新代际并与晋升身份比对。不符 = 锚状态不可
	// 证明，typed 拒绝（不静默吞掉，不拿内存副本冒充观察结果）。
	id, err := loadGeneration(s.dir, genID)
	if err != nil {
		return Identity{}, switched(err, genID)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Identity{}, switched(anchorDamaged("certs: promoted material no longer parses: "+err.Error()), genID)
	}
	fp, err := fingerprint(pair.Leaf)
	if err != nil {
		return Identity{}, switched(err, genID)
	}
	if id.Fingerprint != fp {
		return Identity{}, switched(anchorDamaged(fmt.Sprintf("certs: promoted generation %s re-read as %s, promoted fingerprint was %s: anchor state is unprovable", genID, id.Fingerprint, fp)), genID)
	}
	return id, nil
}

// rollbackInitial 撤掉指针回到初始对。前置（零副作用预检 admitRollback-
// Initial，审计预检共用）：指针存在（否则初始对已是锚，"回滚"会谎称改
// 变了什么）；初始对可加载（绝不把锚指进损坏状态）。
func (s *Store) rollbackInitial() (Identity, error) {
	if err := s.admitRollbackInitial(); err != nil {
		return Identity{}, err
	}
	if err := os.Remove(filepath.Join(s.dir, pointerName)); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: remove active pointer: "+err.Error())
	}
	if err := syncDir(s.dir); err != nil {
		return Identity{}, switched(errs.E(errs.CodeInternal, "certs: sync store directory: "+err.Error()), TargetInitial)
	}
	// 写后必观察：撤指针后从盘上重读初始身份作答。
	certPEM, cerr := os.ReadFile(filepath.Join(s.dir, initialCertName))
	keyPEM, kerr := os.ReadFile(filepath.Join(s.dir, initialKeyName))
	if cerr != nil || kerr != nil {
		return Identity{}, switched(anchorDamaged(fmt.Sprintf("certs: re-read initial pair after rollback failed (%v)", errors.Join(cerr, kerr))), TargetInitial)
	}
	id, err := loadInitialPair(certPEM, keyPEM)
	if err != nil {
		return Identity{}, switched(err, TargetInitial)
	}
	return id, nil
}

// rollbackGeneration 把指针原子改指到另一个 retained 代际。目标先过零副
// 作用准入（admitRollbackGeneration：gens 目录列表匹配——原始输入永不作
// 路径成分、指针在位且不指向目标、目标可加载），再验证切换结果。
func (s *Store) rollbackGeneration(target string) (Identity, error) {
	next, err := s.admitRollbackGeneration(target)
	if err != nil {
		return Identity{}, err
	}
	staging := filepath.Join(s.dir, pointerName+".new-"+target)
	if err := writeNewFile(staging, []byte(target+"\n"), 0o644); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: stage active pointer: "+err.Error())
	}
	if err := os.Rename(staging, filepath.Join(s.dir, pointerName)); err != nil {
		_ = os.Remove(staging)
		return Identity{}, errs.E(errs.CodeInternal, "certs: promote active pointer: "+err.Error())
	}
	if err := syncDir(s.dir); err != nil {
		return Identity{}, switched(errs.E(errs.CodeInternal, "certs: sync store directory: "+err.Error()), target)
	}
	// 写后必观察：重读指针命中的身份，确认与回滚目标一致。
	id, err := loadGeneration(s.dir, target)
	if err != nil {
		return Identity{}, switched(err, target)
	}
	if id.Fingerprint != next.Fingerprint {
		return Identity{}, switched(anchorDamaged("certs: re-read after rollback does not match the rollback target: anchor state is unprovable"), target)
	}
	return id, nil
}

// --- 盘面观察原语 ---------------------------------------------------------

// readPointer 返回指针命名的代际 id。缺席 = (ok=false, nil)；存在但不可
// 读/形态非法 = CERT_ANCHOR_DAMAGED（指针是身份开关，坏开关永不猜着绕过）。
func readPointer(dir string) (string, bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, pointerName))
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, anchorDamaged("certs: read active generation pointer: " + err.Error())
	}
	gen := strings.TrimSpace(string(raw))
	if gen == "" || strings.ContainsAny(gen, "/\\") || gen == "." || gen == ".." || len(gen) > maxTargetLen {
		return "", false, anchorDamaged(fmt.Sprintf("certs: active generation pointer names %q: not a generation id", gen))
	}
	return gen, true, nil
}

// loadGeneration 加载命名代际：cert/key/origin 任一缺失或不可读、pair
// 不匹配、来源记录非法都是 CERT_ANCHOR_DAMAGED——被指针选中的材料是
// serving 身份，任何证明失败都拒绝服务，绝不回退、绝不愈合。
func loadGeneration(dir, gen string) (Identity, error) {
	genDir := filepath.Join(dir, generationsName, gen)
	certPEM, cerr := os.ReadFile(filepath.Join(genDir, genCertName))
	keyPEM, kerr := os.ReadFile(filepath.Join(genDir, genKeyName))
	originRaw, oerr := os.ReadFile(filepath.Join(genDir, originName))
	if cerr != nil || kerr != nil || oerr != nil {
		return Identity{}, anchorDamaged(fmt.Sprintf("certs: ACTIVE generation %s is unreadable (%v): refusing to fall back to replaced material or re-mint the anchor", gen, errors.Join(cerr, kerr, oerr)))
	}
	src := Source(strings.TrimSpace(string(originRaw)))
	if src != SourceSelfSigned && src != SourceImported {
		return Identity{}, anchorDamaged(fmt.Sprintf("certs: ACTIVE generation %s carries unknown origin %q", gen, src))
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Identity{}, anchorDamaged("certs: ACTIVE generation " + gen + " is corrupt (cert/key mismatch): " + err.Error())
	}
	return describe(pair.Leaf, src, gen)
}

// loadInitialPair 加载初始自签对（无指针时的锚；来源恒为铸造）。
func loadInitialPair(certPEM, keyPEM []byte) (Identity, error) {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Identity{}, anchorDamaged("certs: initial TLS pair is corrupt/mismatched: " + err.Error())
	}
	return describe(pair.Leaf, SourceSelfSigned, "")
}

// listGenerations 列出 retained 代际（排序确定）；单个代际加载失败以
// Problem 行诚实列出，不中断整表、不静默隐藏。
func (s *Store) listGenerations() []GenerationInfo {
	entries, err := os.ReadDir(filepath.Join(s.dir, generationsName))
	if err != nil {
		return []GenerationInfo{}
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	out := make([]GenerationInfo, 0, len(ids))
	for _, id := range ids {
		info := GenerationInfo{ID: id}
		if gen, err := loadGeneration(s.dir, id); err != nil {
			info.Problem = err.Error()
		} else {
			info.Fingerprint = gen.Fingerprint
			info.NotAfter = gen.NotAfter
		}
		out = append(out, info)
	}
	return out
}

// --- 铸造与准入 -----------------------------------------------------------

// mintInitial 铸初始自签对并落盘（O_EXCL：并发铸造不得互覆——文件是指
// 纹锚；fsync 文件与目录后才投入使用）。
func (s *Store) mintInitial(certPath, keyPath string) (Identity, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: create store directory: "+err.Error())
	}
	certPEM, keyPEM, err := mintSelfSigned(s.now)
	if err != nil {
		return Identity{}, err
	}
	if err := writeNewFile(keyPath, keyPEM, 0o600); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: write initial key: "+err.Error())
	}
	if err := writeNewFile(certPath, certPEM, 0o644); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: write initial certificate: "+err.Error())
	}
	if err := syncDir(s.dir); err != nil {
		return Identity{}, errs.E(errs.CodeInternal, "certs: sync store directory: "+err.Error())
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Identity{}, anchorDamaged("certs: freshly minted initial pair does not parse: " + err.Error())
	}
	return describe(pair.Leaf, SourceSelfSigned, "")
}

// mintSelfSigned 生成自签服务证书：ECDSA P-256、10 年、SAN 覆盖
// localhost/127.0.0.1/::1、ServerAuth EKU、128 位随机序列号、NotBefore
// 回拨 1 小时（时钟偏移容忍）。这些是行为锚：改变任何一项都是产品决策，
// 不是实现细节。
func mintSelfSigned(now func() time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, errs.E(errs.CodeInternal, "certs: generate key: "+err.Error())
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, errs.E(errs.CodeInternal, "certs: generate serial: "+err.Error())
	}
	t0 := now()
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "naslo", Organization: []string{"naslo"}},
		NotBefore:             t0.Add(-time.Hour),
		NotAfter:              t0.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, errs.E(errs.CodeInternal, "certs: create certificate: "+err.Error())
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, errs.E(errs.CodeInternal, "certs: marshal key: "+err.Error())
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
		nil
}

// admitCandidate 是候选材料的叶子级准入（晋升前判定，零副作用）：有效期
// 窗口、ServerAuth EKU、至少一个 SAN、KeyUsage 钉扎时含 digitalSignature。
// pair 匹配已由 tls.X509KeyPair 证明。链构建与主机名匹配不在此判定
// （doc.go 诚实边界）。KeyUsage 扩展缺席不限制任何用途（RFC 5280）；
// 在场而缺 digitalSignature 无法完成 TLS 服务端握手。
func admitCandidate(leaf *x509.Certificate, now time.Time) error {
	if leaf == nil {
		return materialInvalid("certs: candidate has no parsed leaf")
	}
	if now.Before(leaf.NotBefore) {
		return materialInvalid("certs: candidate is not valid before " + leaf.NotBefore.UTC().Format(time.RFC3339))
	}
	if now.After(leaf.NotAfter) {
		return materialInvalid("certs: candidate expired " + leaf.NotAfter.UTC().Format(time.RFC3339) + "; an expired candidate can never be the rotation target")
	}
	serverAuth := false
	for _, eku := range leaf.ExtKeyUsage {
		if eku == x509.ExtKeyUsageServerAuth {
			serverAuth = true
			break
		}
	}
	if !serverAuth {
		return materialInvalid("certs: candidate carries no ServerAuth EKU")
	}
	if len(leaf.DNSNames) == 0 && len(leaf.IPAddresses) == 0 {
		return materialInvalid("certs: candidate carries no SAN (DNS or IP); a serving certificate must name at least one identity")
	}
	if leaf.KeyUsage != 0 && leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return materialInvalid("certs: candidate KeyUsage lacks digitalSignature; it cannot serve TLS")
	}
	return nil
}

// --- 事实组装 -------------------------------------------------------------

// describe 从解析后的叶子组装操作者可核验事实。SelfSigned 是叶子级事实
// （信任边界：trust.go），Source/Generation 是晋升记录，不凭叶子形状猜。
func describe(leaf *x509.Certificate, src Source, gen string) (Identity, error) {
	fp, err := fingerprint(leaf)
	if err != nil {
		return Identity{}, err
	}
	id := Identity{
		Fingerprint: fp,
		Subject:     leaf.Subject.String(),
		NotBefore:   leaf.NotBefore,
		NotAfter:    leaf.NotAfter,
		SelfSigned:  isSelfSigned(leaf),
		Source:      src,
		Generation:  gen,
	}
	if len(leaf.DNSNames) > 0 {
		id.DNSNames = append([]string{}, leaf.DNSNames...)
	}
	if len(leaf.IPAddresses) > 0 {
		ips := make([]string, 0, len(leaf.IPAddresses))
		for _, ip := range leaf.IPAddresses {
			ips = append(ips, ip.String())
		}
		id.IPAddresses = ips
	}
	return id, nil
}

// isSelfSigned 是叶子级事实判定：主体==签发者且用自身公钥可验证签名
// （CheckSignature 直接验自签名，不带 CheckSignatureFrom 的 CA 约束——
// 自签服务叶子不是 CA，也不该是）。它陈述"这份证书为自己签名"，不陈述
// "客户端信任它"（信任边界见 doc.go）。
func isSelfSigned(leaf *x509.Certificate) bool {
	if leaf == nil || string(leaf.RawSubject) != string(leaf.RawIssuer) {
		return false
	}
	return leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) == nil
}

// fingerprint 是操作者可核验身份：叶子 DER 的 SHA-256。
func fingerprint(leaf *x509.Certificate) (string, error) {
	if leaf == nil {
		return "", anchorDamaged("certs: certificate has no parsed leaf")
	}
	sum := sha256.Sum256(leaf.Raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// newGenerationID 铸造不可猜的代际目录名（id 是凭据路径的一部分）。
func newGenerationID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errs.E(errs.CodeInternal, "certs: generate generation id: "+err.Error())
	}
	return "gen-" + hex.EncodeToString(b[:]), nil
}

// writeNewFile 独占地创建文件、写入、fsync、关闭。O_EXCL：并发创建不得
// 互覆——盘上文件是操作者核对过的指纹锚。
func writeNewFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// materialInvalid / anchorDamaged 把文本包成域 typed 拒绝。文本只携带
// 路径、代次、原因等元数据，永不携带密钥材料。
func materialInvalid(msg string) error {
	return errs.E(CodeCertMaterialInvalid, msg)
}

func anchorDamaged(msg string) error {
	return errs.E(CodeCertAnchorDamaged, msg)
}
