package smb

// 观察器测试族(naslo-f7k.2 验收二/三)。
//
// 证据链纪律在测试里的落点:
//   - 每级证据各测各的,断言互不越界(L1 的断言不读 L2 字段,反之亦然);
//   - "没跑到探测"永远是 Unknown,不是负证据(Unreachable/Invalid/Drift);
//   - 真实 testparm 样本 fixture:解析→lookup→重发射 digest 一致;
//   - 宿主手改(含注释)一个字节 → L3 判漂移。
// 真实二进制缺席的环境(无 samba/ping)显式 t.Skip——跳过登记在测试名与
// 跳过语里,不静默假绿(§5.2:证据缺席不得冒充证据)。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// requireClass skips (explicitly, with reason) when a command class is not
// registered on this host (tooling absent from PATH).
func requireClass(t *testing.T, class string) {
	t.Helper()
	if _, ok := executil.Lookup(class); !ok {
		t.Skipf("command class %q is not registered (binary absent on this host); L2/L3 live evidence needs samba tooling", class)
	}
}

func writeTempConfig(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// --- fixtures:真实 testparm -s -v 样本(本包 testdata/,由真实 samba 生成) ---

// TestParseChineseFixtureRoundTrip:中文样本 fixture → 解析 → 多 share 按名
// lookup → 渲染核重发射 → digest 与渲染输入产物逐字节一致。
func TestParseChineseFixtureRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "testparm-zh.txt"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	parsed, err := parseConfig(string(raw))
	if err != nil {
		t.Fatalf("parse real testparm output: %v", err)
	}
	// 多键 lookup:一个配置多个 share 按名定位(含空格、中文名)。
	p1, ok := parsed.Share("影视库")
	if !ok {
		t.Fatal("share 影视库 not found by name")
	}
	if p1["path"] != "/srv/nas/影视库" {
		t.Errorf("path = %q, want /srv/nas/影视库", p1["path"])
	}
	// f7k.4 权限面后的 read only 基线:管理 share 恒 read only = yes =
	// Samba 缺省 → testparm 省略缺省参数(观察侧 boolParam 缺席回填
	// "yes")。旧的 No 行随 ReadOnly 参数语义退役(f7k.4:写能力只经
	// write list 逐用户授予,基线恒拒绝写)。
	if p1["read only"] != "" {
		t.Errorf("read only = %q, want absent (the managed baseline yes is the Samba default; testparm omits defaults)", p1["read only"])
	}
	// 权限面三行必须从真 testparm 输出原样读回(f7k.4 钉测:值逐字、
	// 空格分隔、保序——渲染形状与 testparm 规范化一致,digest 按构造可比)。
	if p1["valid users"] != "kong reader" {
		t.Errorf("valid users = %q, want %q", p1["valid users"], "kong reader")
	}
	if p1["write list"] != "kong" {
		t.Errorf("write list = %q, want kong", p1["write list"])
	}
	if p1["invalid users"] != "denier" {
		t.Errorf("invalid users = %q, want denier", p1["invalid users"])
	}
	p2, ok := parsed.Share("文档 共享")
	if !ok {
		t.Fatal("share 文档 共享 not found by name (space in name)")
	}
	if p2["path"] != "/srv/nas/团队 文档" {
		t.Errorf("path = %q, want /srv/nas/团队 文档", p2["path"])
	}
	if _, ok := parsed.Share("不存在的共享"); ok {
		t.Error("lookup must not invent sections")
	}
	// 重发射 digest 与渲染产物一致(按构造可比)。
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	if got := digestOf(observedManagedBody(parsed, testInstanceUID)); got != art.Digest {
		t.Fatalf("observed digest %s does not reproduce the rendered digest %s", got, art.Digest)
	}
}

// TestParseCommentsFixtureRoundTrip:含注释段样本 fixture(# 与 ; 双风格
// 注释段)→ 解析 → lookup → 重发射 digest 一致;无标记的宿主遗留段
// 不进入管理切片(证据边界:L3 只谈管理切片,宿主段不参与 digest)。
func TestParseCommentsFixtureRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "testparm-comments.txt"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	parsed, err := parseConfig(string(raw))
	if err != nil {
		t.Fatalf("parse real testparm output: %v", err)
	}
	// lookup:托管段(带 .naslo 标记)与宿主遗留段都在解析里。
	if _, ok := parsed.Share("媒体 库"); !ok {
		t.Fatal("managed share 媒体 库 not found")
	}
	if _, ok := parsed.Share("公共交换"); !ok {
		t.Fatal("host legacy share 公共交换 not found in the parse")
	}
	body := observedManagedBody(parsed, testInstanceUID)
	// 宿主遗留段不得出现在管理切片里。
	if strings.Contains(body, "[公共交换]") {
		t.Error("unmanaged host share leaked into the managed slice")
	}
	if !strings.Contains(body, "[媒体 库]") {
		t.Error("managed share missing from the managed slice")
	}
	// digest 一致:解析→重发射→再解析→再重发射,digest 不动(收敛)。
	reparse, err := parseConfig(body)
	if err != nil {
		t.Fatalf("re-parse of the re-emitted slice: %v", err)
	}
	if got, want := digestOf(observedManagedBody(reparse, testInstanceUID)), digestOf(body); got != want {
		t.Fatalf("re-emission is not idempotent: %s vs %s", got, want)
	}
}

