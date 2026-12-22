package hw

// 观察器测试：真实观察器不执行任何写、每次观察恰好一次冻结 lsblk 调用；
// 源失败如实降级 Coverage；解析与新鲜度遵守冻结规则。含 D-7/D-9 双回归
// 与本机真实捕获的 lsblk fixture。除标注的只读真实 /proc、/sys、lsblk
// 探针外，所有 IO 走注入的 fake——测试不触碰真实设备。

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type recordingRunner struct {
	argv   []string
	stdout []byte
	err    error
	calls  int
}

func (r *recordingRunner) Run(_ context.Context, argv []string) ([]byte, error) {
	r.calls++
	r.argv = argv
	return r.stdout, r.err
}

// TestRealObserveUsesFrozenVector：唯一的外部命令是冻结 lsblk 向量，且
// 恰好执行一次（观察不执行任何写；向量不含任何变更动词）。
func TestRealObserveUsesFrozenVector(t *testing.T) {
	runner := &recordingRunner{stdout: []byte(`{"blockdevices":[]}`)}
	r := &Real{Runner: runner}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if runner.calls != 1 {
		t.Fatalf("runner calls = %d, want 1", runner.calls)
	}
	if len(runner.argv) != len(frozenLSBLK) || runner.argv[0] != "lsblk" {
		t.Fatalf("argv = %v, want frozen vector %v", runner.argv, frozenLSBLK)
	}
	for i, a := range frozenLSBLK {
		if runner.argv[i] != a {
			t.Fatalf("argv[%d] = %q, want %q (vector is frozen)", i, runner.argv[i], a)
		}
	}
	if obs.Coverage != CoverageFull && obs.Coverage != CoveragePartial {
		t.Errorf("coverage = %s, want FULL or PARTIAL (never empty)", obs.Coverage)
	}
	if !obs.IdentitySourcesComplete() {
		t.Errorf("identity sources incomplete despite successful lsblk: %+v", obs.SourceErrs)
	}
	if obs.ID == "" || obs.CompletedAt.IsZero() {
		t.Errorf("observation metadata incomplete: %+v", obs)
	}
}

// TestObserveUsesInjectedClock：观察时间由调用方注入，观察结果不自带
// 硬编码时钟。
func TestObserveUsesInjectedClock(t *testing.T) {
	fixed := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	r := &Real{
		Runner: &recordingRunner{stdout: []byte(`{"blockdevices":[]}`)},
		Now:    func() time.Time { return fixed },
	}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if !obs.StartedAt.Equal(fixed) || !obs.CompletedAt.Equal(fixed) {
		t.Fatalf("started = %v completed = %v, want the injected %v", obs.StartedAt, obs.CompletedAt, fixed)
	}
}

// TestRealObserveDegradedCoverage：lsblk 失败时保留挂载表并标记拓扑源
// 不完整——PARTIAL 图，不是空图。
func TestRealObserveDegradedCoverage(t *testing.T) {
	runner := &recordingRunner{err: context.DeadlineExceeded}
	r := &Real{Runner: runner}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if obs.Coverage != CoveragePartial {
		t.Fatalf("coverage = %s, want PARTIAL", obs.Coverage)
	}
	if obs.IdentitySourcesComplete() {
		t.Errorf("identity sources reported complete despite lsblk failure")
	}
	var lsblkErr bool
	for _, se := range obs.SourceErrs {
		if se.Source == SourceLSBLK {
			lsblkErr = true
		}
	}
	if !lsblkErr {
		t.Errorf("source errors = %+v, want an lsblk entry", obs.SourceErrs)
	}
	if len(obs.Mounts) == 0 {
		t.Errorf("mounts discarded on partial failure (must keep readable subset)")
	}
}

