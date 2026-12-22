package ftpsftp

// 观察器钉测(naslo-lim.4):三级证据链的文件面轴全部在真实字节上钉死
// ——golden 与宿主手改样本逐字节进 testdata(L3 全等/漂移分级、L2 结构
// 拒绝、折叠规则)。L1 门面轴由 vertical_test.go 的真连接腿钉死。

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/storage"
)

// loadSample 读一份 testdata 样本(逐字节;解析钉死的物质基础)。
func loadSample(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("sample %s missing: %v", name, err)
	}
	return string(raw)
}

func TestParseConfigGolden(t *testing.T) {
	body := loadSample(t, "config-golden.json")
	res, err := ParseConfigFile(body)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != StructValid {
		t.Fatalf("golden config must parse: %+v", res)
	}
}

func TestParseUsersGolden(t *testing.T) {
	body := loadSample(t, "users-dump-golden.json")
	res, err := ParseUsersFile(body)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != StructValid {
		t.Fatalf("golden dump must parse: %+v", res)
	}
}

// TestParseConfigHostEdited:宿主手改样本(testdata 逐字节)——管理值变
// 更 + 未知顶层键,两条腿都必须 L2 Invalid / L3 Drift,绝不静默丢弃宿主
// 改动(naslo-5cq 同源:读回侧不回填、不忽略)。
func TestParseConfigHostEdited(t *testing.T) {
	body := loadSample(t, "config-host-edited.json")
	res, err := ParseConfigFile(body)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != StructInvalid {
		t.Fatalf("host-edited config must be structurally invalid, got %+v", res)
	}
	if !strings.Contains(res.Detail, "unknown top-level key") {
		t.Fatalf("the diagnosis must name the foreign key: %q", res.Detail)
	}
	cfgIn := fixtureConfig()
	l3, err := CompareRenderedConfig(cfgIn, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != BytesDrift {
		t.Fatalf("host-edited config must drift, got %+v", l3)
	}
	if !strings.Contains(l3.Diagnosis, "no longer parses as the NAS-managed shape") {
		t.Fatalf("diagnosis bucket: %q", l3.Diagnosis)
	}
}

// TestParseBlankBytesNeverRendered(naslo-ki5gm):空/纯空白的读回字节 =
// 管理文件尚未首落盘的合法空态——L2 如实 Unknown 并说明首落盘,绝不报成
// 「形状损坏」的确证负(「还没赚到证据」≠「渲染产物已损坏」)。config
// 与 users 两个入口都钉。
func TestParseBlankBytesNeverRendered(t *testing.T) {
	blanks := map[string]string{
		"absent (nil read)": "",
		"whitespace only":   "   \n",
	}
	for name, blank := range blanks {
		res, err := ParseConfigFile(blank)
		if err != nil {
			t.Fatal(err)
		}
		if res.Outcome != StructUnknown {
			t.Fatalf("%s: config outcome = %s, want Unknown", name, res.Outcome)
		}
		if !strings.Contains(res.Detail, "never been rendered") {
			t.Fatalf("%s: config detail must name the first landing: %q", name, res.Detail)
		}
		res, err = ParseUsersFile(blank)
		if err != nil {
			t.Fatal(err)
		}
		if res.Outcome != StructUnknown {
			t.Fatalf("%s: users outcome = %s, want Unknown", name, res.Outcome)
		}
		if !strings.Contains(res.Detail, "never been rendered") {
			t.Fatalf("%s: users detail must name the first landing: %q", name, res.Detail)
		}
	}
}

// TestObserveNeverRenderedInstance(naslo-ki5gm):首落盘前的实例观察——
// 两个管理文件都不在盘上,读回零字节。L2/L3 如实 Unknown、availability
// 折 Unknown(证据没赚到),既不变 Available,也不呈现假的确证负。
// 零 binding 输入:L1 无腿,折叠只看文件轴(TestObserveFileAxesPositive 同姿)。
func TestObserveNeverRenderedInstance(t *testing.T) {
	empty := fixtureConfig()
	empty.SFTP, empty.FTP = nil, nil
	obs, err := Observe(context.Background(), empty, fixtureUsers(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Config.Outcome != StructUnknown || !strings.Contains(obs.Config.Detail, "never been rendered") {
		t.Fatalf("config axis = %+v, want Unknown with first-landing detail", obs.Config)
	}
	if obs.Users.Outcome != StructUnknown || !strings.Contains(obs.Users.Detail, "never been rendered") {
		t.Fatalf("users axis = %+v, want Unknown with first-landing detail", obs.Users)
	}
	if obs.RenderedConfig.Outcome != BytesUnknown || obs.RenderedUsers.Outcome != BytesUnknown {
		t.Fatalf("L3 = %+v / %+v, want BytesUnknown on both files", obs.RenderedConfig, obs.RenderedUsers)
	}
	if obs.Availability != storage.AvailabilityUnknown {
		t.Fatalf("availability = %q, want Unknown (evidence not earned)", obs.Availability)
	}
}

func TestCompareRenderedBuckets(t *testing.T) {
	cfgIn := fixtureConfig()
	usersIn := fixtureUsers()
	artCfg, err := RenderConfig(cfgIn)
	if err != nil {
		t.Fatal(err)
	}
	artUsers, err := RenderUsers(usersIn)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("match", func(t *testing.T) {
		l3, err := CompareRenderedConfig(cfgIn, []byte(artCfg.Body))
		if err != nil || l3.Outcome != BytesMatch {
			t.Fatalf("match leg: %+v/%v", l3, err)
		}
		l3, err = CompareRenderedUsers(usersIn, []byte(artUsers.Body))
		if err != nil || l3.Outcome != BytesMatch {
			t.Fatalf("match leg (users): %+v/%v", l3, err)
		}
	})

	t.Run("empty is unknown", func(t *testing.T) {
		l3, err := CompareRenderedConfig(cfgIn, nil)
		if err != nil || l3.Outcome != BytesUnknown {
			t.Fatalf("empty leg: %+v/%v", l3, err)
		}
	})

	t.Run("managed value change", func(t *testing.T) {
		edited := strings.Replace(artCfg.Body, "\"port\": 22022", "\"port\": 22023", 1)
		if edited == artCfg.Body {
			t.Fatal("the edit must hit")
		}
		l3, err := CompareRenderedConfig(cfgIn, []byte(edited))
		if err != nil || l3.Outcome != BytesDrift {
			t.Fatalf("value-change leg: %+v/%v", l3, err)
		}
		if !strings.Contains(l3.Diagnosis, "managed values changed") {
			t.Fatalf("diagnosis bucket: %q", l3.Diagnosis)
		}
	})

	t.Run("whitespace reflow is still drift", func(t *testing.T) {
		reflowed := strings.Replace(artCfg.Body, "\n  ", "\n    ", 1)
		l3, err := CompareRenderedConfig(cfgIn, []byte(reflowed))
		if err != nil || l3.Outcome != BytesDrift {
			t.Fatalf("reflow leg: %+v/%v", l3, err)
		}
		if !strings.Contains(l3.Diagnosis, "outside the semantic surface") {
			t.Fatalf("diagnosis bucket: %q", l3.Diagnosis)
		}
	})

	t.Run("damaged structure", func(t *testing.T) {
		damaged := artCfg.Body[:len(artCfg.Body)/2] + "{"
		l3, err := CompareRenderedConfig(cfgIn, []byte(damaged))
		if err != nil || l3.Outcome != BytesDrift {
			t.Fatalf("damage leg: %+v/%v", l3, err)
		}
		if !strings.Contains(l3.Diagnosis, "no longer parses") {
			t.Fatalf("diagnosis bucket: %q", l3.Diagnosis)
		}
	})

	t.Run("users value change", func(t *testing.T) {
		edited := strings.Replace(artUsers.Body, "\"status\": 0", "\"status\": 1", 1)
		if edited == artUsers.Body {
			t.Fatal("the edit must hit")
		}
		l3, err := CompareRenderedUsers(usersIn, []byte(edited))
		if err != nil || l3.Outcome != BytesDrift {
			t.Fatalf("users value leg: %+v/%v", l3, err)
		}
		if !strings.Contains(l3.Diagnosis, "managed values changed") {
			t.Fatalf("diagnosis bucket: %q", l3.Diagnosis)
		}
	})
}

// TestObserveFileAxesPositive:文件面全正的折叠(L1 轴在 vertical 钉)。
func TestObserveFileAxesPositive(t *testing.T) {
	artCfg, err := RenderConfig(fixtureConfig())
	if err != nil {
		t.Fatal(err)
	}
	artUsers, err := RenderUsers(fixtureUsers())
	if err != nil {
		t.Fatal(err)
	}
	// 零 binding 输入:L1 无腿,折叠只看文件轴——不发明绑定,不虚报协议面。
	empty := fixtureConfig()
	empty.SFTP, empty.FTP = nil, nil
	emptyCfg, err := RenderConfig(empty)
	if err != nil {
		t.Fatal(err)
	}
	obs, err := Observe(context.Background(), empty, fixtureUsers(), []byte(emptyCfg.Body), []byte(artUsers.Body))
	if err != nil {
		t.Fatal(err)
	}
	if obs.Availability != storage.AvailabilityAvailable {
		t.Fatalf("file-positive fold = %q, want Available (%+v)", obs.Availability, obs)
	}
	_ = artCfg
}

// TestFoldUnknownDominates:任一轴 Unknown → Unknown(不可观察≠健康);
// 任一确证负 → Unavailable;全正 → Available。
func TestFoldUnknownDominates(t *testing.T) {
	base := Observation{
		Bindings:       []BindingProbe{{Protocol: ProtocolSFTP, Port: 22022, Outcome: ProbeServed}},
		Config:         L2Result{Outcome: StructValid},
		Users:          L2Result{Outcome: StructValid},
		RenderedConfig: L3Result{Outcome: BytesMatch},
		RenderedUsers:  L3Result{Outcome: BytesMatch},
	}
	if got := FoldObservation(base); got != storage.AvailabilityAvailable {
		t.Fatalf("all-positive = %q, want Available", got)
	}
	u := base
	u.Bindings[0].Outcome = ProbeUnknown
	if got := FoldObservation(u); got != storage.AvailabilityUnknown {
		t.Fatalf("probe-unknown = %q, want Unknown", got)
	}
	u = base
	u.RenderedUsers = L3Result{Outcome: BytesUnknown}
	if got := FoldObservation(u); got != storage.AvailabilityUnknown {
		t.Fatalf("l3-unknown = %q, want Unknown", got)
	}
	// L2 Unknown(首落盘/通道错误)同折 Unknown——不折 Available(naslo-ki5gm)。
	u = base
	u.Config = L2Result{Outcome: StructUnknown}
	if got := FoldObservation(u); got != storage.AvailabilityUnknown {
		t.Fatalf("l2-unknown = %q, want Unknown", got)
	}
	n := base
	n.Bindings[0].Outcome = ProbeNotServed
	if got := FoldObservation(n); got != storage.AvailabilityUnavailable {
		t.Fatalf("refused = %q, want Unavailable", got)
	}
	n = base
	n.Config = L2Result{Outcome: StructInvalid}
	if got := FoldObservation(n); got != storage.AvailabilityUnavailable {
		t.Fatalf("invalid = %q, want Unavailable", got)
	}
}

// TestObserveRefusesMalformedInput:坏输入 typed 422,不构造证据。
func TestObserveRefusesMalformedInput(t *testing.T) {
	bad := fixtureConfig()
	bad.UsersDumpPath = "relative"
	if _, err := Observe(context.Background(), bad, fixtureUsers(), nil, nil); err == nil {
		t.Fatal("malformed config input must refuse before observation")
	}
	badUsers := fixtureUsers()
	badUsers.Users[0].SecretHash = "plaintext-secret"
	if _, err := Observe(context.Background(), fixtureConfig(), badUsers, nil, nil); err == nil {
		t.Fatal("malformed users input must refuse before observation")
	}
}

// TestProbeBindingVocabulary:探测入口的形状门与协议词表。
func TestProbeBindingVocabulary(t *testing.T) {
	if _, err := ProbeBinding(context.Background(), "gopher", "127.0.0.1", 22); err == nil {
		t.Fatal("unknown protocol must refuse")
	}
	if _, err := ProbeBinding(context.Background(), ProtocolFTP, "127.0.0.1", 0); err == nil {
		t.Fatal("port 0 must refuse")
	}
	// 无监听的高端口:确证负(连接被拒),不是 Unknown。
	p, err := ProbeBinding(context.Background(), ProtocolFTP, "127.0.0.1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if p.Outcome != ProbeNotServed {
		t.Fatalf("port 1 probe = %+v, want NotServed (connection refused)", p)
	}
}

// segmentedGreetingServer 起一个本地 listener,接受一条连接后按脚本表演
// (分段问候的受控复现);返回探测目标。连接保持打开直到探测方收线。
func segmentedGreetingServer(t *testing.T, script func(conn net.Conn)) (address string, port int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		script(conn)
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

// holdOpen 阻塞读到对端收线(探测方关闭后返回)。
func holdOpen(conn net.Conn) {
	buf := make([]byte, 64)
	for {
		if _, err := conn.Read(buf); err != nil {
			return
		}
	}
}

// TestProbeBindingSegmentedGreetingIncomplete:合法问候分段到达且首行
// 未终结(首段 "SS",其余在预算内缺席)——协议身份证明不了,必须是
// Unknown,绝不折成确证负 NotServed(单次 Read 只看到首段的误判形态)。
func TestProbeBindingSegmentedGreetingIncomplete(t *testing.T) {
	addr, port := segmentedGreetingServer(t, func(conn net.Conn) {
		_, _ = conn.Write([]byte("SS"))
		holdOpen(conn)
	})
	p, err := ProbeBinding(context.Background(), ProtocolSFTP, addr, port)
	if err != nil {
		t.Fatal(err)
	}
	if p.Outcome != ProbeUnknown {
		t.Fatalf("segmented incomplete greeting outcome = %s (%s), want Unknown — an unproven identity is never a confirmed negative", p.Outcome, p.Detail)
	}
}

// TestProbeBindingSegmentedGreetingComplete:分段到达的完整问候("SS" +
// "H-2.0-OpenSSH_9.8\r\n",段间无换行)必须在读取循环下拼齐首行再判
// ——单次 Read 读到首段的 "SS" 不足以裁决。
func TestProbeBindingSegmentedGreetingComplete(t *testing.T) {
	addr, port := segmentedGreetingServer(t, func(conn net.Conn) {
		_, _ = conn.Write([]byte("SS"))
		time.Sleep(200 * time.Millisecond)
		_, _ = conn.Write([]byte("H-2.0-OpenSSH_9.8\r\n"))
		holdOpen(conn)
	})
	p, err := ProbeBinding(context.Background(), ProtocolSFTP, addr, port)
	if err != nil {
		t.Fatal(err)
	}
	if p.Outcome != ProbeServed {
		t.Fatalf("segmented complete greeting outcome = %s (%s), want Served", p.Outcome, p.Detail)
	}
}
