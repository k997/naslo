package smb

// 纵向切片验收(naslo-f7k.5):导入已有目录 → 建 SharedFolder → SMB
// binding → 隔离 smbd 上 SMB3 客户端读写 → RO 用户写被拒 → drift 检测。
// 验收票:零生产代码改动;发现生产 bug 则报告单列(本文件不含修复)。
//
// 与 vertical_test.go / verticalperm_test.go 的关系:那两份钉 Provider 单域
// 的竖切(渲染/reload/观察链、rw/ro/deny/none 四权限面矩阵);本文件是
// f7k.5 的跨域链路验收——三步全部走真实域入口,每条腿 API+盘面双证:
//
//	storage 域  fslocal.Provider.Import(OpenImportIntent → Prepare 盘点
//	            事务外 → JudgeImport 单写事务落账)——不改字节、不挪 inode;
//	sharing 域  sharing.CreateFolder(空间存在性/重叠/名字准入真跑) +
//	            sharing.CreateBinding(SMB 协议 binding);
//	smb 面      渲染 → 隔离 smbd 真启动(端口证明)→ testparm 解析 →
//	            管理切片 digest 全等 → smbclient SMB3 实连。
//
// 装配缺口(验收发现,零生产改动的诚实登记,详见最终报告):域与
// Provider 之间没有 folder.ReadOnly/binding → RenderInput 的装配适配器;
// 视图根→宿主路径解析(files 域 ViewRoot 同款)没有跨域共享入口。本
// 验收按装配层语义在测试内组装:share 路径 = filepath.Join(import 记录
// 路径, folder 相对路径);ShareSpec.ReadOnly = folder.ReadOnly;授权行由
// 测试给出。这是验收票允许的最小补齐,不是生产入口。
//
// 账号腿的环境分支(诚实分级,不假绿):
//   - euid 0(VM 腿,nas-core golden):两个独立 OS 账号(useradd +
//     smbpasswd -a 真二进制 fixture)——"RO 用户写被拒"是账号级事实。
//     不经 sync.go 的供给链:VM 腿发现生产缺口 F2(见下),报告单列,
//     验收票不带生产 diff。
//   - euid != 0(本机):useradd/smbpasswd <user> 是 root 专属工具
//     (vertical_test.go 头注,本机 Samba 4.25 实测钉死),账号腿退化为
//     平面 passdb + 本账号(verticalperm 形态)——RO 腿是同一账号经
//     只读权限面被拒,不是独立账号。差异如实登记,独立账号腿由 VM 补。
//     本进程 uid < 1000 时显式跳过(Samba min domain uid,verticalperm
//     先例);非 root 宿主另以 entryReadOnly 共享目录腿(归档,ReadOnly
//     folder → write list 整体抑制)钉产品级只读语义。
//
// VM 腿生产发现(F2,报告单列,本票零生产改动):sync.go 的 smbpasswd
// argv 钉死 [-c CONFIG -s USERNAME](commands.go SmbpasswdSetArgs,注释
// "argv 只认 -c")。Samba 的 smbpasswd 不带 -a 只能改既有条目:fresh
// passdb 上必败 "Failed to find entry for user <u>"(Debian 13 Samba VM
// 实机钉死,rc=1)——种子路径 ProvisionPlaceholder 在全新主机上不可达,
// Establish 也无法首建。fixture 以 -a 播种绕开,不掩盖 F2。
//
// 判词语汇:每条腿双证 = 域状态断言(API)+ 数据面证据(字节/端口/
// NT_STATUS_*)。写后必观察:put 的 ACK 从不当落盘证据,一律 os.Stat +
// 字节比对补证。

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/providers/fslocal"
	"naslo/internal/sqlite"
)

// --- 链路 fixture:三步真跑 + 双证断言 -----------------------------------

