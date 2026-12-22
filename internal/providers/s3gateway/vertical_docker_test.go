package s3gateway

// 真机竖切(naslo-lim.5 验收;docs/lessons 原则 9:后端行为实机钉死)。
// 隔离 VersityGW v1.8.0 真容器(ghcr.io/versity/versitygw,镜像在竖切前
// 预拉取)+ aws-cli 2.x 真客户端(amazon/aws-cli 镜像):
//
//	渲染(生产 argv 构造)→ 容器启动(测试编排;凭据走容器 env)→
//	端口就绪 → admin CLI 建主体(access key;实机接口)→ 授权收敛
//	(生产)→ 生产协议面(SigV4:ListBuckets/HeadBucket/观察三链)
//	→ aws-cli 数据面逐腿(put/get/list/delete + 错误腿,exit code 与
//	stderr 逐字断言)→ 优雅停机 → 端口 refused。
//
// docker/aws-cli 镜像缺席的宿主:显式 t.Skip 登记原因(不是绿,是环境
// 缺席;解析与证据形状在 s3client_test/observer_test 的真机样本 golden
// 里独立钉死,不因跳过而缺)。
//
// 容器侧地址纪律:plan 的端点是容器侧形状(0.0.0.0:7070/7071,argv 与
// 容器内绑定一致;宿主侧端口是 docker -p 映射,装配事实)。宿主侧可达
// 地址经 WireProbe/客户端 Base 注入——观察面不信运行代际的自报地址。
//
// 实机事实(本竖切的断言依据,2026-10-05/06 于本宿主逐腿钉死,详见
// doc.go):bucket=根下一级目录;symlink bucket 需 --bucketlinks 且只认
// 根内可解析链接;role=user 默认全拒;bucket policy ro/rw 动作集实时
// 强制;外部 POSIX 写经 S3 可见;IAM 持久于 iam-dir。

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/testutil"
)

const (
	verticalImage  = "ghcr.io/versity/versitygw:latest"
	awsCliImage    = "amazon/aws-cli:latest"
	verticalRootAK = "AKIA01ROOTTESTKEY"
	verticalRootSK = "root-secret-0123456789abcdef"
	verticalUserAK = "AKIA01ROETESTKEY"
	verticalUserSK = "roe-secret-0123456789abcdef"
)

func dockerAvailable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker absent on this host: %v (the vertical legs need a real gateway container)", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Version}}").CombinedOutput()
	if err != nil {
		t.Skipf("docker daemon unreachable: %v: %s", err, bytes.TrimSpace(out))
	}
	// 起栈前孤儿清点(dockerorphans 公共门合同;含本面家族词形
	// s3gw-vertical-*,naslo-6djz)。
	testutil.ReapOrphanStacks(t, "docker")
	for _, image := range []string{verticalImage, awsCliImage} {
		if out, err := exec.Command("docker", "image", "inspect", image).CombinedOutput(); err != nil {
			t.Skipf("image %s not pre-pulled on this host: %v: %s (the vertical needs it; pull it and re-run)", image, err, bytes.TrimSpace(out))
		}
	}
}

// verticalGatewayName 生成网关竖切容器的名字(写手单点,词形
// s3gw-vertical-<port>):port 段保留 docker ps 取证语义(名字即可查端
// 口映射)。词形与 testutil 裸容器清点读面的等价由
// TestVerticalGatewayNameInSweepNamespace 钉死(镜像+钉测;漂移即红,
// naslo-6djz)。
func verticalGatewayName(port int) string {
	return "s3gw-vertical-" + fmt.Sprint(port)
}

