package immich

import (
	"strings"
	"testing"
)

// 策展 compose 声明的钉测(与 jellyfin 同姿势:同一输入同一字节;宿主
// 端口与数据库口令只以 compose 原生插值在场;可选 External Library 整行
// 缺席;声明不含特权面/restart)。
func TestComposeCuratedDeclaration(t *testing.T) {
	got, err := Compose("/nas/data/app-x", nil)
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	for _, want := range []string{
		"services:",
		"  " + ServiceServer + ":\n",
		"    image: " + Image,
		"  " + ServiceML + ":\n",
		"    image: " + MLImage,
		"  " + ServiceRedis + ":\n",
		"    image: " + RedisImage,
		"  " + ServiceDatabase + ":\n",
		"    image: " + DatabaseImage,
		// naslo-6xx.7(用户 2026-10-06 裁决"选 C"):唯一发布面只绑
		// 127.0.0.1(nasd→后端私有通路);0.0.0.0 发布 = LAN 直连后端
		// 的回退形态,声明不兜底。
		`"127.0.0.1:${IMMICH_PORT}:2283"`,
		`DB_PASSWORD: "${IMMICH_DB_PASSWORD:?`,
		`"/nas/data/app-x:/data"`,
		`"/nas/data/app-x/database:/var/lib/postgresql/data"`,
		`"/nas/data/app-x/model-cache:/cache"`,
		"POSTGRES_INITDB_ARGS: --data-checksums",
		"shm_size: 128mb",
		"redis-cli ping | grep -q PONG || exit 1",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("compose missing %q:\n%s", want, got)
		}
	}
	for _, forbidden := range []string{"privileged", "network_mode", "devices", "docker.sock", "restart:", "env_file"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("curated compose declares forbidden surface %q:\n%s", forbidden, got)
		}
	}
}

// §6.2.2 External Library:已有 Shared Folder 原文件树只读进容器,目标
// 路径由共享目录稳定 ID 派生;声明顺序不影响字节(渲染前排序,同集合同
// 字节)。
func TestComposeExternalLibraries(t *testing.T) {
	with, err := Compose("/nas/data/app-x", []ExternalLibrary{
		{FolderID: "sf-photos", HostDir: "/nas/storage/family-photos"},
		{FolderID: "sf-archive", HostDir: "/nas/storage/archive"},
	})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	for _, want := range []string{
		`"/nas/storage/archive:/naslo/photos/external/sf-archive:ro"`,
		`"/nas/storage/family-photos:/naslo/photos/external/sf-photos:ro"`,
	} {
		if !strings.Contains(with, want) {
			t.Fatalf("compose missing external library bind %q:\n%s", want, with)
		}
	}

	reordered, err := Compose("/nas/data/app-x", []ExternalLibrary{
		{FolderID: "sf-archive", HostDir: "/nas/storage/archive"},
		{FolderID: "sf-photos", HostDir: "/nas/storage/family-photos"},
	})
	if err != nil {
		t.Fatalf("compose reordered: %v", err)
	}
	if with != reordered {
		t.Fatalf("external library declaration order leaked into bytes")
	}

	without, err := Compose("/nas/data/app-x", nil)
	if err != nil {
		t.Fatalf("compose without external: %v", err)
	}
	if strings.Contains(without, "/naslo/photos/external") {
		t.Fatalf("no external library chosen but the container path leaked:\n%s", without)
	}
}

func TestComposeDeterministic(t *testing.T) {
	a, err := Compose("/d", []ExternalLibrary{{FolderID: "f1", HostDir: "/m"}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	b, err := Compose("/d", []ExternalLibrary{{FolderID: "f1", HostDir: "/m"}})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	if a != b {
		t.Fatalf("compose is not byte-deterministic:\n%s\n---\n%s", a, b)
	}
}

// bindPathGrammar 是 compose 字节入口的形状守卫(与 jellyfin 同款预算)。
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
		if _, err := Compose("/d", []ExternalLibrary{{FolderID: "f1", HostDir: p}}); err == nil {
			t.Fatalf("external HostDir %q accepted", p)
		}
	}
	if _, err := Compose("", nil); err == nil {
		t.Fatalf("empty dataDir accepted")
	}
}

// §6.2.2 External Library 准入:FolderID 进容器路径段,只收文法安全的
// 稳定 ID;HostDir 绝对有界;重名/跨界重复拒绝。
func TestComposeExternalLibraryGrammar(t *testing.T) {
	bad := []ExternalLibrary{
		{FolderID: "", HostDir: "/m"},
		{FolderID: "../escape", HostDir: "/m"},
		{FolderID: "a/b", HostDir: "/m"},
		{FolderID: "a b", HostDir: "/m"},
		{FolderID: "a\x00b", HostDir: "/m"},
		{FolderID: strings.Repeat("x", 65), HostDir: "/m"},
		{FolderID: "ok", HostDir: "relative"},
	}
	for _, e := range bad {
		if _, err := Compose("/d", []ExternalLibrary{e}); err == nil {
			t.Fatalf("external library %+v accepted", e)
		}
	}
	dup := []ExternalLibrary{
		{FolderID: "sf-1", HostDir: "/a"},
		{FolderID: "sf-1", HostDir: "/b"},
	}
	if _, err := Compose("/d", dup); err == nil {
		t.Fatalf("duplicate FolderID accepted")
	}
}

// §6.3 数据库口令准入:策展面只收上游 .env 文法明示的 A-Za-z0-9(进入
// 双引号 YAML 标量与容器 env,字符集即注入面),下限钉长度(口令是唯一
// 注入凭据,短口令不被安装动词放行)。
func TestValidateDBPassword(t *testing.T) {
	if err := ValidateDBPassword(strings.Repeat("aB3", 16)); err != nil {
		t.Fatalf("valid password refused: %v", err)
	}
	for _, bad := range []string{
		"",
		"short",
		strings.Repeat("a", MaxDBPasswordBytes+1),
		"has space inside password",
		"p@ssword!",
		"pass\"word",
		"pass$word",
		"pass\nword",
		"пароль",
	} {
		if err := ValidateDBPassword(bad); err == nil {
			t.Fatalf("password %q accepted", bad)
		}
	}
}
