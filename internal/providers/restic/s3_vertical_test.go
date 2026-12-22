package restic

// S3 目标的协议级真实验证(naslo-dpt.5):单容器 S3 协议服务(随机凭
// 据、随机宿主端口、用后即清)+ 真实 restic 二进制的完整竖切——
// init → backup → tag 重读/清单重推导/digest 锚定(verify)→ check →
// 恢复抽样(--include 单文件逐字节比对)→ 整恢复逐字节比对;外加
// 不可达端点的 typed 如实失败(能力门控:网络不可达是观察到的失败,
// 不降级硬跑)。
//
// 服务器镜像优先 minio/minio,回落 ghcr.io/versity/versitygw(两者都是
// 真 S3 协议实现;versitygw 同时是 feature-provider-matrix 的 S3 网关
// P0 候选)。只使用本机已缓存的镜像——拉不到镜像的环境诚实 skip,不
// 伪造协议验证。restic S3 语法已用真二进制钉死(s3.go 文件头)。

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/testutil"
)

const s3VerticalTag = "naslo:point:pt-s3-vertical"

// s3Server is one disposable S3 protocol server the test started.
type s3Server struct {
	session       S3Session // Endpoint carries 127.0.0.1:<hostPort>
	bucket        string
	containerName string
}

// s3EndpointBindAttempts bounds the retry over dockerd's auto host-port
// allocation. The race is real and reproduced (naslo-awi1 修前红): dockerd
// picks the host port for `-p 127.0.0.1:0:9000` from the shared ephemeral
// pool sequentially, but programs the bind only at container start — a
// concurrent binder (any sibling vertical's freePort→docker -p window, or
// a loopback ephemeral endpoint of another test's live connection) takes
// the picked port first and `docker run` dies with exit 125 "failed to
// bind host port …: address already in use". That face is transient
// (取瞬态与确定性失败之分:the port pool self-heals, the next allocation
// pointer has advanced) — each retry re-rolls a fresh auto port; every
// other docker run failure stays an immediate honest fatal, and a failed
// attempt's leftover container is reclaimed so instances never leak.
const s3EndpointBindAttempts = 5

func isPortContention(out []byte) bool {
	s := string(out)
	return strings.Contains(s, "address already in use") ||
		strings.Contains(s, "port is already allocated")
}

// s3VerticalContainerName 生成竖切 S3 服务容器的名字(写手单点,词形
// naslo-restic-s3-vt-<nano>-<8hex>):nano 段保跨进程唯一,hex 段保进程
// 内重试腿唯一。词形与 testutil 裸容器清点读面的等价由
// TestS3VerticalContainerNameInSweepNamespace 钉死(镜像+钉测;漂移即
// 红,naslo-6djz)。
func s3VerticalContainerName(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("naslo-restic-s3-vt-%d-%s", time.Now().UnixNano(), randomHex(t, 4))
}

// TestS3VerticalContainerNameInSweepNamespace 钉死写手↔清点读面等价:
// 本面写手词形必须落进 dockerorphans 裸容器清点读面(死属主遗留才可回
// 收),越界词形必须被拒(宽 match 禁止)。纯单元,无 docker 前提。
func TestS3VerticalContainerNameInSweepNamespace(t *testing.T) {
	name := s3VerticalContainerName(t)
	if !testutil.BareSweepCovers(name) {
		t.Fatalf("s3 vertical container name %q outside the orphan sweep read face (writer/reader drift, naslo-6djz)", name)
	}
	for _, off := range []string{
		"naslo-restic-s3-vt-x-01234567",     // nano 段非数字
		"naslo-restic-s3-vt-123-0123456",    // hex 尾段短一位
		"naslo-restic-s3-vtx-123-01234567",  // 家族 literal 挂靠
		"mynaslo-restic-s3-vt-123-01234567", // 前缀挂靠
	} {
		if testutil.BareSweepCovers(off) {
			t.Fatalf("sweep read face wrongly admits %q (wide match forbidden)", off)
		}
	}
}