// acceptanceChain 是三步链跑完后的全部事实(域状态 + 盘面锚点)。
type acceptanceChain struct {
	dir      string // 导入目录(space backing,导入前就有内容)
	mediaDir string // folderRW 的目标目录:<dir>/media
	roDir    string // folderRO 的目标目录:<dir>/archive
	db       *sqlite.DB
	space    storage.Space
	record   storage.ImportRecord
	folderRW sharing.Folder // ReadOnly=false(写腿)
	folderRO sharing.Folder // ReadOnly=true(entryReadOnly 面)
	binding  sharing.Binding
}

// newAcceptanceChain runs the real three-step chain over the real domain
// entries and asserts the dual evidence on the way (API + data plane).
func newAcceptanceChain(t *testing.T) *acceptanceChain {
	t.Helper()
	root := t.TempDir()
	if os.Geteuid() == 0 {
		// VM/root:t.TempDir 的父目录(os.MkdirTemp 层)恒 0700 root——
		// 连接主体(uid≥1000)无法穿越,任何文件打开都在 POSIX 层
		// ACCESS_DENIED,与 SMB 面无关(NATIVE ACL 语义:内核权限是权
		// 威,§6.1)。0711 放行穿越、不放行列目录(各测试的兄弟子树不
		// 互见);本测试自己的子层(archive 树)创建时已是 0755。
		if err := os.Chmod(filepath.Dir(root), 0o711); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "archive")
	mediaDir := filepath.Join(dir, "media")
	roDir := filepath.Join(dir, "archive-ro")
	for _, d := range []string{dir, mediaDir, roDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	existing := []byte("f7k.5 导入前就在的字节\n")
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), existing, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "剧集.txt"), []byte("第1集,第2集\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(root, "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 第 1 步:导入已有目录(fslocal 真实产品路径:意图 → 盘点 → 判定)。
	// 空间名词形追随(naslo-fe1p 词形闸:charset [A-Za-z0-9._+-]):夹具
	// 原用「影视空间」在闸落地后 typed 拒绝(基线即红),改用词形合法名——
	// 下游无空间名断言,仅此一处。
	record, space, err := fslocal.New(db).Import(ctx, "media-archive", dir)
	if err != nil {
		t.Fatalf("import %s: %v", dir, err)
	}
	// API 证:意图 CAS 到 SETTLED 且回填本记录;空间是导入创建的
	// External/Unknown;记录路径逐字等于导入路径。
	intents, err := storage.ListImportIntents(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var settled bool
	for _, it := range intents {
		if it.Path == filepath.Clean(dir) {
			if it.State != storage.ImportStateSettled || it.RecordID != record.UID {
				t.Fatalf("import intent = %s/%s, want SETTLED/%s", it.State, it.RecordID, record.UID)
			}
			settled = true
		}
	}
	if !settled {
		t.Fatal("no import intent recorded for the imported path")
	}
	if space.UID != record.SpaceUID || space.Management != storage.ManagementExternal {
		t.Fatalf("space = %+v, want the import-created External space %s", space, record.SpaceUID)
	}
	// 盘面证:导入不移动数据——inode 身份不变、导入前文件逐字节原样。
	st, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	ino, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("unsupported stat result for the imported directory")
	}
	if uint64(ino.Ino) != record.Inode {
		t.Fatalf("imported directory inode moved: %d != record %d", ino.Ino, record.Inode)
	}
	got, err := os.ReadFile(filepath.Join(dir, "existing.txt"))
	if err != nil || !bytes.Equal(got, existing) {
		t.Fatalf("pre-existing bytes disturbed by import: %q (%v)", got, err)
	}

	// 第 2 步:SharedFolder(真实准入:空间存在性/重叠/名字唯一)。
	folderRW, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "影视库", SpaceUID: space.UID, Path: "media", ReadOnly: false,
	})
	if err != nil {
		t.Fatalf("create folder 影视库: %v", err)
	}
	folderRO, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "归档", SpaceUID: space.UID, Path: "archive-ro", ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("create folder 归档: %v", err)
	}
	for _, f := range []sharing.Folder{folderRW, folderRO} {
		if f.Status != sharing.FolderActive || f.EntityVersion != 1 || f.SpaceUID != space.UID {
			t.Fatalf("folder %q = %+v, want Active/v1 on space %s", f.Name, f, space.UID)
		}
	}
	// 盘面证:folder 相对路径在视图根下真实存在。
	for _, d := range []string{mediaDir, roDir} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Fatalf("folder target %s missing on the data plane: %v", d, err)
		}
	}

	// 第 3 步:SMB binding(独立单行事务,Enabled 起步)。
	binding, _, err := sharing.CreateBinding(ctx, db, folderRW.UID, sharing.BindingSpec{
		Protocol: "SMB", ShareName: "影视库", AccessSemantics: sharing.SemanticsNative,
	})
	if err != nil {
		t.Fatalf("create smb binding: %v", err)
	}
	if binding.Status != sharing.BindingEnabled || binding.Protocol != "SMB" || binding.ShareName != "影视库" {
		t.Fatalf("binding = %+v, want Enabled SMB/影视库", binding)
	}

	return &acceptanceChain{
		dir: dir, mediaDir: mediaDir, roDir: roDir, db: db,
		space: space, record: record, folderRW: folderRW, folderRO: folderRO, binding: binding,
	}
}

