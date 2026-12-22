package smb

// 会话枚举与撤权终止面的单元钉测(naslo-hm4.5)。真实二进制竖切见
// sessions_vertical_test.go(非 root 降级腿)/VM smb-drain 场景(root
// 枚举级证明腿)——本文件只钉纯逻辑与 seam 注入路径:
//
//   - argv builder ↔ policy 互钉(builder 产出必过白名单;白名单外的形状
//     全部拒绝);
//   - smbstatus --json 解析:D-47 id-keyed 对象形状、session join、
//     join 不上的空 holder、section 缺席、坏 JSON fail-closed;
//   - EnumerateSessions 的三值折叠(通道失败/非零退出 root 拒绝/解析
//     失败 → Known=false;成功 → Known=true+确定性序);
//   - DrainShare 的裁决矩阵:ACK+后枚举零连接 → drained;ACK+仍有连接
//     → still-connected;枚举缺席 → unknown(如实降级,绝不谎报
//     drained);交付确证失败+零连接 → 目标态成立;类缺席 → 动Effect
//     前 typed 拒绝(run 零调用)。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func TestCloseShareArgvPolicyRoundTrip(t *testing.T) {
	argv := SmbcontrolCloseShareArgs("/etc/samba/smb.conf", "documents")
	if err := closeShareArgsPolicy(argv); err != nil {
		t.Fatalf("builder output must pass its own policy: %v", err)
	}
	if argv[0] != "smbd" || argv[1] != "close-share" || argv[2] != "documents" {
		t.Fatalf("pinned argv shape drifted: %q", argv)
	}
	// 本地化公开名(§5.2 词汇)是合法数据。
	if err := closeShareArgsPolicy(SmbcontrolCloseShareArgs("/etc/samba/smb.conf", "vertical 验收")); err != nil {
		t.Fatalf("localized share names are legal data: %v", err)
	}
}

func TestCloseShareArgvPolicyRefusals(t *testing.T) {
	cases := map[string][]string{
		"wrong destination":   {"nmbd", "close-share", "documents", "--configfile=/etc/samba/smb.conf"},
		"wrong message":       {"smbd", "shutdown", "documents", "--configfile=/etc/samba/smb.conf"},
		"missing share":       {"smbd", "close-share", "--configfile=/etc/samba/smb.conf"},
		"short config option": {"smbd", "close-share", "documents", "-c/etc/samba/smb.conf"},
		"no config":           {"smbd", "close-share", "documents"},
		"flag-shaped share":   {"smbd", "close-share", "--reload", "--configfile=/etc/samba/smb.conf"},
		"structural share":    {"smbd", "close-share", "doc[uments]", "--configfile=/etc/samba/smb.conf"},
		"empty share":         {"smbd", "close-share", "", "--configfile=/etc/samba/smb.conf"},
		"relative config":     {"smbd", "close-share", "documents", "--configfile=etc/samba/smb.conf"},
	}
	for name, argv := range cases {
		if err := closeShareArgsPolicy(argv); err == nil {
			t.Fatalf("%s: must be refused by the whitelist", name)
		}
	}
}

func TestStatusArgvPolicyRoundTripAndRefusals(t *testing.T) {
	argv := SmbstatusJSONArgs("/etc/samba/smb.conf")
	if err := statusArgsPolicy(argv); err != nil {
		t.Fatalf("builder output must pass its own policy: %v", err)
	}
	for _, bad := range [][]string{
		{"-j", "--configfile=/etc/samba/smb.conf"}, // 短选项不在钉面
		{"--json"},                              // 缺配置
		{"--json", "-s", "/etc/samba/smb.conf"}, // 分体短选项
		{"--json", "--configfile=/etc/samba/smb.conf", "--fast"}, // 超面
		{"--json", "--configfile=etc/smb.conf"},                  // 相对路径
	} {
		if err := statusArgsPolicy(bad); err == nil {
			t.Fatalf("status argv %q must be refused", bad)
		}
	}
}

