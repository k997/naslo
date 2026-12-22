#!/usr/bin/env bash
# naslo-50r VM 腿：svc 动作族按 init 分派的真实 socket 竖切——在 OpenRC
# (Alpine/nas-openrc) 与 runit (Void/nas-runit) 真机上，经 wire 协议
# （helper.Client 同一严格纪律）驱动 svc.unit.* 动作族全链：
# 严格解码 → init 词形门 → 精确 argv spawn → 只读面 stdout 渲染。
#
# 判词以日志逐字标记为准，全部远端输出逐字 tee 进证据日志：
#   腿0 引导形态：helper boot 日志的 actions= 词形（分派结果的机器可查
#       陈述——systemd 的 status/list 在非 systemd 宿主如实缺席，
#       runit 的 reload 如实缺席）；
#   腿1 服务列表（发现面）：svc.unit.list 返回宿主服务升序表；
#   腿2 enable/disable：钉测服务 enable → re-enable（两 init 均幂等
#       exit 0）→ disable → re-disable（OpenRC=INVOCATION_FAILED 非幂
#       等，runit=幂等 exit 0——实机词形差异逐字呈现）；
#   腿3 启停 + 状态读回：start → status(started/run) → restart → stop →
#       status(stopped/down)，只读面词事实逐字（Known=true）；
#   腿4 诚实缺席与门：词表外动词（runit 无 reload → ACTION_UNKNOWN）、
#       不存在服务（INVOCATION_FAILED）、坏词形（HELPER_GATE_REFUSED +
#       SERVICE_UNIT_NAME_INVALID）、systemd 后缀名在裸名宿主由后端如实
#       拒绝；
#   腿N native 消费面全链（naslo-7e95）：native.Control 生产装配形状
#       （ExecRunFunc + helper.Client + DetectInitDefault）在真机 init 上
#       驱动 登记（存在性门）→ 登记审计读回 → 授权 → start → status 结算
#       → 状态两轴 → stop → 结算 → 缺席登记 NOT_FOUND → Retire → 退场审
#       计读回；Register/Retire 携带生产 audit caller 契约（naslo-i7ou.6，
#       naslo-cib1 钉测）；
#   腿D disabled-but-exists 断言探针（naslo-cib1；依据 architecture §10
#       当前语义「列表成功但目标缺席时返回 NOT_FOUND」）：
#       openrc D1=未入静态 runlevel 的 stopped 服务（rc-status --all 无
#       条目 → 登记 typed NOT_FOUND，读回 rc-update 配置原样），
#       openrc D2=Dynamic Runlevel 成员（手动 start 未入静态 runlevel →
#       rc-status --all 列表成员 → 登记过门，读回 rc-update 配置原样=登
#       记不隐式 enable）；runit D1=定义仅在 /etc/sv、管理目录无条目（列
#       表无成员 → 登记 NOT_FOUND，读回管理目录原样），runit D2=管理目
#       录出现条目（显式软链）的对照（列表成员 → 登记过门，软链身份读回
#       原样=登记不隐式增删条目）。D 腿判词逐字（D1/D2-MARKER 与 NATIVE
#       PROBE 行），拒绝路径的审计行缺席（rows=0）同为判词。
#
# 判词：前置失败=总判词 FAIL；逐腿 PASS/FAIL（逐字标记）+ 总判词
# VERDICT: PASS/FAIL。日志路径见输出。
#
# 用法: tests/vm/scenarios/svc-vertical.sh [nas-openrc|nas-runit]
# 前置: 节点已 up（本脚本自带 ./vm up <profile>；发现关机则拉起，结束时
# 回归发现时的电源态）。nas-a/nas-b 不在本腿范围（systemd 词形由既有钉
# 测零回归锚定，nas-a 属并行票不动其电源态）。
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
proj_dir="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-openrc}"
log="$vm_dir/build/svc-vertical-$node-$(date +%Y%m%d-%H%M%S).log"
mkdir -p "$vm_dir/build"

case "$node" in
  nas-openrc) profile=openrc ;;
  nas-runit)  profile=runit ;;
  *) echo "== PRECONDITION FAILED: 本腿只支持 nas-openrc|nas-runit（systemd 词形由既有钉测锚定）=="; exit 1 ;;
esac

cd "$vm_dir"
echo "== scenario svc-vertical (naslo-50r), node: $node profile: $profile =="
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi
if [ "$was_down" -eq 1 ]; then
  ./vm up --profile "$profile"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
echo "-- node identity --"
./vm identity "$node" || true

