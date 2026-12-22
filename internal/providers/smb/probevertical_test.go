package smb

// naslo-tll1 L3/L4 运行时验证竖切(真 smbd 4.25;verticalperm_test.go 同款隔离
// 形态:隔离目录树 + 高端口 + 平面 passdb——非 root 可行的最小认证
// fixture):
//
//	L3 协议行为:生产 Negotiate 对真 smbd 完成 SMB2+ 协商(应答结构 65、
//	    dialect ≥ 0x0202、方向位在);实例停机后同端口 → NotServed(确证负)。
//	L4 可选访问诊断:生产 probeShares 对真 smbd——
//	    启用 share 在 -L 在册 + 树连接 ls 放行 + 文件写入/读回/删除完成;
//	    隐藏 share(browsable=no)不进 -L 清单(Samba 4.25 实机行为,
//	    naslo-gyv2 钉死)但凭据树连接+读写往返成立 → Verified;
//	    停用 share(available=no)在线上真拒绝(声明为启用面 → NotVerified);
//	    错误凭据 → NT_STATUS_LOGON_FAILURE → Unknown(不冒充访问结果);
//	    凭据缺席 → NotRequested,不影响服务结论。
//
// 验证层级(如实分级):Apply 的结算分派(served+verified → serving 等)
// 由 seam 钉测钉住(applyverify_test.go);本竖切证明两条证据轴在真实后端
// 都真实可赚。「Apply 自驱(重写配置→reload→L1-L3→service-normal)」的全链腿依赖
// root 专属的账号供给工具链(useradd/smbpasswd -a,vertical_test.go 头注实
// 测钉死;渲染器不发射 passdb backend,平面 passdb 竖切形态与 Apply 的整
// 文件重写不兼容)——该腿留给 root/VM 黄金臂,本宿主不假绿。

import (
	"context"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
)