// pinnedStatusFixture 是 smbstatus --json 的 id-keyed 形状(D-47):
// sessions/tcons 都是对象;server_id.pid 是字符串;connected_at 原样保留。
// 形状对齐 nas-a(nas-app golden,Debian Samba 4.25.0)root 实捕
// (tests/vm/build/smb-drain-vertical-*.log,2026-10-07):实机的
// connected_at 带微秒与 "-16:00" 形态偏移——本面不做时间解释,字符串
// 原样透传,任何偏移/精度形态都不影响解析;man page 样例的 "+0200"
// 短形态与 lessons 记载的 "+0800" 形态同样落在本面的原样字符串里。
const pinnedStatusFixture = `{
  "timestamp": "2026-10-07T01:06:20.512901-16:00",
  "version": "4.25.0",
  "smb_conf": "/tmp/inst/smb.conf",
  "sessions": {
    "2281256894": {
      "session_id": "2281256894",
      "server_id": {"pid": "10165", "task_id": "0", "vnn": "4294967295", "unique_id": "8144434077735674093"},
      "uid": 1001,
      "gid": 1001,
      "username": "naslo-drain-9f13c2a1b0e4",
      "groupname": "naslo-drain-9f13c2a1b0e4",
      "remote_machine": "127.0.0.1",
      "hostname": "ipv4:127.0.0.1:41238",
      "session_dialect": "SMB3_11",
      "encryption": {"cipher": "AES-128-GCM", "degree": "full"},
      "signing": {"cipher": "", "degree": "none"}
    }
  },
  "tcons": {
    "4219508734": {
      "service": "documents",
      "server_id": {"pid": "10165", "task_id": "0", "vnn": "4294967295", "unique_id": "8144434077735674093"},
      "tcon_id": "4219508734",
      "session_id": "2281256894",
      "machine": "127.0.0.1",
      "connected_at": "2026-10-07T01:06:24.693885-16:00",
      "encryption": {"cipher": "AES-128-GCM", "degree": "full"},
      "signing": {"cipher": "", "degree": "none"}
    },
    "4219508735": {
      "service": "media",
      "server_id": {"pid": "10166", "task_id": "0", "vnn": "4294967295", "unique_id": "8144434077735674094"},
      "tcon_id": "4219508735",
      "session_id": "9999999999",
      "machine": "192.168.1.50",
      "connected_at": "2026-10-07T01:06:24.693885-16:00",
      "encryption": {"cipher": "", "degree": "none"},
      "signing": {"cipher": "", "degree": "none"}
    }
  }
}`

func TestParseStatusJSONJoinsSessionsAndKeepsEmptyHolder(t *testing.T) {
	rows, err := parseStatusJSON([]byte(pinnedStatusFixture))
	if err != nil {
		t.Fatalf("pinned fixture must parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("want 2 tcon rows, got %d: %+v", len(rows), rows)
	}
	// 确定性序:(share, username, pid, sessionID) 升序。
	if rows[0].Share != "documents" || rows[0].Username != "naslo-drain-9f13c2a1b0e4" {
		t.Fatalf("first row = %+v, want the joined documents row", rows[0])
	}
	if rows[0].PID != "10165" || rows[0].Client != "127.0.0.1" || rows[0].SessionID != "2281256894" {
		t.Fatalf("joined row evidence fields drifted: %+v", rows[0])
	}
	if rows[0].ConnectedAt != "2026-10-07T01:06:24.693885-16:00" {
		t.Fatalf("connected_at must stay the raw captured string (no time interpretation in this face): %q", rows[0].ConnectedAt)
	}
	// join 不上的 tcon 照样上报,username 诚实留空(空 holder=不可归因)。
	if rows[1].Share != "media" || rows[1].Username != "" {
		t.Fatalf("unjoinable tcon must surface with an empty holder: %+v", rows[1])
	}
	// onShare 的大小写不敏感定位。
	frozen := SessionEnumeration{Known: true, Sessions: rows}
	if got := frozen.onShare("DOCUMENTS"); len(got) != 1 || got[0].Username != "naslo-drain-9f13c2a1b0e4" {
		t.Fatalf("onShare must locate the share case-insensitively: %+v", got)
	}
}

func TestParseStatusJSONEmptyAndBrokenTables(t *testing.T) {
	// 空实例:sections 缺席 = 合法空表,不是错误。
	rows, err := parseStatusJSON([]byte(`{"timestamp": "2026-10-06T22:15:09+0800", "version": "4.25.0", "smb_conf": "/x"}`))
	if err != nil || len(rows) != 0 {
		t.Fatalf("an idle instance is an empty table, not an error: %v/%+v", err, rows)
	}
	// 坏 JSON:表不可担保,fail-closed。
	if _, err := parseStatusJSON([]byte("smbstatus only works as root!")); err == nil {
		t.Fatal("non-JSON output must fail closed")
	}
	// 解不出 service 的 tcon:行集不完整,整表拒绝(不拿半个表当证据)。
	if _, err := parseStatusJSON([]byte(`{"tcons": {"1": {"session_id": "2", "machine": "m"}}}`)); err == nil {
		t.Fatal("a tcon without service must fail the whole table")
	}
}

// scriptStatus 把脚本化枚举注入 EnumerateSessions。
func scriptStatus(res executil.Result, err error) *Control {
	c := NewControl()
	c.classRegistered = func(class string) bool { return true }
	c.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
		return res, err
	}
	return c
}