func TestParseLSBLK(t *testing.T) {
	sample := `{"blockdevices":[
		{"name":"sda","maj:min":"8:0","type":"disk","size":1000204886016,"ro":false,
		 "children":[
		   {"name":"sda1","maj:min":"8:1","type":"part","size":536870912,"ro":false},
		   {"name":"sda2","maj:min":"8:2","type":"part","size":999154483200,"ro":false,
		    "children":[{"name":"sda2","maj:min":"8:2","type":"ext4","uuid":"u-1","fstype":"ext4","label":"data","ro":false}]}]}]}`
	topo, err := parseLSBLK([]byte(sample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(topo.Nodes) != 4 {
		t.Fatalf("nodes = %d (%v), want 4", len(topo.Nodes), topo.Nodes)
	}
	byMM := map[string][]DeviceNode{}
	for _, n := range topo.Nodes {
		byMM[n.MajorMinor] = append(byMM[n.MajorMinor], n)
	}
	// 分区与其上的文件系统节点共用同一 maj:min（lsblk 的真实形状）：两条
	// 记录都保留，父链各自正确。
	if len(byMM["8:2"]) != 2 {
		t.Fatalf("maj:min 8:2 nodes = %d, want 2 (part + fs signature node)", len(byMM["8:2"]))
	}
	if byMM["8:1"][0].ParentMajorMinor != "8:0" || byMM["8:2"][0].ParentMajorMinor != "8:0" {
		t.Errorf("parent chain wrong: %+v", topo.Nodes)
	}
	if byMM["8:2"][1].ParentMajorMinor != "8:2" {
		t.Errorf("fs signature node parent = %q, want 8:2 (the partition carries it)", byMM["8:2"][1].ParentMajorMinor)
	}
	if len(topo.Filesystems) != 1 || topo.Filesystems[0].UUID != "u-1" ||
		topo.Filesystems[0].Device != "8:2" || topo.Filesystems[0].Fstype != "ext4" {
		t.Fatalf("filesystems = %+v, want one ext4 on 8:2", topo.Filesystems)
	}
}

// lsblkJSONDevice13 是目标基线（Debian 13 / util-linux 2.41.5，验收证据
// tests/vm-acceptance/evidence/S3r-storage-import.log §4/§5.1）上冻结向量的
// 逐字捕获：不带 --bytes 时 SIZE 列是字符串（"8G"），未知字符串列是 null。
// 这正是钉死 int64 的解析器当时炸掉的真实机器形状（D-9）。
const lsblkJSONDevice13 = `{
   "blockdevices": [
      {
         "name": "sda",
         "uuid": "8916bc2a-e5bd-4afa-957f-1c918e06500a",
         "fstype": "ext4",
         "type": "disk",
         "label": "stage3data",
         "ro": false,
         "size": "8G",
         "maj:min": "8:0"
      },{
         "name": "sdb",
         "uuid": null,
         "fstype": null,
         "type": "disk",
         "label": null,
         "ro": false,
         "size": "8G",
         "maj:min": "8:16"
      },{
         "name": "vda",
         "uuid": null,
         "fstype": null,
         "type": "disk",
         "label": null,
         "ro": false,
         "size": "8G",
         "maj:min": "254:0",
         "children": [
            {
               "name": "vda1",
               "uuid": null,
               "fstype": null,
               "type": "part",
               "label": null,
               "ro": false,
               "size": "8G",
               "maj:min": "254:1"
            }
         ]
      }
   ]
}`

// TestParseLSBLKSurvivesDevice13StringSizes 是 D-9 回归（修复前红，修复后
// 绿）：目标基线的人类可读尺寸字符串必须解析成与 --bytes 形相同的字节数
// （"8G" == 8589934592，同一设备上与 --bytes 核对过），文件系统事实必须
// 存活——不可解析的尺寸永远不得再带走整个身份扫描。
func TestParseLSBLKSurvivesDevice13StringSizes(t *testing.T) {
	topo, err := parseLSBLK([]byte(lsblkJSONDevice13))
	if err != nil {
		t.Fatalf("parse: %v — util-linux 2.41.5 humanized sizes are a supported form, not garbage", err)
	}
	const gib = int64(1024 * 1024 * 1024)
	for _, n := range topo.Nodes {
		if n.SizeBytes != 8*gib {
			t.Errorf("node %s size = %d, want 8G = %d (1024-based, as --bytes reports)", n.Name, n.SizeBytes, 8*gib)
		}
	}
	if len(topo.Nodes) != 4 {
		t.Fatalf("nodes = %d (%+v), want 4", len(topo.Nodes), topo.Nodes)
	}
	found := false
	for _, fs := range topo.Filesystems {
		if fs.UUID == "8916bc2a-e5bd-4afa-957f-1c918e06500a" && fs.Device == "8:0" && fs.Fstype == "ext4" && fs.Label == "stage3data" {
			found = true
		}
	}
	if !found {
		t.Errorf("filesystems = %+v, want the stage3data ext4 on 8:0", topo.Filesystems)
	}
}

// TestParseLSBLKSizeFormsAgree 钉死解析器的双形接受：同一拓扑以字符串形
// （不带 --bytes）与数值形（--bytes）拼写必须产出相同投影。
func TestParseLSBLKSizeFormsAgree(t *testing.T) {
	numeric := `{"blockdevices":[
		{"name":"sda","maj:min":"8:0","type":"disk","size":8589934592,"ro":false,
		 "children":[{"name":"sda1","maj:min":"8:1","type":"part","size":4831838208,"ro":false}]}]}`
	stringForm := `{"blockdevices":[
		{"name":"sda","maj:min":"8:0","type":"disk","size":"8G","ro":false,
		 "children":[{"name":"sda1","maj:min":"8:1","type":"part","size":"4.5Gi","ro":false}]}]}`
	topoNum, err := parseLSBLK([]byte(numeric))
	if err != nil {
		t.Fatalf("parse numeric (--bytes) form: %v", err)
	}
	topoStr, err := parseLSBLK([]byte(stringForm))
	if err != nil {
		t.Fatalf("parse string (humanized) form: %v", err)
	}
	if !reflect.DeepEqual(topoNum, topoStr) {
		t.Errorf("projections diverge across size forms:\n numeric: %+v\n string:  %+v", topoNum, topoStr)
	}
	if len(topoNum.Nodes) != 2 || topoNum.Nodes[0].SizeBytes != 8589934592 || topoNum.Nodes[1].SizeBytes != 4831838208 {
		t.Errorf("size decoding wrong: %+v", topoNum.Nodes)
	}
}

// TestParseLSBLKSizeTolerance 钉死容忍边界：纯字节数字符串、null 尺寸
// （lsblk 对未知列输出 null）、裸 SI 后缀值都解码；真正不可解析的尺寸
// 解析失败（fail loud，源降级 PARTIAL），绝不静默报零。
func TestParseLSBLKSizeTolerance(t *testing.T) {
	ok := `{"blockdevices":[
		{"name":"sda","maj:min":"8:0","type":"disk","size":"512","ro":false},
		{"name":"sdb","maj:min":"8:16","type":"disk","size":null,"ro":false},
		{"name":"sdc","maj:min":"8:32","type":"disk","size":"1.5M","ro":false}]}`
	topo, err := parseLSBLK([]byte(ok))
	if err != nil {
		t.Fatalf("parse tolerance sample: %v", err)
	}
	if topo.Nodes[0].SizeBytes != 512 {
		t.Errorf(`"512" = %d, want 512 (bare byte count)`, topo.Nodes[0].SizeBytes)
	}
	if topo.Nodes[1].SizeBytes != 0 {
		t.Errorf("null size = %d, want 0 (unknown size, not garbage)", topo.Nodes[1].SizeBytes)
	}
	if topo.Nodes[2].SizeBytes != int64(1.5*1024*1024) {
		t.Errorf(`"1.5M" = %d, want %d`, topo.Nodes[2].SizeBytes, int64(1.5*1024*1024))
	}
	bad := `{"blockdevices":[{"name":"sda","maj:min":"8:0","type":"disk","size":"eight quux","ro":false}]}`
	if _, err := parseLSBLK([]byte(bad)); err == nil {
		t.Fatalf("unparseable size accepted — must fail the parse and degrade the source")
	}
}

func TestParseLSBLKGarbageIsError(t *testing.T) {
	if _, err := parseLSBLK([]byte("not json")); err == nil {
		t.Fatalf("garbage output parsed without error")
	}
}

// TestParseLSBLKHardwareIdentity（naslo-ulf）钉死 WWN/SERIAL 列的解析纪律：
// 非空值是逐字硬件数据；JSON null 与显式空串都解码为空字符串——null 是
// lsblk 对无该 ID 设备的合法缺席拼写，显式空串按数据直取（有列、值为空，
// 同样是"无身份可升级"）。解析器不加工、不推断、不猜测。
func TestParseLSBLKHardwareIdentity(t *testing.T) {
	sample := `{"blockdevices":[
		{"name":"sda","maj:min":"8:0","type":"disk","size":8589934592,"ro":false,
		 "wwn":"0x5000cca264eb01d7","serial":"WD-WX12A5KZ8T4P",
		 "children":[
		   {"name":"sda1","maj:min":"8:1","type":"part","size":1000,"ro":false,
		    "wwn":null,"serial":""}]}]}`
	topo, err := parseLSBLK([]byte(sample))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	byName := map[string]DeviceNode{}
	for _, n := range topo.Nodes {
		byName[n.Name] = n
	}
	sda := byName["sda"]
	if sda.WWN != "0x5000cca264eb01d7" || sda.Serial != "WD-WX12A5KZ8T4P" {
		t.Errorf("disk identity = (%q, %q), want the verbatim values", sda.WWN, sda.Serial)
	}
	sda1 := byName["sda1"]
	if sda1.WWN != "" || sda1.Serial != "" {
		t.Errorf("partition identity = (%q, %q), want zero values (null / empty string are absence, not data)", sda1.WWN, sda1.Serial)
	}
}

// TestParseLSBLKOldVectorMissingColumns（naslo-ulf 旧格式兼容）：缺 WWN/SERIAL
// 键的旧向量捕获（frozenLSBLK 扩展前的机器形状）必须照常解析——缺列解码为
// 零值，不报错、不降级。旧 testdata/lsblk-human.json 正是这一形状的真实
// 捕获，一并在此钉住。
func TestParseLSBLKOldVectorMissingColumns(t *testing.T) {
	oldShape := `{"blockdevices":[
		{"name":"sdb","maj:min":"8:16","type":"disk","size":8589934592,"ro":false}]}`
	topo, err := parseLSBLK([]byte(oldShape))
	if err != nil {
		t.Fatalf("parse old-vector shape: %v", err)
	}
	if len(topo.Nodes) != 1 || topo.Nodes[0].WWN != "" || topo.Nodes[0].Serial != "" {
		t.Fatalf("nodes = %+v, want one disk with zero-valued identity fields", topo.Nodes)
	}
	rawHuman, err := os.ReadFile(filepath.Join("testdata", "lsblk-human.json"))
	if err != nil {
		t.Fatalf("read human fixture: %v", err)
	}
	humanTopo, err := parseLSBLK(rawHuman)
	if err != nil {
		t.Fatalf("parse real pre-ulf capture: %v", err)
	}
	for _, n := range humanTopo.Nodes {
		if n.WWN != "" || n.Serial != "" {
			t.Errorf("node %s carries identity (%q, %q) from a capture with no such columns", n.Name, n.WWN, n.Serial)
		}
	}
}

// TestParseLSBLKNameFormDoesNotMoveAnchors 钉死身份相关投影对 NAME 拼写的
// 字节稳定性：内核名与完整设备路径两种拼写产出相同的文件系统事实。
func TestParseLSBLKNameFormDoesNotMoveAnchors(t *testing.T) {
	kernelNames := `{"blockdevices":[
		{"name":"sda","maj:min":"8:0","type":"disk","ro":false,
		 "children":[{"name":"sda1","maj:min":"8:1","type":"part","ro":false,
		  "children":[{"name":"sda1","maj:min":"8:1","type":"ext4","uuid":"u-1","fstype":"ext4","label":"data","ro":false}]}]}]}`
	fullPaths := strings.ReplaceAll(kernelNames, `"name":"sda`, `"name":"/dev/sda`)
	kernelTopo, err := parseLSBLK([]byte(kernelNames))
	if err != nil {
		t.Fatalf("parse kernel names: %v", err)
	}
	pathTopo, err := parseLSBLK([]byte(fullPaths))
	if err != nil {
		t.Fatalf("parse full paths: %v", err)
	}
	fsKernel, fsPaths := kernelTopo.Filesystems, pathTopo.Filesystems
	if !reflect.DeepEqual(fsKernel, fsPaths) {
		t.Errorf("filesystem projection moved with NAME spelling:\n kernel names: %+v\n full paths:   %+v", fsKernel, fsPaths)
	}
	if len(fsKernel) != 1 || fsKernel[0].UUID != "u-1" || fsKernel[0].Device != "8:1" || fsKernel[0].Fstype != "ext4" {
		t.Errorf("filesystem projection = %+v, want one ext4 on 8:1 with uuid u-1", fsKernel)
	}
}

// rejectingLSBLKRunner 模拟拒绝布尔长选项值形的 util-linux 世代：任何携带
// "--paths=..." 的 argv 让整条命令以 getopt_long 的原始报文失败（Debian 13
// / util-linux 2.41.5 实测，2.42.3 复现），在任何列打印之前。其余成功。
type rejectingLSBLKRunner struct {
	argv  []string
	calls int
}

func (r *rejectingLSBLKRunner) Run(_ context.Context, argv []string) ([]byte, error) {
	r.calls++
	r.argv = argv
	for _, a := range argv {
		if strings.HasPrefix(a, "--paths=") {
			return nil, errors.New(`lsblk: option "--paths" doesn't allow an argument`)
		}
	}
	return []byte(lsblkJSONSample), nil
}

// lsblkJSONSample 是一次全拓扑列举、8:1 上一个 ext4 文件系统——观察必须
// 带进身份判定的形状。
const lsblkJSONSample = `{"blockdevices":[
	{"name":"sda","maj:min":"8:0","type":"disk","size":1000204886016,"ro":false,
	 "children":[
	   {"name":"sda1","maj:min":"8:1","type":"part","size":999154483200,"ro":false,
	    "children":[
	      {"name":"sda1","maj:min":"8:1","type":"ext4","uuid":"u-1","fstype":"ext4","label":"data","ro":false}]}]}]}`

// TestRealObserveSurvivesModernLSBLK 是 D-7 回归（向量去掉 "--paths=false"
// 之前红，之后绿）：拒绝值形的 util-linux 不得带走拓扑源——lsblk 源不记
// 错误、身份源保持完整、文件系统事实抵达投影。
func TestRealObserveSurvivesModernLSBLK(t *testing.T) {
	runner := &rejectingLSBLKRunner{}
	r := &Real{Runner: runner}
	obs, err := r.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if runner.calls != 1 {
		t.Fatalf("runner calls = %d, want 1", runner.calls)
	}
	if obs.Coverage != CoverageFull && obs.Coverage != CoveragePartial {
		t.Fatalf("coverage = %s, want FULL or PARTIAL (never FAILED/empty)", obs.Coverage)
	}
	for _, se := range obs.SourceErrs {
		if se.Source == SourceLSBLK {
			t.Fatalf("lsblk source failed: %q — a modern util-linux must not degrade the topology scan", se.Err)
		}
	}
	if !obs.IdentitySourcesComplete() {
		t.Errorf("identity sources incomplete despite an executable vector: %+v", obs.SourceErrs)
	}
	found := false
	for _, fs := range obs.Filesystems {
		if fs.UUID == "u-1" && fs.Device == "8:1" && fs.Fstype == "ext4" {
			found = true
		}
	}
	if !found {
		t.Errorf("filesystems = %+v, want the ext4 on 8:1 (identity strong field must survive)", obs.Filesystems)
	}
}

// TestFrozenVectorTwoGenerations 钉死两代受支持 util-linux 都能执行的向量
// 形状：不带任何 --paths 形（值形被现行世代直接拒绝，且不需要——该标志
// 只改 NAME 列拼写，从不是身份锚）、JSON 模式、--bytes 整数字节尺寸
// （不带它时 Debian 13 / util-linux 2.41.5 打印人类可读尺寸字符串——
// D-9 的拓扑杀手），以及恰好冻结的列集。
func TestFrozenVectorTwoGenerations(t *testing.T) {
	if len(frozenLSBLK) < 2 || frozenLSBLK[0] != "lsblk" {
		t.Fatalf("vector = %v, want an lsblk invocation", frozenLSBLK)
	}
	if frozenLSBLK[1] != "--json" {
		t.Errorf("vector[1] = %q, want --json (whole-topology listing)", frozenLSBLK[1])
	}
	hasBytes := false
	for _, a := range frozenLSBLK {
		if a == "--bytes" {
			hasBytes = true
		}
		if strings.HasPrefix(a, "--paths") {
			t.Errorf("vector carries %q: no --paths form is accepted by both generations — omit it (NAME column is not an identity anchor)", a)
		}
	}
	if !hasBytes {
		t.Errorf("vector = %v, want --bytes: without it util-linux 2.41.5 prints SIZE as a humanized string (\"8G\"), the D-9 topology-killer", frozenLSBLK)
	}
	for i, a := range frozenLSBLK {
		if a == "--output" && i+1 < len(frozenLSBLK) {
			if frozenLSBLK[i+1] != "NAME,UUID,FSTYPE,TYPE,LABEL,RO,SIZE,MAJ:MIN,WWN,SERIAL" {
				t.Errorf("--output = %q, want the frozen column set NAME,UUID,FSTYPE,TYPE,LABEL,RO,SIZE,MAJ:MIN,WWN,SERIAL (naslo-ulf: hardware strong identity fields ride the vector)", frozenLSBLK[i+1])
			}
			return
		}
	}
	t.Errorf("vector = %v, want an --output column set", frozenLSBLK)
}

// TestFrozenVectorAcceptedByHostLSBLK 让冻结向量经生产 runner 打到本机真实
// lsblk——与生产完全相同的只读 sysfs 读取——使拒绝该向量的宿主 util-linux
// （正是 D-7 失败模式）在开发机上先失败。未安装 lsblk 的宿主跳过。
func TestFrozenVectorAcceptedByHostLSBLK(t *testing.T) {
	if _, err := exec.LookPath("lsblk"); err != nil {
		t.Skip("lsblk not installed on this host")
	}
	if _, err := (ExecRunner{}).Run(context.Background(), frozenLSBLK); err != nil {
		t.Fatalf("host util-linux rejected the frozen vector %v: %v", frozenLSBLK, err)
	}
}

// TestParseRealLSBLKFixtures 用本机真实捕获的两种输出形状跑解析器
// （testdata/lsblk-*.json，util-linux 2.42.4 逐字捕获，非手编 JSON）：
// 两次捕获的同一 maj:min 节点必须给出相同的字节数——humanized 字符串与
// --bytes 整数在真实机器上等价。
func TestParseRealLSBLKFixtures(t *testing.T) {
	rawBytes, err := os.ReadFile(filepath.Join("testdata", "lsblk-bytes.json"))
	if err != nil {
		t.Fatalf("read bytes fixture: %v", err)
	}
	rawHuman, err := os.ReadFile(filepath.Join("testdata", "lsblk-human.json"))
	if err != nil {
		t.Fatalf("read human fixture: %v", err)
	}
	bytesTopo, err := parseLSBLK(rawBytes)
	if err != nil {
		t.Fatalf("parse real --bytes fixture: %v", err)
	}
	humanTopo, err := parseLSBLK(rawHuman)
	if err != nil {
		t.Fatalf("parse real humanized fixture: %v", err)
	}
	if len(bytesTopo.Nodes) == 0 {
		t.Fatal("real fixture parsed to an empty topology — capture regression")
	}
	// naslo-ulf：字节形捕获自扩展后的冻结向量（util-linux 2.42.4 逐字），
	// 本机 sda 携带 serial="drive-scsi0"（合成 VM ID，逐字进 DeviceNode），
	// wwn 全为 null→零值；human 形捕获于向量扩展前，全节点身份零值。
	for _, n := range bytesTopo.Nodes {
		switch n.MajorMinor {
		case "8:0":
			if n.Serial != "drive-scsi0" {
				t.Errorf("sda serial = %q, want the verbatim capture value", n.Serial)
			}
		default:
			if n.Serial != "" {
				t.Errorf("node %s serial = %q, want zero value", n.Name, n.Serial)
			}
		}
		if n.WWN != "" {
			t.Errorf("node %s wwn = %q, want zero value (null on this host)", n.Name, n.WWN)
		}
	}
	if len(bytesTopo.Nodes) != len(humanTopo.Nodes) {
		t.Fatalf("node count diverges across real capture forms: %d vs %d",
			len(bytesTopo.Nodes), len(humanTopo.Nodes))
	}
	sizeOf := map[string]int64{}
	for _, n := range bytesTopo.Nodes {
		sizeOf[n.MajorMinor] = n.SizeBytes
	}
	// util-linux 的 humanizer 对显示值取整（"476.9G"），所以字符串形的
	// 解码只在显示干净的值（"8G"）上与 --bytes 逐字节相等；对真实捕获
	// 只要求舍入精度内一致（2%）——精确等值已由 D-9 测试钉死。
	for _, n := range humanTopo.Nodes {
		want, ok := sizeOf[n.MajorMinor]
		if !ok {
			t.Errorf("node %s (%s) missing from the --bytes capture", n.Name, n.MajorMinor)
			continue
		}
		tolerance := want / 50
		if n.SizeBytes < want-tolerance || n.SizeBytes > want+tolerance {
			t.Errorf("node %s (%s): humanized string decoded to %d, --bytes reported %d — beyond display rounding",
				n.Name, n.MajorMinor, n.SizeBytes, want)
		}
	}
}

func TestUnescapeMountPath(t *testing.T) {
	cases := map[string]string{
		"/mnt/data":          "/mnt/data",
		"/mnt/my\\040dir":    "/mnt/my dir",
		"/tmp/a\\040b\\040c": "/tmp/a b c",
		"/tab\\011sep":       "/tab\tsep",
		"/plain\\x":          "/plain\\x",
	}
	for in, want := range cases {
		if got := unescapeMountPath(in); got != want {
			t.Errorf("unescape(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMountinfoParsing 在本机真实 mountinfo 上操练解析器（只读）。
func TestMountinfoParsing(t *testing.T) {
	mounts, err := readMountinfo()
	if err != nil {
		t.Fatalf("readMountinfo: %v", err)
	}
	if len(mounts) == 0 {
		t.Fatalf("no mounts parsed — parser regression")
	}
	for _, m := range mounts {
		if !strings.HasPrefix(m.MountPoint, "/") {
			t.Errorf("mount point not absolute: %+v", m)
		}
		if m.Device == "" || m.Fstype == "" {
			t.Errorf("mount missing device/fstype: %+v", m)
		}
	}
}

// TestDeviceNumberHugeDevT 钉死 huge dev_t 解码：8 位以下的 minor、12 位
// major、扩展 minor（20 位）都要完整往返——不得按旧的 16 位拼装截断。
// 编码方向即内核 huge_encode_dev（stat(2) 的 st_dev 形）。
func TestDeviceNumberHugeDevT(t *testing.T) {
	encode := func(major, minor uint64) uint64 {
		return (minor & 0xff) | (major&0xfff)<<8 | (minor&^uint64(0xff))<<12
	}
	cases := []struct {
		major, minor uint64
		want         string
	}{
		{8, 1, "8:1"},
		{8, 16, "8:16"},
		{259, 0, "259:0"},           // nvme
		{253, 0, "253:0"},           // device-mapper / zram range
		{511, 255, "511:255"},       // conventional minor width boundary
		{511, 262143, "511:262143"}, // 18-bit minor: 超常规位宽，不得截断
	}
	for _, c := range cases {
		dev := encode(c.major, c.minor)
		if got := deviceNumber(dev); got != c.want {
			t.Errorf("deviceNumber(encode(%d,%d)) = %q, want %q", c.major, c.minor, got, c.want)
		}
	}
	// 常规 16 位拼装会截断的向量，单独钉死：
	if got := deviceNumber(encode(511, 262143)); got != "511:262143" {
		t.Errorf("huge minor truncated: %q", got)
	}
}

// TestDeviceOfPathMatchesSysfs：DeviceOfPath 解析出的 major:minor 必须是
// 内核拼写——对块设备承载的挂载点（major 非 0），/sys/dev/block/<maj:min>
// 必须存在。btrfs 等匿名设备号（0:x）不进 sysfs 块映射，跳过即可（解码
// 本身仍是正确的 st_dev 事实）。无 sysfs 或无块设备挂载的环境诚实跳过。
func TestDeviceOfPathMatchesSysfs(t *testing.T) {
	if _, err := os.Stat("/sys/dev/block"); err != nil {
		t.Skip("no sysfs block map on this host")
	}
	mounts, err := readMountinfo()
	if err != nil {
		t.Fatalf("readMountinfo: %v", err)
	}
	verified := 0
	for _, m := range mounts {
		major := strings.SplitN(m.Device, ":", 2)[0]
		if major == "0" {
			continue // 匿名设备号（btrfs/overlay/proc 等）
		}
		mm, err := DeviceOfPath(m.MountPoint)
		if err != nil {
			t.Fatalf("DeviceOfPath(%s): %v", m.MountPoint, err)
		}
		if _, err := os.Stat("/sys/dev/block/" + mm); err != nil {
			t.Errorf("decoded %q for %s has no /sys/dev/block entry: %v", mm, m.MountPoint, err)
		}
		verified++
	}
	if verified == 0 {
		t.Skip("no block-backed mount on this host to verify against sysfs")
	}
	if _, err := DeviceOfPath("/definitely/not/here/naslo"); err == nil {
		t.Fatal("missing path must error (ENOENT is a typed absence for the caller)")
	}
}

func TestFreshnessRules(t *testing.T) {
	now := time.Now()
	obs := &Observation{CompletedAt: now.Add(-10 * time.Second), Coverage: CoverageFull}
	if !obs.Fresh(now) {
		t.Errorf("10s-old observation should be fresh")
	}
	old := &Observation{CompletedAt: now.Add(-ValidityWindow - time.Second), Coverage: CoverageFull}
	if old.Fresh(now) {
		t.Errorf("over-window observation must not be fresh")
	}
	// 墙钟回拨不能复活有效期：未来时间戳 fail closed。
	future := &Observation{CompletedAt: now.Add(time.Hour), Coverage: CoverageFull}
	if future.Fresh(now) {
		t.Errorf("future-timestamped observation must not be fresh")
	}
	failed := &Observation{CompletedAt: now, Coverage: CoverageFailed}
	if failed.Fresh(now) {
		t.Errorf("FAILED observation must never be fresh")
	}
	if (*Observation)(nil).Fresh(now) {
		t.Errorf("nil observation must not be fresh")
	}
}
