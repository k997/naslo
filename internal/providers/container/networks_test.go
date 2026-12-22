package container

import (
	"context"
	"net/netip"
	"os/exec"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func networkProviderForTest(t *testing.T, networkRow string, wantName string) (*Provider, *int, *int, *int) {
	t.Helper()
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	listCalls, inspectCalls, attCalls := 0, 0, 0
	run := func(_ context.Context, class string, args, _ []string) (executil.Result, error) {
		switch class {
		case ClassVersion:
			return okRes(dockerGreenVersion), nil
		case ClassNetworkList:
			if sameArgv(args, NetworkListArgs(engineProbeProject)) {
				return okRes(""), nil
			}
			if !sameArgv(args, NetworkListArgs(matrixProject)) {
				panic("unexpected network-list argv")
			}
			listCalls++
			return okRes(networkRow), nil
		case ClassNetworkInspect:
			if !sameArgv(args, NetworkInspectArgs([]string{wantName})) {
				panic("unexpected network-inspect argv")
			}
			inspectCalls++
			return okRes(`[{"Subnet":"10.20.0.0/24"}]`), nil
		case ClassComposePs:
			if !sameArgv(args, PsArgs("/srv/apps/alpha/docker-compose.yml", matrixProject)) {
				panic("unexpected compose-ps argv")
			}
			ps := `{"Service":"web","Name":"` + matrixProject + `-web-1","Image":"nginx","State":"running","Health":"none","ExitCode":0}` + "\n"
			return okRes(ps), nil
		case ClassInspectNetworks:
			if !sameArgv(args, ContainerNetworksInspectArgs([]string{matrixProject + "-web-1"})) {
				panic("unexpected container-networks argv")
			}
			attCalls++
			return okRes(`{"` + wantName + `":{}}` + "\n"), nil
		default:
			panic("unexpected command class " + class)
		}
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, MaxRedrive: networkTestIntPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	return p, &listCalls, &inspectCalls, &attCalls
}

func TestAppNetworkSubnetsRejectsMissingDriver(t *testing.T) {
	name := matrixProject + "_default"
	row := `{"Name":"` + name + `","Labels":"com.docker.compose.project=` + matrixProject + `"}` + "\n"
	p, listCalls, inspectCalls, attCalls := networkProviderForTest(t, row, name)

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if err == nil {
		t.Fatal("AppNetworkSubnets accepted a compose network with no Driver")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed dependency-blocked refusal", err)
	}
	if *listCalls == 0 {
		t.Fatal("network listing was not read")
	}
	if *inspectCalls != 0 {
		t.Fatalf("inspected %d networks after listing lacked Driver, want 0", *inspectCalls)
	}
	if *attCalls != 0 {
		t.Fatalf("read container attachments after listing lacked Driver, want 0: %d", *attCalls)
	}
}

func TestAppNetworkSubnetsRejectsNonBridgeDriver(t *testing.T) {
	name := matrixProject + "_default"
	row := `{"Name":"` + name + `","Driver":"macvlan","Labels":"com.docker.compose.project=` + matrixProject + `"}` + "\n"
	p, listCalls, inspectCalls, attCalls := networkProviderForTest(t, row, name)

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if err == nil {
		t.Fatal("AppNetworkSubnets accepted a compose network with Driver=macvlan")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed dependency-blocked refusal", err)
	}
	if *listCalls == 0 {
		t.Fatal("network listing was not read")
	}
	if *inspectCalls != 0 {
		t.Fatalf("inspected %d networks after non-bridge Driver, want 0", *inspectCalls)
	}
	if *attCalls != 0 {
		t.Fatalf("read container attachments after non-bridge Driver, want 0: %d", *attCalls)
	}
}

func TestAppNetworkSubnetsRejectsSharedNetworkName(t *testing.T) {
	name := "shared_default"
	row := `{"Name":"` + name + `","Driver":"bridge","Labels":"com.docker.compose.project=` + matrixProject + `"}` + "\n"
	p, listCalls, inspectCalls, attCalls := networkProviderForTest(t, row, name)

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if err == nil {
		t.Fatal("AppNetworkSubnets accepted a non-project-scoped shared network")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed dependency-blocked refusal", err)
	}
	if *listCalls == 0 {
		t.Fatal("network listing was not read")
	}
	if *inspectCalls != 0 {
		t.Fatalf("inspected %d networks after listing a shared network name, want 0", *inspectCalls)
	}
	if *attCalls != 0 {
		t.Fatalf("read container attachments after listing a shared network name, want 0: %d", *attCalls)
	}
}

func TestAppNetworkSubnetsAcceptsDerivedBridgeComposeNetwork(t *testing.T) {
	name := matrixProject + "_default"
	row := `{"Name":"` + name + `","Driver":"bridge","Labels":"com.docker.compose.project=` + matrixProject + `"}` + "\n"
	p, listCalls, inspectCalls, attCalls := networkProviderForTest(t, row, name)

	subnets, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if err != nil {
		t.Fatalf("AppNetworkSubnets: %v", err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.20.0.0/24")}
	if len(subnets) != len(want) || subnets[0] != want[0] {
		t.Fatalf("subnets = %v, want %v", subnets, want)
	}
	if *listCalls != 1 {
		t.Fatalf("network list calls = %d, want 1", *listCalls)
	}
	if *inspectCalls != 1 {
		t.Fatalf("network inspect calls = %d, want 1", *inspectCalls)
	}
	if *attCalls != 1 {
		t.Fatalf("container attachment inspect calls = %d, want 1", *attCalls)
	}
}

// multiNetworkProviderForTest scripts the multi-network read-back: the
// listing answers two project-scoped bridge networks and the inspect arm
// must receive BOTH names in one argv (the compose ≥2-network shape).
// The attachment leg answers one project container attached only to the
// FIRST network (the ordinary compose shape).
func multiNetworkProviderForTest(t *testing.T, inspectStdout string, wantNames []string) (*Provider, *int, *int) {
	t.Helper()
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	listCalls, inspectCalls, attCalls := 0, 0, 0
	run := func(_ context.Context, class string, args, _ []string) (executil.Result, error) {
		switch class {
		case ClassVersion:
			return okRes(dockerGreenVersion), nil
		case ClassNetworkList:
			if sameArgv(args, NetworkListArgs(engineProbeProject)) {
				return okRes(""), nil
			}
			if !sameArgv(args, NetworkListArgs(matrixProject)) {
				panic("unexpected network-list argv")
			}
			listCalls++
			row := ""
			for _, n := range wantNames {
				row += `{"Name":"` + n + `","Driver":"bridge","Labels":"com.docker.compose.project=` + matrixProject + `"}` + "\n"
			}
			return okRes(row), nil
		case ClassNetworkInspect:
			if !sameArgv(args, NetworkInspectArgs(wantNames)) {
				panic("unexpected network-inspect argv")
			}
			inspectCalls++
			return okRes(inspectStdout), nil
		case ClassComposePs:
			if !sameArgv(args, PsArgs("/srv/apps/alpha/docker-compose.yml", matrixProject)) {
				panic("unexpected compose-ps argv")
			}
			ps := `{"Service":"web","Name":"` + matrixProject + `-web-1","Image":"nginx","State":"running","Health":"none","ExitCode":0}` + "\n"
			return okRes(ps), nil
		case ClassInspectNetworks:
			if !sameArgv(args, ContainerNetworksInspectArgs([]string{matrixProject + "-web-1"})) {
				panic("unexpected container-networks argv")
			}
			attCalls++
			return okRes(`{"` + wantNames[0] + `":{}}` + "\n"), nil
		default:
			panic("unexpected command class " + class)
		}
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, MaxRedrive: networkTestIntPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	return p, &inspectCalls, &attCalls
}

// TestAppNetworkSubnetsAcceptsMultiNetworkIPAMNDJSON pins the multi-name
// inspect dialect (real binary, byte-sampled 2026-10-18, this host's docker
// 29.2.1): `docker network inspect --format '{{json .IPAM.Config}}' a b`
// renders the template once per name — N newline-terminated JSON arrays in
// argv order, NOT one concatenated array. A compose project declaring ≥2
// networks must come back with every network's subnet.
func TestAppNetworkSubnetsAcceptsMultiNetworkIPAMNDJSON(t *testing.T) {
	names := []string{matrixProject + "_default", matrixProject + "_front"}
	// Byte shape sampled from the real daemon (192.168.160.0/20 default,
	// 192.168.176.0/20 front — docker's address-pool order on the sampling
	// host); one array per name, one line each, trailing newline.
	stdout := "[{\"Subnet\":\"192.168.160.0/20\",\"Gateway\":\"192.168.160.1\"}]\n" +
		"[{\"Subnet\":\"192.168.176.0/20\",\"Gateway\":\"192.168.176.1\"}]\n"
	p, inspectCalls, attCalls := multiNetworkProviderForTest(t, stdout, names)

	subnets, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if err != nil {
		t.Fatalf("AppNetworkSubnets on a two-network project: %v", err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("192.168.160.0/20"),
		netip.MustParsePrefix("192.168.176.0/20"),
	}
	if len(subnets) != len(want) {
		t.Fatalf("subnets = %v, want %v", subnets, want)
	}
	for i := range want {
		if subnets[i] != want[i] {
			t.Fatalf("subnets[%d] = %v, want %v (argv-order flatten)", i, subnets[i], want[i])
		}
	}
	if *inspectCalls != 1 {
		t.Fatalf("network inspect calls = %d, want 1 (all names in one argv)", *inspectCalls)
	}
	if *attCalls != 1 {
		t.Fatalf("container attachment inspect calls = %d, want 1", *attCalls)
	}
}

// TestParseIPAMSubnetsPinnedDialect pins the multi-name inspect parse face
// against the real-binary shapes (byte-sampled 2026-10-18, docker 29.2.1):
// one JSON array per name per line in argv order, `null` for a network
// without IPAM config, and typed refusals for anything else.
func TestParseIPAMSubnetsPinnedDialect(t *testing.T) {
	two := "[{\"Subnet\":\"192.168.160.0/20\",\"Gateway\":\"192.168.160.1\"}]\n" +
		"[{\"Subnet\":\"192.168.176.0/20\",\"Gateway\":\"192.168.176.1\"}]\n"
	got, err := parseIPAMSubnets([]byte(two), 2)
	if err != nil {
		t.Fatalf("two-name NDJSON of arrays: %v", err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("192.168.160.0/20"),
		netip.MustParsePrefix("192.168.176.0/20"),
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("subnets = %v, want %v (argv order)", got, want)
	}

	// Single name stays the degenerate same shape (one array line).
	got, err = parseIPAMSubnets([]byte("[{\"Subnet\":\"10.20.0.0/24\"}]\n"), 1)
	if err != nil || len(got) != 1 || got[0] != netip.MustParsePrefix("10.20.0.0/24") {
		t.Fatalf("single-name shape: got %v, err %v", got, err)
	}

	// A network without IPAM config renders the literal `null` line
	// (sampled: `docker network inspect --format ... none host` →
	// `null\nnull\n`); it contributes no rows, dialect stays readable.
	got, err = parseIPAMSubnets([]byte("null\n[{\"Subnet\":\"10.20.0.0/24\"}]\n"), 2)
	if err != nil || len(got) != 1 || got[0] != netip.MustParsePrefix("10.20.0.0/24") {
		t.Fatalf("null-line mix: got %v, err %v", got, err)
	}

	refusals := []struct {
		name   string
		stdout string
		names  int
	}{
		{"line count below name count (truncated answer)", two, 3},
		{"line count above name count", two, 1},
		{"empty answer for a name", "", 1},
		{"object dialect instead of arrays", "{\"Subnet\":\"10.20.0.0/24\"}\n", 1},
		{"row lacks a subnet", "[{\"Gateway\":\"10.20.0.1\"}]\n", 1},
		{"subnet is not a prefix", "[{\"Subnet\":\"not-a-prefix\"}]\n", 1},
		{"garbage line", "garbage\n", 1},
	}
	for _, r := range refusals {
		if _, err := parseIPAMSubnets([]byte(r.stdout), r.names); err == nil {
			t.Fatalf("%s: the parse face accepted it — must refuse (fail-closed)", r.name)
		}
	}
}

// TestNetworkInspectMultiNameDialectRealDocker pins the multi-name inspect
// dialect against the REAL daemon (naslo-nn63, 纪律 9): read-only, against
// the builtin networks — `bridge` carries IPAM rows, `none`/`host` render
// the literal `null` line — and the production parse face must read those
// exact bytes (one array per name, argv order, count check). Nothing is
// created or mutated; the pull-probe pattern (vertical_test.go) runs the
// probe straight through the real binary.
func TestNetworkInspectMultiNameDialectRealDocker(t *testing.T) {
	needDaemon(t)
	out, err := exec.Command(dockerBin, "network", "inspect", "--format", "{{json .IPAM.Config}}",
		"bridge", "none", "host").Output()
	if err != nil {
		t.Skipf("builtin networks unreadable (%v) — engine outside the pinned support", err)
	}
	subnets, perr := parseIPAMSubnets(out, 3)
	if perr != nil {
		t.Fatalf("the parse face cannot read the real daemon's multi-name bytes: %v\nbytes: %q", perr, out)
	}
	if len(subnets) == 0 {
		t.Fatalf("the real default bridge yielded no subnet through the parse face: %q", out)
	}
	// First line is bridge's array (the only builtin with IPAM rows); the
	// null lines contribute nothing — order and count are the dialect.
	if !subnets[0].IsValid() {
		t.Fatalf("bridge subnet %v is not a valid prefix (bytes: %q)", subnets[0], out)
	}
}

// foreignAttachmentProviderForTest scripts the naslo-4bf6 trigger shape:
// the label-filtered listing answers one project-scoped bridge network
// (every pre-existing leg passes), compose ps lists one running project
// container, and the engine's container-network inspect answer is scripted
// verbatim (the caller owns the attachment bytes). The container name is
// the ps row's derived-shape name.
func foreignAttachmentProviderForTest(t *testing.T,
	psStdout, containerInspectStdout string) (*Provider, *int) {
	t.Helper()
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: matrixAppID, ComposeFile: "/srv/apps/alpha/docker-compose.yml"}); err != nil {
		t.Fatal(err)
	}
	attCalls := 0
	container := matrixProject + "-web-1"
	run := func(_ context.Context, class string, args, _ []string) (executil.Result, error) {
		switch class {
		case ClassVersion:
			return okRes(dockerGreenVersion), nil
		case ClassNetworkList:
			if sameArgv(args, NetworkListArgs(engineProbeProject)) {
				return okRes(""), nil
			}
			if !sameArgv(args, NetworkListArgs(matrixProject)) {
				panic("unexpected network-list argv")
			}
			row := `{"Name":"` + matrixProject + `_app","Driver":"bridge","Labels":"com.docker.compose.project=` + matrixProject + `"}` + "\n"
			return okRes(row), nil
		case ClassNetworkInspect:
			if !sameArgv(args, NetworkInspectArgs([]string{matrixProject + "_app"})) {
				panic("unexpected network-inspect argv")
			}
			return okRes(`[{"Subnet":"10.20.0.0/24"}]`), nil
		case ClassComposePs:
			if !sameArgv(args, PsArgs("/srv/apps/alpha/docker-compose.yml", matrixProject)) {
				panic("unexpected compose-ps argv")
			}
			return okRes(psStdout), nil
		case ClassInspectNetworks:
			if !sameArgv(args, ContainerNetworksInspectArgs([]string{container})) {
				panic("unexpected container-networks argv")
			}
			attCalls++
			return okRes(containerInspectStdout), nil
		default:
			panic("unexpected command class " + class)
		}
	}
	p, err := New(Config{Bin: "/usr/bin/docker", Registry: reg, Run: run, MaxRedrive: networkTestIntPtr(0)})
	if err != nil {
		t.Fatal(err)
	}
	return p, &attCalls
}

// TestAppNetworkSubnetsRejectsForeignContainerAttachment 是 naslo-4bf6 的
// 红测:项目自有网络全 bridge(既有腿全过),但项目容器真实附着了
// 他应用的 compose 网络(Generic compose 以 external:true 引用)。隔离闸
// 必须 typed 拒绝并携带触发的网络名——读不到的附着不是没有附着。
func TestAppNetworkSubnetsRejectsForeignContainerAttachment(t *testing.T) {
	foreign := "nas-ffffffffffffffff_app"
	ps := `{"Service":"web","Name":"` + matrixProject + `-web-1","Image":"nginx","State":"running","Health":"none","ExitCode":0}` + "\n"
	att := `{"` + matrixProject + `_app":{},"` + foreign + `":{}}` + "\n"
	p, attCalls := foreignAttachmentProviderForTest(t, ps, att)

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if err == nil {
		t.Fatal("AppNetworkSubnets accepted a container attached to another app's network — cross-app direct reach passes the isolation gate")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed dependency-blocked refusal", err)
	}
	if !strings.Contains(err.Error(), foreign) {
		t.Fatalf("refusal must carry the triggering network name %q, got %v", foreign, err)
	}
	if *attCalls == 0 {
		t.Fatal("the container network attachments were never read")
	}
}

// TestAppNetworkSubnetsRejectsAmbientHostAttachment 钉附着词表的另一半:
// ambient host namespace 同样是越界键(实机方言:host 模式渲染 "host"
// 键,文件头登记)——「只在自有 app 网之外再挂 host 网」逃不出本闸。
func TestAppNetworkSubnetsRejectsAmbientHostAttachment(t *testing.T) {
	ps := `{"Service":"web","Name":"` + matrixProject + `-web-1","Image":"nginx","State":"running","Health":"none","ExitCode":0}` + "\n"
	att := `{"host":{}}` + "\n"
	p, _ := foreignAttachmentProviderForTest(t, ps, att)

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed dependency-blocked refusal for the ambient host attachment", err)
	}
	if !strings.Contains(err.Error(), `"host"`) {
		t.Fatalf("refusal must carry the triggering network name, got %v", err)
	}
}

// TestAppNetworkSubnetsRejectsUnprovableAttachment 钉诚实边界:容器渲染
// 空附着对象不在本引擎在案方言之内(文件头:任何 netns 都渲染非空对象)
// ——netns 不可证 = 拒绝启动,绝不折算成「无附着」放行(fail-closed)。
func TestAppNetworkSubnetsRejectsUnprovableAttachment(t *testing.T) {
	ps := `{"Service":"web","Name":"` + matrixProject + `-web-1","Image":"nginx","State":"running","Health":"none","ExitCode":0}` + "\n"
	p, _ := foreignAttachmentProviderForTest(t, ps, "{}\n")

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed dependency-blocked refusal for the unprovable netns", err)
	}
	if !strings.Contains(err.Error(), matrixProject+"-web-1") {
		t.Fatalf("refusal must carry the container name, got %v", err)
	}
}

// TestAppNetworkSubnetsUnreadableListingIsNotAnEmptyPass 钉 fail-closed:
// compose ps 枚举腿不可证(解析失败落重驱+裁决+park)时,附着核对无从
// 谈起——typed 降级上抛,绝不是「零容器 = 零附着」放行。
func TestAppNetworkSubnetsUnreadableListingIsNotAnEmptyPass(t *testing.T) {
	ps := "garbage-not-engine-json\n"
	p, _ := foreignAttachmentProviderForTest(t, ps, "{}\n")

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if !errs.Is(err, CodeRuntimeUnavailable) {
		t.Fatalf("err = %v, want the typed unavailability degradation (fail-closed), never an empty pass", err)
	}
}

// TestAppNetworkSubnetsUnreadableAttachmentsIsNotAnEmptyPass 同款钉在
// 附着腿:inspect 应答不是引擎 JSON 时 typed 降级,不当作无附着放行。
func TestAppNetworkSubnetsUnreadableAttachmentsIsNotAnEmptyPass(t *testing.T) {
	ps := `{"Service":"web","Name":"` + matrixProject + `-web-1","Image":"nginx","State":"running","Health":"none","ExitCode":0}` + "\n"
	p, _ := foreignAttachmentProviderForTest(t, ps, "garbage\n")

	_, err := p.AppNetworkSubnets(context.Background(), matrixAppID)
	if !errs.Is(err, CodeRuntimeUnavailable) {
		t.Fatalf("err = %v, want the typed unavailability degradation (fail-closed), never an empty pass", err)
	}
}

// TestParseContainerNetworksPinnedDialect pins the attachment parse face
// against the real-binary shapes (byte-sampled 2026-10-19, docker 29.2.1,
// 文件头登记): one JSON object per container per line in argv order, keys
// are the network names, and typed refusals for anything else.
func TestParseContainerNetworksPinnedDialect(t *testing.T) {
	// 两名逐行对象(argv 序);键集是本面唯一读取的事实。
	two := `{"nas-0000000000000000_app":{},"bridge":{}}` + "\n" +
		`{"nas-0000000000000000_app":{}}` + "\n"
	got, err := parseContainerNetworks([]byte(two), 2)
	if err != nil {
		t.Fatalf("two-name NDJSON of objects: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2 (argv order)", len(got))
	}
	if _, ok := got[0]["bridge"]; !ok {
		t.Fatalf("first container must carry the bridge key, got %v", got[0])
	}
	if _, ok := got[0]["nas-0000000000000000_app"]; !ok {
		t.Fatalf("first container must carry the app key, got %v", got[0])
	}
	if len(got[1]) != 1 {
		t.Fatalf("second container keys = %v, want only the app net", got[1])
	}

	// 单名退化为同形状一行。
	got, err = parseContainerNetworks([]byte(`{"none":{}}`+"\n"), 1)
	if err != nil || len(got) != 1 || len(got[0]) != 1 {
		t.Fatalf("single-name shape: got %v, err %v", got, err)
	}

	refusals := []struct {
		name   string
		stdout string
		names  int
	}{
		{"line count below name count (truncated answer)", "{}\n", 2},
		{"line count above name count", "{}\n{}\n", 1},
		{"empty answer for a name", "", 1},
		{"null line (not this engine's dialect)", "null\n", 1},
		{"array dialect instead of objects", "[{}]\n", 1},
		{"garbage line", "garbage\n", 1},
	}
	for _, r := range refusals {
		if _, err := parseContainerNetworks([]byte(r.stdout), r.names); err == nil {
			t.Fatalf("%s: the parse face accepted it — must refuse (fail-closed)", r.name)
		}
	}
}

func networkTestIntPtr(v int) *int { return &v }