// hostPath resolves a folder's view-root relative path to the host path the
// share exports (装配层语义的最小测试内补齐,见文件头缺口登记)。
func (c *acceptanceChain) hostPath(f sharing.Folder) string {
	return filepath.Join(c.record.Path, f.Path)
}

// renderInput assembles the render input from the domain facts: share names
// from the folders' product identity, paths from view-root resolution,
// entry-level read-only from the folder product bit. stateDir 携带隔离
// 实例的状态根(实例隔离块归管理切片渲染;纯渲染腿传空)。
func (c *acceptanceChain) renderInput(t *testing.T, port int, stateDir string, rows []PrincipalAccess) RenderInput {
	t.Helper()
	in := RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{
			{Name: c.binding.ShareName, Path: c.hostPath(c.folderRW), Visible: true,
				ACLMode: ACLNative, ReadOnly: c.folderRW.ReadOnly, Access: rows},
			{Name: c.folderRO.Name, Path: c.hostPath(c.folderRO), Visible: true,
				ACLMode: ACLNative, ReadOnly: c.folderRO.ReadOnly, Access: rows},
		},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: port}},
		RequireEncryption: true,
		StateDir:          stateDir,
	}
	if _, err := Render(in); err != nil {
		t.Fatalf("render from domain facts: %v", err)
	}
	return in
}

// --- 账号腿(环境分支) ---------------------------------------------------

// acceptancePrincipals 是写腿/拒腿的两个主体。非 root 宿主上 rwUser 与
// roUser 是同一 OS 账号(面级 RO,文件头差异登记);root/VM 上是两个独立
// 账号(useradd + smbpasswd -a 真二进制 fixture,见文件头 F2)。
type acceptancePrincipals struct {
	rwUser string
	roUser string
	rwAuth string // smbclient -A authfile 路径
	roAuth string
	// provision 在 smb.conf 落盘之后运行(root 分支:smbpasswd -c 要读
	// 它定位隔离 passdb——本票首轮 VM 腿的教训:供给先于落盘 = "Can't
	// load <conf>")。非 root 分支是 no-op(passdb 文件已在 plan 期写好)。
	provision func(t *testing.T, ctx context.Context)
}