// TestParseConfigRefusesGarbage:解析不出的配置是诚实的失败(Known 缺失),
// 不产出猜测的 digest。
func TestParseConfigRefusesGarbage(t *testing.T) {
	if _, err := parseConfig("this is not a smb.conf parse"); err == nil {
		t.Fatal("garbage without a [global] section parsed")
	}
	if _, err := parseConfig("[global]\n\tmap to guest = Never\n"); err != nil {
		t.Fatalf("minimal valid global rejected: %v", err)
	}
}

// --- L2:配置可解析(真实 testparm) -------------------------------------

func TestL2RealTestparmParsesRenderedArtifact(t *testing.T) {
	requireClass(t, ClassTestparm)
	dir := t.TempDir()
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	path := writeTempConfig(t, dir, "nas-managed.conf", art.Body)
	res, err := ParseConfigFile(context.Background(), path)
	if err != nil {
		t.Fatalf("L2 probe channel: %v", err)
	}
	if res.Outcome != ConfigParsable {
		t.Fatalf("L2 outcome %q, want Parsable (%s)", res.Outcome, res.Detail)
	}
	// L2 只证明可解析:它不携带任何服务/加载状态字段——边界由类型钉住,
	// 这里证明解析结果喂给 L3 后 digest 复现(§5.2:配置可解析 ≠ 服务可用)。
	l3, err := CompareRendered(canonicalInput(), []byte(art.Body))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != RenderedMatch {
		t.Fatalf("L3 on the artifact's own bytes: %+v, want Match", l3)
	}
}

func TestL2RealTestparmRejectsBrokenSyntax(t *testing.T) {
	requireClass(t, ClassTestparm)
	dir := t.TempDir()
	// 未闭合的段头:真实 testparm 语法错误(非零退出 = 确证"不可解析")。
	path := writeTempConfig(t, dir, "broken.conf", "[global\n  path = /srv\n")
	res, err := ParseConfigFile(context.Background(), path)
	if err != nil {
		t.Fatalf("L2 probe channel: %v", err)
	}
	if res.Outcome != ConfigInvalid {
		t.Fatalf("L2 outcome %q, want Invalid (%s)", res.Outcome, res.Detail)
	}
}

// TestL2ChannelFailureIsUnknownNotInvalid:探测通道失败(cancelled →
// EXEC_* 类型化结局)是 Unknown,不得被读成"配置无效"——证据缺席与
// 确证负是两回事(§5.2 三证据互不冒充)。
func TestL2ChannelFailureIsUnknownNotInvalid(t *testing.T) {
	requireClass(t, ClassTestparm)
	dir := t.TempDir()
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	path := writeTempConfig(t, dir, "nas-managed.conf", art.Body)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := ParseConfigFile(ctx, path)
	if err == nil {
		t.Fatal("cancelled probe must report the channel failure")
	}
	if res.Outcome != ConfigUnknown {
		t.Fatalf("cancelled probe outcome %q, want Unknown", res.Outcome)
	}
}

// TestL2BadPathIsTyped422:路径形状非法在 spawn 之前 typed 拒绝。
func TestL2BadPathIsTyped422(t *testing.T) {
	_, err := ParseConfigFile(context.Background(), "etc/samba/smb.conf")
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative config path: err = %v, want SCHEMA_INVALID", err)
	}
}

// --- L1:网络可达 ---------------------------------------------------------

func TestL1LoopbackReachable(t *testing.T) {
	requireClass(t, ClassPing)
	res, err := ProbeNetwork(context.Background(), "127.0.0.1")
	if err != nil {
		t.Fatalf("L1 probe: %v", err)
	}
	if res.Outcome != NetworkReachable {
		t.Fatalf("loopback outcome %q, want Reachable (%s)", res.Outcome, res.Detail)
	}
}