# ---- 构建产物：nas-helper（静态）+ wire 驱动器（helper.Client 同纪律）
#      + native 消费面驱动器（native.Control 生产装配同形状）----
echo "-- build nas-helper + svc driver + native driver --"
helper_bin="$vm_dir/build/nas-helper-pin"
driver_src="$vm_dir/build/svcdriver/main.go"
driver_bin="$vm_dir/build/svc-driver"
native_src="$vm_dir/build/nativedriver/main.go"
native_bin="$vm_dir/build/native-driver"
mkdir -p "$(dirname "$driver_src")"
cat > "$driver_src" <<'DRV_EOF'

// _svc-driver.go — naslo-50r VM 腿的 wire 驱动器：经 helper.Client（与
// 生产消费者(两进程形态:nas-manager,svc 动作族消费方)同一客户端纪律）逐动作呼叫 svc.unit.*，结果/拒绝逐字
// 打行。动作序列由 argv 给出：action unit|-（"-" = list 空 payload）。
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"naslo/internal/helper"
)

func main() {
	if len(os.Args) < 4 || (len(os.Args)-2)%2 != 0 {
		fmt.Fprintln(os.Stderr, "usage: svc-driver <socket> <action> <unit|-> ...")
		os.Exit(2)
	}
	c := helper.NewClient(os.Args[1])
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	for i := 2; i+1 < len(os.Args); i += 2 {
		action, unit := os.Args[i], os.Args[i+1]
		var payload any
		if unit == "-" {
			payload = helper.ListPayload{}
		} else {
			payload = helper.UnitPayload{Unit: unit}
		}
		res, err := c.Call(ctx, action, payload)
		if err != nil {
			fmt.Printf("SVC %s %s ERR %v\n", action, unit, err)
			continue
		}
		fmt.Printf("SVC %s %s OK %s\n", action, unit, string(res))
	}
}
DRV_EOF
mkdir -p "$(dirname "$native_src")"
cat > "$native_src" <<'NAT_EOF'
// _native-driver.go — naslo-7e95/naslo-cib1 VM 腿的 native 消费面驱动器：
// 与生产装配（nativewiring.go assembleNative）同一形状——native.NewControl
// + ExecRunFunc + helper.Client + helper.DetectInitDefault——在真机 init
// 上驱动 native 登记闭环。两种模式：
//
//	full           登记（存在性门）→ 登记审计读回 → 授权 → start（status
//	                 结算）→ 状态两轴 → stop → 缺席登记门 → Retire → 退场
//	                 审计读回。
//	probe-register disabled-but-exists 的登记门取证探针（naslo-cib1）：登
//	                 记结果逐字呈现，预期结局由场景按 architecture §10 判
//	                 词（driver 不判词）；拒绝与过门都读回登记审计行——
//	                 rows=0（拒绝 → 无登记事实 → 无假事件）与 rows=1（过
//	                 门 → 事件与登记行同事务）都是场景判词输入。
//
// Register/Retire 携带生产 audit caller 契约（naslo-i7ou.6）：
// instance.AuditContext{Source:"API", ActorID:"vm-native-driver"}——生产
// API 面 nativeAuditCaller 的驱动器同形（来源 API + 主体逐字可回查）。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/native"
	"naslo/internal/sqlite"
)

func codeOf(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return string(errs.CodeInternal)
}

// auditCaller 是驱动器的生产同形 audit caller：nativewiring.go 的
// nativeAuditCaller 把会话主体折算成 {Source:"API", ActorID:…}，事件随登
// 记行同事务落库；驱动器在 VM 腿扮演同一调用角色，来源/主体逐字断言。
var auditCaller = instance.AuditContext{Source: "API", ActorID: "vm-native-driver"}

// printRegisterAudit 读回 nativesvc.register 审计行（caller 契约的事件证
// 据）。probe 路径按 details 的 unit 键定位——拒绝路径没有 uid 可循；
// rows=0 与 rows=1 都是场景判词输入。
func printRegisterAudit(ctx context.Context, db *sqlite.DB, unit string) {
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT source, COALESCE(actor_id, ''), target FROM audit_events "+
				"WHERE action = 'nativesvc.register' AND details_json LIKE ? ORDER BY at, id",
			`%"unit":"`+unit+`"%`)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			n++
			var src, actor, target string
			if err := rows.Scan(&src, &actor, &target); err != nil {
				return err
			}
			fmt.Printf("NATIVE PROBE AUDIT nativesvc.register rows=%d src=%s actor=%s target=%s\n", n, src, actor, target)
		}
		if n == 0 {
			fmt.Printf("NATIVE PROBE AUDIT nativesvc.register rows=0\n")
		}
		return rows.Err()
	})
	if err != nil {
		fmt.Printf("NATIVE PROBE AUDIT nativesvc.register ERR %v\n", err)
	}
}