func TestEnumerateSessionsFoldsFailuresIntoKnownFalse(t *testing.T) {
	spec := Spec{Address: "127.0.0.1", Port: 1445, ConfigPath: "/tmp/inst/smb.conf"}
	cases := []struct {
		name   string
		res    executil.Result
		err    error
		detail string
	}{
		{"root refusal", executil.Result{ExitCode: 1, Stderr: []byte("smbstatus only works as root!\n")}, nil, statusRootRefusal},
		{"channel failure", executil.Result{}, errors.New("EXEC_TIMEOUT"), "enumeration channel failed"},
		{"parse failure", executil.Result{ExitCode: 0, Stdout: []byte("not json")}, nil, "pinned JSON shape"},
	}
	for _, tc := range cases {
		enum, err := scriptStatus(tc.res, tc.err).EnumerateSessions(context.Background(), spec)
		if err != nil {
			t.Fatalf("%s: an observation fact must not surface as an error: %v", tc.name, err)
		}
		if enum.Known {
			t.Fatalf("%s: must fold into Known=false", tc.name)
		}
		if !strings.Contains(enum.Detail, tc.detail) {
			t.Fatalf("%s: detail must carry the cause: %q", tc.name, enum.Detail)
		}
	}
	// 工具缺席 = typed 拒绝(与控制动词同码)。
	absent := NewControl()
	absent.classRegistered = func(class string) bool { return false }
	if _, err := absent.EnumerateSessions(context.Background(), spec); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("absent smbstatus must be a typed precheck refusal: %v", err)
	}
}

func TestEnumerateSessionsReturnsOrderedTable(t *testing.T) {
	spec := Spec{Address: "127.0.0.1", Port: 1445, ConfigPath: "/tmp/inst/smb.conf"}
	enum, err := scriptStatus(executil.Result{ExitCode: 0, Stdout: []byte(pinnedStatusFixture)}, nil).
		EnumerateSessions(context.Background(), spec)
	if err != nil || !enum.Known || len(enum.Sessions) != 2 {
		t.Fatalf("enumeration = %+v/%v, want a known 2-row table", enum, err)
	}
	if enum.Detail != "" {
		t.Fatalf("a known enumeration carries no unknown-detail: %q", enum.Detail)
	}
}