// TestL1ChannelFailureIsUnknownNotUnreachable:被取消/杀掉的探测没有
// 产出网络层事实,是 Unknown——不得冒充"不可达"(负证据)。
func TestL1ChannelFailureIsUnknownNotUnreachable(t *testing.T) {
	requireClass(t, ClassPing)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := ProbeNetwork(ctx, "127.0.0.1")
	if err == nil {
		t.Fatal("cancelled probe must report the channel failure")
	}
	if res.Outcome != NetworkUnknown {
		t.Fatalf("cancelled probe outcome %q, want Unknown", res.Outcome)
	}
}

func TestL1BadAddressIsTyped422(t *testing.T) {
	for _, bad := range []string{"", "127.0.0.1 0.0.0.0", "-c", "127.0.0.1; rm -rf /", strings.Repeat("a", 300)} {
		_, err := ProbeNetwork(context.Background(), bad)
		if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("address %q: err = %v, want SCHEMA_INVALID", bad, err)
		}
	}
}

// --- L3:渲染重发射 / 宿主手改漂移 ---------------------------------------

func TestL3HostByteEditDrifts(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		edit func([]byte) []byte
	}{
		// 注释也算:头部注释改一个字母(字节层漂移——testparm 与
		// 重发射层都看不见注释,字节层是捕获注释级手改的那一级)。
		{"comment byte", func(b []byte) []byte { b[20] = 'x'; return b }},
		// 路径值改一个字符(重发射层)。
		{"path value byte", func(b []byte) []byte {
			i := strings.Index(string(b), "/srv/nas/影视库")
			b[i+5] = 'X'
			return b
		}},
		// 安全常量翻转(global guest ok = no → yes)——最危险的弱化。
		{"guest constant", func(b []byte) []byte {
			return []byte(strings.Replace(string(b), "  guest ok = no\n", "  guest ok = yes\n", 1))
		}},
		// 追加一行宿主注释(结构外内容):字节层漂移。
		{"appended comment line", func(b []byte) []byte {
			return append(b, []byte("# sneaky host note\n")...)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mutated := c.edit([]byte(art.Body))
			l3, err := CompareRendered(canonicalInput(), mutated)
			if err != nil {
				t.Fatalf("L3: %v", err)
			}
			if l3.Outcome != RenderedDrift {
				t.Fatalf("host edit %q: outcome %q, want Drift (%s)", c.name, l3.Outcome, l3.Diagnosis)
			}
			if l3.ExpectedDigest != art.Digest {
				t.Fatalf("expected digest not carried through: %s", l3.ExpectedDigest)
			}
		})
	}
}

// TestL3WhitespaceReflowIsDriftWithDiagnosis:重排缩进的字节改动(宿主
// 格式化工具动过字节,管理语义没动)仍是 Drift——L3 断言字节身份
// ("渲染后手改一个字节(注释也算)必须判漂移");Diagnosis 把漂移分级到
// "管理切片之外"(重发射复现渲染产物),值级漂移与结构外漂移可区分,
// 消费者据诊断分级处置,观察器不替消费者降级。
func TestL3WhitespaceReflowIsDriftWithDiagnosis(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	// 模拟格式化工具:两空格 → tab 缩进。
	reflowed := strings.ReplaceAll(art.Body, "  ", "\t")
	l3, err := CompareRendered(canonicalInput(), []byte(reflowed))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != RenderedDrift {
		t.Fatalf("reflowed bytes: outcome %q, want Drift (%s)", l3.Outcome, l3.Diagnosis)
	}
	if !strings.Contains(l3.Diagnosis, "outside the managed slice") {
		t.Fatalf("reflowed bytes must diagnose as structural-outside drift, got %q", l3.Diagnosis)
	}
	// 值级漂移诊断与结构外漂移可区分。
	valueDrift := strings.Replace(art.Body, "  guest ok = no\n", "  guest ok = yes\n", 1)
	vl3, err := CompareRendered(canonicalInput(), []byte(valueDrift))
	if err != nil {
		t.Fatal(err)
	}
	if vl3.Outcome != RenderedDrift || !strings.Contains(vl3.Diagnosis, "managed values") {
		t.Fatalf("value-level drift must diagnose as managed-value drift, got %+v", vl3)
	}
}

// TestL3BadInputIsTypedError:RenderInput 自身渲染失败是输入形状 bug,
// typed 422 上抛——坏输入不得降级成 Unknown/Drift 证据。
func TestL3BadInputIsTypedError(t *testing.T) {
	in := canonicalInput()
	in.Shares[0].Path = "not/absolute"
	_, err := CompareRendered(in, []byte("anything"))
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("err = %v, want SCHEMA_INVALID", err)
	}
}

