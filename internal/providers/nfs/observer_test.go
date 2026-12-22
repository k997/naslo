package nfs

// 观察器测试族(naslo-0t4.4):解析核 golden 钉测(真实 /etc/exports 语法
// 与 showmount 输出格式样本)、重发射 digest 全等、漂移诊断分级、L2 负
// 证据分诊、availability 折叠矩阵。
//
// golden 样本来源:testdata/exports-golden.exports(真实 /etc/exports 语法
// 形态:注释/空行/CIDR/通配/净组/裸客户端)与 testdata/showmount-golden.txt
// (showmount -e 的枚举格式:"Export list for <host>:" + 路径/客户端行)。

import (
	"context"
	"os"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// stubProbe swaps the showmount probe seam for the duration of one test and
// restores it afterwards (panic-safe via defer).
func stubProbe(f func(ctx context.Context, class string, args, env []string) (executil.Result, error)) (restore func()) {
	old := runProbe
	runProbe = f
	return func() { runProbe = old }
}

func goldenExports(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/exports-golden.exports")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// goldenUID 是 golden 样本 managed header 携带的实例 UID(pin-* 26 字符,
// instance.ValidUID 钉形);样本与 goldenInput 必须同 UID 才能重发射出同
// 一代际。
const goldenUID = "pin-gold000000000000000000"

// goldenInput 是 golden 样本「已发射事实」的 RenderInput 投影:去掉注释
// 与空行后,样本的每一条目都能从它逐字节重发射。
func goldenInput() RenderInput {
	return RenderInput{
		InstanceUID: goldenUID,
		Exports: []ExportSpec{
			{Path: "/srv/nas/media", Clients: []ClientSpec{
				{Pattern: "192.168.1.0/24"},
				{Pattern: "10.0.0.5", ReadOnly: true},
			}},
			{Path: "/srv/nas/docs", Clients: []ClientSpec{
				{Pattern: "docs.example", ReadOnly: true},
			}},
			{Path: "/srv/nas/backup", Clients: []ClientSpec{
				{Pattern: "backup-host", ReadOnly: true},
			}},
		},
	}
}

func TestParseExportsGoldenSample(t *testing.T) {
	p, err := parseExports(goldenExports(t))
	if err != nil {
		t.Fatalf("golden sample must parse: %v", err)
	}
	if len(p.Entries) != 3 {
		t.Fatalf("parsed %d entries, want 3: %+v", len(p.Entries), p.Entries)
	}
	media := p.Entries[0]
	if media.Path != "/srv/nas/media" || len(media.Clients) != 2 {
		t.Fatalf("first entry misparsed: %+v", media)
	}
	if media.Clients[0].Pattern != "192.168.1.0/24" || media.Clients[0].ReadOnly {
		t.Fatalf("client 0 misparsed: %+v", media.Clients[0])
	}
	if !media.Clients[1].ReadOnly {
		t.Fatalf("client 1 must read ro: %+v", media.Clients[1])
	}
	if p.Entries[2].Clients[0].Pattern != "backup-host" || !p.Entries[2].Clients[0].ReadOnly {
		t.Fatalf("backup entry misparsed: %+v", p.Entries[2])
	}
}

func TestParseExportsRefusals(t *testing.T) {
	cases := map[string]string{
		"mid-line hash":     "/srv/nas a(rw) # trailing\n",
		"bare relative":     "srv/nas a(rw)\n",
		"no client":         "/srv/nas\n",
		"unclosed parens":   "/srv/nas a(rw\n",
		"empty pattern":     "/srv/nas (rw)\n",
		"nested parens":     "/srv/nas a((rw))\n",
		"line path only sp": "/srv/nas \t\n",
	}
	for name, body := range cases {
		if _, err := parseExports(body); err == nil {
			t.Errorf("%s: parse must refuse %q", name, body)
		}
	}
}

// TestReEmissionDigestEquality:渲染 → 解析 → 重发射 的 digest 全等链。
// 管理事实(条目/客户端/读写轴/实例 UID 标记)逐字节复现;注释与空白是
// 发射外字节。
func TestReEmissionDigestEquality(t *testing.T) {
	art, err := Render(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	p, err := parseExports(art.Body)
	if err != nil {
		t.Fatalf("renderer output must parse: %v", err)
	}
	if uid, ok := ManagedUID(art.Body); !ok || uid != goldenUID {
		t.Fatalf("rendered header must carry the input's minted uid (got %q ok=%v)", uid, ok)
	}
	if got := digestOf(observedManagedBody(p, goldenUID)); got != art.Digest {
		t.Fatalf("re-emission digest %s != rendered digest %s", got, art.Digest)
	}
	// golden 样本(带注释/空行/尾部注释块)重发射后也必须复现同一代
	// (重发射携带样本自己的 header UID)。
	golden := goldenExports(t)
	p2, err := parseExports(golden)
	if err != nil {
		t.Fatal(err)
	}
	markerUID, ok := ManagedUID(golden)
	if !ok || markerUID != goldenUID {
		t.Fatalf("golden sample must carry the golden uid in its header (got %q ok=%v)", markerUID, ok)
	}
	if got := digestOf(observedManagedBody(p2, markerUID)); got != art.Digest {
		t.Fatalf("golden sample re-emission %s != rendered digest %s", got, art.Digest)
	}
}

// TestHostTamperedUIDReEmitsAsDrift:宿主改写 header 实例 UID = 改了管理
// 值(naslo-lim.2 词形)——重发射携带观察到的 UID,不回填输入侧 UID 掩盖
// 改动,漂移如实落在 changed-values 分级。
func TestHostTamperedUIDReEmitsAsDrift(t *testing.T) {
	art, err := Render(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(art.Body, goldenUID, "pin-tampered00000000000000", 1)
	r, err := CompareRendered(goldenInput(), []byte(tampered))
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedDrift || !strings.Contains(r.Diagnosis, "changed managed entries") {
		t.Fatalf("uid rewrite = %+v, want Drift with the changed-values diagnosis (uid is a managed value)", r)
	}
}

// TestBareClientReEmitsAsRwDrift:裸客户端(无括号选项)是宿主形态,
// 观察核按 exports 默认(rw)重建——重发射落不同 digest,漂移如实。
func TestBareClientReEmitsAsRwDrift(t *testing.T) {
	p, err := parseExports("/srv/nas/data backup-host\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.Entries[0].Clients[0].ReadOnly {
		t.Fatal("a bare client must derive rw (the exports default)")
	}
	p2, err := parseExports("/srv/nas/data backup-host(ro,sync)\n")
	if err != nil {
		t.Fatal(err)
	}
	if !p2.Entries[0].Clients[0].ReadOnly {
		t.Fatal("an explicit ro client must read ro")
	}
}

func TestCompareRenderedOutcomes(t *testing.T) {
	art, err := Render(goldenInput())
	if err != nil {
		t.Fatal(err)
	}

	// Match:逐字节相同。
	r, err := CompareRendered(goldenInput(), []byte(art.Body))
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedMatch {
		t.Fatalf("byte-identical fragment = %s, want Match", r.Outcome)
	}

	// Unknown:空字节是证据缺失,不是漂移。
	r, err = CompareRendered(goldenInput(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedUnknown {
		t.Fatalf("empty fragment = %s, want Unknown", r.Outcome)
	}

	// Drift(发射外字节):只动 marker 行之外的注释——UID 锚逐字完好,
	// 重发射复现 → 诊断如实分级(marker 前缀行是身份锚,改它属于锚丢失,
	// 不是注释编辑;见 TestHostTamperedUIDReEmitsAsDrift 与出示纪律)。
	edited := strings.Replace(art.Body, "(reserved client ports).", "(reserved client ports) (tuned)", 1)
	r, err = CompareRendered(goldenInput(), []byte(edited))
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedDrift || !strings.Contains(r.Diagnosis, "outside the emitted facts") {
		t.Fatalf("comment edit = %+v, want Drift with outside-facts diagnosis", r)
	}

	// Drift(管理值):一个 client 的读写轴被翻转。
	valueEdit := strings.Replace(art.Body,
		"10.0.0.5(ro,sync,root_squash,no_subtree_check,secure)",
		"10.0.0.5(rw,sync,root_squash,no_subtree_check,secure)", 1)
	r, err = CompareRendered(goldenInput(), []byte(valueEdit))
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedDrift || !strings.Contains(r.Diagnosis, "changed managed entries") {
		t.Fatalf("managed value edit = %+v, want Drift with changed-values diagnosis", r)
	}

	// Drift(条目删除):宿主删掉一条 NAS 导出。
	lineCut := art.Body[:0] + strings.Replace(art.Body, "/srv/nas/docs docs.example(ro,sync,root_squash,no_subtree_check,secure)\n", "", 1)
	r, err = CompareRendered(goldenInput(), []byte(lineCut))
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedDrift || !strings.Contains(r.Diagnosis, "changed managed entries") {
		t.Fatalf("entry removal = %+v, want Drift with changed-values diagnosis", r)
	}

	// Drift(损坏):宿主把文件改成解析不了的形状。
	r, err = CompareRendered(goldenInput(), []byte("not an exports file at all\n"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedDrift || !strings.Contains(r.Diagnosis, "no longer parses") {
		t.Fatalf("damaged fragment = %+v, want Drift with parse diagnosis", r)
	}

	// 输入形状 bug:422 上抛,不伪装成证据结局。
	if _, err := CompareRendered(RenderInput{InstanceUID: goldenUID, Exports: []ExportSpec{{Path: "relative", Clients: []ClientSpec{{Pattern: "h"}}}}}, []byte(art.Body)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad render input = %v, want SCHEMA_INVALID", err)
	}
}

func TestParseShowmountGoldenSample(t *testing.T) {
	raw, err := os.ReadFile("testdata/showmount-golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	paths, err := parseShowmount(string(raw))
	if err != nil {
		t.Fatalf("golden showmount output must parse: %v", err)
	}
	if len(paths) != 3 {
		t.Fatalf("parsed %d exports, want 3: %+v", len(paths), paths)
	}
	if clients := paths["/srv/nas/media"]; len(clients) != 2 || clients[0] != "192.168.1.0/24" {
		t.Fatalf("media clients misparsed: %v", clients)
	}
	if _, ok := paths["/srv/nas/媒体库"]; !ok {
		t.Fatal("UTF-8 export path must survive the parse")
	}
}

func TestParseShowmountRefusals(t *testing.T) {
	for name, out := range map[string]string{
		"empty output":  "",
		"header only":   "Export list for nas.example:\n",
		"non-path line": "garbage line\n",
	} {
		if _, err := parseShowmount(out); err == nil {
			t.Errorf("%s: parse must refuse %q", name, out)
		}
	}
}

func TestCoversExpected(t *testing.T) {
	list := map[string][]string{"/a": {"x"}, "/b": {"y"}}
	if missing, ok := coversExpected(list, []string{"/a", "/b"}); !ok {
		t.Fatalf("covered list reported missing %v", missing)
	}
	missing, ok := coversExpected(list, []string{"/a", "/c"})
	if ok || len(missing) != 1 || missing[0] != "/c" {
		t.Fatalf("missing detection = %v/%v, want [/c]/false", missing, ok)
	}
}

func TestFoldAvailabilityMatrix(t *testing.T) {
	cases := []struct {
		name string
		l1   L1Outcome
		l2   L2Outcome
		l3   L3Outcome
		want string
	}{
		{"all positive", ExportLoaded, Served, RenderedMatch, storage.AvailabilityAvailable},
		{"unknown dominates (l2)", ExportLoaded, ServedUnknown, RenderedMatch, storage.AvailabilityUnknown},
		{"unknown dominates (l3)", ExportLoaded, Served, RenderedUnknown, storage.AvailabilityUnknown},
		{"unknown dominates (l1)", ExportListUnknown, ServedUnknown, RenderedMatch, storage.AvailabilityUnknown},
		// 涵盖例外(2026-10-05 审查裁决):L1 通道损坏(非 root 读锁的
		// 常态)而协议面已确证服务且文件全等 → 不降级——mountd 的枚举
		// 正来自装载表。没有这个涵盖,非 root nasd 的 NFS binding 永久
		// Unknown。
		{"l1 unknown subsumed by served l2", ExportListUnknown, Served, RenderedMatch, storage.AvailabilityAvailable},
		{"l1 unknown not subsumed without l2", ExportListUnknown, ServedUnknown, RenderedMatch, storage.AvailabilityUnknown},
		// 未被涵盖的 L1 Unknown 仍支配负证据(包内既定折叠语义)。
		{"l1 unknown not subsumed without l3 match", ExportListUnknown, Served, RenderedDrift, storage.AvailabilityUnknown},
		{"not loaded", ExportNotLoaded, Served, RenderedMatch, storage.AvailabilityUnavailable},
		{"not served", ExportLoaded, NotServed, RenderedMatch, storage.AvailabilityUnavailable},
		{"drift", ExportLoaded, Served, RenderedDrift, storage.AvailabilityUnavailable},
		{"unknown beats negative", ExportListUnknown, NotServed, RenderedDrift, storage.AvailabilityUnknown},
	}
	for _, tc := range cases {
		if got := FoldAvailability(tc.l1, tc.l2, tc.l3); got != tc.want {
			t.Errorf("%s: FoldAvailability = %s, want %s", tc.name, got, tc.want)
		}
	}
}

// TestParseExportfsTable:exportfs -v 表输出的 golden 钉测(行形状:
// "<绝对路径> <client>(<options>)",每行一个 client;干净空输出 =
// 合法空表;非路径形状行 = 解析拒绝 → Unknown,永不产 verdict)。
// 真二进制的 root 全栈表钉测属 VM 竖切(f7k.5)。
func TestParseExportfsTable(t *testing.T) {
	paths, err := parseExportfsTable("/srv/a  192.168.1.0/24(ro,root_squash)\n" +
		"/srv/a\tclient2.example(rw)\n" +
		"/srv/b <world>(ro,wdroot)\n\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || len(paths["/srv/a"]) != 2 || len(paths["/srv/b"]) != 1 {
		t.Fatalf("paths = %v, want two paths with 2+1 client specs", paths)
	}
	if paths["/srv/a"][0] != "192.168.1.0/24(ro,root_squash)" || paths["/srv/a"][1] != "client2.example(rw)" {
		t.Fatalf("client specs = %v, want them verbatim", paths["/srv/a"])
	}

	// 干净空输出 = 合法空表(零导出——覆盖判定自然报 NotLoaded)。
	if empty, err := parseExportfsTable(""); err != nil || len(empty) != 0 {
		t.Fatalf("empty output = %v, %v; want a valid empty table", empty, err)
	}

	for _, bad := range []string{
		"exportfs: some diagnostic on stdout\n",
		"relative/path client(ro)\n",
		"/abs/only\n",
	} {
		if _, err := parseExportfsTable(bad); err == nil {
			t.Fatalf("output %q parsed; want a refusal", bad)
		}
	}
}

// TestObserveRejectsBadAddress:观察入口的形状预检(typed 422,零探测)。
func TestObserveRejectsBadAddress(t *testing.T) {
	art, err := Render(goldenInput())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Observe(t.Context(), "bad address;rm", []byte(art.Body), goldenInput()); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("observe with a bad address = %v, want SCHEMA_INVALID", err)
	}
}

// TestShowmountNegativeEvidenceDispatch(naslo-ptcm E):showmount 非零
// 退出的 stderr 样本矩阵——确证负只结算 errno 111(Connection refused)
// 与 Program not registered;"Unable to receive" 不携带 errno 111 时是
// 通道不可判定(errno 113 No route to host 等网络不可达形态与它同词形,
// 本机 nfs-utils 3.1.1 构建甚至不打 errno 注)——网络不可达 ≠ 无服务,
// 折成 NotServed 会让 Apply 把网络故障误结算 provably-dead。样本文本按
// TI-RPC clnt_spcreateerror 的带注词形;本机实机词形与真二进制分诊钉测
// 在 vertical_test.go。
func TestShowmountNegativeEvidenceDispatch(t *testing.T) {
	samples := []struct {
		name   string
		stderr string
		want   L2Outcome
	}{
		{"connection refused (errno 111, annotated form)",
			"clnt_create: RPC: Port mapper failure - Unable to receive: errno 111 (Connection refused)\n", NotServed},
		{"program not registered",
			"clnt_create: RPC: Program not registered\n", NotServed},
		{"no route to host (errno 113) — unreachable is not unserved",
			"clnt_create: RPC: Port mapper failure - Unable to receive: errno 113 (No route to host)\n", ServedUnknown},
		{"plain Unable to receive without an errno annotation",
			"clnt_create: RPC: Unable to receive\n", ServedUnknown},
		{"timed out",
			"clnt_create: RPC: Timed out\n", ServedUnknown},
	}
	for _, tc := range samples {
		t.Run(tc.name, func(t *testing.T) {
			restore := stubProbe(func(_ context.Context, class string, _, _ []string) (executil.Result, error) {
				if class != ClassShowmountQuery {
					t.Errorf("unexpected class %q; want %s", class, ClassShowmountQuery)
				}
				return executil.Result{ExitCode: 1, Stderr: []byte(tc.stderr)}, nil
			})
			defer restore()
			res, err := QueryExports(t.Context(), "127.0.0.1")
			if err != nil {
				t.Fatalf("dispatch leg must not error (exit-1 stderr is evidence, not a channel failure): %v", err)
			}
			if res.Outcome != tc.want {
				t.Fatalf("stderr %q: outcome = %s (%s), want %s", tc.stderr, res.Outcome, res.Detail, tc.want)
			}
		})
	}
}