// planAcceptancePrincipals 决定环境分支并备好账号素材。必须在 v.write
// 之前调用:非 root 分支要换 plumbing 的 passdb backend(平面文件)。
func planAcceptancePrincipals(t *testing.T, v *isolatedSmbd) acceptancePrincipals {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatalf("resolve current user: %v", err)
	}
	writeAuth := func(name, path, password string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(fmt.Sprintf("username = %s\npassword = %s\n", name, password)), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if os.Geteuid() == 0 {
		useradd, smbpasswd := lookSbin("useradd"), lookSbin("smbpasswd")
		if useradd == "" || smbpasswd == "" {
			t.Skip("useradd/smbpasswd absent on this host: the root-branch account fixture needs the real tools")
		}
		rwName, roName := "naslo-acc-"+randomSuffix(t), "naslo-acc-"+randomSuffix(t)
		rwPw, roPw := "f7k5-rw-纵向-写腿-42!", "f7k5-ro-只读-腿-密码-42!"
		rwAuth, roAuth := filepath.Join(v.root, "auth-rw"), filepath.Join(v.root, "auth-ro")
		for _, p := range []struct{ name string }{{rwName}, {roName}} {
			t.Cleanup(func() { removeUser(t, p.name) })
		}
		return acceptancePrincipals{rwUser: rwName, roUser: roName, rwAuth: rwAuth, roAuth: roAuth,
			provision: func(t *testing.T, ctx context.Context) {
				for _, p := range []struct{ name, pw string }{{rwName, rwPw}, {roName, roPw}} {
					// OS 用户腿(真 useradd;不用 --system:system 段
					// uid < 1000 被 Samba min domain uid 拒认证——VM
					// 实机钉过 uid 1002 认证通过)。
					out, err := exec.Command(useradd, "--no-create-home", "--shell", "/usr/sbin/nologin", p.name).CombinedOutput()
					if err != nil {
						t.Fatalf("useradd %s: %v: %s", p.name, err, out)
					}
					// passdb 腿(真 smbpasswd;-a 播种首条目:F2 的
					// 生产 argv 无 -a 对 fresh passdb 必败,VM 实机钉过)。
					pwOut, err := runStdinTool(smbpasswd, []string{"-c", v.confPath, "-a", "-s", p.name}, []byte(p.pw))
					if err != nil {
						t.Fatalf("smbpasswd -a %s: %v: %s", p.name, err, pwOut)
					}
				}
				writeAuth(rwName, rwAuth, rwPw)
				writeAuth(roName, roAuth, roPw)
			}}
	}

	// 非 root:平面 passdb + 本账号(uid < 1000 显式跳过,verticalperm 先例)。
	if n, err := strconv.Atoi(me.Uid); err != nil || n < 1000 {
		t.Skipf("current uid %s is below Samba's min domain uid (1000): the flat-passdb auth leg would fail for a non-account reason", me.Uid)
	}
	passdb := filepath.Join(v.root, "smbpasswd")
	v.withPassdbFile(passdb)
	pw := "f7k5-面级-只读-密码-42!"
	if err := os.WriteFile(passdb, []byte(smbpasswdEntry(me.Username, me.Uid, []byte(pw))), 0o600); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(v.root, "auth")
	writeAuth(me.Username, auth, pw)
	return acceptancePrincipals{rwUser: me.Username, roUser: me.Username, rwAuth: auth, roAuth: auth,
		provision: func(*testing.T, context.Context) {}}
}

