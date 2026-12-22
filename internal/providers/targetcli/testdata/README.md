# targetcli Provider 实机证据夹具(naslo-ndrn)

全部夹具逐字采自 VM lab 单 lab 的 `nas-a` 节点(192.168.79.11,golden=nas-block,
指纹 242941952-1791811263-242941952),采集时间 2026-10-12 21:36–21:57 +08:00,
内核 6.12.107+deb13-amd64,targetcli 2.1.53(/usr/bin/targetcli),rtslib-fb
(Debian trixie)。执行通道:主 checkout `tests/vm ./vm exec nas-a '<cmd>'`,全部
sudo;helper 家族所有 configfs 配方同时以 `strace -f -yy`(临时安装,采集后已
purge)逐 syscall 钉死。纪律 9:解析与配方一律以本目录为事实源,不凭文档想象。

| 夹具 | 出处命令(均在 nas-a 上 sudo 执行) |
| --- | --- |
| `targetcli-ls-empty.txt` | `targetcli ls`(空态,exit 0) |
| `targetcli-ls-backstores.txt` | `targetcli ls /backstores`(iblock b1+b3 在位) |
| `saveconfig-populated.json` | `targetcli saveconfig /tmp/ndrn-saveconfig.json` 后 `cat`(1 target + ACL + LUN + portal + 2 backstore) |
| `saveconfig-empty.json` | 全部销毁后 `cat /etc/rtslib-fb-target/saveconfig.json`(空态快照) |
| `errors-wordforms.txt` | 重复/占用/缺席类拒绝的真实 stdout/stderr 与退出码(每条附命令) |
| `configfs-recipes-strace.txt` | strace 钉死的 rtslib/configfs 写序列与 kernel 错误词形(每段附命令) |
| `persistence-units.txt` | `systemctl cat rtslib-fb-targetctl.service`、`list-unit-files`、`targetctl` 缺省路径、saveconfig 缺省路径证据 |

要点(与实现一一对应,详见代码注释):

1. helper 不解析 targetcli 的 stdout;写后读回全部走 configfs 直读。快照
   (`saveconfig.json`)按 nvmet 家族先例当不透明字节处理(仅记 bytes+sha256)。
2. rtslib 给每个 backstore 独占一个新建 `core/<plugin>_<N>` HBA 目录;在既有
   HBA 目录里放第二个对象,enable 写入恒 I/O error(实测钉死)。
3. iSCSI portal 按 addr:port 全 fabric 引用计数:多个 target 可共享同一
   0.0.0.0:3260 np(单监听 socket);端口冲突仅对外部 socket 或同端口异址 np。
4. 持久化:configfs 易失;显式 `targetcli saveconfig [path]` 才落
   /etc/rtslib-fb-target/saveconfig.json(注意:不是票面假设的 /etc/target/);
   开机恢复单元 `rtslib-fb-targetctl.service`(enabled)执行 `targetctl restore`,
   快照缺席时如实容忍。
5. LUN 与 ACL 有双向自动映射不变量(rtslib 行为):建 LUN 时为每个既有 ACL 建
   `lun_<id>` 映射;建 ACL 时为每个既有 LUN 建映射。helper 原样复刻。

采集轮全部对象(`naslo-ndrn-*` / `iqn.2026-01.org.naslo.test:*`)已销毁,
configfs 空态、saveconfig 复位空快照、临时文件与 strace 包已清除;残留仅
targetcli 自身的 root 运行时文件(/root/.targetcli/{history.txt,prefs.bin}),
属工具自身行为,生产运行同样会产生。
