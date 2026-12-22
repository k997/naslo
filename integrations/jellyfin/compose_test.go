package jellyfin

import (
	"strings"
	"testing"
)

// 策展 compose 声明的钉测:同一输入同一字节;端口只以 compose 原生插值
// 变量在场(值由动词写 .env);媒体面按 Shared Folder 逐个只读挂载,容器
// 内路径是 MediaTarget 的纯派生(§5.5);声明不含特权面。
func TestComposeCuratedDeclaration(t *testing.T) {
	got, err := Compose("/nas/data/app-x", []MediaMount{{SharedFolderID: "sf_movies", HostPath: "/nas/media/library"}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	for _, want := range []string{
		"image: " + Image,
		`user: "${JELLYFIN_USER:?`,
		// naslo-6xx.7(用户 2026-10-06 裁决"选 C"):唯一发布面只绑
		// 127.0.0.1(nasd→后端私有通路);0.0.0.0 发布 = LAN 直连后端
		// 的回退形态,声明不兜底。
		`"127.0.0.1:${JELLYFIN_PORT}:8096"`,
		`"/nas/data/app-x/config:/config"`,
		`"/nas/data/app-x/cache:/cache"`,
		// §5.5 契约示例逐字:sf_movies → /naslo/media/sf_movies(默认只读)。
		`"/nas/media/library:/naslo/media/sf_movies:ro"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("compose missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{"privileged", "network_mode", "devices", "docker.sock", "restart:"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("curated compose declares forbidden surface %q:\n%s", forbidden, got)
		}
	}
}

// 多 SharedFolder 挂载(§5.5 本轮实现面):每个 SF 一张只读绑定,容器内
// 路径 = MediaTarget(ID);渲染按 ID 排序(声明顺序不是事实,升级重排
// 不产生假漂移)。挂载点与库创建 paths 参数同源(MediaTarget),钉死这
// 个一致性: compose 字节里的每个 target 恰为 MediaTarget(声明 ID)。
func TestComposePerSharedFolderMounts(t *testing.T) {
	got, err := Compose("/nas/data/app-x", []MediaMount{
		{SharedFolderID: "sf_tv", HostPath: "/nas/media/tv"},
		{SharedFolderID: "sf_movies", HostPath: "/nas/media/movies"},
	})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	for _, want := range []string{
		`"/nas/media/movies:/naslo/media/sf_movies:ro"`,
		`"/nas/media/tv:/naslo/media/sf_tv:ro"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("compose missing %q:\n%s", want, got)
		}
	}
	movies := strings.Index(got, "/naslo/media/sf_movies")
	tv := strings.Index(got, "/naslo/media/sf_tv")
	if movies < 0 || tv < 0 || movies > tv {
		t.Fatalf("mounts are not rendered in SharedFolderID order:\n%s", got)
	}
	if n := strings.Count(got, "/naslo/media/"); n != 2 {
		t.Fatalf("media mount count = %d, want exactly one bind per declared SF:\n%s", n, got)
	}
}

func TestComposeOmitsUnchosenMediaMapping(t *testing.T) {
	got, err := Compose("/nas/data/app-x", nil)
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	if strings.Contains(got, MediaRoot) {
		t.Fatalf("unchosen media mapping leaked into the declaration:\n%s", got)
	}
}

func TestComposeDeterministic(t *testing.T) {
	a, err := Compose("/d", []MediaMount{
		{SharedFolderID: "sf_b", HostPath: "/m2"},
		{SharedFolderID: "sf_a", HostPath: "/m1"},
	})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	// 同集合不同声明顺序:同字节(渲染按 ID 排序)。
	b, err := Compose("/d", []MediaMount{
		{SharedFolderID: "sf_a", HostPath: "/m1"},
		{SharedFolderID: "sf_b", HostPath: "/m2"},
	})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	if a != b {
		t.Fatalf("compose is not byte-deterministic across declaration order:\n%s\n---\n%s", a, b)
	}
}

// bindPathGrammar 是 compose 字节入口的形状守卫:相对路径、换行注入、
// 破坏双引号标量的引号/反斜杠、NUL、越界一律 typed 拒;媒体挂载另有
// SharedFolderID 文法与去重(进容器路径段的 ID 是路径的事实)。
func TestComposeBindPathGrammar(t *testing.T) {
	bad := []string{
		"media/library",
		"/m\n  privileged: true",
		`/m"`,
		`/m\`,
		"/m\x00",
		"/m\x1b",
		"/" + strings.Repeat("x", MaxBindPathBytes),
	}
	for _, p := range bad {
		if _, err := Compose(p, nil); err == nil {
			t.Fatalf("dataDir %q accepted", p)
		}
		if _, err := Compose("/d", []MediaMount{{SharedFolderID: "sf_x", HostPath: p}}); err == nil {
			t.Fatalf("media HostPath %q accepted", p)
		}
	}
	if _, err := Compose("", nil); err == nil {
		t.Fatalf("empty dataDir accepted")
	}

	badIDs := []string{"", "sf movies", "sf/movies", ".hidden", "../etc", strings.Repeat("x", MaxSharedFolderIDBytes+1)}
	for _, id := range badIDs {
		if _, err := Compose("/d", []MediaMount{{SharedFolderID: id, HostPath: "/m"}}); err == nil {
			t.Fatalf("SharedFolderID %q accepted", id)
		}
	}
	if _, err := Compose("/d", []MediaMount{
		{SharedFolderID: "sf_x", HostPath: "/m1"},
		{SharedFolderID: "sf_x", HostPath: "/m2"},
	}); err == nil {
		t.Fatalf("duplicate SharedFolderID accepted")
	}
	for _, ok := range []string{"sf_movies", "SF-2", "shf_abc123", "x"} {
		if _, err := Compose("/d", []MediaMount{{SharedFolderID: ok, HostPath: "/m"}}); err != nil {
			t.Fatalf("SharedFolderID %q refused: %v", ok, err)
		}
	}
}

// 容器身份的准入形状:数字 uid 或 uid:gid;空/越界/非数字/名字形态拒绝
// (名字解析走宿主用户库,策展面只收 ID)。
func TestValidateUserGrammar(t *testing.T) {
	for _, ok := range []string{"1000", "1000:1000", "65532:65532"} {
		if err := ValidateUser(ok); err != nil {
			t.Fatalf("user %q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "jellyfin", "jellyfin:users", "1000:", "1000:x", "-1", "99999999999999", "1000\n"} {
		if err := ValidateUser(bad); err == nil {
			t.Fatalf("user %q accepted", bad)
		}
	}
}
