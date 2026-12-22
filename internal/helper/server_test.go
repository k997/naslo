package helper

// wire golden 回归（privilege.md §3，adminport/executor 负例表形态）：
// 每条向量都是写进真实服务端 socket 的裸帧——不做任何客户端平滑——
// 逐一钉死严格解析器拒绝什么、放行什么；拒绝体断言到 decision。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeRunner 记录收到的 spawn 计划并回放脚本化结果。
type fakeRunner struct {
	mu    sync.Mutex
	plans []SpawnPlan
	inv   Invocation
	err   error
}

func (f *fakeRunner) Run(_ context.Context, plan SpawnPlan) (Invocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.plans = append(f.plans, plan)
	return f.inv, f.err
}

func (f *fakeRunner) recorded() []SpawnPlan {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SpawnPlan(nil), f.plans...)
}

// fakeTool 在临时目录造一个"可执行文件"——helper 测试不真执行它
// （runner 是假的），resolveTool 只需要 stat 到常规可执行文件。
func fakeTool(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake tool: %v", err)
	}
	return path
}

// testEnv 汇集一套缺省测试环境：假工具、受限写根、假 runner 与审计行
// 收集器（naslo-ykml 缝的测试落点）。
type testEnv struct {
	Dir     string
	Runner  *fakeRunner
	Tools   string
	Library string // 受限写根

	auditMu    sync.Mutex
	auditLines []string
}

// audit 实现 ServerConfig.Audit 缝：逐行收集。
func (env *testEnv) audit(line string) {
	env.auditMu.Lock()
	defer env.auditMu.Unlock()
	env.auditLines = append(env.auditLines, line)
}

// auditLog 返回已收集审计行的快照。
func (env *testEnv) auditLog() []string {
	env.auditMu.Lock()
	defer env.auditMu.Unlock()
	return append([]string(nil), env.auditLines...)
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	env := &testEnv{Dir: dir, Runner: &fakeRunner{}, Tools: filepath.Join(dir, "tools")}
	if err := os.MkdirAll(env.Tools, 0o755); err != nil {
		t.Fatalf("mkdir tools: %v", err)
	}
	env.Library = filepath.Join(dir, "library")
	if err := os.MkdirAll(env.Library, 0o755); err != nil {
		t.Fatalf("mkdir library: %v", err)
	}
	return env
}

// registry 装配满配注册表（mount 双动作 + file.write）。
func (env *testEnv) registry(t *testing.T) *Registry {
	t.Helper()
	r := NewRegistry()
	if _, err := r.RegisterMountFamily(MountTools{
		MountTool:  fakeTool(t, env.Tools, "mount"),
		UmountTool: fakeTool(t, env.Tools, "umount"),
		// env.Dir 进管理根:本夹具的 mount.add 目标都在临时目录下
		// (围栏是纯词形判定,词法收编即真实测试形态)。
		ManagedRoots: []string{"/srv/spaces", env.Dir},
	}); err != nil {
		t.Fatalf("register mount family: %v", err)
	}
	if _, err := r.RegisterFileWriteFamily([]string{env.Library}); err != nil {
		t.Fatalf("register file write family: %v", err)
	}
	return r
}