// printAuditByTarget 按 target（uid）读回一类审计行（full 链的登记/退场
// 同事务事件读回）。
func printAuditByTarget(ctx context.Context, db *sqlite.DB, action, target string) {
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT source, COALESCE(actor_id, '') FROM audit_events "+
				"WHERE action = ? AND target = ? ORDER BY at, id",
			action, target)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			n++
			var src, actor string
			if err := rows.Scan(&src, &actor); err != nil {
				return err
			}
			fmt.Printf("NATIVE AUDIT %s rows=%d src=%s actor=%s target=%s\n", action, n, src, actor, target)
		}
		if n == 0 {
			fmt.Printf("NATIVE AUDIT %s rows=0 target=%s\n", action, target)
		}
		return rows.Err()
	})
	if err != nil {
		fmt.Printf("NATIVE AUDIT %s ERR %v\n", action, err)
	}
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: native-driver <socket> <service> <full|probe-register>")
		os.Exit(2)
	}
	sock, svc, mode := os.Args[1], os.Args[2], os.Args[3]
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	kind := helper.DetectInitDefault()
	fmt.Printf("NATIVE INIT %s\n", kind)
	home := "/tmp/naslo-native-pin"
	if err := os.MkdirAll(filepath.Join(home, "records"), 0o700); err != nil {
		fmt.Printf("NATIVE HOME ERR %v\n", err)
		os.Exit(1)
	}
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(home, "native.db"), Bootstrap: true})
	if err != nil {
		fmt.Printf("NATIVE DB ERR %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	ctl := native.NewControl(native.Config{
		DB:         db,
		RecordsDir: filepath.Join(home, "records"),
		Run:        native.ExecRunFunc(),
		Helper:     helper.NewClient(sock),
		Init:       kind,
	})
	if mode == "probe-register" {
		// 取证探针（naslo-cib1）：disabled-but-exists 的服务能否过存在性
		// 门，逐字呈现不判词——预期结局由场景按 §10 语义断言。
		rec, err := ctl.Register(ctx, auditCaller, svc, "")
		if err != nil {
			fmt.Printf("NATIVE PROBE REGISTER ERR code=%s detail=%v\n", codeOf(err), err)
		} else {
			fmt.Printf("NATIVE PROBE REGISTER OK uid=%s unit=%s\n", rec.UID, rec.Unit)
		}
		printRegisterAudit(ctx, db, svc)
		return
	}
	rec, err := ctl.Register(ctx, auditCaller, svc, "")
	if err != nil {
		fmt.Printf("NATIVE REGISTER ERR %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("NATIVE REGISTER OK uid=%s unit=%s\n", rec.UID, rec.Unit)
	printAuditByTarget(ctx, db, "nativesvc.register", rec.UID)
	rc, err := ctl.Start(ctx, rec.UID)
	if err != nil {
		fmt.Printf("NATIVE START ERR %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("NATIVE START state=%s word=%s known=%t detail=%q\n", rc.State, rc.ActiveWord, rc.ActiveKnown, rc.Detail)
	_, obs, err := ctl.State(ctx, rec.UID)
	if err != nil {
		fmt.Printf("NATIVE STATE ERR %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("NATIVE STATE active=%s/%t enabled=%s/%t\n", obs.Active.Word, obs.Active.Known, obs.Enabled.Word, obs.Enabled.Known)
	rc, err = ctl.Stop(ctx, rec.UID)
	if err != nil {
		fmt.Printf("NATIVE STOP ERR %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("NATIVE STOP state=%s word=%s known=%t detail=%q\n", rc.State, rc.ActiveWord, rc.ActiveKnown, rc.Detail)
	// 存在性门的诚实缺席：宿主上不存在的服务 → NOT_FOUND，绝不凭申报登记。
	if _, err := ctl.Register(ctx, auditCaller, "no-such-native-svc", ""); err != nil {
		fmt.Printf("NATIVE REGISTER-ABSENT code=%s\n", codeOf(err))
	} else {
		fmt.Println("NATIVE REGISTER-ABSENT code=NONE (fail-open!)")
		os.Exit(1)
	}
	rr, err := ctl.Retire(ctx, auditCaller, rec.UID)
	if err != nil {
		fmt.Printf("NATIVE RETIRE ERR %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("NATIVE RETIRE OK rowExisted=%t recordRemoved=%t\n", rr.RowExisted, rr.RecordRemoved)
	printAuditByTarget(ctx, db, "nativesvc.retire", rec.UID)
}
NAT_EOF
(cd "$proj_dir" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$helper_bin" ./cmd/nas-helper)
(cd "$proj_dir" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$driver_bin" "$driver_src")
(cd "$proj_dir" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$native_bin" "$native_src")
echo "built: $helper_bin $(sha256sum "$helper_bin" | cut -c1-16)… $driver_bin $native_bin"

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"

run_logged() { # run_logged <远端命令…> — 逐字 tee 进证据日志
  local cmd="$1"
  set +e
  ./vm exec "$node" "$cmd" 2>&1 | tee -a "$log"
  local rc="${PIPESTATUS[0]}"
  set -e
  echo "remote-rc=$rc" | tee -a "$log"
  return "$rc"
}

# 现场清理：上轮可能残留的远端件。
./vm exec "$node" "sudo rm -rf /tmp/naslo-svc-pin /usr/local/bin/nas-helper-pin /usr/local/bin/svc-driver /usr/local/bin/native-driver /tmp/naslo-native-pin" 2>/dev/null || true

verdict=PASS

echo "-- 前置：产物部署 + helper 起动（root）+ 生产 socket 几何复刻 --"
scp -q "${SSH_OPTS[@]}" "$helper_bin" "$driver_bin" "$native_bin" "$remote:/tmp/"
run_logged 'set -x
uid=$(id -u naslab)
sudo install -m 755 /tmp/nas-helper-pin /usr/local/bin/nas-helper-pin
sudo install -m 755 /tmp/svc-driver /usr/local/bin/svc-driver
sudo install -m 755 /tmp/native-driver /usr/local/bin/native-driver
sudo groupadd -f naslo
sudo usermod -aG naslo naslab
sudo rm -rf /run/naslo && sudo mkdir -p /run/naslo && sudo chown root:naslo /run/naslo && sudo chmod 750 /run/naslo
sudo rm -f /run/naslo/helper.sock /tmp/naslo-svc-helper.log
## 生产 socket 的组属主来自单元 Group=naslo（naslo-69j）；本腿无 systemd
## 单元：helper 进程内刻意不 chgrp（组属主归部署保障），这里 bind 后补
## chgrp——socket 文件继承创建进程组，root:root 会让设计消费者不可达
## （69j 实测教训；sudo -u root -g 组合被节点 sudoers 拒，Alpine 实测）。
sudo sh -c "nohup /usr/local/bin/nas-helper-pin --socket /run/naslo/helper.sock --allow-uid $uid > /tmp/naslo-svc-helper.log 2>&1 &"
for i in 1 2 3 4 5 6 7 8 9 10; do sudo test -S /run/naslo/helper.sock && break; sleep 1; done
sudo test -S /run/naslo/helper.sock && sudo chgrp naslo /run/naslo/helper.sock
sudo ls -l /run/naslo/ 2>&1
sudo cat /tmp/naslo-svc-helper.log' || true
if ! grep -q "nas-helper.*listening" "$log"; then
  echo "== PRECONDITION FAILED: nas-helper 未在节点上起动 =="
  echo "log: $log"
  if [ "$was_down" -eq 1 ]; then ./vm down >/dev/null 2>&1 || true; fi
  exit 1
fi

# 钉测服务定义 + 全动作序列（init 分支的远端件由本函数生成）。
if [ "$node" = "nas-openrc" ]; then
  setup_pin='
cat > /tmp/naslo-pin <<RCEOF
#!/sbin/openrc-run
description="naslo-50r pin test service (resident sleep)"
command="/bin/sleep"
command_args="2147483647"
command_background=true
pidfile="/run/naslo-pin.pid"
RCEOF
sudo install -m 755 /tmp/naslo-pin /etc/init.d/naslo-pin'
  enable_pin='sudo rc-update add naslo-pin default'
  disable_pin_probe='sudo rc-update del naslo-pin default'
  teardown_pin='sudo rc-update del naslo-pin default 2>/dev/null; sudo rc-service naslo-pin stop 2>/dev/null; sudo rm -f /etc/init.d/naslo-pin /tmp/naslo-pin'
else
  setup_pin='
sudo mkdir -p /etc/sv/naslo-pin
printf "#!/bin/sh\nexec sleep 2147483647\n" | sudo tee /etc/sv/naslo-pin/run >/dev/null
sudo chmod 755 /etc/sv/naslo-pin/run
sudo ln -sfn /etc/sv/naslo-pin /var/service/naslo-pin
sleep 7'
  # svonly 是腿 D1 的定义态：服务定义在场、管理目录零条目（naslo-cib1）。
  setup_pin_svonly='
sudo mkdir -p /etc/sv/naslo-pin
printf "#!/bin/sh\nexec sleep 2147483647\n" | sudo tee /etc/sv/naslo-pin/run >/dev/null
sudo chmod 755 /etc/sv/naslo-pin/run'
  enable_pin='sudo ln -sfn /etc/sv/naslo-pin /var/service/naslo-pin'
  disable_pin_probe='sudo rm -f /var/service/naslo-pin'
  teardown_pin='sudo rm -f /var/service/naslo-pin; sleep 2; sudo rm -rf /etc/sv/naslo-pin'
fi

echo "-- 腿0-4 观察本体 --"
run_logged "set -x
$setup_pin
echo '=== boot log actions= (腿0 引导形态) ==='
sudo cat /tmp/naslo-svc-helper.log
echo '=== wire calls ==='
sudo -u naslab /usr/local/bin/svc-driver /run/naslo/helper.sock \
  svc.unit.list - \
  svc.unit.enable naslo-pin \
  svc.unit.enable naslo-pin \
  svc.unit.start naslo-pin \
  svc.unit.status naslo-pin \
  svc.unit.restart naslo-pin \
  svc.unit.status naslo-pin \
  svc.unit.stop naslo-pin \
  svc.unit.status naslo-pin \
  svc.unit.disable naslo-pin \
  svc.unit.disable naslo-pin \
  svc.unit.reload naslo-pin \
  svc.unit.status no-such-svc \
  svc.unit.start bad/name \
  svc.unit.start sshd.service
$teardown_pin" || true

# ---- 腿N：native 消费面全链（naslo-7e95）——生产装配形状在真机 init 上
# 驱动 登记（+ 同事务审计读回）→授权→start→status 结算→两轴状态→stop→
# 缺席登记门→Retire（+ 同事务审计读回）。
echo "-- 腿N native 消费面全链 --"
run_logged "set -x
$setup_pin
$enable_pin
sudo rm -rf /tmp/naslo-native-pin
sudo -u naslab /usr/local/bin/native-driver /run/naslo/helper.sock naslo-pin full
$teardown_pin
sudo rm -rf /tmp/naslo-native-pin" || true

# ---- 腿D：disabled-but-exists 断言探针（naslo-cib1；判词依据 =
# architecture §10「OpenRC 服务必须是成功读取并解析的 rc-status --all 列
# 表成员（包含 Dynamic Runlevel 条目）；runit 服务必须出现在配置的服务管
# 理目录中……列表成功但目标缺席时返回 NOT_FOUND。登记不隐式 enable，也
# 不改变宿主启动配置」）。每条探针独立 home + 前后读回，判词走 D1/D2-
# MARKER 与 NATIVE PROBE 行。
echo "-- 腿D disabled-but-exists 断言探针 --"
if [ "$node" = "nas-openrc" ]; then
  run_logged "
## D1 未入静态 runlevel 的 stopped 服务（前置：定义在场、未 enable、已停）
$setup_pin
$disable_pin_probe
sudo rc-service naslo-pin stop 2>/dev/null || true
sleep 1
echo '=== D1 host rc-update show（静态 runlevel 逐字） ==='
rc-update show
echo '=== D1 host rc-status --all 对 naslo-pin 的覆盖（逐字） ==='
rc-status --all | grep naslo-pin || echo '(naslo-pin absent from rc-status --all)'
echo '=== D1 host rc-service naslo-pin status ==='
rc-service naslo-pin status || true
echo '=== D1 helper 逐字（svc.unit.list + svc.unit.status） ==='
sudo -u naslab /usr/local/bin/svc-driver /run/naslo/helper.sock svc.unit.list - svc.unit.status naslo-pin
echo '=== D1 marker（rc-status 存在性覆盖面） ==='
if rc-status --all 2>/dev/null | grep -qE '(^|[[:space:]])naslo-pin([[:space:]]|$)'; then
  echo 'D1-MARKER rc-status naslo-pin: LISTED'
else
  echo 'D1-MARKER rc-status naslo-pin: ABSENT'
fi
sudo rm -rf /tmp/naslo-native-pin
sudo -u naslab /usr/local/bin/native-driver /run/naslo/helper.sock naslo-pin probe-register
echo '=== D1 read-back（登记拒绝后 rc-update 配置原样） ==='
rc-update show
if rc-update show 2>/dev/null | grep -qE '(^|[[:space:]])naslo-pin([[:space:]]|$)'; then
  echo 'D1-MARKER rc-update naslo-pin: PRESENT'
else
  echo 'D1-MARKER rc-update naslo-pin: ABSENT'
fi
$teardown_pin
sudo rm -rf /tmp/naslo-native-pin" || true

  run_logged "
## D2 Dynamic Runlevel 成员（手动 start、未入静态 runlevel → rc-status --all 列表成员）
$setup_pin
sudo rc-service naslo-pin start
sleep 1
echo '=== D2 host rc-status --all（naslo-pin 所在节逐字） ==='
rc-status --all | grep -B2 naslo-pin || true
echo '=== D2 host rc-service naslo-pin status ==='
rc-service naslo-pin status || true
echo '=== D2 helper 逐字（svc.unit.list + svc.unit.status） ==='
sudo -u naslab /usr/local/bin/svc-driver /run/naslo/helper.sock svc.unit.list - svc.unit.status naslo-pin
echo '=== D2 marker（dynamic 成员覆盖面） ==='
if rc-status --all 2>/dev/null | grep -qE '(^|[[:space:]])naslo-pin([[:space:]]|$)'; then
  echo 'D2-MARKER rc-status naslo-pin: LISTED'
else
  echo 'D2-MARKER rc-status naslo-pin: ABSENT'
fi
sudo rm -rf /tmp/naslo-native-pin
sudo -u naslab /usr/local/bin/native-driver /run/naslo/helper.sock naslo-pin probe-register
echo '=== D2 read-back（登记成功后 rc-update 配置原样=登记不隐式 enable） ==='
rc-update show
if rc-update show 2>/dev/null | grep -qE '(^|[[:space:]])naslo-pin([[:space:]]|$)'; then
  echo 'D2-MARKER rc-update naslo-pin: PRESENT'
else
  echo 'D2-MARKER rc-update naslo-pin: ABSENT'
fi
$teardown_pin
sudo rm -rf /tmp/naslo-native-pin" || true
else
  run_logged "
## D1 定义仅存在 /etc/sv，服务管理目录无条目（前置：显式摘除管理目录条目）
sudo rm -f /var/service/naslo-pin
sleep 2
$setup_pin_svonly
echo '=== D1 host ls -l /var/service（逐字） ==='
ls -l /var/service
echo '=== D1 host sv status（条目缺席逐字） ==='
sv status /var/service/naslo-pin || true
echo '=== D1 helper 逐字（svc.unit.list + svc.unit.status） ==='
sudo -u naslab /usr/local/bin/svc-driver /run/naslo/helper.sock svc.unit.list - svc.unit.status naslo-pin
echo '=== D1 marker（管理目录覆盖面） ==='
if test -e /var/service/naslo-pin; then
  echo 'D1-MARKER svcdir naslo-pin: PRESENT'
else
  echo 'D1-MARKER svcdir naslo-pin: ABSENT'
fi
sudo rm -rf /tmp/naslo-native-pin
sudo -u naslab /usr/local/bin/native-driver /run/naslo/helper.sock naslo-pin probe-register
echo '=== D1 read-back（登记拒绝后管理目录原样） ==='
ls -l /var/service
if test -e /var/service/naslo-pin; then
  echo 'D1-MARKER svcdir naslo-pin: PRESENT'
else
  echo 'D1-MARKER svcdir naslo-pin: ABSENT'
fi
$teardown_pin
sudo rm -rf /tmp/naslo-native-pin" || true

  run_logged "
## D2 对照：管理目录出现条目（显式软链 enable）→ 列表成员 → 过存在性门
$setup_pin_svonly
$enable_pin
sleep 7
echo '=== D2 host ls -l /var/service（逐字） ==='
ls -l /var/service
echo '=== D2 host readlink（登记前软链身份逐字） ==='
readlink /var/service/naslo-pin || true
echo '=== D2 host sv status ==='
sv status /var/service/naslo-pin || true
echo '=== D2 helper 逐字（svc.unit.list + svc.unit.status） ==='
sudo -u naslab /usr/local/bin/svc-driver /run/naslo/helper.sock svc.unit.list - svc.unit.status naslo-pin
echo '=== D2 marker（管理目录条目在场） ==='
if test -e /var/service/naslo-pin; then
  echo 'D2-MARKER svcdir naslo-pin: PRESENT'
else
  echo 'D2-MARKER svcdir naslo-pin: ABSENT'
fi
sudo rm -rf /tmp/naslo-native-pin
sudo -u naslab /usr/local/bin/native-driver /run/naslo/helper.sock naslo-pin probe-register
echo '=== D2 read-back（登记成功后管理目录原样=登记不隐式增删条目） ==='
ls -l /var/service
readlink /var/service/naslo-pin || true
if test -e /var/service/naslo-pin; then
  echo 'D2-MARKER svcdir naslo-pin: PRESENT'
else
  echo 'D2-MARKER svcdir naslo-pin: ABSENT'
fi
$teardown_pin
sudo rm -rf /tmp/naslo-native-pin" || true
fi

echo "-- 收尾：helper 下电 --"
run_logged '## 收尾下电（naslo-cib1 实测钉死）：Alpine busybox 的 pkill/pgrep 默认
## 按 cmdline[0] 匹配且 -x 要求全路径逐字相等——既有收尾 pkill -x
## nas-helper-pin 在 nas-openrc 上 rc=1 从未杀中（7e95 轮即如此）；
## Void procps 的 -x 则按 comm 匹配。两 init 的公共有效词形是 -f 锚点
## 正则（^ 排除承载命令串的 bash 自身——无锚 -f 会自匹配自杀，实测）。
sudo pkill -f "^/usr/local/bin/nas-helper-pin( |\$)" || true
sleep 1
if pgrep -f "^/usr/local/bin/nas-helper-pin( |\$)" >/dev/null 2>&1; then
  echo "CLEANUP-MARKER helper: ALIVE"
else
  echo "CLEANUP-MARKER helper: GONE"
fi
sudo rm -rf /run/naslo /tmp/naslo-svc-helper.log' || true

# ---- 逐腿判定（grep -E 词形逐字标记；capture 到变量再匹配，防管道 SIGPIPE）----
check() { # check <腿> <pattern>
  local leg="$1" p="$2"
  if grep -Eq -- "$p" "$log"; then
    echo "  $leg: PASS ($p)"
  else
    echo "  $leg: FAIL 缺证据 ($p)"
    verdict=FAIL
  fi
}

if [ "$node" = "nas-openrc" ]; then
  check "腿0 引导形态(systemd 动作缺席/openrc 八动作在册)" 'nas-helper .*actions=\[[^]]*svc.unit.disable svc.unit.enable svc.unit.list svc.unit.reload svc.unit.restart svc.unit.start svc.unit.status svc.unit.stop[^]]*\]'
  check "腿1 服务列表" '^SVC svc.unit.list - OK '
  check "腿2 enable 幂等" '^SVC svc.unit.enable naslo-pin OK'
  check "腿2 disable" '^SVC svc.unit.disable naslo-pin OK'
  check "腿2 re-disable 非幂等(INVOCATION_FAILED)" '^SVC svc.unit.disable naslo-pin ERR .*INVOCATION_FAILED'
  check "腿3 start" '^SVC svc.unit.start naslo-pin OK'
  check "腿3 status started(Known)" '"word":"started","known":true'
  check "腿3 restart" '^SVC svc.unit.restart naslo-pin OK'
  check "腿3 status stopped(Known)" '"word":"stopped","known":true'
  check "腿4 reload 未定义(INVOCATION_FAILED)" '^SVC svc.unit.reload naslo-pin ERR .*INVOCATION_FAILED'
else
  check "腿0 引导形态(reload 如实缺席+systemd 动作不在册)" 'nas-helper .*actions=\[[^]]*svc.unit.disable svc.unit.enable svc.unit.list svc.unit.restart svc.unit.start svc.unit.status svc.unit.stop[^]]*\]'
  check "腿1 服务列表" '^SVC svc.unit.list - OK '
  check "腿2 enable 幂等" '^SVC svc.unit.enable naslo-pin OK'
  check "腿2 re-disable 幂等" '^SVC svc.unit.disable naslo-pin OK'
  check "腿3 start" '^SVC svc.unit.start naslo-pin OK'
  check "腿3 status run(Known)" '"word":"run","known":true'
  check "腿3 status down(Known)" '"word":"down","known":true'
  check "腿4 reload 不在册(ACTION_UNKNOWN)" '^SVC svc.unit.reload naslo-pin ERR .*ACTION_UNKNOWN'
fi
check "腿4 不存在服务(INVOCATION_FAILED)" '^SVC svc.unit.status no-such-svc ERR .*INVOCATION_FAILED'
check "腿4 systemd 后缀名(INVOCATION_FAILED)" '^SVC svc.unit.start sshd.service ERR .*INVOCATION_FAILED'
check "腿4 词形外名字(HELPER_GATE_REFUSED)" '^SVC svc.unit.start bad/name ERR .*HELPER_GATE_REFUSED'
check "收尾 helper 下电无残留" '^CLEANUP-MARKER helper: GONE$'

# 腿N：native 消费面全链（分派在真机 init 上认对 init；生产装配形状；
# Register/Retire 携带生产 audit caller 契约——事件与登记/退场同事务，
# 来源/主体读回逐字钉测，naslo-cib1）。
if [ "$node" = "nas-openrc" ]; then
  check "腿N native init 分派(openrc)" '^NATIVE INIT openrc$'
  check "腿N native 登记(存在性门过)" '^NATIVE REGISTER OK uid=pin-[A-Za-z0-9_-]+ unit=naslo-pin$'
  check "腿N native start 结算(Succeeded/started)" '^NATIVE START state=Succeeded word=started known=true'
  check "腿N native 状态两轴(started + default)" '^NATIVE STATE active=started/true enabled=default/true$'
  check "腿N native stop 结算(Succeeded/stopped)" '^NATIVE STOP state=Succeeded word=stopped known=true'
  check "腿N native 缺席登记门(NOT_FOUND)" '^NATIVE REGISTER-ABSENT code=NOT_FOUND$'
  check "腿N native 撤权清理(行+记录同灭)" '^NATIVE RETIRE OK rowExisted=true recordRemoved=true$'
else
  check "腿N native init 分派(runit)" '^NATIVE INIT runit$'
  check "腿N native 登记(存在性门过)" '^NATIVE REGISTER OK uid=pin-[A-Za-z0-9_-]+ unit=naslo-pin$'
  check "腿N native start 结算(Succeeded/run)" '^NATIVE START state=Succeeded word=run known=true'
  check "腿N native 状态两轴(run + linked)" '^NATIVE STATE active=run/true enabled=linked/true$'
  check "腿N native stop 结算(Succeeded/down)" '^NATIVE STOP state=Succeeded word=down known=true'
  check "腿N native 缺席登记门(NOT_FOUND)" '^NATIVE REGISTER-ABSENT code=NOT_FOUND$'
  check "腿N native 撤权清理(行+记录同灭)" '^NATIVE RETIRE OK rowExisted=true recordRemoved=true$'
fi
check "腿N native 登记审计(caller 契约,同事务)" '^NATIVE AUDIT nativesvc.register rows=1 src=API actor=vm-native-driver target=pin-'
check "腿N native 退场审计(caller 契约,同事务)" '^NATIVE AUDIT nativesvc.retire rows=1 src=API actor=vm-native-driver target=pin-'

# 腿D：disabled-but-exists 断言探针（naslo-cib1；判词依据 = architecture
# §10 存在性门语义：列表成功但目标缺席 → typed NOT_FOUND；dynamic 条目与
# 管理目录条目是合法成员；登记不隐式 enable/不隐式增删条目）。
if [ "$node" = "nas-openrc" ]; then
  check "腿D1 未入静态 runlevel 的 stopped 服务不在 rc-status --all" '^D1-MARKER rc-status naslo-pin: ABSENT$'
  check "腿D1 helper status 逐字(stopped/Known)" '"unit":"naslo-pin","word":"stopped","known":true'
  check "腿D1 登记拒绝(typed NOT_FOUND)" '^NATIVE PROBE REGISTER ERR code=NOT_FOUND'
  check "腿D1 拒绝路径无登记审计行(rows=0)" '^NATIVE PROBE AUDIT nativesvc.register rows=0$'
  check "腿D1 读回 rc-update 配置未被登记改动" '^D1-MARKER rc-update naslo-pin: ABSENT$'
  check "腿D2 manual 动态节成员在 rc-status --all" '^D2-MARKER rc-status naslo-pin: LISTED$'
  check "腿D2 dynamic 成员登记过门" '^NATIVE PROBE REGISTER OK uid=pin-[A-Za-z0-9_-]+ unit=naslo-pin$'
  check "腿D2 过门路径登记审计行(caller 契约)" '^NATIVE PROBE AUDIT nativesvc.register rows=1 src=API actor=vm-native-driver target=pin-'
  check "腿D2 读回 rc-update 配置未被登记改动(不隐式 enable)" '^D2-MARKER rc-update naslo-pin: ABSENT$'
else
  check "腿D1 定义仅在 /etc/sv 时服务目录无条目" '^D1-MARKER svcdir naslo-pin: ABSENT$'
  check "腿D1 helper status 缺席(INVOCATION_FAILED)" '^SVC svc.unit.status naslo-pin ERR .*INVOCATION_FAILED'
  check "腿D1 登记拒绝(typed NOT_FOUND)" '^NATIVE PROBE REGISTER ERR code=NOT_FOUND'
  check "腿D1 拒绝路径无登记审计行(rows=0)" '^NATIVE PROBE AUDIT nativesvc.register rows=0$'
  check "腿D1 读回服务目录未被登记改动" '^D1-MARKER svcdir naslo-pin: ABSENT$'
  check "腿D2 服务目录条目在场(对照)" '^D2-MARKER svcdir naslo-pin: PRESENT$'
  check "腿D2 软链身份逐字(登记前后原样)" '^/etc/sv/naslo-pin$'
  check "腿D2 条目在场登记过门" '^NATIVE PROBE REGISTER OK uid=pin-[A-Za-z0-9_-]+ unit=naslo-pin$'
  check "腿D2 过门路径登记审计行(caller 契约)" '^NATIVE PROBE AUDIT nativesvc.register rows=1 src=API actor=vm-native-driver target=pin-'
  check "腿D2 读回服务目录未被登记改动(不隐式增删条目)" '^D2-MARKER svcdir naslo-pin: PRESENT$'
fi

# 现场清理：远端件下节点。
./vm exec "$node" "sudo rm -f /usr/local/bin/nas-helper-pin /usr/local/bin/svc-driver /usr/local/bin/native-driver /tmp/nas-helper-pin /tmp/svc-driver /tmp/native-driver; sudo rm -rf /tmp/naslo-native-pin" 2>/dev/null || true

echo "log: $log"
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (node=$node ip=$ip) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字日志见上) =="
fi

if [ "$was_down" -eq 1 ]; then
  ./vm down >/dev/null 2>&1 || true
fi

[ "$verdict" = PASS ]