// 已知负载敏感形登记(naslo-59aq,2026-10-19 受控归因):全量套件高负载下
// 本测 init 腿出现过「Connection closed by foreign host」红(单跑稳定绿)。
// 词形来源实机钉死:`client.BucketExists: ... Connection closed by foreign
// host .... Retry again.` = restic 0.19.1 s3 backend 的 errors.Wrap 词 +
// minio-go v7.1.0 Client.do 对 url.Error 内含 EOF 的统一改写——是「对端在
// 首个 S3 请求(BucketExists HEAD/location GET)中途关闭连接」的专属词形,
// 不是 restic 客户端超时。机制边界(注入实证):对测试自起容器钉 CFS CPU
// 配额 0.05→0.001(0.1% 单核)梯度全绿——纯资源饿载只拉伸时延,不出此形、
// 不触 ClassInit 预算(档 naslo-59aq-cpu-quota-*-green.log);在途请求点
// 中断供给链路(docker kill 测试自起容器,中继随断)→ 2.0s 逐字复红同腿
// 同形(档 naslo-59aq-supplychain-interruption-red.log);只停滞不中断则
// 由 ClassInit 预算 typed EXEC_TIMEOUT 收口(与下方不可达端点钉面同律)。
// 裁决:该红形归宿主供给链路在途中断类(环境),非 versitygw 服务端行为、
// 非产品契约缺口、非测试竞速;容器侧资源界(cgroup 配额/保留)覆盖不到
// 宿主中继进程,不为罕见环境红重构供给面(host 网络会重引 awi1 bind 竞速)。
// 协议:全量可疑红 → 本测单跑 `-count=1` 复验,单跑绿按环境死亡归档;
// 禁以放大 timeout 处置。

// startS3Server starts ONE containerized S3 protocol server with random
// credentials on a random host port and pre-creates the bucket (restic
// never creates buckets — the provision responsibility is the caller's,
// 真二进制钉死). Cleanup removes the container; the data dir is a
// t.TempDir child (removed by the test harness). 容器携带会话标签
// (testutil.StampBareSession,词形 naslo-restic-s3-vt-*,与 dockerorphans
// 裸容器清点读面同源;被杀会话的遗留容器由下一轮竖切清扫回收,naslo-6djz)。
func startS3Server(t *testing.T) s3Server {
	t.Helper()
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker not available; the S3 protocol vertical needs a real S3 service container")
	}
	if out, err := exec.Command(docker, "info", "--format", "ok").CombinedOutput(); err != nil {
		t.Skipf("docker daemon unavailable (%s: %v); the S3 protocol vertical needs a running daemon", strings.TrimSpace(string(out)), err)
	}
	testutil.ReapOrphanStacks(t, docker)
	const (
		protoPort = "9000" // every supported image serves the S3 API here
		user      = "root"
	)
	type imageSpec struct {
		image string
		args  func(dataDir, bucket string) []string
	}
	specs := []imageSpec{
		// minio: creds via env; buckets are top-level dirs of the volume.
		{image: "minio/minio:latest", args: func(dataDir, _ string) []string {
			return nil // handled separately (env-driven)
		}},
		// versitygw: creds via flags; buckets are top-level dirs of the
		// posix root.
		{image: "ghcr.io/versity/versitygw:latest", args: func(_, _ string) []string {
			return nil // handled separately (flag-driven)
		}},
	}
	var chosen *imageSpec
	for i := range specs {
		if err := exec.Command(docker, "image", "inspect", specs[i].image).Run(); err == nil {
			chosen = &specs[i]
			break
		}
	}
	if chosen == nil {
		t.Skip("no S3 server image cached locally (minio/minio, ghcr.io/versity/versitygw); " +
			"the registry is unreachable in this environment — the protocol vertical skips instead of faking it")
	}

	ak := "naslovt" + randomHex(t, 8)
	sk := randomHex(t, 24)
	sessionRoot := t.TempDir()
	dataDir := filepath.Join(sessionRoot, "data")
	if err := exec.Command("mkdir", "-p", dataDir).Run(); err != nil {
		t.Fatal(err)
	}
	// The server writes repository bytes into the mounted dir; run the
	// container as THIS user so cleanup never leaves root-owned
	// leftovers (用后即清 covers the bytes too, not only the container).
	if err := os.Chmod(dataDir, 0o777); err != nil {
		t.Fatal(err)
	}
	bucket := "naslo-vt-" + randomHex(t, 4)
	if err := exec.Command("mkdir", "-p", filepath.Join(dataDir, bucket)).Run(); err != nil {
		t.Fatal(err)
	}

	name := s3VerticalContainerName(t)
	runArgs := []string{"run", "-d", "--name", name,
		"--label", testutil.StampBareSession(t, sessionRoot),
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-p", "127.0.0.1:0:" + protoPort,
		"-v", dataDir + ":/data"}
	var serverArgs []string
	switch chosen.image {
	case "minio/minio:latest":
		runArgs = append(runArgs,
			"-e", "MINIO_ROOT_USER="+ak, "-e", "MINIO_ROOT_PASSWORD="+sk)
		serverArgs = []string{"server", "/data"}
	default: // versitygw
		// --keep-alive is REQUIRED: the default (off) closes the
		// connection after every response, which races restic's pool with
		// "server closed idle connection" (deterministic mechanism, 真
		// 二进制钉死 2026-10-06 — the full-suite run went red once before
		// this was pinned). MinIO keeps alive by default; the flag is the
		// versitygw face of the same server semantics.
		serverArgs = []string{"--keep-alive", "--access", ak, "--secret", sk, "--port", ":" + protoPort, "posix", "/data"}
	}
	runArgs = append(runArgs, chosen.image)
	runArgs = append(runArgs, serverArgs...)
	var out []byte
	for attempt := 0; attempt < s3EndpointBindAttempts; attempt++ {
		out, err = exec.Command(docker, runArgs...).CombinedOutput()
		if err == nil {
			break
		}
		// A failed run can still have created the container (the bind
		// fires after create) — reclaim it so neither this retry nor the
		// host inherits an instance leftover (用后即清 covers the failed
		// attempts too).
		_ = exec.Command(docker, "rm", "-f", name).Run()
		if !isPortContention(out) {
			break // deterministic failure — retrying would only mask it
		}
	}
	if err != nil {
		t.Fatalf("start the S3 server container: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	t.Cleanup(func() {
		_ = exec.Command(docker, "rm", "-f", name).Run()
	})

	// Discover the random host port and wait for the protocol face.
	port, err := portOf(t, docker, name, protoPort, user)
	if err != nil {
		t.Fatalf("discover the S3 server host port: %v", err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		conn, derr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), time.Second)
		if derr == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			logs, _ := exec.Command(docker, "logs", name).CombinedOutput()
			t.Fatalf("the S3 server never opened its protocol port: %v (logs: %s)", derr, strings.TrimSpace(string(logs)))
		}
		time.Sleep(300 * time.Millisecond)
	}
	return s3Server{
		session: S3Session{
			Endpoint:  net.JoinHostPort("127.0.0.1", port),
			Bucket:    bucket,
			AccessKey: ak,
			SecretKey: sk,
			UseTLS:    false, // the plaintext endpoint MUST compose the explicit http:// form
		},
		bucket:        bucket,
		containerName: name,
	}
}

