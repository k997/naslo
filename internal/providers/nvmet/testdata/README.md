# nvmet Provider 实机证据夹具(naslo-hk3x)

全部夹具逐字采自 VM lab 单 lab 的 `nas-a` 节点(192.168.79.11,golden=nas-block,
指纹 242941952-1791811263-242941952),采集时间 2026-10-12 22:57–23:20 +08:00,
内核 6.12.107+deb13-amd64,nvmetcli 0.9-1(Debian forky/sid arch:all .deb,SHA256
锁定见 tests/vm/config/artifacts.env;trixie 无此包)。执行通道:主 checkout
`tests/vm ./vm exec nas-a '<cmd>'`;Provider 链经 helper socket 跑
`internal/providers/nvmet/vertical_vm_test.go`(tag vmvertical)。纪律 9:解析与
配方一律以本目录为事实源,不凭文档想象。

| 夹具 | 出处命令(均在 nas-a 上执行) |
| --- | --- |
| `nvmetcli-deb-package-facts.txt` | `dpkg-deb -I` / `dpkg-deb -c` nvmetcli_0.9-1_all.deb + 节点依赖闭合实测(import 冒烟) |
| `nvmetcli-wordforms.txt` | `nvmetcli --help`(sudo rc=255 与非 root stderr 词形)、`nvmetcli save`、`restore` 缺席文件词形 |
| `configfs-tree-populated.txt` | `find /sys/kernel/config/nvmet` + 逐属性 `cat` + `find -type l`(全链在位态;含 default-group rmdir EPERM 词形) |
| `nvmetcli-ls-populated.txt` | `sudo nvmetcli ls`(rc 0) |
| `saveconfig-populated.json` | helper 全链建立后 `cat /etc/nvmet/config.json`(1 subsystem + 2 ns + 2 hosts + port 1;与手工 `nvmetcli save` 逐字节 cmp 一致) |
| `saveconfig-empty.json` | 撤销全链+收 port 后 `nvmetcli save /tmp/...` 的空态快照 |
| `kernel-error-wordforms.txt` | 重复 mkdir EEXIST、坏 trtype EIO、enable 无 device_path EIO、同 svcid 双 port 内核静默、非空 rmdir EBUSY、default group EPERM(每段附命令) |
| `provider-vertical-transcript.txt` | vertical_vm_test.go 四腿(probe/up/errors/down)+ 端口第三形状 + 零残留终态(红→绿逐字记录) |
| `persistence-service-absence.txt` | `systemctl list-unit-files \| grep -i nvmet`(rc=1)= boot 恢复单元缺席的实机依据 |

要点(与实现一一对应,详见代码注释):

1. helper 不解析 nvmetcli 的 stdout/stderr;kernel 读回走 configfs 直读,
   快照按不透明字节处理(仅记 bytes+sha256)。spawnEffect argv 恒为
   `save <绝对 config.json 路径>`。
2. configfs 拓扑词形:port→subsystem 与 subsystem→host 全是**相对符号链接**
   (`../../../../nvmet/…`);verifyConfigfsLink 的相对分支即此实钉。
3. 内核对「同 trsvcid 第二个 port」静默接受(rc 0,监听仍单 socket)——4420
   唯一性是 userspace 责任,helper 的 nvmetPortOccupied configfs 扫描必要。
4. 实测修复(红→绿):revoke 只删 allowed_hosts 链接会留下全局 hosts/<nqn>
   对象,快照永不回空态;helper 现在在无引用时顺带删除并读回
   (removeOrphanNvmetHost;仍被其他子系统引用的对象保持原样)。
5. install-tools 自包含安装必须补 deb 自带的 /etc/nvmet/ 目录——缺它则
   helper 持久化目录门在首次 mutation 前 typed 拒绝(竖切实测钉过词形)。
6. 持久化:configfs 易失;trixie 无 nvmet.service(list-unit-files 空),
   boot 恢复链(装/启用 nvmet.service + restore)归 naslo-12pu。

采集轮全部对象(nqn.2026-01.org.naslo:hk3x-*)、port 1、host 对象、/etc/nvmet、
file backing、helper 进程与 /tmp 产物已全部销毁并逐项读回复核;nvmet 模块已
rmmod;configfs 只剩先于本票存在的 LIO target 子树。nvmetcli 本体按 restic/
rclone 先例留在 /usr/local(受控版本工具,不进 golden),节点 identity 记录
本轮部署的 helper sha256。