// runStdinTool 交付两行 batch 载荷(pw\npw\n)给 fixture 工具,返回组合
// 输出(错误归因素材;秘密不进 argv,与生产同纪律)。
func runStdinTool(bin string, args []string, pw []byte) (string, error) {
	payload := append(append(append([]byte{}, pw...), '\n'), append(append([]byte{}, pw...), '\n')...)
	cmd := exec.Command(bin, args...)
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// runAcceptanceSmbClient 对隔离实例跑一组真 smbclient 命令。不带
// --configfile:客户端面不需要服务端配置,定位只靠 -p/-m/-A 的显式参数
// (服务端配置身份由 testparm/smbcontrol 侧的证据链钉;客户端加载它只
// 会引入无关的服务端参数面)。组合输出逐字返回(它带着断言要读的
// NT_STATUS_* 证据)。
func runAcceptanceSmbClient(ctx context.Context, t *testing.T, bin string, port int, share, authFile, cmds string) (string, error) {
	t.Helper()
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmdArgs := []string{
		"//127.0.0.1/" + share,
		"-p", fmt.Sprint(port),
		"-A", authFile,
		"-m", "SMB3",
		"-c", cmds,
	}
	cmd := exec.CommandContext(cctx, bin, cmdArgs...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// rowsFor 组装授权行:root 环境是两个独立账号(RW+RO);非 root 是本账号
// 单行(只读语义由 entryReadOnly 面承载)。
func (p acceptancePrincipals) rowsFor() []PrincipalAccess {
	rows := []PrincipalAccess{{Username: p.rwUser, Access: rights.AccessReadWrite}}
	if p.roUser != p.rwUser {
		rows = append(rows, PrincipalAccess{Username: p.roUser, Access: rights.AccessReadOnly})
	}
	return rows
}

// grantDataPlane 把 RW 共享目录的 POSIX 属主对齐到 RW 主体(NATIVE ACL
// 语义:内核权限是权威,SMB write list 在其上再 gate——§6.1)。root 分支
// (VM):目录默认 root 属主,RW 主体的 put 会在 POSIX 层被拒,与本票要
// 钉的 SMB 面语义混叠——目录归 RW 账号所有后,SMB 面的拒/放行才是被测
// 变量。非 root 分支:本账号就是属主,no-op。归档(只读入口)保持 root
// 属主:拒绝腿的否定断言不依赖属主变化。
func (p acceptancePrincipals) grantDataPlane(t *testing.T, c *acceptanceChain) {
	t.Helper()
	if os.Geteuid() != 0 {
		return
	}
	u, err := user.Lookup(p.rwUser)
	if err != nil {
		t.Fatalf("lookup rw account %s: %v", p.rwUser, err)
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		t.Fatalf("rw account uid %q: %v", u.Uid, err)
	}
	if err := os.Chown(c.hostPath(c.folderRW), uid, -1); err != nil {
		t.Fatalf("chown %s to %s: %v", c.hostPath(c.folderRW), p.rwUser, err)
	}
}

// --- 腿 1:导入 → SharedFolder → SMB binding -----------------------------

// TestVerticalAcceptanceChainImportFolderBinding:三步链真跑,API+盘面双证。
// 域状态断言在 newAcceptanceChain 内逐件落;本测试补渲染面证据——域事实
// 组装的管理片段携带真实宿主目录,共享目录在盘面真实存在。
func TestVerticalAcceptanceChainImportFolderBinding(t *testing.T) {
	c := newAcceptanceChain(t)
	in := c.renderInput(t, freePort(t), "", []PrincipalAccess{
		{Username: "naslo-f7k5", Access: rights.AccessReadWrite},
	})
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	// 片段证:两条 share 的公开名与真实宿主路径逐字在管理片段内。
	for _, want := range []string{
		"[" + c.binding.ShareName + "]", "path = " + c.hostPath(c.folderRW),
		"[" + c.folderRO.Name + "]", "path = " + c.hostPath(c.folderRO),
	} {
		if !strings.Contains(art.Body, want) {
			t.Fatalf("managed fragment lacks %q:\n%s", want, art.Body)
		}
	}
	// 入口只读位落参面:归档(ReadOnly folder)的 write list 被抑制,
	// 影视库的写能力在 write list(行内唯一 RW 主体)。
	if !strings.Contains(art.Body, "[归档]\n  path = "+c.hostPath(c.folderRO)) {
		t.Fatalf("RO folder share section is not the entry-readonly face:\n%s", art.Body)
	}
	roFace, err := PermFaceFrom(in.Shares[1].Access, in.Shares[1].ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	if len(roFace.WriteList) != 0 || len(roFace.ValidUsers) == 0 {
		t.Fatalf("entryReadOnly face = %+v, want write list wiped with the gate intact", roFace)
	}
	// 盘面证再确认:被导出的两个目录真实存在(共享边界 = 真实目录)。
	for _, d := range []string{c.hostPath(c.folderRW), c.hostPath(c.folderRO)} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Fatalf("exported path %s is not a real directory: %v", d, err)
		}
	}
}

// --- 腿 2:SMB3 客户端读 + 写 ---------------------------------------------

// TestVerticalAcceptanceSMB3ReadWrite:smbclient 以 SMB3 真连隔离 smbd,
// 读回导入前就存在的文件逐字节相等,写入新文件后 os.Stat + 字节比对
// (写后必观察)。SMB3 证明:客户端 -m SMB3 封顶 + 服务端管理基线
// server max protocol = SMB3 + smb encrypt = required——SMB2 方言不支
// 持强制加密,认证会话成立即协商落在 3.x。
func TestVerticalAcceptanceSMB3ReadWrite(t *testing.T) {
	requireClass(t, ClassDaemon)
	smbclient := lookSbin("smbclient")
	if smbclient == "" {
		t.Skip("smbclient absent on this host: the wire-level read/write proof needs a real client")
	}

	v := newIsolatedSmbd(t)
	prin := planAcceptancePrincipals(t, v) // 非 root 分支换 passdb backend,必须先于 v.write
	c := newAcceptanceChain(t)
	in := c.renderInput(t, v.spec.Port, v.root, prin.rowsFor())
	art := v.write(t, in)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	// 账号供给在 smb.conf 落盘之后(smbpasswd -c 读它定位隔离 passdb)。
	prin.provision(t, ctx)
	prin.grantDataPlane(t, c)
	ctl := NewControl()
	ctl.ProofWindow = 15 * time.Second
	start, err := ctl.Start(ctx, v.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.State != StateServing || start.Port.Outcome != PortServing {
		t.Fatalf("start receipt = %+v, want serving via port proof", start)
	}
	// 管理片段过真 testparm 解析不漂移(文件身份在服务前成立)。
	if got := v.observeDigest(t); got != art.Digest {
		t.Fatalf("observed managed digest %s != rendered %s", got, art.Digest)
	}

	// 读腿:导入前就在的文件经 SMB3 读回,逐字节相等。
	localGet := filepath.Join(v.root, "fetched.txt")
	out, err := runAcceptanceSmbClient(ctx, t, smbclient, v.spec.Port, c.binding.ShareName, prin.rwAuth,
		fmt.Sprintf("get 剧集.txt %s", localGet))
	if err != nil {
		t.Fatalf("SMB3 get refused: %v: %s", err, out)
	}
	got, err := os.ReadFile(localGet)
	if err != nil || string(got) != "第1集,第2集\n" {
		t.Fatalf("read-back bytes = %q (%v), want the pre-existing content", got, err)
	}

	// 写腿:put 的 ACK 不是落盘证据——os.Stat + 字节比对补证。
	localPut := filepath.Join(v.root, "probe-src")
	if err := os.WriteFile(localPut, []byte("f7k.5 SMB3 写腿字节"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runAcceptanceSmbClient(ctx, t, smbclient, v.spec.Port, c.binding.ShareName, prin.rwAuth,
		fmt.Sprintf("put %s f7k5-write.txt", localPut))
	if err != nil {
		t.Fatalf("SMB3 put refused: %v: %s", err, out)
	}
	landed, err := os.ReadFile(filepath.Join(c.hostPath(c.folderRW), "f7k5-write.txt"))
	if err != nil {
		t.Fatalf("put ACKed but the file is not on the data plane (写后必观察): %v", err)
	}
	if string(landed) != "f7k.5 SMB3 写腿字节" {
		t.Fatalf("landed bytes = %q, want the probe payload", landed)
	}
}

// --- 腿 3:RO 用户写被拒 ---------------------------------------------------

// TestVerticalAcceptanceROFaceDenied:RO 主体 put → NT_STATUS_ACCESS_DENIED
// + 盘面零文件。root 环境(VM)的 RO 主体是独立 OS 账号;非 root 宿主是
// 同一账号经只读面(文件头差异登记)。同 share 的 RW 主体写入成立作阳性
// 对照——证明拒绝来自权限面,不是 share 坏了。归档腿另钉产品级只读位:
// ReadOnly folder → write list 整体抑制,写能力主体同样被拒。
func TestVerticalAcceptanceROFaceDenied(t *testing.T) {
	requireClass(t, ClassDaemon)
	smbclient := lookSbin("smbclient")
	if smbclient == "" {
		t.Skip("smbclient absent on this host: the wire-level denial proof needs a real client")
	}

	v := newIsolatedSmbd(t)
	prin := planAcceptancePrincipals(t, v) // 非 root 分支换 passdb backend,必须先于 v.write
	c := newAcceptanceChain(t)
	in := c.renderInput(t, v.spec.Port, v.root, prin.rowsFor())
	art := v.write(t, in)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	prin.provision(t, ctx)
	prin.grantDataPlane(t, c)
	ctl := NewControl()
	ctl.ProofWindow = 15 * time.Second
	start, err := ctl.Start(ctx, v.spec)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.State != StateServing || start.Port.Outcome != PortServing {
		t.Fatalf("start receipt = %+v, want serving via port proof", start)
	}
	if got := v.observeDigest(t); got != art.Digest {
		t.Fatalf("observed managed digest %s != rendered %s", got, art.Digest)
	}

	localPut := filepath.Join(v.root, "probe-src")
	if err := os.WriteFile(localPut, []byte("deny-face-probe"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 盘面基线:拒绝腿前后,目标目录只有播种文件(零新增文件)。
	roBaseline := dirEntries(t, c.roDir)

	// 阳性对照:同一实例上 RW 主体在影视库写入成立。
	out, err := runAcceptanceSmbClient(ctx, t, smbclient, v.spec.Port, c.binding.ShareName, prin.rwAuth,
		fmt.Sprintf("put %s rw-probe.txt", localPut))
	if err != nil {
		t.Fatalf("rw principal put refused on the rw face (control leg broken): %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(c.hostPath(c.folderRW), "rw-probe.txt")); err != nil {
		t.Fatalf("rw put ACKed but nothing landed (写后必观察): %v", err)
	}
	rwBaseline := dirEntries(t, c.hostPath(c.folderRW))

	// RO 用户腿(独立账号环境):RO 行在写入口上只进 valid users 不进
	// write list——put 被拒,盘面零新增。非 root 环境的 RO 主体就是写
	// 主体本账号,该腿不适用(面级退化,文件头差异登记)。
	if prin.roUser != prin.rwUser {
		out, err = runAcceptanceSmbClient(ctx, t, smbclient, v.spec.Port, c.binding.ShareName, prin.roAuth,
			fmt.Sprintf("put %s ro-rw-face-probe.txt", localPut))
		if err == nil {
			t.Fatalf("the RO user put accepted on the rw entry (fail-open): %s", out)
		}
		if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
			t.Fatalf("RO user put must surface NT_STATUS_ACCESS_DENIED, got: %s", out)
		}
		if after := dirEntries(t, c.hostPath(c.folderRW)); after != rwBaseline {
			t.Fatalf("the RO user wrote to the rw entry's data plane: %d entries", after)
		}
	}

	// RO 主体:put 被拒(NT_STATUS_ACCESS_DENIED),盘面零文件。
	out, err = runAcceptanceSmbClient(ctx, t, smbclient, v.spec.Port, c.folderRO.Name, prin.roAuth,
		fmt.Sprintf("put %s ro-probe.txt", localPut))
	if err == nil {
		t.Fatalf("RO principal put accepted (fail-open): %s", out)
	}
	if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
		t.Fatalf("RO put must surface NT_STATUS_ACCESS_DENIED, got: %s", out)
	}
	if after := dirEntries(t, c.roDir); after != roBaseline {
		t.Fatalf("the RO face wrote to the data plane: %d -> %d entries", roBaseline, after)
	}

	// 归档腿(entryReadOnly):影视库的写能力主体换到只读入口同样被拒。
	out, err = runAcceptanceSmbClient(ctx, t, smbclient, v.spec.Port, c.folderRO.Name, prin.rwAuth,
		fmt.Sprintf("put %s entry-ro-probe.txt", localPut))
	if err == nil {
		t.Fatalf("entryReadOnly folder admitted a put (fail-open): %s", out)
	}
	if !strings.Contains(out, "NT_STATUS_ACCESS_DENIED") {
		t.Fatalf("entryReadOnly put must surface NT_STATUS_ACCESS_DENIED, got: %s", out)
	}
	if after := dirEntries(t, c.roDir); after != roBaseline {
		t.Fatalf("the entryReadOnly face wrote to the data plane: %d entries", after)
	}
}

// --- 腿 4:drift 检测并如实呈现 -------------------------------------------

// TestVerticalAcceptanceDriftDetectedNotSilent:手改 smb.conf → Observe 检测
// 并如实呈现(digest 漂移 + 诊断 + availability 折叠),不覆盖、不静默。
// 配置文件用生产形态(Apply 发射的纯管理片段,无隔离前奏),观察不重放:
// 漂移后文件字节保持宿主手改态;恢复后 digest 复现(机制可复算)。
func TestVerticalAcceptanceDriftDetectedNotSilent(t *testing.T) {
	requireClass(t, ClassTestparm)
	requireClass(t, ClassPing)

	c := newAcceptanceChain(t)
	in := c.renderInput(t, freePort(t), "", []PrincipalAccess{
		{Username: "naslo-f7k5", Access: rights.AccessReadWrite},
	})
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(t.TempDir(), "smb.conf")
	if err := os.WriteFile(conf, []byte(art.Body), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	observe := func() Observation {
		t.Helper()
		fragment, err := os.ReadFile(conf)
		if err != nil {
			t.Fatal(err)
		}
		obs, err := Observe(ctx, "127.0.0.1", conf, fragment, in)
		if err != nil {
			t.Fatalf("observe: %v", err)
		}
		return obs
	}

	// 基线:三链全正(可达/可解析/片段与渲染产物字节相等)。
	base := observe()
	if base.Network.Outcome != NetworkReachable || base.Config.Outcome != ConfigParsable ||
		base.Rendered.Outcome != RenderedMatch || base.Availability != storage.AvailabilityAvailable {
		t.Fatalf("baseline observation = %+v, want all-positive/Available", base)
	}

	// 手改管理值(导出路径改一个字符)→ Drift + 管理值诊断 + digest 对,
	// availability 如实折叠为 Unavailable(提示,不吞)。
	handEdited := strings.Replace(art.Body, c.hostPath(c.folderRW), c.hostPath(c.folderRW)+"X", 1)
	if handEdited == art.Body {
		t.Fatal("the managed path value must appear exactly once in the artifact")
	}
	if err := os.WriteFile(conf, []byte(handEdited), 0o600); err != nil {
		t.Fatal(err)
	}
	drifted := observe()
	if drifted.Rendered.Outcome != RenderedDrift {
		t.Fatalf("a hand-edited managed value must drift: %+v", drifted.Rendered)
	}
	if !strings.Contains(drifted.Rendered.Diagnosis, "managed values") {
		t.Fatalf("drift diagnosis must name the managed-value change: %q", drifted.Rendered.Diagnosis)
	}
	if drifted.Rendered.ExpectedDigest != art.Digest ||
		drifted.Rendered.ObservedDigest == art.Digest {
		t.Fatalf("digest pair must pin expected=rendered, observed=drifted: %+v", drifted.Rendered)
	}
	if drifted.Availability != storage.AvailabilityUnavailable {
		t.Fatalf("drift availability = %s, want Unavailable (检测并提示)", drifted.Availability)
	}
	// 不覆盖:观察后文件仍是宿主手改字节(观察不重放、不修复)。
	if got, err := os.ReadFile(conf); err != nil || string(got) != handEdited {
		t.Fatalf("observation must not rewrite the config: %v", err)
	}

	// 恢复 → digest 复现(观察机制可复算,不是一次性巧合)。
	if err := os.WriteFile(conf, []byte(art.Body), 0o600); err != nil {
		t.Fatal(err)
	}
	if restored := observe(); restored.Rendered.Outcome != RenderedMatch ||
		restored.Availability != storage.AvailabilityAvailable {
		t.Fatalf("restored config must reproduce Match/Available: %+v", restored)
	}
}

// dirEntries counts directory entries (盘面零文件的枚举面;HOST-010 同款
// 纪律:否定断言用枚举,不用推断)。
func dirEntries(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}
