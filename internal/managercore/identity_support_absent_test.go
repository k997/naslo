package managercore

// identity_support_absent_test.go — identity 缺席钉测(naslo-ux3u 立钉,
// naslo-milm 收窄,naslo-uhpp 与 naslo-xhaq 再收窄):identity 协调通道
// (naslo-milm)落地、support 档位通道(naslo-uhpp)落地、reauth 步升证据
// 跨进程通道(naslo-xhaq)落地后,缺席面从三面收窄为「accounts+groups 的
// identity 管理面 / protocol accounts 供给腿」两条。host-users 的观察/
// 建议读腿与 import 写腿均已挂载——import 的步升证据位(票 token)经协调
// 通道转发,对端验票后落 Core 库;本面 import 无证据时答 nasd 同词
// 428(步升缺位),挂载形态逐动词词形钉在 face_identity_test.go。support
// bundle 的挂载态真实形状钉在 face_support_test.go(naslo-uhpp)。逐条
// 裁决(全文见 face_identity.go 与 contentcore/serviceidentity.go 文件头):
//
//   - accounts/groups(用户/组管理面,naslo-6fge)整棵子树缺席:十三 verbs
//     的协调竖切(列表/创建/角色/状态/凭据建立/删除三动词/组管理)不是本
//     票;凭据建立腿(auth store)与 reauth 守卫同属 Core 会话事实,其解阻塞
//     票即 naslo-xhaq 落地的 reauth 协调通道形状(票+协调端点+结算族)的
//     后续消费。Manager 库没有 principals,整棵子树保持 typed 404。
//   - protocol accounts 的 PROTOCOL 供给腿(naslo-x1ir 起缺席,本钉的
//     404 行保持):供给是多腿宿主效应编排(passdb establish → 记账 → SMB
//     配置收敛 → 读回),其 SMB 渲染面在 Manager 缺席(lxg8 第 4 条)——
//     没有 SMB 面的供给不服务任何人;凭据出射/编排缝的安全设计自成票
//     (lxg8 第 3 条预留)。【naslo-7i4z 更新】SMB 面与供给腿已落地,但
//     它们都**不在 Manager 面上**:SMB 协议面在 Manager(sharing 子树),
//     账号管理面(supply/withdrawal/state 动词)与凭据出射编排在 Core
//     (/api/v1/identity/accounts 的统一账户 API,Manager 库零身份事实)。
//     本文件的 404 行钉的是 Manager 面仍不挂账号管理子树(§1.1:身份事
//     实归 Core 库),与供给腿在 Core 侧落地是同一裁决的两面——裁决全
//     文见 contentcore/servicecredentials.go 文件头。
//   - support bundle(跨域收集):缺席裁决随 naslo-uhpp 解除——档位走
//     SourceFunc/DomainSource 契约跨通道,出口合并在 support.Builder.Build
//     (唯一合成点),Core 不可达 typed SERVER_BUSY 诚实拒绝;挂载态钉测
//     在 face_support_test.go,本文件不再对它持 404 钉。
//
// 与 routeprobe_test.go 的分工:那边钉缺席前缀的代表样本,这里钉缺席面
// 的**完整动词形状**(逐 method+path,合法 admin 身份头下逐字答 typed
// 404)——缺席不是授权假象(401/403 = 面在场只是无权 = 装配漂移),也不
// 是前缀级巧合。identity 耦合集(principals/principal_roles/
// identity_protocol_credentials/identity_protocol_unix_bindings,§1.1 归
// Core 库)在真实管理写与 import 拒绝之后恒零行——无双写证明的 identity
// 延伸。

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestManagerIdentitySupportFaceShapesAbsent 反向钉:缺席面的每一条路由
// 形状,在 Manager 面上以合法 admin 身份头访问必须答各自的缺席词形
// (404 = 面不存在;host-users import 不在本表——它已挂载,无证据时答
// nasd 同词 428,见 face_identity_test.go)。路由清单逐字取自
// internal/api 的服务面(identity_admin.go / bundle.go 的 Handler 注册
// 表;host-users 的挂载动词不在此列);任一条答错词形 = 装配漂移,即红。
func TestManagerIdentitySupportFaceShapesAbsent(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	shapes := []struct {
		method, path string
		// want 是缺席词形:404(面不存在)。
		want int
		// body 是该形状的探测体:缺席面体不参与裁决,恒 {}。
		body string
		// note 是该形状的归属裁决(失败输出可回查)。
		note string
	}{
		// 用户/组管理面(naslo-6fge)整棵子树缺席(naslo-milm 裁决:十三
		// verbs 协调竖切不是本票;凭据腿与 reauth 守卫同属 Core 会话事实)。
		{http.MethodGet, "/api/v1/identity/accounts", http.StatusNotFound, "{}", "accounts list"},
		{http.MethodPost, "/api/v1/identity/accounts", http.StatusNotFound, "{}", "account create"},
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/role", http.StatusNotFound, "{}", "account role"},
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/state", http.StatusNotFound, "{}", "account state"},
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/credential", http.StatusNotFound, "{}", "account credential"},
		{http.MethodGet, "/api/v1/identity/accounts/usr-1/deletion", http.StatusNotFound, "{}", "account deletion precheck"},
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/deletion", http.StatusNotFound, "{}", "account deletion"},
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/invalidation", http.StatusNotFound, "{}", "account invalidation"},
		// PROTOCOL 供给腿(naslo-x1ir 缺席,本钉保持;naslo-7i4z 裁决:动
		// 词与编排在 Core 侧落地,Manager 面恒不挂账号管理子树——§1.1 身
		// 份事实归 Core 库;smb_account_gates 是 Manager 侧运营账本,不
		// 是身份事实)。
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/smb/credential", http.StatusNotFound, "{}", "protocol SMB supply"},
		{http.MethodPost, "/api/v1/identity/accounts/usr-1/smb/withdrawal", http.StatusNotFound, "{}", "protocol SMB withdrawal"},
		{http.MethodGet, "/api/v1/identity/groups", http.StatusNotFound, "{}", "groups list"},
		{http.MethodPost, "/api/v1/identity/groups", http.StatusNotFound, "{}", "group create"},
		{http.MethodGet, "/api/v1/identity/groups/grp-1/members", http.StatusNotFound, "{}", "group members list"},
		{http.MethodPost, "/api/v1/identity/groups/grp-1/members", http.StatusNotFound, "{}", "group member add"},
		{http.MethodDelete, "/api/v1/identity/groups/grp-1/members/usr-1", http.StatusNotFound, "{}", "group member remove"},
	}
	for _, s := range shapes {
		rec := doManager(t, h, s.method, s.path, s.body, adminHeaders(), "")
		if rec.Code != s.want {
			t.Fatalf("%s %s (%s) answered %d (body %s), want %d — the absence verdict drifted",
				s.method, s.path, s.note, rec.Code, rec.Body.String(), s.want)
		}
		if !strings.Contains(strings.TrimSpace(rec.Body.String()), `"NOT_FOUND"`) {
			t.Fatalf("%s %s (%s) body %q, want the typed 404 JSON envelope", s.method, s.path, s.note, rec.Body.String())
		}
	}
}