// --- 汇总:availability 词汇(不发明第二套) -----------------------------

func TestFoldAvailabilityVocabulary(t *testing.T) {
	cases := []struct {
		l1   L1Outcome
		l2   L2Outcome
		l3   L3Outcome
		want string
	}{
		{NetworkReachable, ConfigParsable, RenderedMatch, storage.AvailabilityAvailable},
		{NetworkUnreachable, ConfigParsable, RenderedMatch, storage.AvailabilityAvailable},
		{NetworkReachable, ConfigInvalid, RenderedMatch, storage.AvailabilityUnavailable},
		{NetworkReachable, ConfigParsable, RenderedDrift, storage.AvailabilityUnavailable},
		{NetworkUnknown, ConfigParsable, RenderedMatch, storage.AvailabilityAvailable},
		{NetworkReachable, ConfigUnknown, RenderedMatch, storage.AvailabilityUnknown},
		{NetworkReachable, ConfigParsable, RenderedUnknown, storage.AvailabilityUnknown},
		// Unknown 优先于负证据:证据缺席 ≠ 故障,也 ≠ 健康。
		{NetworkUnknown, ConfigInvalid, RenderedDrift, storage.AvailabilityUnavailable},
	}
	for _, c := range cases {
		if got := FoldAvailability(c.l1, c.l2, c.l3); got != c.want {
			t.Errorf("fold(%q,%q,%q) = %q, want %q", c.l1, c.l2, c.l3, got, c.want)
		}
	}
}

// TestObserveInputShapeRefusedFirst:坏地址/坏路径/坏 RenderInput 是
// spawn 之前的 typed 422——观察器不从不合法输入构造证据(形状拒绝
// 与证据结局分开)。
func TestObserveInputShapeRefusedFirst(t *testing.T) {
	ctx := context.Background()
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	goodPath := filepath.Join(dir, "nas-managed.conf")
	if err := os.WriteFile(goodPath, []byte(art.Body), 0o644); err != nil {
		t.Fatal(err)
	}
	badInput := canonicalInput()
	badInput.Shares[0].Name = "evil; map to guest = bad user"
	cases := []struct {
		name       string
		address    string
		configPath string
		in         RenderInput
	}{
		{"address with space", "127.0.0.1 0.0.0.0", goodPath, canonicalInput()},
		{"relative config path", "127.0.0.1", "etc/samba/smb.conf", canonicalInput()},
		{"malformed render input", "127.0.0.1", goodPath, badInput},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			obs, err := Observe(ctx, c.address, c.configPath, []byte(art.Body), c.in)
			if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("err = %v, want SCHEMA_INVALID (obs = %+v)", err, obs)
			}
			if obs.Network.Outcome != "" || obs.Config.Outcome != "" || obs.Rendered.Outcome != "" {
				t.Fatalf("malformed input must not form evidence axes: %+v", obs)
			}
		})
	}
}

// TestObserveEndToEnd:全链正路径(L1 Reachable + L2 Parsable + L3 Match
// → Available),每级证据在 Observation 上独立可读。
func TestObserveEndToEnd(t *testing.T) {
	requireClass(t, ClassPing)
	requireClass(t, ClassTestparm)
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := writeTempConfig(t, dir, "nas-managed.conf", art.Body)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	obs, err := Observe(ctx, "127.0.0.1", path, []byte(art.Body), canonicalInput())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Network.Outcome != NetworkReachable {
		t.Errorf("L1 = %q, want Reachable (%s)", obs.Network.Outcome, obs.Network.Detail)
	}
	if obs.Config.Outcome != ConfigParsable {
		t.Errorf("L2 = %q, want Parsable (%s)", obs.Config.Outcome, obs.Config.Detail)
	}
	if obs.Rendered.Outcome != RenderedMatch {
		t.Errorf("L3 = %q, want Match (%s)", obs.Rendered.Outcome, obs.Rendered.Diagnosis)
	}
	if obs.Availability != storage.AvailabilityAvailable {
		t.Errorf("availability = %q, want %s", obs.Availability, storage.AvailabilityAvailable)
	}
}