func TestVerticalRuntimeVerificationAgainstRealSmbd(t *testing.T) {
	requireClass(t, ClassDaemon)
	if lookSbin("smbclient") == "" {
		t.Skip("smbclient absent on this host: the wire-level access verification needs a real client")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatalf("resolve current user: %v", err)
	}
	if uid, err := strconv.Atoi(me.Uid); err != nil || uid < 1000 {
		t.Skipf("current uid %s is below Samba's min domain uid (1000): the flat-passdb auth leg would fail for a non-account reason", me.Uid)
	}

	v := newIsolatedSmbd(t)
	passdbPath := filepath.Join(v.root, "smbpasswd")
	v.withPassdbFile(passdbPath)
	onDir := filepath.Join(v.root, "probe-on")
	offDir := filepath.Join(v.root, "probe-off")
	hiddenDir := filepath.Join(v.root, "probe-hidden")
	for _, dir := range []string{onDir, offDir, hiddenDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	password := []byte("runtime-验证-竖切-42!")
	if err := os.WriteFile(passdbPath, []byte(smbpasswdEntry(me.Username, me.Uid, password)), 0o600); err != nil {
		t.Fatal(err)
	}

	rw := PrincipalAccess{Username: me.Username, Access: rights.AccessReadWrite}
	in := RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{
			{Name: "probe-on", Path: onDir, Visible: true, ACLMode: ACLNative, Access: []PrincipalAccess{rw}},
			// 隐藏声明面:browsable=no(naslo-gyv2)。Samba 4.25 的 -L 清单
			// 不列它,但凭据树连接+读写往返必须成立 → Verified——在册性
			// 缺席不是访问面差异,不得钉确证负。
			{Name: "probe-hidden", Path: hiddenDir, Visible: false, ACLMode: ACLNative, Access: []PrincipalAccess{rw}},
			// 停用声明面:available=no,线上的树连接必须拒绝(L4 的反臂
			// 正例);主体行给占位他人(渲染门要求每面至少一个主体)。
			{Name: "probe-off", Path: offDir, Visible: true, Disabled: true, ACLMode: ACLNative,
				Access: []PrincipalAccess{{Username: "naslo-absent", Access: rights.AccessReadOnly}}},
		},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: v.spec.Port}},
		RequireEncryption: true,
		StateDir:          v.root,
	}
	v.write(t, in)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	ctl := NewControl()
	ctl.ProofWindow = 15 * time.Second
	start, err := ctl.Start(ctx, v.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.State != StateServing || start.Port.Outcome != PortServing {
		t.Fatalf("start receipt = %+v, want serving via the port proof", start)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer stopCancel()
		_, _ = ctl.Stop(stopCtx, v.spec)
	})

	// L3 正臂:生产 Negotiate 对真 smbd(加密必需的真实基线)必须 Served,
	// 且携带协商出的 dialect。
	proto, err := Negotiate(ctx, v.spec.Address, v.spec.Port)
	if err != nil {
		t.Fatalf("negotiate probe channel: %v", err)
	}
	if proto.Outcome != ProtocolServed {
		t.Fatalf("negotiate = %q (%s), want Served against the live smbd", proto.Outcome, proto.Detail)
	}
	if proto.Dialect == "" {
		t.Fatal("a served negotiate must record the negotiated dialect")
	}

	// L4 正臂:声明面在真实例上成立(启用树连接/读写成功;停用 share
	// 在线上拒绝)。
	creds := &AccessCredentials{Username: me.Username, Password: append([]byte(nil), password...)}
	access := probeShares(ctx, v.spec, in, creds)
	if access.Outcome != AccessVerified {
		t.Fatalf("access verification = %q (%+v), want Verified on the real face", access.Outcome, access)
	}
	if len(access.Shares) != 3 {
		t.Fatalf("the declared face must be exercised per share, got %+v", access.Shares)
	}
	for _, sh := range access.Shares {
		if sh.Outcome != AccessVerified {
			t.Fatalf("share %q (enabled=%v) = %q (%s), want Verified", sh.Share, sh.Enabled, sh.Outcome, sh.Detail)
		}
	}

	// 隐藏腿实机钉死(naslo-gyv2):probe-hidden(Visible=false → 渲染
	// browseable = no)在真 smbd 4.25 上凭据读写往返 Verified(上面逐
	// share 循环已覆盖),且确实不进 -L 实例清单;可见对照 probe-on 在册。
	// 分支判定本身由单元矩阵(probe_shares_test.go)钉,这里钉线上行为。
	inv, invDetail, invOK := enumShares(ctx, v.spec, creds)
	if !invOK {
		t.Fatalf("share inventory enumeration failed on the live instance: %s", invDetail)
	}
	if !inv["probe-on"] {
		t.Fatalf("the visible control share must be listed by smbclient -L, got %v", inv)
	}
	if inv["probe-hidden"] {
		t.Fatalf("a browsable=no share must stay out of the smbclient -L inventory (Samba 4.25), got %v", inv)
	}

	// L4 反臂①:错误凭据 → LOGON_FAILURE → Unknown(不冒充结果)。
	bad := &AccessCredentials{Username: me.Username, Password: []byte("wrong-密码-不是它")}
	badAccess := probeShares(ctx, v.spec, in, bad)
	if badAccess.Outcome != AccessUnknown {
		t.Fatalf("access with wrong credentials = %q (%s), want Unknown (LOGON_FAILURE is not a negative access result)", badAccess.Outcome, badAccess.Detail)
	}

	// L4 反臂②:probe-off 在线上真拒绝(available=no 的 wire 事实)——把
	// 停用 share 声明为启用面,验证结果必须翻成确证负。
	var declaredEnabled ShareSpec
	for _, sh := range in.Shares {
		if sh.Name == "probe-off" {
			declaredEnabled = sh
			break
		}
	}
	if declaredEnabled.Name != "probe-off" {
		t.Fatal("the disabled control share must be part of the declared face")
	}
	declaredEnabled.Disabled = false // 声明翻成启用;线上仍是 available=no
	misdeclared := in
	misdeclared.Shares = []ShareSpec{declaredEnabled}
	misAccess := probeShares(ctx, v.spec, misdeclared, creds)
	if misAccess.Outcome != AccessNotVerified {
		t.Fatalf("a disabled share declared enabled = %q (%+v), want NotVerified (the wire refuses it)", misAccess.Outcome, misAccess)
	}

	// L4 可选诊断:凭据缺席 → NotRequested;服务 verdict 由 Apply 的
	// 必要 L1-L3 证据独立决定。
	noAccess := probeShares(ctx, v.spec, in, nil)
	if noAccess.Outcome != AccessNotRequested || noAccess.Detail == "" {
		t.Fatalf("access without credentials = %+v, want NotRequested with the cause on record", noAccess)
	}

	// L4 反臂:停机后同端口 → NotServed(确证负,非 unknown)。
	if _, err := ctl.Stop(ctx, v.spec); err != nil {
		t.Fatalf("stop: %v", err)
	}
	after, err := Negotiate(ctx, v.spec.Address, v.spec.Port)
	if err != nil {
		t.Fatalf("negotiate after stop: %v", err)
	}
	if after.Outcome != ProtocolNotServed {
		t.Fatalf("negotiate against the stopped instance = %q (%s), want NotServed", after.Outcome, after.Detail)
	}
}
