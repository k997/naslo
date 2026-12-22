package gerbera

// 渲染器/plan/config 解码的钉测(naslo-lim.7):确定性、封闭键集、形状
// 拒绝、双锚一致、语义重发射分级诊断。全部纯函数,零 IO。

import (
	"strings"
	"testing"
)

func testInput() ConfigInput {
	return ConfigInput{
		InstanceUID:  "pin-abcdefghijklmnopqrstuv",
		FriendlyName: "naslo-media",
		Port:         49494,
		IP:           "",
		Image:        "gerbera/gerbera@sha256:ae15b8ee665d929405c0e634064ad371c3884840a909e5bac96517848ababc32",
		Sources: []Source{
			{FolderUID: "sf-bbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "music", HostPath: "/srv/media/music"},
			{FolderUID: "sf-aaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "photos", HostPath: "/srv/media/photos"},
		},
	}
}

func TestRenderPlanDeterministic(t *testing.T) {
	in := testInput()
	a1, err := RenderPlan(in)
	if err != nil {
		t.Fatalf("render plan: %v", err)
	}
	a2, err := RenderPlan(in)
	if err != nil {
		t.Fatalf("render plan again: %v", err)
	}
	if a1.Digest != a2.Digest || a1.Body != a2.Body {
		t.Fatal("the same input must render identical bytes")
	}
	// 确定性序: sources 按 name 字节序(music 在 photos 前,'m' < 'p')。
	if !strings.Contains(a1.Body, `"name": "music"`) || strings.Count(a1.Body, "folderUid") != 2 {
		t.Fatalf("plan body does not carry the rendered sources:\n%s", a1.Body)
	}
	if strings.Index(a1.Body, `"folderUid": "sf-bbbbbbbbbbbbbbbbbbbbbbbbbb"`) > strings.Index(a1.Body, `"folderUid": "sf-aaaaaaaaaaaaaaaaaaaaaaaaaa"`) {
		t.Fatal("sources must render in name byte order (music before photos)")
	}
	if !strings.Contains(a1.Body, `"instance": "pin-abcdefghijklmnopqrstuv"`) {
		t.Fatal("the plan must carry the minted instance id in the naslo marker")
	}
}

func TestRenderConfigDeterministicAndPinned(t *testing.T) {
	in := testInput()
	a1, err := RenderConfig(in)
	if err != nil {
		t.Fatalf("render config: %v", err)
	}
	a2, err := RenderConfig(in)
	if err != nil {
		t.Fatalf("render config again: %v", err)
	}
	if a1.Digest != a2.Digest || a1.Body != a2.Body {
		t.Fatal("the same input must render identical bytes")
	}
	for _, want := range []string{
		`<name>naslo-media</name>`,
		`<port>49494</port>`,
		`<naslo managed="true" instance="pin-abcdefghijklmnopqrstuv"/>`,
		`<ui enabled="no"/>`,
		`<transcoding enabled="no"/>`,
		`<virtual-layout type="builtin"/>`,
		`location="/naslo/music" mode="inotify" recursive="yes" hidden-files="no"`,
		`location="/naslo/photos" mode="inotify" recursive="yes" hidden-files="no"`,
		`<home>/var/lib/gerbera/</home>`,
		`<webroot>/usr/local/share/gerbera/web</webroot>`,
		`<database-file>gerbera.db</database-file>`,
	} {
		if !strings.Contains(a1.Body, want) {
			t.Fatalf("rendered config must carry %q:\n%s", want, a1.Body)
		}
	}
	if strings.Contains(a1.Body, "<ip>") {
		t.Fatal("an empty ip must not render an <ip> element (default-equal lines never render)")
	}
	udn, _ := UDN(in.InstanceUID)
	if !strings.Contains(a1.Body, "<udn>"+udn+"</udn>") {
		t.Fatalf("the rendered UDN must be the deterministic derivation of the uid, got body:\n%s", a1.Body)
	}
	// ip 声明时发射。
	in.IP = "127.0.0.1"
	withIP, err := RenderConfig(in)
	if err != nil {
		t.Fatalf("render with ip: %v", err)
	}
	if !strings.Contains(withIP.Body, "<ip>127.0.0.1</ip>") {
		t.Fatal("a declared ip must render the <ip> element")
	}
}

func TestPlanValidationRefusals(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ConfigInput)
	}{
		{"bad uid", func(c *ConfigInput) { c.InstanceUID = "wrong" }},
		{"empty friendly name", func(c *ConfigInput) { c.FriendlyName = "" }},
		{"control char in friendly name", func(c *ConfigInput) { c.FriendlyName = "a\nb" }},
		{"port below the backend floor", func(c *ConfigInput) { c.Port = 8080 }},
		{"port above the space", func(c *ConfigInput) { c.Port = 70000 }},
		{"bad ip", func(c *ConfigInput) { c.IP = "not-an-ip" }},
		{"floating image tag", func(c *ConfigInput) { c.Image = "gerbera/gerbera:latest" }},
		{"wrong image repo", func(c *ConfigInput) {
			c.Image = "evil/gerbera@sha256:ae15b8ee665d929405c0e634064ad371c3884840a909e5bac96517848ababc32"
		}},
		{"source name uppercase", func(c *ConfigInput) {
			c.Sources[0].Name = "Music"
		}},
		{"source name leading dash", func(c *ConfigInput) {
			c.Sources[0].Name = "-music"
		}},
		{"duplicate mount name", func(c *ConfigInput) {
			c.Sources[1].Name = "music"
		}},
		{"duplicate host path", func(c *ConfigInput) {
			c.Sources[1].HostPath = c.Sources[0].HostPath
		}},
		{"duplicate folder uid", func(c *ConfigInput) {
			c.Sources[1].FolderUID = c.Sources[0].FolderUID
		}},
		{"source without folder identity", func(c *ConfigInput) {
			c.Sources[0].FolderUID = ""
		}},
		// naslo-e7nya:源路径含冒号在 plan 准入即拒——它过了准入也永过
		// 不了 deploy argv 白名单(恰 2 冒号),报错词与根因必须对齐。
		{"source host path with colon", func(c *ConfigInput) {
			c.Sources[0].HostPath = "/srv/media/12:30"
		}},
		{"relative host path", func(c *ConfigInput) {
			c.Sources[0].HostPath = "relative/path"
		}},
		{"dot-dot host path", func(c *ConfigInput) {
			c.Sources[0].HostPath = "/srv/../etc"
		}},
		{"host root", func(c *ConfigInput) {
			c.Sources[0].HostPath = "/"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput()
			tc.mutate(&in)
			if _, err := RenderPlan(in); err == nil {
				t.Fatal("the mutated input must be refused")
			}
			if _, err := RenderConfig(in); err == nil {
				t.Fatal("the config render must share the same refusal gate")
			}
		})
	}
}

