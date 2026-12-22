//go:build linux

package main

// media_test.go — media 罐头词形钉(naslo-2uf ①):罐头供给的容器内挂载
// 落点必须从策展 MediaTarget 纯派生(/naslo/media/<id>),与生产 compose
// 渲染同一函数产出;旧的手写 /media 词不得回归。真容器腿由
// NASLO_E2E_MEDIA=1 的 e2e 承担;本测试无 docker 也成立,钉的是词形
// 同源(策展派生只有一个来源,两腿不漂移)。

import (
	"strings"
	"testing"

	curated "naslo/integrations/jellyfin"
)

func TestMediaBindSpecIsCuratedDerivation(t *testing.T) {
	got := mediaBindSpec("/host/media")
	want := "/host/media:" + curated.MediaTarget(e2eMediaSharedFolderID) + ":ro"
	if got != want {
		t.Fatalf("media bind spec = %q, want curated derivation %q", got, want)
	}
	// 契约示例逐字(§5.5:sf_movies → /naslo/media/sf_movies),恒只读。
	if !strings.HasPrefix(got, "/host/media:/naslo/media/"+e2eMediaSharedFolderID+":") ||
		!strings.HasSuffix(got, ":ro") {
		t.Fatalf("media bind spec %q drifted off the §5.5 contract word /naslo/media/%s (:ro)", got, e2eMediaSharedFolderID)
	}
	if strings.Contains(got, ":/media:") || strings.Contains(got, ":/media/") {
		t.Fatalf("media bind spec %q still carries the legacy hand-written /media word", got)
	}
}

func TestMediaSharedFolderIDMatchesCuratedSegmentGrammar(t *testing.T) {
	// 进容器路径段的 SF ID 必须满足策展文法(路径段可入 compose 派生:
	// URL-safe、无分隔符;curated.Compose 渲染处把同一文法作为准入)。
	id := e2eMediaSharedFolderID
	if id == "" || strings.ContainsAny(id, "/.\\") {
		t.Fatalf("e2e shared folder id %q is outside the curated path-segment grammar", id)
	}
	if curated.MediaTarget(id) != curated.MediaRoot+"/"+id {
		t.Fatalf("MediaTarget(%q) = %q, want pure derivation from MediaRoot %q", id, curated.MediaTarget(id), curated.MediaRoot)
	}
}