// TestVerticalGatewayNameInSweepNamespace 钉死写手↔清点读面等价:本面
// 写手词形必须落进 dockerorphans 裸容器清点读面(死属主遗留才可回收),
// 越界词形必须被拒(宽 match 禁止)。纯单元,无 docker 前提。
func TestVerticalGatewayNameInSweepNamespace(t *testing.T) {
	name := verticalGatewayName(34567)
	if !testutil.BareSweepCovers(name) {
		t.Fatalf("gateway vertical container name %q outside the orphan sweep read face (writer/reader drift, naslo-6djz)", name)
	}
	for _, off := range []string{
		"s3gw-vertical-abc",       // port 段非数字
		"s3gw-vertical",           // 缺 port 段
		"s3gw-vertical-123-extra", // 尾部挂靠
		"naslo-s3gw-vertical-123", // 前缀挂靠
	} {
		if testutil.BareSweepCovers(off) {
			t.Fatalf("sweep read face wrongly admits %q (wide match forbidden)", off)
		}
	}
}

// verticalGateway 是一个隔离真容器实例的全部素材。
type verticalGateway struct {
	name     string
	base     string // 宿主侧 S3 端点(观察客户端的可达地址)
	adminURL string // 宿主侧 admin 端点
	port     int
	root     string // 宿主侧网关根(挂 /data/root)
	shareDir string // 宿主侧 Shared Fixture 目录(网关根下直挂 = bucket 形状,实机钉死)
	plan     RenderInput
}

func startVerticalGateway(t *testing.T) *verticalGateway {
	return startVerticalGatewayWithDelay(t, 0)
}

// heldPort 是被 listener 真占住的回环端口:从 grab 一路持有到 release
// (把端口交接给真正的绑定者)或测试结束(cleanup 兜底),占位期内无
// 人能抢占(naslo-iqp6)。
type heldPort struct {
	ln   net.Listener
	port int
}

func holdPort(t *testing.T) *heldPort {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold loopback port: %v", err)
	}
	h := &heldPort{ln: l, port: l.Addr().(*net.TCPAddr).Port}
	t.Cleanup(h.release)
	return h
}

func (h *heldPort) Port() int { return h.port }

// release 关闭占位 listener,把端口交给真正的绑定者(幂等)。
func (h *heldPort) release() {
	if h.ln != nil {
		_ = h.ln.Close()
		h.ln = nil
	}
}

// portGrabRaced 识别端口被抢占的 docker 词形;仅这类瞬态抢占重试,其他
// 失败确定性上报不重试(工程纪律:区分瞬态与确定性失败)。
func portGrabRaced(out []byte) bool {
	s := string(out)
	return strings.Contains(s, "port is already allocated") ||
		strings.Contains(s, "address already in use")
}

// runGatewayContainer 以「持有→交接→有界重试」起网关容器:旧姿势
// freePort grab-then-close 在释放到 docker -p 绑定之间隔着整个容器编排
// 期,多包并行竖切时被抢成不可归因的 "port is already allocated"。现在
// 每次尝试 holdPort 占住端口、恰在 docker run 前一刻释放交接(窗口收窄
// 到一次 exec);若仍撞上抢占词形,换新端口重试(至多 3 次)。成功后注
// 册容器清理并返回实际宿主端口与容器名。
func runGatewayContainer(t *testing.T, buildArgs func(port, adminPort int) (name string, args []string)) (port, adminPort int, name string) {
	t.Helper()
	for attempt := 1; ; attempt++ {
		hp, ha := holdPort(t), holdPort(t)
		n, args := buildArgs(hp.Port(), ha.Port())
		// 交接:释放占位 listener,端口随 -p 交给 docker。
		hp.release()
		ha.release()
		out, err := exec.Command("docker", args...).CombinedOutput()
		if err == nil {
			t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", n).Run() })
			return hp.Port(), ha.Port(), n
		}
		if attempt >= 3 || !portGrabRaced(out) {
			t.Fatalf("start gateway container: %v: %s", err, bytes.TrimSpace(out))
		}
		t.Logf("host ports raced between handover and docker bind (attempt %d: %s); retrying on fresh ports",
			attempt, bytes.TrimSpace(out))
	}
}