func TestDrainShareAdjudicationMatrix(t *testing.T) {
	spec := Spec{Address: "127.0.0.1", Port: 1445, ConfigPath: "/tmp/inst/smb.conf"}
	empty := `{"sessions": {}, "tcons": {}}`
	remaining := pinnedStatusFixture

	// run 脚本:第一次 run(close-share 交付),之后每次 run(枚举)。
	drainScript := func(deliverRes executil.Result, deliverErr error, enumRes executil.Result, enumErr error) *Control {
		c := NewControl()
		c.classRegistered = func(class string) bool { return true }
		calls := 0
		c.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			calls++
			if class == ClassCloseShare {
				return deliverRes, deliverErr
			}
			if class != ClassStatus {
				return executil.Result{}, errors.New("unexpected class " + class)
			}
			_ = calls
			return enumRes, enumErr
		}
		return c
	}

	t.Run("ack plus empty after is drained", func(t *testing.T) {
		r, err := drainScript(executil.Result{ExitCode: 0}, nil, executil.Result{ExitCode: 0, Stdout: []byte(empty)}, nil).
			DrainShare(context.Background(), spec, "documents")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		if r.State != DrainDrained || !r.Known() || !r.DeliveryKnown {
			t.Fatalf("receipt = %+v, want drained with delivery known", r)
		}
		if !strings.Contains(r.Detail, "tree connections of the named share only") {
			t.Fatalf("the scope statement must name what close-share does and does not touch: %q", r.Detail)
		}
	})

	t.Run("ack plus remaining connections is still-connected", func(t *testing.T) {
		r, err := drainScript(executil.Result{ExitCode: 0}, nil, executil.Result{ExitCode: 0, Stdout: []byte(remaining)}, nil).
			DrainShare(context.Background(), spec, "documents")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		if r.State != DrainStillConnected || !r.Known() {
			t.Fatalf("receipt = %+v, want still-connected (a known provable outcome)", r)
		}
		if r.Err == nil || !strings.Contains(r.Err.Error(), "1 connection(s) remain") {
			t.Fatalf("a still-connected receipt must carry the observed count: %v", r.Err)
		}
		if !strings.Contains(r.Err.Error(), "re-observe, never blind re-drain") {
			t.Fatalf("the reconnect race must be named, not retried blindly: %v", r.Err)
		}
		if len(r.After) != 2 {
			t.Fatalf("the honest after-table must ride the receipt: %+v", r.After)
		}
	})

	t.Run("enumeration unavailable is honest unknown with scope", func(t *testing.T) {
		r, err := drainScript(executil.Result{ExitCode: 0}, nil,
			executil.Result{ExitCode: 1, Stderr: []byte("smbstatus only works as root!\n")}, nil).
			DrainShare(context.Background(), spec, "documents")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		if r.State != DrainUnknown || r.Known() || r.DeliveryKnown == false {
			t.Fatalf("receipt = %+v, want unknown with a known delivery", r)
		}
		if !strings.Contains(r.Detail, statusRootRefusal) || !strings.Contains(r.Detail, `"documents"`) {
			t.Fatalf("the unknown receipt must carry the cause AND the scope: %q", r.Detail)
		}
		if r.State == DrainDrained {
			t.Fatal("an unproven drain must never report drained (诚实降级)")
		}
	})

	t.Run("proof class absent never fakes drained", func(t *testing.T) {
		c := NewControl()
		registered := map[string]bool{ClassCloseShare: true, ClassStatus: false}
		c.classRegistered = func(class string) bool { return registered[class] }
		c.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			return executil.Result{ExitCode: 0}, nil
		}
		r, err := c.DrainShare(context.Background(), spec, "documents")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		if r.State != DrainUnknown || r.Known() {
			t.Fatalf("receipt = %+v, want honest unknown when the proof leg is absent", r)
		}
	})

	t.Run("delivery failed but share empty means the goal state holds", func(t *testing.T) {
		r, err := drainScript(executil.Result{ExitCode: 1, Stderr: []byte("message send failed\n")}, nil,
			executil.Result{ExitCode: 0, Stdout: []byte(empty)}, nil).
			DrainShare(context.Background(), spec, "documents")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		if r.State != DrainDrained || r.Err == nil {
			t.Fatalf("receipt = %+v, want drained with the delivery failure still on the receipt", r)
		}
		if !strings.Contains(r.Detail, "goal state holds") {
			t.Fatalf("the not-this-verb's-doing arm must be stated: %q", r.Detail)
		}
	})

	t.Run("unobservable delivery adjudicates by re-observation", func(t *testing.T) {
		r, err := drainScript(executil.Result{}, errs.E(executil.CodeUncertain, "the close-share child was killed mid-delivery"),
			executil.Result{ExitCode: 0, Stdout: []byte(empty)}, nil).
			DrainShare(context.Background(), spec, "documents")
		if err != nil {
			t.Fatalf("drain: %v", err)
		}
		if r.State != DrainDrained {
			t.Fatalf("receipt = %+v, want drained via re-observation", r)
		}
		if !strings.Contains(r.Detail, "EXEC_UNCERTAIN") {
			t.Fatalf("the unobservable delivery must be recorded: %q", r.Detail)
		}
	})

	t.Run("close-share class absent refuses before any effect", func(t *testing.T) {
		c := NewControl()
		registered := map[string]bool{ClassCloseShare: false}
		c.classRegistered = func(class string) bool { return registered[class] }
		spawned := 0
		c.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			spawned++
			return executil.Result{}, nil
		}
		r, err := c.DrainShare(context.Background(), spec, "documents")
		if !errs.Is(err, executil.CodeClassUnregistered) {
			t.Fatalf("absent close-share must be a typed refusal: %v", err)
		}
		if r.State != "" || spawned != 0 {
			t.Fatalf("a refused verb must have zero effects: state=%q spawned=%d", r.State, spawned)
		}
	})

	t.Run("input shapes refuse typed", func(t *testing.T) {
		c := drainScript(executil.Result{ExitCode: 0}, nil, executil.Result{ExitCode: 0, Stdout: []byte(empty)}, nil)
		if _, err := c.DrainShare(context.Background(), spec, "[global]"); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("a structural share name must be a typed 422: %v", err)
		}
	})
}

func TestDrainSharePreEnumerationFailureIsRecordedNotFatal(t *testing.T) {
	spec := Spec{Address: "127.0.0.1", Port: 1445, ConfigPath: "/tmp/inst/smb.conf"}
	empty := `{"sessions": {}, "tcons": {}}`
	c := NewControl()
	c.classRegistered = func(class string) bool { return true }
	calls := 0
	c.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
		calls++
		if calls == 1 { // 前枚举
			return executil.Result{ExitCode: 1, Stderr: []byte(statusRootRefusal)}, nil
		}
		if calls == 2 { // 交付
			return executil.Result{ExitCode: 0}, nil
		}
		return executil.Result{ExitCode: 0, Stdout: []byte(empty)}, nil // 后枚举成功
	}
	r, err := c.DrainShare(context.Background(), spec, "documents")
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if r.State != DrainDrained {
		t.Fatalf("a failed pre-enumeration must not poison the verdict: %+v", r)
	}
	if !strings.Contains(r.Detail, "pre-drain enumeration unavailable") {
		t.Fatalf("the pre-leg absence must be recorded honestly: %q", r.Detail)
	}
}