// newTestServer 以缺省环境起一个真服务端；mutate 可改配置。
func newTestServer(t *testing.T, mutate func(*ServerConfig)) (*Server, *testEnv) {
	t.Helper()
	env := newTestEnv(t)
	cfg := ServerConfig{
		SocketPath: filepath.Join(env.Dir, "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   env.registry(t),
		Runner:     env.Runner,
		Audit:      env.audit,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	srv, err := Serve(cfg)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, env
}

// dialRaw 打开一条不做任何平滑的裸连接。
func dialRaw(t *testing.T, srv *Server) net.Conn {
	t.Helper()
	conn, err := net.Dial("unix", srv.SocketPath())
	if err != nil {
		t.Fatalf("dial raw: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// rawFrame 写一个裸长度前缀帧。
func rawFrame(t *testing.T, conn net.Conn, body string) {
	t.Helper()
	buf := make([]byte, 4+len(body))
	buf[0], buf[1], buf[2], buf[3] = 0, 0, byte(len(body)>>8), byte(len(body))
	copy(buf[4:], body)
	if _, err := conn.Write(buf); err != nil {
		t.Fatalf("write raw frame: %v", err)
	}
}

// rawFrameToleratingClose 写裸帧但容忍 EPIPE:身份门在 accept 时拒绝——
// 服务端写完拒绝帧即关连接,客户端迟到的首写撞上关闭是 accept-time 门的
// 合法竞态(高负载下必然偶发),断连证据由后续 readResp 的拒绝帧验证。
func rawFrameToleratingClose(t *testing.T, conn net.Conn, body string) {
	t.Helper()
	buf := make([]byte, 4+len(body))
	buf[0], buf[1], buf[2], buf[3] = 0, 0, byte(len(body)>>8), byte(len(body))
	copy(buf[4:], body)
	if _, err := conn.Write(buf); err != nil && !errors.Is(err, syscall.EPIPE) {
		t.Fatalf("write raw frame: %v", err)
	}
}

// rawFrameHeader 只写 4B 长度头（帧级违规向量用）。
func rawFrameHeader(t *testing.T, conn net.Conn, n uint32) {
	t.Helper()
	head := []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	if _, err := conn.Write(head); err != nil {
		t.Fatalf("write frame header: %v", err)
	}
}

// readResp 读一个响应帧；服务端断连（nil, false）时返回零值。
func readResp(t *testing.T, conn net.Conn) ([]byte, bool) {
	t.Helper()
	var head [4]byte
	if _, err := readFull(conn, head[:]); err != nil {
		return nil, false
	}
	n := int(head[0])<<24 | int(head[1])<<16 | int(head[2])<<8 | int(head[3])
	if n == 0 || n > MaxResponseFrameBytes {
		t.Fatalf("response frame length %d out of bounds", n)
	}
	buf := make([]byte, n)
	if _, err := readFull(conn, buf); err != nil {
		return nil, false
	}
	return buf, true
}

// TestRegistryTypesIntrospection 钉 registry.types 内省动词（naslo-98hg）：
// 应答与未知动作拒绝体里的 registered 词表同源（都是 Registry.Types()）；
// 零效应（不进注册表，不在自身集合里）；payload 封闭——非空对象是形状
// 违规，拒绝后断连（与动作 payload 同规）。
func TestRegistryTypesIntrospection(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	cl := NewClient(srv.SocketPath())

	t.Run("client Types answers the sorted registered set", func(t *testing.T) {
		actions, err := cl.Types(context.Background())
		if err != nil {
			t.Fatalf("Types: %v", err)
		}
		want := []string{ActionFileWrite, ActionMount, ActionUmount, ActionMountpointEnsure}
		if !slices.Equal(actions, want) {
			t.Fatalf("types = %v, want %v", actions, want)
		}
		for _, a := range actions {
			if a == ActionRegistryTypes || strings.HasPrefix(a, ActionFormatPrefix) {
				t.Fatalf("types = %v: the introspection verb itself and unregistered families must stay absent", actions)
			}
		}
	})

	t.Run("non-empty-object payload is a shape refusal that disconnects", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"t2","action":"registry.types","payload":{"junk":1}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("expected a refusal frame before the disconnect")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error == nil || resp.Error.Code != errs.CodeSchemaInvalid {
			t.Fatalf("resp = %s, want SCHEMA_INVALID refusal", raw)
		}
		if _, ok := readResp(t, conn); ok {
			t.Fatalf("payload shape violation must disconnect after the refusal")
		}
	})

	t.Run("empty-object payload answers ok with id echoed", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"t3","action":"registry.types","payload":{}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("expected an ok frame")
		}
		resp := decodeWire(t, raw)
		if !resp.OK || resp.ID != "t3" {
			t.Fatalf("resp = %s, want ok with id echoed", raw)
		}
		var result RegistryTypesResult
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			t.Fatalf("result %s is not a RegistryTypesResult: %v", resp.Result, err)
		}
		if !slices.Equal(result.Actions, []string{ActionFileWrite, ActionMount, ActionUmount, ActionMountpointEnsure}) {
			t.Fatalf("actions = %v, want the registered set", result.Actions)
		}
	})
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// decodeWire 把响应帧解进宽松视图（断言用；严格性由 decodeResponse 在
// 客户端侧另行覆盖）。
func decodeWire(t *testing.T, raw []byte) Response {
	t.Helper()
	var resp Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode wire response %s: %v", raw, err)
	}
	return resp
}

// TestWireGoldenVectors：严格解析器的正负例矩阵（裸帧、真 socket）。
func TestWireGoldenVectors(t *testing.T) {
	srv, env := newTestServer(t, nil)
	emptyTarget := filepath.Join(env.Dir, "empty-target")
	if err := os.MkdirAll(emptyTarget, 0o755); err != nil {
		t.Fatalf("mkdir empty target: %v", err)
	}
	validPayload := fmt.Sprintf(`{"source":"/dev/disk/by-id/test-disk","target":%q}`, emptyTarget)
	validRequest := `{"v":1,"id":"g1","action":"mount.add","payload":` + validPayload + `}`
	// mount.add 效应后有 mountinfo 读回腿（naslo-yp2s）：门读表时目标尚未
	// 挂载、效应后已挂载。两相位假表按子测试各自注入（每次成功的
	// mount.add 对表恰读两次：遮蔽门一次、读回一次）；只观察拒绝/失败
	// 终态的子测试不需要注入——真表里没有这些临时路径。
	mountedWorld := func(t *testing.T) {
		t.Helper()
		before := "1 0 254:0 / / rw - btrfs /dev/root rw\n"
		after := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(emptyTarget))
		restoreTableAlternating(t, before, after)
	}

	t.Run("valid mount frame renders argv and answers ok", func(t *testing.T) {
		mountedWorld(t)
		conn := dialRaw(t, srv)
		rawFrame(t, conn, validRequest)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("the server dropped a VALID frame")
		}
		// Golden bytes: the success envelope is part of the wire contract.
		if got, want := string(raw), `{"v":1,"id":"g1","ok":true,"result":{}}`; got != want {
			t.Fatalf("success envelope = %s, want %s", got, want)
		}
		plans := env.Runner.recorded()
		if len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want 1", len(plans))
		}
		if plans[0].Env == nil || len(plans[0].Env) != 0 {
			t.Fatalf("spawn env = %v, want the literal empty environment", plans[0].Env)
		}
		want := []string{"/dev/disk/by-id/test-disk", emptyTarget}
		if fmt.Sprint(plans[0].Args) != fmt.Sprint(want) {
			t.Fatalf("argv = %v, want %v", plans[0].Args, want)
		}
		if plans[0].Timeout != mountFamilyTimeout {
			t.Fatalf("spawn timeout = %v, want the declared family timeout", plans[0].Timeout)
		}
	})

	t.Run("identity gate refuses unlisted uid at accept time", func(t *testing.T) {
		guarded, guardedEnv := newTestServer(t, func(c *ServerConfig) {
			c.AllowUIDs = []int{os.Getuid() + 1} // 任何非本测试 uid 的表
		})
		conn := dialRaw(t, guarded)
		rawFrameToleratingClose(t, conn, validRequest)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("the gate refused without a readable refusal frame")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error == nil || resp.Error.Decision != DecisionIdentityRefused {
			t.Fatalf("gate answer = %s, want an %s refusal", raw, DecisionIdentityRefused)
		}
		if resp.Error.Code != CodeHelperIdentityRefused {
			t.Fatalf("gate code = %s, want %s", resp.Error.Code, CodeHelperIdentityRefused)
		}
		if plans := guardedEnv.Runner.recorded(); len(plans) != 0 {
			t.Fatalf("a refused connection must not reach the registry; runner saw %d plans", len(plans))
		}
	})

	t.Run("unknown action is a typed decision and keeps the connection", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"u1","action":"reboot.system","payload":{}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("unknown action dropped the connection; want a readable typed refusal")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error == nil || resp.Error.Decision != DecisionActionUnknown {
			t.Fatalf("unknown action answer = %s, want %s", raw, DecisionActionUnknown)
		}
		if resp.Error.Code != CodeActionUnknown {
			t.Fatalf("code = %s, want %s", resp.Error.Code, CodeActionUnknown)
		}
		// 决策不是断连：同一条连接继续服务。
		mountedWorld(t)
		rawFrame(t, conn, validRequest)
		if raw, ok := readResp(t, conn); !ok {
			t.Fatalf("connection did not survive a semantic refusal")
		} else if !decodeWire(t, raw).OK {
			t.Fatalf("follow-up valid request failed: %s", raw)
		}
	})

	t.Run("gate refusal carries the stable reason and keeps the connection", func(t *testing.T) {
		contented := filepath.Join(env.Dir, "contented")
		if err := os.MkdirAll(contented, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(contented, "placeholder"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		conn := dialRaw(t, srv)
		rawFrame(t, conn, fmt.Sprintf(`{"v":1,"id":"s1","action":"mount.add","payload":{"source":"/dev/disk/by-id/x","target":%q}}`, contented))
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("gate refusal dropped the connection")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error == nil || resp.Error.Decision != DecisionGateRefused {
			t.Fatalf("gate answer = %s, want %s", raw, DecisionGateRefused)
		}
		if resp.Error.Details["reason"] != ReasonTargetShadowsContent {
			t.Fatalf("reason = %v, want %s", resp.Error.Details["reason"], ReasonTargetShadowsContent)
		}
	})

	t.Run("observed exec failure reports the three facts", func(t *testing.T) {
		failing, failingEnv := newTestServer(t, func(c *ServerConfig) {
			c.Runner = &fakeRunner{inv: Invocation{ExitCode: 32, StderrTail: "mount: bad superblock"}}
		})
		// 目标取本子测试自己的 env(其管理根闭包只收编自己的目录)。
		failTarget := filepath.Join(failingEnv.Dir, "empty-target")
		if err := os.MkdirAll(failTarget, 0o755); err != nil {
			t.Fatalf("mkdir empty target: %v", err)
		}
		conn := dialRaw(t, failing)
		rawFrame(t, conn, `{"v":1,"id":"g1","action":"mount.add","payload":`+
			fmt.Sprintf(`{"source":"/dev/disk/by-id/test-disk","target":%q}}`, failTarget))
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("exec failure dropped the connection")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error == nil || resp.Error.Decision != DecisionInvocationFailed {
			t.Fatalf("exec failure answer = %s, want %s", raw, DecisionInvocationFailed)
		}
		if resp.Error.Details["exitCode"] != "32" || !strings.Contains(resp.Error.Details["stderrTail"], "bad superblock") {
			t.Fatalf("details = %v, want exitCode 32 and the stderr tail", resp.Error.Details)
		}
	})

	t.Run("unknown envelope field refused and disconnects", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"x1","action":"mount.add","payload":{},"extra":true}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("want the readable protocol refusal before the disconnect")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error == nil || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
		if resp.Error.Code != "SCHEMA_INVALID" {
			t.Fatalf("code = %s, want SCHEMA_INVALID", resp.Error.Code)
		}
		if _, ok := readResp(t, conn); ok {
			t.Fatalf("a protocol violation must disconnect")
		}
	})

	t.Run("duplicate envelope key refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"x2","id":"x3","action":"mount.add","payload":{}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("duplicate key dropped the connection without the refusal")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error == nil || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
		if _, ok := readResp(t, conn); ok {
			t.Fatalf("a duplicate key must disconnect")
		}
	})

	t.Run("unknown payload field refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"x4","action":"mount.add","payload":{"source":"/dev/x","target":"/mnt/x","smuggled":1}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("unknown payload field dropped the conn; want the readable refusal")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error == nil || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("duplicate payload key refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"x5","action":"mount.add","payload":{"source":"/dev/x","source":"/dev/y","target":"/mnt/x"}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("duplicate payload key dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("nesting beyond the jsonx depth budget refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"x6","action":"mount.add","payload":{"source":`+
			strings.Repeat("[", 20)+strings.Repeat("]", 20)+`,"target":"/mnt/x"}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("over-deep frame dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("trailing data after the frame value refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, validRequest+`{"v":1}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("trailing data dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("wrong protocol version refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":2,"id":"x7","action":"mount.add","payload":{}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("wrong version dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("missing payload refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"x8","action":"file.write"}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("missing payload dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("zero-length frame refused", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrameHeader(t, conn, 0)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("zero-length frame dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
		if _, ok := readResp(t, conn); ok {
			t.Fatalf("a frame-length violation must disconnect")
		}
	})

	t.Run("oversized frame refused from the header alone", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrameHeader(t, conn, MaxRequestFrameBytes+1)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("oversized frame dropped the conn")
		}
		if resp := decodeWire(t, raw); resp.OK || resp.Error.Decision != DecisionProtocolRefused {
			t.Fatalf("answer = %s, want %s", raw, DecisionProtocolRefused)
		}
	})

	t.Run("clean EOF between frames closes quietly", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, validRequest)
		if _, ok := readResp(t, conn); !ok {
			t.Fatalf("valid frame must answer")
		}
		// 客户端直接关闭：服务端安静收尾，不写任何东西。
		_ = conn.Close()
	})

	t.Run("file.write round trip over the wire", func(t *testing.T) {
		conn := dialRaw(t, srv)
		target := filepath.Join(env.Library, "smb.conf")
		content := "[global]\nserver string = naslo\n"
		body := fmt.Sprintf(`{"v":1,"id":"f1","action":"file.write","payload":{"path":%q,"content":%q,"mode":384}}`,
			target, base64.StdEncoding.EncodeToString([]byte(content)))
		rawFrame(t, conn, body)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("file.write dropped the connection")
		}
		resp := decodeWire(t, raw)
		if !resp.OK {
			t.Fatalf("file.write answered %s", raw)
		}
		var result FileWriteResult
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		if result.Bytes != len(content) || result.Path != target {
			t.Fatalf("result = %+v, want path %q bytes %d", result, target, len(content))
		}
		got, err := os.ReadFile(target)
		if err != nil || string(got) != content {
			t.Fatalf("read-back = %q (%v), want %q", got, err, content)
		}
		fi, err := os.Stat(target)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v (%v), want 0600", fi, err)
		}
	})

	t.Run("spawn failure before exec is a deterministic failure", func(t *testing.T) {
		spawnFail, spawnEnv := newTestServer(t, func(c *ServerConfig) {
			c.Runner = &fakeRunner{err: errors.New("fork/exec: no such file")}
		})
		spawnTarget := filepath.Join(spawnEnv.Dir, "empty-target")
		if err := os.MkdirAll(spawnTarget, 0o755); err != nil {
			t.Fatalf("mkdir empty target: %v", err)
		}
		conn := dialRaw(t, spawnFail)
		rawFrame(t, conn, `{"v":1,"id":"g1","action":"mount.add","payload":`+
			fmt.Sprintf(`{"source":"/dev/disk/by-id/test-disk","target":%q}}`, spawnTarget))
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("spawn failure dropped the connection")
		}
		resp := decodeWire(t, raw)
		if resp.OK || resp.Error.Decision != DecisionInvocationFailed || resp.Error.Details["reason"] != ReasonSpawnFailed {
			t.Fatalf("answer = %s, want %s/%s", raw, DecisionInvocationFailed, ReasonSpawnFailed)
		}
	})
}

// TestAdmitUIDPinsUIDZeroHasNoSpecialStatus：allowlist 判定对 uid 0 无任何
// 特殊地位——表外即拒（默认拒 uid0/显式 allow 的字面语义）。
func TestAdmitUIDPinsUIDZeroHasNoSpecialStatus(t *testing.T) {
	if admitUID([]int{1000}, 0) {
		t.Fatalf("uid 0 admitted by an allowlist that does not name it")
	}
	if admitUID(nil, 0) {
		t.Fatalf("uid 0 admitted by an empty allowlist")
	}
	if admitUID([]int{1000}, 1000) != true || admitUID([]int{1000}, 1001) {
		t.Fatalf("ordinary allowlist membership broken")
	}
	if admitUID([]int{0}, 0) != true {
		t.Fatalf("an explicitly named uid 0 must be admittable (deployment declares it)")
	}
}

// socketPermissionsArePinned：目录与 socket 的落盘权限位钉死（0750/0660，
// socketDirMode/socketFileMode 常量），三方一致化的代码侧半边——另两方是
// scripts/systemd/nas-helper.service（RuntimeDirectoryMode=0750、Group=naslo）
// 与 internal/helper/doc.go。进程内 stat 即可钉代码侧行为，不需要 systemd。
// 依据（naslo-69j）：0750 root:naslo 是授权调用方 nasd（uid naslo）可达的
// 最小放宽；0700 时代 allow-uid 放行的 uid 物理不可达（naslo-9fu 实证）。
func socketPermissionsArePinned(t *testing.T, srv *Server) {
	t.Helper()
	dirInfo, err := os.Stat(filepath.Dir(srv.SocketPath()))
	if err != nil {
		t.Fatalf("stat socket dir: %v", err)
	}
	if !dirInfo.IsDir() {
		t.Fatalf("socket parent is not a directory: %v", dirInfo.Mode())
	}
	if got := dirInfo.Mode().Perm(); got != socketDirMode {
		t.Fatalf("socket dir mode = %04o, want %04o (must stay reachable by the authorized caller's group)", got, socketDirMode)
	}
	sockInfo, err := os.Stat(srv.SocketPath())
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if sockInfo.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket path is not a socket: %v", sockInfo.Mode())
	}
	if got := sockInfo.Mode().Perm(); got != socketFileMode {
		t.Fatalf("socket mode = %04o, want %04o (connect needs the group write bit, not more)", got, socketFileMode)
	}
}

// TestSocketPermissionsPinned：服务端启动后目录 0750、socket 0660 落盘实测。
func TestSocketPermissionsPinned(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	socketPermissionsArePinned(t, srv)
}

// TestSocketPermissionsReclaimExistingDir：已存在的目录（手工/旧版本残留、
// systemd 重建的任何偏差）被显式归位到 0750——旧实现此处是 Chmod 回 0700，
// 正是它把单元的 RuntimeDirectoryMode 覆盖成死字（naslo-9fu 实证）。
func TestSocketPermissionsReclaimExistingDir(t *testing.T) {
	env := newTestEnv(t)
	socketPath := filepath.Join(env.Dir, "pre", "helper.sock")
	if err := os.MkdirAll(filepath.Dir(socketPath), 0o700); err != nil {
		t.Fatalf("mkdir pre-existing dir: %v", err)
	}
	cfg := ServerConfig{
		SocketPath: socketPath,
		AllowUIDs:  []int{os.Getuid()},
		Registry:   env.registry(t),
		Runner:     env.Runner,
		Audit:      env.audit,
	}
	srv, err := Serve(cfg)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	socketPermissionsArePinned(t, srv)
}

// TestPerFrameDeadlineClosesStuckConnections（naslo-v15z）：逐帧读写
// deadline。授权对端（allowlist uid）写完 4B 长度头后停住——服务端的
// 阻塞读必须挂在 deadline 上，预算到点按帧级违规拒绝并断连，连接
// goroutine 不被永久钉死。deadline 每帧前重设：慢而连续的调用方不受
// 惩罚，只有整帧无进度才收口。红测（修前）：readFrame 无 deadline，
// 阻塞读只能被测试自己的短观察窗截获——收不到拒绝帧也等不到断连。
func TestPerFrameDeadlineClosesStuckConnections(t *testing.T) {
	// 帧预算是自己的常量(naslo-aqs0 解耦:客户端呼叫预算为覆盖慢动作
	// 族整体时长已提到 20 min,帧级挂死防护保持 5 min 量级不跟随放宽)。
	if connFrameBudget() != frameBudget || frameBudget >= defaultCallTimeout {
		t.Fatalf("connFrameBudget = %v (frameBudget=%v, call budget=%v): the frame budget must stay its own 5-minute constant below the call budget",
			connFrameBudget(), frameBudget, defaultCallTimeout)
	}
	// 缩窗注入（原子写：Close 不等待在途连接 goroutine，还原与它们的
	// 逐帧读取并发）：生产 5 min 预算不可在测试里等，驱动的是同一条
	// 超时路径。
	connFrameBudgetNanos.Store(int64(500 * time.Millisecond))
	t.Cleanup(func() { connFrameBudgetNanos.Store(int64(frameBudget)) })

	srv, env := newTestServer(t, nil)
	uid := os.Getuid()

	t.Run("half-frame connection is refused and closed inside the budget", func(t *testing.T) {
		conn := dialRaw(t, srv)
		// 测试侧观察窗：服务端必须在窗内自己收口。修前（无 deadline）：
		// 窗口耗尽也收不到任何字节——阻塞读被挂死。
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatalf("set client read deadline: %v", err)
		}
		rawFrameHeader(t, conn, 512) // 半帧：长度头之后正文永不来
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("the server never closed the half-frame connection inside the observation window: a stuck peer pins the connection goroutine forever when readFrame has no deadline")
		}
		if resp := decodeWire(t, raw); resp.OK {
			t.Fatalf("resp = %s, want a refusal before the disconnect", raw)
		}
		if _, ok := readResp(t, conn); ok {
			t.Fatalf("the server must disconnect the half-frame connection after the refusal")
		}
		assertAuditLine(t, env.auditLog(), fmt.Sprintf(`audit uid=%d id="" action="-" decision=%s`, uid, DecisionProtocolRefused))
	})

	t.Run("deadline resets per frame: slow-but-continuous callers survive", func(t *testing.T) {
		conn := dialRaw(t, srv)
		req := `{"v":1,"id":"d1","action":"registry.types","payload":{}}`
		// 帧间隔 300ms < 500ms 预算、三帧总跨度 ~900ms > 预算：一次性
		// deadline（连接级）在第 3 帧必死；逐帧重设则全程存活——钉
		// 「每帧前 SetReadDeadline」而不是只在建连时设一次。
		for i := 0; i < 3; i++ {
			rawFrame(t, conn, req)
			if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatalf("set client read deadline: %v", err)
			}
			raw, ok := readResp(t, conn)
			if !ok || !decodeWire(t, raw).OK {
				t.Fatalf("frame %d unanswered (ok=%v): the per-frame deadline must not punish a caller that keeps making progress", i+1, ok)
			}
			time.Sleep(300 * time.Millisecond)
		}
	})
}

// TestServeFrameBufferClearedAfterProcessing(naslo-adlc):含密码物料的
// 请求帧在单帧处理(含响应写出)完成后必须清零——服务端与客户端
// client.go 的 defer clear、runner 的一次性 stdin 纪律对称:同一份
// base64 SMB 明文密码不驻留 root 进程内存交 GC。经 processFrame
// (naslo-adlc 自 serveConn 提取的单帧腿)直测「处理后缓冲为零」;红测
// (修前):serveConn 循环里 raw 处理完原样交 GC,无清零点。
func TestServeFrameBufferClearedAfterProcessing(t *testing.T) {
	r, _, conf := smbAccountTestRegistry(t, validSMBConfigBody)
	runner := &scriptedRunner{steps: []scriptedStep{{inv: Invocation{ExitCode: 0}}}}
	srv := &Server{cfg: ServerConfig{Registry: r, Runner: runner}}

	// 帧内含 base64 编码的一次性密码(canary)——正是票面所指的驻留物料。
	const canary = "one-time-secret-canary"
	payload, err := json.Marshal(SMBPasswdPayload{ConfigPath: conf, Name: "naslo-adlc-1", Password: []byte(canary)})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if !strings.Contains(string(payload), base64.StdEncoding.EncodeToString([]byte(canary))) {
		t.Fatal("the fixture must actually carry base64 password material")
	}
	v := ProtocolVersion
	raw, err := json.Marshal(Request{V: &v, ID: "adlc", Action: ActionSMBPasswdAdd, Payload: payload})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	// net.Pipe 是同步管道:排空响应帧,writeFrame 不阻塞。
	serverEnd, client := net.Pipe()
	defer client.Close()
	go io.Copy(io.Discard, client)
	if cont := srv.processFrame(serverEnd, os.Getuid(), raw); !cont {
		t.Fatal("a successfully served password frame must keep the connection open")
	}
	_ = serverEnd.Close()
	for i, b := range raw {
		if b != 0 {
			t.Fatalf("frame buffer byte %d = %#x after processing: password material must be cleared, not handed to GC (naslo-adlc)", i, b)
		}
	}
}

// TestDestructiveActionAuditSubject（naslo-33pu）：破坏性族动作的审计行
// 必须携带动作主体（设备 major:minor 或目标路径）——disk.wipe 擦了哪块
// 盘、file.write 写了哪个文件、失败/结果不明落在哪个对象上，取证面要
// 能从审计行回答。主体不是 payload：payload 物料不入行的纪律不变，非
// 破坏动作（mount.add）不加 subject。红测（修前）：审计行只有动作名与
// 结局，不含 major:minor。
func TestDestructiveActionAuditSubject(t *testing.T) {
	device := "/dev/block/8:0"

	// subjectServer 起一个带破坏性族注册表与指定 runner 的真服务端，
	// 返回审计收集环境（wire/testEnv 同源，路径对准同一 env）。
	subjectServer := func(t *testing.T, runner Runner) (*Server, *testEnv) {
		t.Helper()
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterWipeFamily(WipeTools{
			ProbeTool: fakeTool(t, env.Tools, "blkid"),
			WipeTool:  fakeTool(t, env.Tools, "wipefs"),
		}); err != nil {
			t.Fatalf("register wipe family: %v", err)
		}
		if _, err := r.RegisterFileWriteFamily([]string{env.Library}); err != nil {
			t.Fatalf("register file write family: %v", err)
		}
		if _, err := r.RegisterMountFamily(MountTools{
			MountTool:  fakeTool(t, env.Tools, "mount"),
			UmountTool: fakeTool(t, env.Tools, "umount"),
			// env.Dir 进管理根:本夹具的 mount.add 目标在临时目录下。
			ManagedRoots: []string{"/srv/spaces", env.Dir},
		}); err != nil {
			t.Fatalf("register mount family: %v", err)
		}
		srv, err := Serve(ServerConfig{
			SocketPath: filepath.Join(env.Dir, "helper.sock"),
			AllowUIDs:  []int{os.Getuid()},
			Registry:   r,
			Runner:     runner,
			Audit:      env.audit,
		})
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
		t.Cleanup(func() { _ = srv.Close() })
		return srv, env
	}

	// auditLinesFor 抽出指定动作名的全部审计行。
	auditLinesFor := func(env *testEnv, action string) []string {
		var found []string
		for _, l := range env.auditLog() {
			if strings.Contains(l, fmt.Sprintf("action=%q ", action)) {
				found = append(found, l)
			}
		}
		return found
	}

	t.Run("disk.wipe audit line names the wiped device by major:minor", func(t *testing.T) {
		world := blankWorld(device)
		world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n" // argv 单源（naslo-ff01）
		world.install(t)
		runner := &scriptedRunner{steps: []scriptedStep{
			preflightMatchedStep("/dev/sda"),
			{inv: Invocation{ExitCode: 0}}, // wipefs -a
			{inv: Invocation{ExitCode: 2}}, // blkid：无签名，缺席终态
		}}
		srv, env := subjectServer(t, runner)
		if _, err := callWipe(t, srv, wipePayload(device)); err != nil {
			t.Fatalf("wipe: %v", err)
		}
		lines := auditLinesFor(env, "disk.wipe")
		if len(lines) != 1 {
			t.Fatalf("audit lines %v must carry exactly one disk.wipe line", env.auditLog())
		}
		if !strings.Contains(lines[0], `subject="8:0"`) {
			t.Fatalf("audit line %q must name the wiped device's major:minor as its subject", lines[0])
		}
	})

	t.Run("disk.wipe unproven outcome still names the device", func(t *testing.T) {
		world := blankWorld(device)
		world.sysfs["8:0"]["uevent"] = "MAJOR=8\nMINOR=0\nDEVNAME=sda\n" // argv 单源（naslo-ff01）
		world.install(t)
		runner := &scriptedRunner{steps: []scriptedStep{
			preflightMatchedStep("/dev/sda"),
			{inv: Invocation{ExitCode: 0}}, // wipefs -a
			{inv: Invocation{ExitCode: 0, StdoutTail: "DEVNAME=/dev/sda\nUUID=old\nTYPE=ext4\n"}}, // 读回不认账
		}}
		srv, env := subjectServer(t, runner)
		if _, err := callWipe(t, srv, wipePayload(device)); err == nil {
			t.Fatalf("an unproven wipe must be refused, not answered ok")
		}
		lines := auditLinesFor(env, "disk.wipe")
		if len(lines) != 1 {
			t.Fatalf("audit lines %v must carry exactly one disk.wipe line", env.auditLog())
		}
		if !strings.Contains(lines[0], "decision=INVOCATION_UNCERTAIN") || !strings.Contains(lines[0], `subject="8:0"`) {
			t.Fatalf("audit line %q must carry the uncertain decision and the wiped device's major:minor", lines[0])
		}
	})

	t.Run("file.write audit line names the target path", func(t *testing.T) {
		srv, env := subjectServer(t, &fakeRunner{})
		target := filepath.Join(env.Library, "drop-in.conf")
		cl := NewClient(srv.SocketPath())
		if _, err := cl.Call(context.Background(), ActionFileWrite, FileWritePayload{
			Path: target, Content: []byte("managed\n"),
		}); err != nil {
			t.Fatalf("file.write: %v", err)
		}
		lines := auditLinesFor(env, ActionFileWrite)
		if len(lines) != 1 {
			t.Fatalf("audit lines %v must carry exactly one file.write line", env.auditLog())
		}
		if !strings.Contains(lines[0], fmt.Sprintf("subject=%q", target)) {
			t.Fatalf("audit line %q must name the written path as its subject", lines[0])
		}
	})

	t.Run("non-destructive mount.add audit line carries no subject", func(t *testing.T) {
		srv, env := subjectServer(t, &fakeRunner{})
		emptyTarget := filepath.Join(env.Dir, "empty-target")
		if err := os.MkdirAll(emptyTarget, 0o755); err != nil {
			t.Fatalf("mkdir empty target: %v", err)
		}
		// 读回腿两相位假表（naslo-yp2s）：门见未挂载、效应后见已挂载。
		before := "1 0 254:0 / / rw - btrfs /dev/root rw\n"
		after := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(emptyTarget))
		restoreTableAlternating(t, before, after)
		cl := NewClient(srv.SocketPath())
		if _, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/test-disk", Target: emptyTarget,
		}); err != nil {
			t.Fatalf("mount.add: %v", err)
		}
		lines := auditLinesFor(env, ActionMount)
		if len(lines) != 1 {
			t.Fatalf("audit lines %v must carry exactly one mount.add line", env.auditLog())
		}
		if strings.Contains(lines[0], "subject=") {
			t.Fatalf("audit line %q: only the destructive family carries a subject", lines[0])
		}
		if !strings.HasSuffix(lines[0], "decision=OK") {
			t.Fatalf("audit line %q must stay the plain key=value shape", lines[0])
		}
	})
}

// TestAuditLinePerAction（naslo-ykml）：逐动作审计验收——执行与拒绝各产生
// 恰一行审计；身份拒绝与帧级违规也各一行。行词形 = 单行 key=value
// （audit uid/id/action/decision[/code/reason]），payload 物料绝不入行。
// 落点缝由 newTestServer 注入 testEnv 收集器。
func TestAuditLinePerAction(t *testing.T) {
	srv, env := newTestServer(t, nil)
	uid := os.Getuid()

	// 执行动作：registry.types 内省零效应应答 → decision=OK。
	cl := NewClient(srv.SocketPath())
	if _, err := cl.Types(context.Background()); err != nil {
		t.Fatalf("Types: %v", err)
	}

	// 语义拒绝：未注册动作（ACTION_UNKNOWN，连接保持）。
	conn := dialRaw(t, srv)
	rawFrame(t, conn, `{"v":1,"id":"u1","action":"nope.action","payload":{}}`)
	raw, ok := readResp(t, conn)
	if !ok {
		t.Fatalf("expected the unknown-action refusal frame")
	}
	if resp := decodeWire(t, raw); resp.OK || resp.Error == nil || resp.Error.Decision != DecisionActionUnknown {
		t.Fatalf("resp = %s, want ACTION_UNKNOWN refusal", raw)
	}

	// 门拒绝：mount.add 相对 source——reason token 进审计行，payload 本体不进。
	conn = dialRaw(t, srv)
	rawFrame(t, conn, `{"v":1,"id":"g1","action":"mount.add","payload":{"source":"rel","target":"/srv/spaces/x"}}`)
	raw, ok = readResp(t, conn)
	if !ok {
		t.Fatalf("expected the gate refusal frame")
	}
	if resp := decodeWire(t, raw); resp.OK || resp.Error == nil || resp.Error.Code != CodeHelperGateRefused {
		t.Fatalf("resp = %s, want gate refusal", raw)
	}

	// 帧级违规：垃圾帧 → PROTOCOL_REFUSED 一行，拒绝后断连。
	conn = dialRaw(t, srv)
	rawFrameToleratingClose(t, conn, `{garbage`)
	raw, ok = readResp(t, conn)
	if !ok {
		t.Fatalf("expected the protocol refusal frame")
	}
	if resp := decodeWire(t, raw); resp.OK || resp.Error == nil || resp.Error.Decision != DecisionProtocolRefused {
		t.Fatalf("resp = %s, want protocol refusal", raw)
	}

	lines := env.auditLog()
	assertAuditLine(t, lines, fmt.Sprintf(`audit uid=%d id="" action="-" decision=PROTOCOL_REFUSED code=SCHEMA_INVALID`, uid))
	assertAuditLine(t, lines, fmt.Sprintf(`audit uid=%d id="u1" action="nope.action" decision=ACTION_UNKNOWN code=ACTION_UNKNOWN`, uid))
	assertAuditLine(t, lines, fmt.Sprintf(`audit uid=%d id="g1" action="mount.add" decision=GATE_REFUSED code=HELPER_GATE_REFUSED reason="PATH_NOT_ABSOLUTE"`, uid))
	okLine := ""
	for _, l := range lines {
		if strings.Contains(l, `action="registry.types"`) {
			okLine = l
		}
	}
	if okLine == "" || !strings.HasSuffix(okLine, "decision=OK") {
		t.Fatalf("audit lines %v must carry a decision=OK registry.types line", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, "/srv/spaces/x") || strings.Contains(l, `source`) {
			t.Fatalf("audit line %q must not carry payload material", l)
		}
	}

	// 身份拒绝一行（action="-"）：allowlist 不含本进程 uid 的服务端。
	srv2, env2 := newTestServer(t, func(cfg *ServerConfig) { cfg.AllowUIDs = []int{uid + 1} })
	conn2 := dialRaw(t, srv2)
	rawFrameToleratingClose(t, conn2, `{"v":1,"id":"x1","action":"mount.add","payload":{}}`)
	raw, ok = readResp(t, conn2)
	if !ok {
		t.Fatalf("expected the identity refusal frame")
	}
	if resp := decodeWire(t, raw); resp.OK || resp.Error == nil || resp.Error.Decision != DecisionIdentityRefused {
		t.Fatalf("resp = %s, want identity refusal", raw)
	}
	assertAuditLine(t, env2.auditLog(), fmt.Sprintf(`audit uid=%d id="" action="-" decision=IDENTITY_REFUSED`, uid))
}

// assertAuditLine 断言审计行集合里恰有逐字相等的一行。
func assertAuditLine(t *testing.T, lines []string, want string) {
	t.Helper()
	for _, l := range lines {
		if l == want {
			return
		}
	}
	t.Fatalf("audit lines %v must contain %q", lines, want)
}

// naslo-0jac8④ 红测：direct/sequence 效应的 ctx 必须携带执行预算——
// 修复前 execute 传 context.Background()（无 deadline），一次挂死的内核/
// configfs 操作会占住连接 goroutine 直到客户端兜底断开。
func TestDirectAndSequenceEffectsCarryAnExecutionBudget(t *testing.T) {
	server := &Server{cfg: ServerConfig{
		Runner: RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) {
			return Invocation{ExitCode: 0}, nil
		}),
	}}

	t.Run("direct", func(t *testing.T) {
		var deadline time.Time
		eff := effect{direct: func(ctx context.Context) (any, error) {
			deadline, _ = ctx.Deadline()
			return struct{}{}, nil
		}}
		if _, err := server.execute(eff); err != nil {
			t.Fatalf("execute direct effect: %v", err)
		}
		if deadline.IsZero() {
			t.Fatal("direct effect ran with a deadline-less context; a hung kernel/configfs operation would pin the connection goroutine")
		}
		if budget := time.Until(deadline); budget <= 0 || budget > effectBudget {
			t.Fatalf("direct effect budget = %s, want (0, %s]", budget, effectBudget)
		}
	})

	t.Run("sequence", func(t *testing.T) {
		var applyDeadline, verifyDeadline time.Time
		eff := effect{sequence: &sequenceEffect{
			Apply: func(ctx context.Context) (any, error) {
				applyDeadline, _ = ctx.Deadline()
				return sequenceOutcome{Digest: "d0"}, nil
			},
			Persist: &spawnEffect{Tool: "/bin/true", Args: []string{"save"}, Timeout: time.Second},
			Verify: func(ctx context.Context, _ any) (any, error) {
				verifyDeadline, _ = ctx.Deadline()
				return struct{}{}, nil
			},
		}}
		if _, err := server.execute(eff); err != nil {
			t.Fatalf("execute sequence effect: %v", err)
		}
		if applyDeadline.IsZero() || verifyDeadline.IsZero() {
			t.Fatalf("sequence legs ran without a budget (apply=%v verify=%v)", applyDeadline, verifyDeadline)
		}
	})
}