// portOf reads the container's random host port mapping.
func portOf(t *testing.T, docker, name, protoPort, user string) (string, error) {
	t.Helper()
	out, err := exec.Command(docker, "port", name, protoPort, user).Output()
	if err != nil {
		// Some docker versions drop the user argument's necessity.
		if out, err = exec.Command(docker, "port", name, protoPort).Output(); err != nil {
			return "", err
		}
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	// "127.0.0.1:54321" or "0.0.0.0:54321"
	_, port, ok := strings.Cut(line, ":")
	if !ok || port == "" {
		return "", fmt.Errorf("unparsable docker port output %q", string(out))
	}
	return port, nil
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	const digits = "0123456789abcdef"
	out := make([]byte, 2*n)
	for i, v := range b {
		out[2*i] = digits[v>>4]
		out[2*i+1] = digits[v&0x0f]
	}
	return string(out)
}

// TestResticS3VerticalRealBinary: the §8.1 acceptance legs over a REAL S3
// object-storage target — every fact is READ BACK (the tag re-list, the
// inventory, the repository config, the restored bytes), never an engine
// receipt (写后必观察/no-false-completion).
func TestResticS3VerticalRealBinary(t *testing.T) {
	needRestic(t)
	srv := startS3Server(t)
	s := srv.session
	if err := s.Validate(); err != nil {
		t.Fatalf("session validate: %v", err)
	}
	dir := t.TempDir()
	r, err := New(Config{
		Location: s.Location(), // s3:http://127.0.0.1:<port>/<bucket>
		Password: "naslo-s3-vertical-password",
		CacheDir: filepath.Join(dir, "cache"),
		S3:       &s,
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	ctx := t.Context()

	// 资格腿:the real binary must answer the certified series.
	if _, err := r.LockVersion(ctx); err != nil {
		t.Fatalf("lock version: %v", err)
	}

	// init: the receipt is the repository identity READ BACK through the
	// object store.
	initReceipt, err := r.Init(ctx)
	if err != nil {
		logs, _ := exec.Command("docker", "logs", srv.containerName).CombinedOutput()
		t.Fatalf("init: %v (S3 server logs: %s)", err, strings.TrimSpace(string(logs)))
	}
	if !hexID.MatchString(initReceipt.RepositoryID) {
		t.Fatalf("repository id %q is not a full 64-hex id", initReceipt.RepositoryID)
	}
	// The repository config is REALLY in the bucket (写后必观察 — the
	// second session re-observes it through the same object store).
	cfg, err := r.Config(ctx)
	if err != nil || cfg.ID != initReceipt.RepositoryID {
		t.Fatalf("config read-back: %+v, %v", cfg, err)
	}
	if _, err := r.Init(ctx); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("second init must be ALREADY_EXISTS, got %v", err)
	}

	// The dataset: one random-binary file so the restore proof is byte
	// discipline, not coincidence.
	srcDir := filepath.Join(dir, "src")
	files := map[string][]byte{
		"a.txt":     []byte("naslo s3 vertical top-level file\n"),
		"sub/b.txt": []byte("naslo s3 vertical subtree file b\n"),
	}
	randomBinary := make([]byte, 4096)
	if _, err := rand.Read(randomBinary); err != nil {
		t.Fatal(err)
	}
	files["sub/data.bin"] = randomBinary
	for rel, content := range files {
		p := filepath.Join(srcDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// backup: the receipt must carry a snapshot id (no invented facts).
	receipt, err := r.Backup(ctx, srcDir, []string{s3VerticalTag})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	snapID, err := receipt.SnapshotIDResolved()
	if err != nil {
		t.Fatalf("backup receipt: %v", err)
	}
	if receipt.TotalFilesProcessed != 3 {
		t.Fatalf("backup receipt processed %d files, want 3", receipt.TotalFilesProcessed)
	}

	// verify 腿:tag 重读唯一 + 清单重推导 + digest 锚定,然后 Readback
	// 复验(immutable snapshot 同 digest);篡改锚点必须 typed 拒绝。
	snaps, err := r.Snapshots(ctx, []string{s3VerticalTag})
	if err != nil {
		t.Fatalf("tag read-back: %v", err)
	}
	snap, err := SelectSnapshotByTag(snaps, s3VerticalTag, snapID)
	if err != nil {
		t.Fatalf("tag selection: %v", err)
	}
	entries, err := r.Ls(ctx, snapID)
	if err != nil {
		t.Fatalf("ls read-back: %v", err)
	}
	m, err := DeriveManifest(snap.Paths[0], entries)
	if err != nil {
		t.Fatalf("manifest derivation: %v", err)
	}
	anchor := m.Digest()
	verified, err := r.Readback(ctx, s3VerticalTag, snapID, anchor)
	if err != nil {
		t.Fatalf("readback verification: %v", err)
	}
	if verified.Digest() != anchor {
		t.Fatalf("re-derived digest moved: %s vs %s", verified.Digest(), anchor)
	}
	if _, err := r.Readback(ctx, s3VerticalTag, snapID, strings.Repeat("0", 64)); !errs.Is(err, CodeHistoryUnknown) {
		t.Fatalf("digest drift must refuse typed, got %v", err)
	}

	// check 腿(结构+数据,§8.1 验证独立):read the DATA bytes back
	// through the object store.
	check, err := r.Check(ctx, true)
	if err != nil {
		t.Fatalf("check(read-data): %v", err)
	}
	if check.NumErrors != 0 {
		t.Fatalf("check receipt: %+v", check)
	}

	// 恢复抽样:exactly ONE manifest path (--include) through the real
	// restore seam, proven by staged BYTE comparison.
	sampleTarget := filepath.Join(dir, "restore-sample")
	if err := exec.Command("mkdir", "-p", sampleTarget).Run(); err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSuffix(snap.Paths[0], "/")
	if _, err := r.Restore(ctx, snapID, sampleTarget, []string{root + "/sub/data.bin"}); err != nil {
		t.Fatalf("sample restore: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(sampleTarget, strings.TrimPrefix(root, "/"), "sub", "data.bin"))
	if err != nil {
		t.Fatalf("sample restore read-back: %v", err)
	}
	if !bytes.Equal(got, randomBinary) {
		t.Fatal("the sampled restore is not byte-identical to the source")
	}
	// The sample must not leak beyond the decided set.
	if _, err := os.ReadFile(filepath.Join(sampleTarget, strings.TrimPrefix(root, "/"), "a.txt")); err == nil {
		t.Fatal("the sample restore leaked beyond the decided include set")
	}

	// 整恢复:every file round-trips byte-identical at the provider
	// layout (<target>/<source-path-trimmed>/…).
	whole := filepath.Join(dir, "restore-whole")
	if err := exec.Command("mkdir", "-p", whole).Run(); err != nil {
		t.Fatal(err)
	}
	rr, err := r.Restore(ctx, snapID, whole, nil)
	if err != nil {
		t.Fatalf("whole restore: %v", err)
	}
	if rr.TotalFiles < 3 {
		t.Fatalf("restore receipt totals: %+v", rr)
	}
	for rel, content := range files {
		got, err := os.ReadFile(filepath.Join(whole, strings.TrimPrefix(snap.Paths[0], "/"), filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("restore of %s: %v", rel, err)
		}
		if !bytes.Equal(got, content) {
			t.Fatalf("restore of %s is not byte-identical", rel)
		}
	}
}

// TestResticS3UnreachableEndpointIsTypedHonest: an object store that
// cannot be reached is an OBSERVED failure surfacing the engine's own
// stderr (connection refused) — never a fabricated success, never a
// degraded run (能力门控:typed 如实,不降级硬跑). The engine retries
// internally; the class budget bounds the outcome.
func TestResticS3UnreachableEndpointIsTypedHonest(t *testing.T) {
	needRestic(t)
	dead := S3Session{
		Endpoint:  "127.0.0.1:1", // nothing listens here
		Bucket:    "naslo-dead-bkt",
		AccessKey: "naslo-dead-key",
		SecretKey: "naslo-dead-secret",
		UseTLS:    false,
	}
	r, err := New(Config{
		Location: dead.Location(),
		Password: "naslo-s3-vertical-password",
		S3:       &dead,
	})
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	_, err = r.Snapshots(ctx, nil)
	if err == nil {
		t.Fatal("a snapshot read against an unreachable object store must fail, never read back empty-as-success")
	}
	// Two honest typed faces exist, both pinned (2026-10-06 S3 竖切):
	//   - an observed exit carrying the engine's own dial failure
	//     (restic's retry backoff completes inside the class budget); or
	//   - the cancel-safe class budget fires first → the typed
	//     EXEC_TIMEOUT kill ("no side effects to reconcile").
	// Wider class budgets are NOT a test affordance (不得扩大 timeout
	// 掩盖): whichever typed face lands proves the same discipline —
	// unreachability is never folded into a fabricated success.
	if exit, ok := AsExitError(err); ok {
		if !strings.Contains(exit.Stderr, "connection refused") && !strings.Contains(exit.Stderr, "dial tcp") {
			t.Fatalf("the engine's own connection failure must surface, got: %s", exit.Stderr)
		}
		return
	}
	if !errs.Is(err, executil.CodeTimeout) && !errs.Is(err, executil.CodeCancelled) {
		t.Fatalf("unreachability must surface as an observed exit or the typed class-budget kill, got %v", err)
	}
}

// TestResticS3MissingCredentialsRefusedPreSpawn: the missing-credential
// seam is refused before ANY spawn (the New gate — the real binary is
// never asked to fail on absent AWS env).
func TestResticS3MissingCredentialsRefusedPreSpawn(t *testing.T) {
	needRestic(t)
	loc := "s3:http://127.0.0.1:1/naslo-bkt"
	if _, err := New(Config{Location: loc, Password: "pw"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("missing S3 seam must refuse typed pre-spawn, got %v", err)
	}
	if _, ok := executil.Lookup(ClassBackup); !ok {
		t.Fatal("backup class must be registered (the real-binary posture)")
	}
}
