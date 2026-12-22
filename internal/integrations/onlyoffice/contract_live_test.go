package onlyoffice

// contract_live_test.go — 真实 DS 的活体竖切(纪律 9:后端行为差异实机
// 钉死)。默认 skip;操作员在本机起了真实 Document Server 时注入两个
// 环境变量即红转绿:
//
//	ONLYOFFICE_LIVE_DS_URL    如 http://127.0.0.1:8888
//	ONLYOFFICE_LIVE_DS_SECRET 该 DS 部署配置的 JWT_SECRET
//
// 本测试只断言「本包与真实上游的互操作」:版本命令探测(可达 + 密钥
// 一致 + 契约内)+ 用本包签发的令牌通过 DS 的 JWT 门(版本命令的
// 应答即证据)。回调方向的形状由 testdata/ 的实机捕获 fixtures 另行
// 钉死(jwt_test.go),不依赖活体。

import (
	"context"
	"os"
	"testing"
)

func TestProbeAgainstLiveDocumentServer(t *testing.T) {
	base := os.Getenv("ONLYOFFICE_LIVE_DS_URL")
	secret := os.Getenv("ONLYOFFICE_LIVE_DS_SECRET")
	if base == "" || secret == "" {
		t.Skip("live document server not configured (set ONLYOFFICE_LIVE_DS_URL / ONLYOFFICE_LIVE_DS_SECRET)")
	}
	version, err := ProbeInstance(context.Background(), NewOutboundClient(), base, secret)
	if err != nil {
		t.Fatalf("live probe refused: %v", err)
	}
	if version == "" {
		t.Fatal("live probe answered without a version")
	}
	t.Logf("live document server version: %s (contract %s)", version, SupportedContract)
}