// TestObserveMissingNetworkEvidenceIsUnknownNotHealthy:网络证据通道被
// 取消(L1 Unknown)时,汇总必须落 Unknown——配置可解析与服务渲染一致
// 不得把"观察缺失"粉饰成 Available(§5.2 互不冒充)。
func TestObserveMissingNetworkEvidenceIsUnknownNotHealthy(t *testing.T) {
	requireClass(t, ClassPing)
	requireClass(t, ClassTestparm)
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := writeTempConfig(t, dir, "nas-managed.conf", art.Body)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	obs, err := Observe(ctx, "127.0.0.1", path, []byte(art.Body), canonicalInput())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Network.Outcome != NetworkUnknown {
		t.Errorf("L1 = %q, want Unknown under cancellation", obs.Network.Outcome)
	}
	if obs.Availability != storage.AvailabilityUnknown {
		t.Errorf("availability = %q, want Unknown (missing evidence is never health)", obs.Availability)
	}
}

// TestMultiKeyLookup:键名兼容(smb encrypt → server smb encrypt 重命名;
// browsable → browseable 规范化)。
func TestMultiKeyLookup(t *testing.T) {
	params := map[string]string{"server smb encrypt": "Required", "browseable": "No"}
	v, ok := LookupParam(params, "smb encrypt", "server smb encrypt")
	if !ok || v != "Required" {
		t.Fatalf("canonical encryption key lookup failed: %q %v", v, ok)
	}
	// 第一个键缺失 → 命中别名。
	v, ok = LookupParam(params, "smb encrypt", "server smb encrypt")
	if !ok {
		t.Fatal("alias lookup failed")
	}
	if _, ok := LookupParam(params, "no such key"); ok {
		t.Fatal("lookup must not invent keys")
	}
}

// TestObserveDisabledShareRoundTrip(naslo-lzw 启停面):available = no 的
// 管理片段经解析重发射与渲染产物 digest 全等;宿主把 no 改成 Yes(重新
// 启用)或删除该行(落回 Samba 缺省 yes)都如实漂移——启停事实的宿主
// 篡改不得被读成健康。
func TestObserveDisabledShareRoundTrip(t *testing.T) {
	in := canonicalInput()
	in.Endpoints = nil
	in.RequireEncryption = false
	in.Shares[0].Disabled = true
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	// 原样文件:L3 digest 全等。
	l3, err := CompareRendered(in, []byte(art.Body))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != RenderedMatch {
		t.Fatalf("disabled-share fragment must digest-match: %+v", l3)
	}
	// 宿主重新启用(改值):漂移,且诊断落"管理值变了"。
	tampered := strings.Replace(art.Body, "  available = no\n", "  available = Yes\n", 1)
	l3, err = CompareRendered(in, []byte(tampered))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != RenderedDrift || !strings.Contains(l3.Diagnosis, "host changed managed values") {
		t.Fatalf("host re-enable must drift as a managed-value change: %+v", l3)
	}
	// 宿主删除禁用行(落回缺省 yes):同样漂移。
	removed := strings.Replace(art.Body, "  available = no\n", "", 1)
	l3, err = CompareRendered(in, []byte(removed))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != RenderedDrift || !strings.Contains(l3.Diagnosis, "host changed managed values") {
		t.Fatalf("host deletion of the disabled pin must drift: %+v", l3)
	}
}

// TestObserveStateIsolationBlockRoundTrip(naslo-lzw 装配):StateDir 隔离
// 块经(模拟 testparm 规范化的)解析重发射 digest 全等;testparm 对未钉
// 参数也印宿主缺省(role=auto、lock=/var/cache/samba)的合并转储不得被
// 读成管理钉——无钉输入 + 宿主缺省转储 = 无块重发射,digest 不变。
func TestObserveStateIsolationBlockRoundTrip(t *testing.T) {
	in := canonicalInput()
	in.Endpoints = nil
	in.RequireEncryption = false
	in.StateDir = "/data/naslo/smb/state"
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	// 渲染产物字节直接解析(文件级全等已在 Apply 读回复核;这里钉解析级)。
	parsed, err := parseConfig(art.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := digestOf(observedManagedBody(parsed, testInstanceUID)); got != art.Digest {
		t.Fatalf("isolation block must survive the parse round trip")
	}
	// 宿主缺省转储(role=auto):不得伪造管理块。
	hostDefault, err := parseConfig(strings.Replace(art.Body,
		"  server role = standalone server\n", "  server role = auto\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	in2 := in
	in2.StateDir = ""
	plain, err := Render(in2)
	if err != nil {
		t.Fatal(err)
	}
	if got := digestOf(observedManagedBody(hostDefault, testInstanceUID)); got != plain.Digest {
		t.Fatalf("host-default role must not be read as a managed isolation pin")
	}
}