// startVerticalGatewayWithDelay 给网关进程注入受控启动间隙(故障注入:
// delay>0 时 --entrypoint sh -c 'sleep N; exec versitygw …',放大
// docker-proxy 绑定宿主端口与容器进程起监听之间的窗口);delay=0 保持
// 镜像原生 entrypoint(生产形状)。naslo-wsh3 实红:宿主侧映射端口的
// 裸 TCP 拨号在该窗口内即通过,admin 腿随后 connection refused。
func startVerticalGatewayWithDelay(t *testing.T, delay time.Duration) *verticalGateway {
	t.Helper()
	root := t.TempDir()
	gwRoot := filepath.Join(root, "gwroot")
	iamDir := filepath.Join(root, "iam")
	share := filepath.Join(gwRoot, "media") // Shared Folder = 根下同名条目(bucket 名 = 条目名,实机定律)
	inside := filepath.Join(gwRoot, "real-dir")
	for _, d := range []string{gwRoot, iamDir, share, inside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 根内符号链接 bucket(--bucketlinks 腿):宿主侧写入,容器内可解析
	// (/data/root/real-dir);根外链接被后端拒绝,实机钉死,不在本竖切
	// 重建(那需要第二个挂载点,已在手工实机腿钉死并记录于 doc.go)。
	if err := os.Symlink("/data/root/real-dir", filepath.Join(gwRoot, "link-bucket")); err != nil {
		t.Fatal(err)
	}
	in := RenderInput{
		InstanceUID: testInstanceUID,
		// 容器侧地址:argv 与容器内绑定一致;Trusted 是装配的显式声明
		// (渲染器的可信界面门)。
		Endpoint:      Endpoint{Address: "0.0.0.0", Port: 7070, Trusted: true},
		AdminEndpoint: &Endpoint{Address: "0.0.0.0", Port: 7071, Trusted: true},
		Region:        "us-east-1",
		RootPath:      "/data/root",
		IamDir:        "/data/iam",
		HealthPath:    "/health",
		Metadata:      MetadataXattr,
		ReadOnly:      false,
		BucketLinks:   true,
		Buckets: []BucketSpec{
			{Name: "media", DirName: "media", Grants: []Grant{
				// ro 集(实机强制形状:GetObject+ListBucket;Put 被实时拒绝)。
				{Account: verticalUserAK, Actions: []string{"s3:GetObject", "s3:ListBucket"}},
			}},
			{Name: "link-bucket", DirName: "link-bucket"}, // 无 grant = 活体策略缺席声明
		},
	}
	gwArgs, err := GatewayArgs(in)
	if err != nil {
		t.Fatalf("build gateway argv: %v", err)
	}
	// 端口占位到交接 + 抢占有界重试(runGatewayContainer 注)。
	port, adminPort, name := runGatewayContainer(t,
		func(p, ap int) (string, []string) {
			n := verticalGatewayName(p)
			args := []string{
				"run", "-d", "--name", n,
				// 会话标签(dockerorphans 裸容器清点合同;被杀会话的遗留网关容
				// 器由下一轮竖切清扫按属主证据回收,naslo-6djz)。
				"--label", testutil.StampBareSession(t, root),
				// 宿主 uid:容器以本进程用户写数据(零特权;锁文件/对象属主可
				// 被测试清理,不留 root 属主残留)。
				"-u", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
				"-p", fmt.Sprintf("127.0.0.1:%d:7070", p),
				"-p", fmt.Sprintf("127.0.0.1:%d:7071", ap),
				"-v", gwRoot + ":/data/root",
				"-v", iamDir + ":/data/iam",
				"-e", "ROOT_ACCESS_KEY_ID=" + verticalRootAK,
				"-e", "ROOT_SECRET_ACCESS_KEY=" + verticalRootSK,
			}
			if delay > 0 {
				// 故障注入:argv 全为无空格 token,join 安全(测试内部形状)。
				args = append(args, "--entrypoint", "sh", verticalImage,
					"-c", fmt.Sprintf("sleep %d; exec versitygw %s",
						int(delay.Seconds()), strings.Join(gwArgs, " ")))
			} else {
				args = append(args, verticalImage)
				args = append(args, gwArgs...)
			}
			return n, args
		})
	gw := &verticalGateway{
		name:     name,
		base:     fmt.Sprintf("http://127.0.0.1:%d", port),
		adminURL: fmt.Sprintf("http://127.0.0.1:%d", adminPort),
		port:     port, root: gwRoot, shareDir: share, plan: in,
	}
	// 就绪等待:判据 = 两个面各自以「腿真正使用的路径」拿到应用层证据。
	// 实机钉死(naslo-wsh3,宿主 3/3 确定性复现):127.0.0.1 发布端口由
	// docker-proxy 持有(ss -ltn 可见),容器进程绑定监听之前 proxy 就
	// 接受连接——宿主侧裸 TCP 拨号成功时容器内可能尚无任何监听者(容器
	// 进程启动即崩的装置下拨号同样成功),随后 admin 腿在容器内拨
	// 127.0.0.1:7071 得 connection refused(UJ71 实红同文)。故:
	//   S3 面:GET /health 经映射端口拿到一次完整 HTTP 应答(数据面腿
	//     走的就是这条 proxy→容器监听者链路,应用层应答证明全链在服务)。
	//   admin 面:与 admin CLI 腿同一 exec 形状的 list-users 退出 0(腿
	//     拨容器内 127.0.0.1:7071,不经映射;只读,无副作用)。
	// 无固定等待;每轮判据可判定,不是放宽断言而是消除竞态。
	deadline := time.Now().Add(30 * time.Second)
	for {
		if httpAnswers(gw.base) {
			if code, _ := runVersitygwAdmin(name, "list-users"); code == 0 {
				return gw
			}
		}
		if time.Now().After(deadline) {
			// 超时取证:容器状态/端口映射/容器日志(naslo-wsh3 纪律:
			// 失败时保留可回查的进程与监听证据)。
			ps, _ := exec.Command("docker", "ps", "-a", "--filter", "name="+name,
				"--format", "{{.Names}} {{.Status}} {{.Ports}}").CombinedOutput()
			logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
			t.Fatalf("gateway did not answer within the readiness window: ps=%s logs=%s",
				bytes.TrimSpace(ps), bytes.TrimSpace(logs))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// httpAnswers 报告映射端点上的一次完整 HTTP 应答:经 docker-proxy 到容
// 器内监听者的整条链路有任何 HTTP 状态行返回才算 true(裸 TCP 只到
// proxy,proxy 在应用监听前就接受连接)。
func httpAnswers(base string) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(base + "/health")
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return true
}

// runVersitygwAdmin 在网关容器内跑一条 versitygw admin 子命令,返回退出
// 码与合并输出——readiness 探针与 admin CLI 腿共用同一 exec 形状:就绪
// 判据与被判定的腿必须是同一条路径(naslo-wsh3:宿主侧映射端口的 TCP
// 拨号不经过容器内 admin 面,不构成它的就绪证据)。
func runVersitygwAdmin(name string, args ...string) (int, string) {
	full := []string{"exec", "-e",
		"ADMIN_ENDPOINT_URL=http://127.0.0.1:7071",
		"-e", "ADMIN_ACCESS_KEY_ID=" + verticalRootAK,
		"-e", "ADMIN_SECRET_ACCESS_KEY=" + verticalRootSK,
		name, "versitygw", "admin",
	}
	full = append(full, args...)
	cmd := exec.Command("docker", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return code, strings.TrimSpace(stdout.String() + stderr.String())
}

// versitygwInContainer 在网关容器内跑一条 versitygw 子命令(admin CLI 形状)
// ——admin 凭据经容器 env,新用户 secret 是容器内 argv(工具事实,生产
// 边界见 doc.go;测试容器是一次性隔离面)。
func versitygwInContainer(t *testing.T, gw *verticalGateway, args ...string) (int, string) {
	t.Helper()
	return runVersitygwAdmin(gw.name, args...)
}

// awsLeg 跑一条 aws-cli 真客户端腿,返回 exit code 与 stderr(逐字)。
func awsLeg(t *testing.T, gw *verticalGateway, ak, sk string, awsArgs ...string) (int, string) {
	t.Helper()
	full := []string{
		"run", "--rm", "--network", "host",
		"-e", "AWS_ACCESS_KEY_ID=" + ak,
		"-e", "AWS_SECRET_ACCESS_KEY=" + sk,
		"-e", "AWS_DEFAULT_REGION=us-east-1",
		"-e", "AWS_EC2_METADATA_DISABLED=true",
		"-v", gw.root + ":/w",
		awsCliImage,
		"--endpoint-url", gw.base,
		"--no-paginate",
	}
	full = append(full, awsArgs...)
	cmd := exec.Command("docker", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return code, strings.TrimSpace(stderr.String())
}

func TestVerticalRealGatewayDataPlane(t *testing.T) {
	dockerAvailable(t)
	gw := startVerticalGateway(t)
	ctx := context.Background()

	// ── 主体供给:admin CLI 建一个 access key 用户(实机接口;凭据走
	// 容器 env)。角色 user 默认全拒(实机钉死)。
	code, out := versitygwInContainer(t, gw, "create-user",
		"--access", verticalUserAK, "--secret", verticalUserSK,
		"--role", "user", "--user-id", "1000", "--group-id", "1000")
	if code != 0 {
		t.Fatalf("admin create-user: exit=%d out=%s", code, out)
	}

	// ── 生产协议面:SigV4 客户端过真网关 ─────────────────────────────
	client := NewClient(gw.base, verticalRootAK, verticalRootSK, "us-east-1", false)
	if err := client.Health(ctx, "/health"); err != nil {
		t.Fatalf("health leg: %v", err)
	}
	buckets, err := client.ListBuckets(ctx)
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}
	// 实机形状:根下每个子目录都是一个 bucket(sf-media 直挂目录、
	// real-dir、link-bucket 符号链接)——三个名字,排序字节序。
	var names []string
	for _, b := range buckets {
		names = append(names, b.Name)
	}
	if strings.Join(names, ",") != "link-bucket,media,real-dir" {
		t.Fatalf("ListBuckets = %v, want [link-bucket media real-dir](root child + inside-root symlink are buckets; the external tree is observed, not invented)", names)
	}

	// 错误腿(生产客户端):错凭据 = SignatureDoesNotMatch(实机钉死)。
	bad := NewClient(gw.base, verticalRootAK, "wrong-secret-0000000000000000", "us-east-1", false)
	if _, err := bad.ListBuckets(ctx); err == nil {
		t.Fatal("wrong secret must fail")
	} else {
		var s3err *S3Error
		if !asS3Error(err, &s3err) || s3err.Code != "SignatureDoesNotMatch" {
			t.Fatalf("wrong secret must answer SignatureDoesNotMatch, got %v", err)
		}
	}
	// 缺席 bucket = 404(实机 HeadBucket 404)。
	if err := client.HeadBucket(ctx, "no-such-bucket"); err == nil {
		t.Fatal("missing bucket must fail")
	} else {
		var s3err *S3Error
		if !asS3Error(err, &s3err) || s3err.Status != 404 {
			t.Fatalf("missing bucket must answer 404, got %v", err)
		}
	}

	// ── 外部 POSIX 写可见(§5.3):绕过 S3 直接落盘的文件,S3 面可读 ──
	seed := "hello naslo s3 vertical\n"
	if err := os.WriteFile(filepath.Join(gw.shareDir, "seed-external.txt"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	// ── 授权收敛(生产)→ 活体策略字节比对(生产观察)────────────────
	if err := ApplyAuthorization(ctx, client, gw.plan); err != nil {
		t.Fatalf("apply authorization: %v", err)
	}
	art, err := Render(gw.plan)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	live := &liveFace{alive: true, body: art.Body, digest: art.Digest, base: gw.base, health: "/health"}
	obs, err := Observe(ctx, client, live, gw.plan, ProbeCredentials{
		AccessKey: verticalRootAK, SecretKey: verticalRootSK,
	})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Availability != "Available" || obs.Face.Outcome != FaceServed {
		t.Fatalf("the live gateway must observe Available/Served, got %+v", obs)
	}
	for _, p := range obs.Face.Probes {
		if p.Bucket == "media" && p.PolicyMatch != PolicyEqual {
			t.Fatalf("media policy must equal the plan bytes, got %+v", p)
		}
		if p.Bucket == "link-bucket" && p.PolicyMatch != PolicyAbsentDeclared {
			t.Fatalf("link-bucket must carry the declared absence, got %+v", p)
		}
	}

	// ── aws-cli 真客户端数据面(exit code + stderr 逐字)──────────────
	// put(根用户;经 link-bucket 符号链接 bucket)。
	code, stderr := awsLeg(t, gw, verticalRootAK, verticalRootSK,
		"s3api", "put-object", "--bucket", "link-bucket", "--key", "docs/hello.txt", "--body", "/w/media/seed-external.txt")
	if code != 0 {
		t.Fatalf("aws put-object: exit=%d stderr=%s", code, stderr)
	}

	// get + 内容读回比对(写后必观察)。
	code, stderr = awsLeg(t, gw, verticalRootAK, verticalRootSK,
		"s3api", "get-object", "--bucket", "link-bucket", "--key", "docs/hello.txt", "/w/seed-readback.txt")
	if code != 0 {
		t.Fatalf("aws get-object: exit=%d stderr=%s", code, stderr)
	}
	got, err := os.ReadFile(filepath.Join(gw.root, "seed-readback.txt"))
	if err != nil || string(got) != seed {
		t.Fatalf("read-back drifted: %v %q", err, got)
	}

	// list。
	code, stderr = awsLeg(t, gw, verticalRootAK, verticalRootSK,
		"s3api", "list-objects-v2", "--bucket", "link-bucket")
	if code != 0 {
		t.Fatalf("aws list-objects-v2: exit=%d stderr=%s", code, stderr)
	}

	// 错误腿 1:未知 key → NoSuchKey(实机逐字)。
	code, stderr = awsLeg(t, gw, verticalRootAK, verticalRootSK,
		"s3api", "get-object", "--bucket", "link-bucket", "--key", "no/such-key", "/w/out.bin")
	if code != 254 {
		t.Fatalf("missing key: exit=%d, want 254 (stderr=%s)", code, stderr)
	}
	wantErr := `aws: [ERROR]: An error occurred (NoSuchKey) when calling the GetObject operation: The specified key does not exist.`
	if stderr != wantErr {
		t.Fatalf("missing key stderr drifted:\n got: %s\nwant: %s", stderr, wantErr)
	}

	// 错误腿 2:错凭据 → SignatureDoesNotMatch(实机逐字)。
	code, stderr = awsLeg(t, gw, verticalRootAK, "wrong-secret-0000000000000000",
		"s3api", "list-buckets")
	if code != 254 {
		t.Fatalf("wrong secret: exit=%d, want 254 (stderr=%s)", code, stderr)
	}
	wantErr = `aws: [ERROR]: An error occurred (SignatureDoesNotMatch) when calling the ListBuckets operation: The request signature we calculated does not match the signature you provided. Check your key and signing method.`
	if stderr != wantErr {
		t.Fatalf("wrong secret stderr drifted:\n got: %s\nwant: %s", stderr, wantErr)
	}

	// 错误腿 3:缺席 bucket head → 404(实机逐字)。
	code, stderr = awsLeg(t, gw, verticalRootAK, verticalRootSK,
		"s3api", "head-bucket", "--bucket", "no-such-bucket")
	if code != 254 {
		t.Fatalf("missing bucket: exit=%d, want 254 (stderr=%s)", code, stderr)
	}
	wantErr = `aws: [ERROR]: An error occurred (404) when calling the HeadBucket operation: Not Found`
	if stderr != wantErr {
		t.Fatalf("missing bucket stderr drifted:\n got: %s\nwant: %s", stderr, wantErr)
	}

	// ── 权限语义(真客户端):ro 集实时强制(实机钉死形状)────────────
	// ro 主体读外部 POSIX 写入的对象(policy GetObject 授予;§5.3 外部
	// 修改可见性经真客户端复核)。
	code, stderr = awsLeg(t, gw, verticalUserAK, verticalUserSK,
		"s3api", "get-object", "--bucket", "media", "--key", "seed-external.txt", "/w/out-roe.bin")
	if code != 0 {
		t.Fatalf("ro grant get: exit=%d stderr=%s", code, stderr)
	}
	// ro 主体写 → AccessDenied(实机逐字)。
	code, stderr = awsLeg(t, gw, verticalUserAK, verticalUserSK,
		"s3api", "put-object", "--bucket", "media", "--key", "roe.txt", "--body", "/w/media/seed-external.txt")
	if code != 254 {
		t.Fatalf("ro grant put: exit=%d, want 254 (stderr=%s)", code, stderr)
	}
	wantErr = `aws: [ERROR]: An error occurred (AccessDenied) when calling the PutObject operation: Access Denied.`
	if stderr != wantErr {
		t.Fatalf("ro put stderr drifted:\n got: %s\nwant: %s", stderr, wantErr)
	}

	// delete(root)。
	code, stderr = awsLeg(t, gw, verticalRootAK, verticalRootSK,
		"s3api", "delete-object", "--bucket", "link-bucket", "--key", "docs/hello.txt")
	if code != 0 {
		t.Fatalf("aws delete-object: exit=%d stderr=%s", code, stderr)
	}

	// ── admin CLI 账户面(实机表格形状;账户 = access key 粒度)────────
	code, out = versitygwInContainer(t, gw, "list-users")
	if code != 0 {
		t.Fatalf("admin list-users: exit=%d out=%s", code, out)
	}
	// 实机 v1.8.0 表格逐字(单用户输入 → 定宽列;真机抓取钉死):
	wantTable := "Account           Role  UserID  GroupID  ProjectID\n" +
		"-------           ----  ------  -------  ---------\n" +
		"AKIA01ROETESTKEY  user  1000    1000     0"
	if out != wantTable {
		t.Fatalf("admin list-users table drifted:\n got: %q\nwant: %q", out, wantTable)
	}

	// ── 优雅停机 → 端口 refused(HOST-010 完成证明)──────────────────
	if out, err := exec.Command("docker", "rm", "-f", gw.name).CombinedOutput(); err != nil {
		t.Fatalf("stop gateway: %v: %s", err, bytes.TrimSpace(out))
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", gw.port), time.Second)
		if err != nil {
			if !strings.Contains(err.Error(), "refused") {
				t.Fatalf("post-stop dial = %v, want connection refused", err)
			}
			break // refused = 无监听者(正面负证据)
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("the port still answers after the gateway stopped — the stop is not proven")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestVerticalGatewayReadinessOutlastsStartupGap 把 naslo-wsh3 的修前红
// 钉进仓库(前一次修法 5af7c5a 补宿主侧 admin 端口拨号即被本红证伪)。
// 受控 3s 启动间隙下:127.0.0.1 发布端口由 docker-proxy 持有,宿主侧裸
// TCP 拨号在间隙内即通过(容器进程崩溃的装置下同样通过);随后 admin
// create-user 在容器内拨 127.0.0.1:7071 → connection refused(修前红,
// 宿主 3/3 确定性复现,UJ71 实红同文)。修后判据(S3 面 /health 完整
// HTTP 应答 + admin 面 list-users 退出 0)必须等到间隙闭合才就绪——
// readiness 一过 create-user 立即绿。
func TestVerticalGatewayReadinessOutlastsStartupGap(t *testing.T) {
	dockerAvailable(t)
	gw := startVerticalGatewayWithDelay(t, 3*time.Second)
	code, out := versitygwInContainer(t, gw, "create-user",
		"--access", verticalUserAK, "--secret", verticalUserSK,
		"--role", "user", "--user-id", "1000", "--group-id", "1000")
	if code != 0 {
		t.Fatalf("admin create-user right after readiness under an injected startup gap: exit=%d out=%s "+
			"(the readiness predicate passed while the gateway listeners were still down)", code, out)
	}
}