func TestPlanInputOfRoundTrip(t *testing.T) {
	in := testInput()
	art, err := RenderPlan(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	got, err := PlanInputOf(art.Body)
	if err != nil {
		t.Fatalf("plan input of: %v", err)
	}
	if got.InstanceUID != in.InstanceUID || got.FriendlyName != in.FriendlyName ||
		got.Port != in.Port || got.IP != in.IP || got.Image != in.Image ||
		len(got.Sources) != len(in.Sources) {
		t.Fatalf("round trip drifted: %+v", got)
	}
	for i, s := range got.Sources {
		if s != in.Sources[i] {
			t.Fatalf("source %d drifted: %+v vs %+v", i, s, in.Sources[i])
		}
	}
	// 重渲染同字节(确定性闭环)。
	again, err := RenderPlan(got)
	if err != nil {
		t.Fatalf("re-render: %v", err)
	}
	if again.Digest != art.Digest {
		t.Fatal("re-rendering the reconstructed input must reproduce the digest")
	}
}

func TestPlanInputOfClosedKeys(t *testing.T) {
	art, _ := RenderPlan(testInput())
	tampered := strings.Replace(art.Body, `"sources"`, `"evilKey": 1, "sources"`, 1)
	if _, err := PlanInputOf(tampered); err == nil {
		t.Fatal("an unknown top-level key must be refused (structural drift)")
	}
	// 锚的 instance 行被移除(map 序:instance 在 managed 之前)。
	noMarker := strings.Replace(art.Body, `  "instance": "pin-abcdefghijklmnopqrstuv",`+"\n", ``, 1)
	if noMarker == art.Body {
		t.Fatal("the test must actually remove the instance line")
	}
	if _, err := PlanInputOf(noMarker); err == nil {
		t.Fatal("a plan without the managed marker must be refused")
	}
	if _, err := PlanInputOf("{broken"); err == nil {
		t.Fatal("unparseable JSON must be refused")
	}
}

func TestDecodeConfigAndSemanticCompare(t *testing.T) {
	in := testInput()
	art, err := RenderConfig(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	dec, derr := DecodeConfig(art.Body)
	if derr != nil {
		t.Fatalf("decode: %v", derr)
	}
	udn, _ := UDN(in.InstanceUID)
	if dec.FriendlyName != "naslo-media" || dec.UDN != udn || dec.Port != 49494 ||
		dec.IP != "" || dec.InstanceUID != in.InstanceUID || len(dec.Sources) != 2 {
		t.Fatalf("decoded shape drifted: %+v", dec)
	}
	if dec.Sources[0] != "/naslo/music" || dec.Sources[1] != "/naslo/photos" {
		t.Fatalf("decoded sources drifted: %v", dec.Sources)
	}

	// 空白/缩进级漂移:L2 仍 Valid,语义面等价(诊断素材)。
	wsDrift := strings.Replace(art.Body, "  <server>", "\t  <server>", 1)
	dec2, derr2 := DecodeConfig(wsDrift)
	if derr2 != nil {
		t.Fatalf("whitespace drift must not break the structure decode: %v", derr2)
	}
	want, _ := RenderConfig(in)
	if !decodeConfigEqual(dec2, mustDecode(t, want.Body)) {
		t.Fatal("whitespace drift must not change the decoded values")
	}

	// 管理值变更(友好名手改):L2 Valid、语义面不等。
	valueDrift := strings.Replace(art.Body, "naslo-media", "hand-edited", 1)
	dec3, derr3 := DecodeConfig(valueDrift)
	if derr3 != nil {
		t.Fatalf("value drift must still decode: %v", derr3)
	}
	if decodeConfigEqual(dec3, mustDecode(t, want.Body)) {
		t.Fatal("a managed value change must change the decoded projection")
	}

	// 锚损坏:L2 Invalid。
	anchorGone := strings.Replace(art.Body,
		`<naslo managed="true" instance="pin-abcdefghijklmnopqrstuv"/>`, ``, 1)
	if _, derr := DecodeConfig(anchorGone); derr == nil {
		t.Fatal("a config without the NAS anchor must be refused")
	}
	// 锚 UID 与 plan 不符在观察面核对(compareConfig 的双锚一致性腿)。
	wrongUID := strings.Replace(art.Body,
		`instance="pin-abcdefghijklmnopqrstuv"`, `instance="pin-zzzzzzzzzzzzzzzzzzzzzz"`, 1)
	if _, derr := DecodeConfig(wrongUID); derr != nil {
		t.Fatalf("a wrong-but-well-formed uid decodes (the plan-side check owns the mismatch): %v", derr)
	}
	// 截断:L2 Invalid。
	if _, derr := DecodeConfig(art.Body[:len(art.Body)/2]); derr == nil {
		t.Fatal("a truncated config must be refused")
	}
	// 未知元素(L2 Invalid;后端容忍它是后端的事,NAS 面只认自己的发射形状)。
	unknownEl := strings.Replace(art.Body, "<alive>180</alive>", "<alive>180</alive><evil>1</evil>", 1)
	if _, derr := DecodeConfig(unknownEl); derr == nil {
		t.Fatal("an unknown element must be refused (the renderer's element set is closed)")
	}
	// ui 打开 = 恒发射基线被改:L2 Invalid。
	uiOn := strings.Replace(art.Body, `<ui enabled="no"/>`, `<ui enabled="yes"/>`, 1)
	if _, derr := DecodeConfig(uiOn); derr == nil {
		t.Fatal("opening the web admin face must be refused (constant baseline)")
	}
}

func mustDecode(t *testing.T, body string) DecodeConfigResult {
	t.Helper()
	dec, err := DecodeConfig(body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return dec
}

func TestXMLSpecialCharsInFriendlyName(t *testing.T) {
	in := testInput()
	in.FriendlyName = `NAS <Media> & "Player" 'X'`
	art, err := RenderConfig(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(art.Body, `<name>NAS &lt;Media&gt; &amp; &quot;Player&quot; &apos;X&apos;</name>`) {
		t.Fatalf("the friendly name must be escaped:\n%s", art.Body)
	}
	dec, err := DecodeConfig(art.Body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if dec.FriendlyName != in.FriendlyName {
		t.Fatalf("unescape must round-trip: %q vs %q", dec.FriendlyName, in.FriendlyName)
	}
}

func TestUDNShape(t *testing.T) {
	uid := "pin-abcdefghijklmnopqrstuv"
	a, err := UDN(uid)
	if err != nil {
		t.Fatalf("udn: %v", err)
	}
	b, err := UDN(uid)
	if err != nil || a != b {
		t.Fatal("the udn derivation must be deterministic")
	}
	// uuid 形态:uuid: + 8-4-4-4-12(41 字节)。
	if len(a) != 41 || a[:5] != "uuid:" || a[13] != '-' || a[18] != '-' || a[23] != '-' || a[28] != '-' {
		t.Fatalf("udn %q is not uuid-shaped", a)
	}
	if _, err := UDN("wrong"); err == nil {
		t.Fatal("a non-minted uid must be refused")
	}
}