// TestManagerIdentityFactsStayCoreOwned 是无双写断言的 identity 延伸:
// 真实管理写(自检日程,落 Manager 自己的 maintenance_tasks)证明库是活
// 的,再对本票点名的 identity 耦合集断言恒零行——principals/principal_
// roles/identity_protocol_credentials/identity_protocol_unix_bindings
// 归 Core 库(§1.1),Manager 的任何装配与动词不得写它们(「不得写 Core
// 库任何表」;表缺席 = 迁移链漂移,测试自身过时,显式红)。import 无证据
// 的拒绝腿(步升缺位,不出 Manager)同样不落行。
func TestManagerIdentityFactsStayCoreOwned(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler

	// 管理写动词先行(与 wiring_test.go 的无双写证明同姿势):库可写、
	// 门与面都活着,之后的零行才是「没写」而不是「写不进」。
	recAdd := doManager(t, h, http.MethodPost, "/api/v1/system/selftest/schedules",
		`{"name":"nightly","dailyAtUTC":"02:30"}`, adminHeaders(), "")
	if recAdd.Code != http.StatusCreated && recAdd.Code != http.StatusOK {
		t.Fatalf("selftest schedule add: status %d body %s", recAdd.Code, recAdd.Body.String())
	}
	// 缺席/拒绝动词路径再走一遍(拒绝不产生副作用——拒绝路径若偷偷落行,
	// 这里就红)。bundle 导出已挂载(naslo-uhpp):Core 指向死端口,域收
	// 集 typed SERVER_BUSY 诚实拒绝整包——不是 200 单域包,拒绝路径同样
	// 不落任何行。
	recImport := doManager(t, h, http.MethodPost, "/api/v1/identity/host-users/import",
		`{"name":"somehostuser"}`, adminHeaders(), "")
	if recImport.Code != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("evidence-absent import answered %d, want %d (PRECONDITION_REQUIRED, the nasd word)",
			recImport.Code, errs.CodePreconditionRequired.HTTPStatus())
	}
	recExport := doManager(t, h, http.MethodPost, "/api/v1/support/bundles",
		`{"level":"admin"}`, adminHeaders(), "")
	if recExport.Code != http.StatusServiceUnavailable ||
		!strings.Contains(recExport.Body.String(), `"SERVER_BUSY"`) ||
		!strings.Contains(recExport.Body.String(), "support coordination: the core is unreachable") {
		t.Fatalf("bundle export with unreachable core answered %d (body %s), want the typed SERVER_BUSY refusal",
			recExport.Code, recExport.Body.String())
	}

	identityTables := []string{
		"principals",
		"principal_roles",
		"identity_protocol_credentials",
		"identity_protocol_unix_bindings",
	}
	ctx := context.Background()
	for _, table := range identityTables {
		assertTableEmpty(t, ctx, asm.db, table)
	}
}
