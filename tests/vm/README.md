# tests/vm — naslo 集成测试 VM 环境

本目录是 naslo 测试套件的 VM 集成测试环境：提供 KVM Debian 真机节点、裸数据盘、故障注入
原语与受控版本工具安装。需要真实宿主行为（挂载、服务、网络、特权动作）的测试放在这里，
单元测试与各包同目录（docs/architecture.md §12 的特权边界决定了哪些行为只能在 VM 验证）。

每台 NAS 节点是完整 Debian 13 虚拟机（独立内核 / systemd / /dev / udev / Samba / NFS），
不用容器模拟 NAS。普通 NAS profile 不运行容器 daemon；`app-docker` 是隔离例外，
仅用于架构 §7 的真实 Docker 应用生命周期与撤权关流测试。第三方依赖 Docker 仍只放在
fixture 节点。

本套件由 Nexora `tests/vm` 迁移（naslo-0iz），golden 构建脚本、cloud-init 模板与命令面
保持同构；与原版的全部差异见文末「与 Nexora 原版的差异」。

## golden 镜像分层

```text
宿主机 (Linux + KVM + libvirt)
  └── ./vm                              统一控制台
        ├── cache/debian-13-generic-amd64.qcow2     官方 base（只下载一次）
        ├── images/nas-core.qcow2                   golden: NAS SUT 底座（无容器 daemon）
        │     ├── images/nas-zfs.qcow2              派生(backing←core): OpenZFS
        │     ├── images/nas-app.qcow2              派生(backing←core): rootless Podman
        │     ├── images/nas-app-docker.qcow2       派生(backing←core): rootful Docker 应用测试
        │     ├── images/nas-block.qcow2            派生(backing←core): LIO/iSCSI + NVMe-oF 工具链
        │     ├── runtime/nas-a/system.qcow2        节点 CoW overlay（nas-a 192.168.79.11）
        │     └── runtime/nas-b/system.qcow2        节点 CoW overlay（nas-b 192.168.79.12）
        ├── images/nas-fixture.qcow2                golden: 外部依赖模拟器（Docker+NUT）
        │     └── runtime/fixture-a                 fixture 节点（192.168.79.13）
        └── libvirt 网络 naslo-lab (192.168.79.0/24 NAT, virbr79)
              按 MAC 预留 IP: nas-builder=.10  nas-a=.11  nas-b=.12  fixture-a=.13
```

| golden | 基于 | 内容 | 适用 |
| --- | --- | --- | --- |
| `nas-core` | Debian base | systemd、ext4/XFS/btrfs、mdadm/LVM、ACL/quota、Samba/NFS 工具、smartmontools、qemu-guest-agent；**无 Docker/Podman** | 存储/SMB/NFS/API/Files 功能 |
| `nas-zfs` | ← core | OpenZFS（zfsutils + dkms + headers + ZED） | OpenZFS 托管链 |
| `nas-app` | ← core | rootless Podman、uidmap、slirp4netns/passt、fuse-overlayfs、dbus-user-session、Quadlet、subuid/lingering 预配；ffmpeg/ffprobe/poppler/exiftool | M9 App 管理 |
| `nas-app-docker` | ← core | rootful Docker CE/Compose、契约镜像 Jellyfin 12.1.0、Immich v3.2.4 服务/机器学习/数据库与 Valkey、alpine:3.20、busybox:latest 预缓存 | 架构 §7 生命周期/撤权验收 |
| `nas-block` | ← core | targetcli-fb/LIO（含 python3-rtslib-fb）、open-iscsi（iscsiadm）、nvme-cli；iscsi 服务 stopped+disabled、无 target/LUN/ACL 配置；内核模块不预加载（nvmetcli 不在 trixie，NVMe-oF target 走 configfs + nvme-cli） | M18 块共享（iSCSI/NVMe-oF） |
| `nas-fixture` | Debian base（16G 盘） | Docker CE + compose、NUT server + dummy-ups、测试 CA/compose 脚手架 | M8/M10 的外部端点、UPS |
| `nas-openrc` | Alpine 官方 bios-cloudinit 云镜像（3.22，独立 base） | OpenRC 即 init；bash/sudo/qemu-guest-agent；sshd enabled；无 systemd（naslo-50r） | OpenRC init 方言钉测（svc 族 VM 腿） |
| `nas-runit` | Void 官方 ROOTFS（20250202，Debian builder 内装配成盘，独立 base） | runit 即 PID1；内核 + grub(BIOS)/串口控制台；sshd/dhcpcd/agetty-ttyS0 enable；naslab 烘焙（无 cloud-init，naslo-50r） | runit init 方言钉测（svc 族 VM 腿） |

`nas-app-docker` 的七个应用镜像由宿主 Docker 缓存并导入 guest，构建不依赖 guest registry 连通性。构建前宿主须缓存
Jellyfin、Alpine、busybox、Immich 服务/机器学习/Postgres 和 Valkey 表中列出的 tag。Jellyfin 12.1.0 是本仓固定契约镜像，config
image ID 必须以 `sha256:6370ab0005b4` 开头（与 `integrations/jellyfin` 的真实契约测试记录一致）。构建器把镜像组导出到临时只读盘，依据归档 OCI manifest digest
校验 guest 导入结果，并验证 Jellyfin 版本标签为 `12.1`。

### 关键边界（沿袭 Nexora 的设计裁决，出处 tests/vm/README 与 D6/D5 冻结）

- **普通 NAS SUT 节点不运行容器 daemon。** 例外仅为 `app-docker` profile：它在独立的
  `nas-a` 测试节点运行产品正式支持的 rootful Docker，用于真实生命周期与流撤权验收；
  不与通用存储/网络证据轮混用。Docker 不作为通用 NAS 环境的默认 daemon。
- **就绪条件按 golden 角色判定。** `./vm up` 等待 SSH + cloud-init，再检查对应组件
  （nas-zfs → `zfs version`；nas-app → rootless `podman info`；
  nas-app-docker → Docker active + Compose + 七个预缓存镜像；nas-block →
  `targetcli`/`iscsiadm`/`nvme` 版本在场 + `modprobe target_core_mod`；nas-fixture → docker active）。
- **Restic/rclone 不进 golden。** Debian trixie 自带版本不满足锁定要求；由测试 setup 调
  `./vm install-tools` 按 SHA256 锁定安装。
- **VM 功能认证 ≠ 真实硬件认证。** qcow2 覆盖不了真实 HBA/SATA/NVMe/SMART/断电 flush 与
  真 UPS 断电，这些归真实硬件认证。

## 与 Nexora lab 并存

本套件为单 lab（按 docs/reusable-code.md 资产#58 的适配注记「按单 lab 裁剪」，移除了
Nexora 的 NAS_LAB_ID 多 lab 并行机制），与 Nexora 的 lab 并存靠独立的项目级身份区分
（写在 config.env，入 git）：

| 资源 | naslo | Nexora（现状） |
| --- | --- | --- |
| libvirt 网络 | `naslo-lab` / virbr79 / 192.168.79.0/24 | `nas-lab` / virbr77 / 192.168.77.0/24（多 lab 另占 78/80） |
| libvirt 域名 | `naslo-nas-a` `naslo-nas-b` `naslo-fixture-a` | `nas-a` `nas-b` `fixture-a` |
| runtime | `tests/vm/runtime/` | 各自仓库内，互不可见 |

节点逻辑名（nas-a/nas-b/fixture-a）、盘序（serial=NASDISK1..N）与 MAC 表跨项目复用——
各自是独立 L2/NAT，互不冲突。网段冲突时 `ensure_network` 的 net-define 会显式报错，
用 `config.env.local` 覆盖 `NAS_LAB_NET_PREFIX`（建议末八位组互异以免桥名冲突）。

## 节点与 profile

节点：`nas-a`(.11) / `nas-b`(.12) 为被测 NAS（SUT）；`fixture-a`(.13) 为外部依赖模拟器
（S3/WebDAV/SFTP/NUT/测试 CA 的宿主）；`nas-openrc`(.14) / `nas-runit`(.15) 为非 systemd
init 方言钉测节点（naslo-50r，独立 golden/base，可与 Debian 系 profile 并存运行，互不动对方
电源态）。每台 NAS 节点默认 3 块 virtio-scsi 裸数据盘
（qcow2 稀疏，serial=NASDISK1..N，固定 by-id 路径），支持热插拔。

| profile | golden | 节点 | 资源/VM | 数据盘 | 用途 |
| --- | --- | --- | --- | --- | --- |
| `lite` | nas-core | nas-a nas-b | 1C/768M | 3 | 最小资源档 |
| `normal`（默认） | nas-core | nas-a nas-b | 1C/1G | 3 | 功能通用 |
| `heavy` | nas-core | nas-a nas-b | 2C/2G | 3 | 压力/性能 |
| `zfs` | nas-zfs | nas-a nas-b | 2C/2G | **5** | OpenZFS：4 盘 RAIDZ2 + 1 盘 replace/spare |
| `app` | nas-app | nas-a nas-b | 2C/2G | 3 | M9：Podman/Quadlet |
| `app-docker` | nas-app-docker | nas-a | 4C/6G | 3 | 隔离的官方 Docker 生命周期/撤权关流 VM |
| `block` | nas-block | nas-a nas-b | 2C/2G | 3 | M18：块共享 iSCSI/NVMe-oF 双端钉测 |
| `full` | nas-core | nas-a nas-b **fixture-a** | 1C/1G | 3 | M8/M10：备份端点/Sync 端点/UPS |
| `fixture` | nas-fixture | fixture-a | 1C/1G | — | 仅外部依赖模拟器 |
| `openrc` | nas-openrc | nas-openrc (.14) | 1C/768M | 1 | naslo-50r：OpenRC init 方言钉测（Alpine 3.22） |
| `runit` | nas-runit | nas-runit (.15) | 1C/768M | 1 | naslo-50r：runit init 方言钉测（Void） |

## 快速开始

```bash
./vm check                # 宿主机依赖检查（首次需先完成下方『宿主机准备』）
./vm up                   # 默认 profile：缺 nas-core 时自动构建（首次 10~25 分钟）
./vm ssh nas-a            # 免密（naslab 用户, sudo NOPASSWD）
./vm status
./vm down                 # 优雅关机，磁盘保留

./vm up --profile zfs     # 自动补建 nas-zfs，5 块数据盘
./vm up --profile app     # 自动补建 nas-app
./vm up --profile app-docker  # 自动构建 Docker 测试 golden，仅启动 nas-a
./vm up --profile full    # 自动补建 nas-fixture 并带上 fixture-a
```

首次构建按需进行且带依赖顺序（zfs/app/block 先建 core）；`./vm image-build all` 一次性构建
全部 golden。之后 `up` 秒级、`reset` 约一分钟。

## 世界快照（world，场景级 pristine 回放）

证据轮的 retake 成本主要在"重建 fresh install 世界"。在世界的目标状态就绪后
（两进程形态安装 contentd+nas-manager + 存储 import + 各 set/repo/job 建好），把节点停止，打一次 world 快照；
之后每个场景/每次修复重跑前先回放，秒级回到 pristine：

```bash
./vm stop nas-a
./vm world save nas-a fresh-install          # 停止态整目录快照（OS 盘+数据盘+标记）
./vm world list nas-a
./vm world restore nas-a fresh-install       # 当前目录轮转 .bak 后回放
./vm start nas-a                              # 或 ./vm up（域未定义/配置漂移时）
./vm world delete nas-a stale-world
```

- save/restore 都要求节点优雅停止；`crash`（virsh destroy）与优雅停止超时转 destroy 都会
  留下 `.last-stop=crash` 标记，`world save` 见标记即拒绝——start 后再优雅 stop 一次即可清除。
- restore 把当前节点目录轮转为 `runtime/<node>.bak`（只保留最近一份），确认无误可删
  （`./vm doctor` 会列出 .bak 孤儿）。

## 节点身份链（identity）

`<node>/identity`（key=value）由平台自动维护，回答"这个节点现在是谁"：

- `golden` / `golden_fp`：`create_node`（每次 up）写入；指纹是 golden 镜像的
  virtual-size-mtime-bytes 组合。`FORCE` 重建 golden 后指纹必然漂移，`./vm doctor`
  据此 WARN"节点 OS 盘 backing 已过期"。
- `<bin>_sha256`（`contentd_sha256`、`nas_manager_sha256`、`nas_helper_sha256`…）：`./vm deploy` 成功后写入产物
  哈希。证据轮开头与要求比对，不匹配即停。
- `world` / `world_saved_at`：`world restore` 时从 manifest 抄入。

## 命令参考

| 命令 | 作用 |
| --- | --- |
| `./vm check` | 宿主机依赖检查 |
| `./vm up [--profile …]` | 构建缺失 golden 并启动节点 |
| `./vm down` | 优雅关闭（保磁盘，下次 up 快速恢复） |
| `./vm status` | 环境总览（VM/SSH/cloud-init/golden/磁盘） |
| `./vm reset [system\|storage\|all]` | `system`: 重装 OS、保留数据盘；`storage`: 保留 OS、换新裸盘；`all`: 全部重置 |
| `./vm ssh <node>` / `exec <node> <cmd…>` | 交互登录 / 脚本化远程执行 |
| `./vm console <node>` / `logs <node> [unit]` | 串口排障 / 节点日志 |
| `./vm start/stop/crash <node>` | 上电 / 优雅停止 / 模拟断电（virsh destroy） |
| `./vm disk list/unplug/plug <node> <diskN>` | 磁盘热插拔；`diskN` 可超出 profile 盘数（= 热扩展盘） |
| `./vm net disconnect/connect/status <node>` | 链路断开/恢复（运行时状态，重启自动恢复） |
| `./vm image-build [nas-core\|nas-zfs\|nas-app\|nas-block\|nas-fixture\|nas-openrc\|nas-runit\|all\|auto]` | 构建 golden（默认 auto=当前 profile 所需；`FORCE=1` 重建） |
| `./vm image-status` | 查看 golden 及 backing 链 |
| `./vm install-tools <node…> [--tools restic,rclone]` | 受控版本工具安装 |
| `./vm deploy [node…]` | 宿主机交叉编译 `NAS_BUILD_TARGETS`（默认 `cmd/contentd` + `cmd/nas-manager` + `cmd/nas-helper`，两进程部署形态 naslo-mht4）并安装到 NAS 节点 |
| `./vm ip <node>` | 输出节点 IP（纯计算；runbook/端口转发用） |
| `./vm identity <node>` | 输出节点身份（golden/指纹/二进制 sha/world） |
| `./vm forward start <node> <host:guest>` / `stop <host>` / `list` | 宿主→节点端口转发登记式管理 |
| `./vm doctor` | 一键体检：项目身份/内存/停机标记/.bak 孤儿/网络/盘数/身份漂移/磁盘/steal/转发 |
| `./vm world save/restore <node> <name>` | 节点世界快照保存/回放（优雅停止态） |
| `./vm world list [node]` / `delete <node> <name>` | 查看/删除已存世界 |
| `./vm custody seal <id> …` | 证据轮凭证托管（seal/list/show/verify/invalidate；机制源自 Nexora NX-0300） |

## 受控版本工具（M8 Backup / M10 Sync setup 用）

`config/artifacts.env` 锁定版本与 SHA256（锁定值沿用 Nexora ADR-029 冻结口径）：

| 工具 | 锁定版本 | 校验 |
| --- | --- | --- |
| restic | 0.19.0 | 锁定 SHA256 + 官方 SHA256SUMS 双重校验 |
| rclone | 1.75.0 | 锁定 SHA256（zip） |

```bash
./vm up --profile full
./vm install-tools nas-a nas-b           # 安装全部锁定工具到 /usr/local/bin 并复核版本
./vm install-tools nas-a --tools restic
```

下载缓存于 `cache/artifacts/`，源可用 `config.env.local` 的 `RESTIC_DOWNLOAD_URLS` /
`RCLONE_DOWNLOAD_URLS` 覆盖（空格分隔多源）。锁定值任何不符即 fail-closed。

## fixture-a 服务清单（M8/M10 外部依赖）

| 服务 | 位置/用法 |
| --- | --- |
| SFTP | fixture-a 自带 sshd（测试自行创建专用用户/chroot，不复用 naslab） |
| S3 (MinIO) | `docker compose -f /opt/fixtures/minio.compose.yml up -d`（:9000，minioadmin/minioadmin）；镜像钉版 `minio/minio:RELEASE.2025-10-15T17-29-55Z` |
| WebDAV | `docker compose -f /opt/fixtures/webdav.compose.yml up -d`（:8080，webdav/webdav）；镜像按 digest 钉版（=rclone tag 1.75.0） |
| NUT/UPS | 常驻 `192.168.79.13:3493`（只读 `labmon/labmon`）。状态注入：`sudo cp /opt/fixtures/ups-states/{online\|onbatt\|lowbatt\|fsd}.dev /etc/nut/lab-ups.dev` |
| 测试 CA | `fixture-a:/opt/fixtures/gen-ca.sh`（幂等） |

镜像钉版取值与解析证据见 Nexora 仓 `tests/vm/config/cloud-init/image-builder-fixture.yaml.tpl`
注记（NX-0057）。

## nas-core / nas-zfs / nas-app / nas-block 初始状态（lab 不替 NAS 软件干活）

| 组件 | nas-core | nas-zfs | nas-app | nas-block |
| --- | --- | --- | --- | --- |
| smbd/nmbd、nfs-kernel-server | 已安装 + STOPPED + disabled | 同左 | 同左 | 同左 |
| `/etc/samba/smb.conf` | 最小 `server role = standalone server`（原配置存 `smb.conf.dist`） | 同左 | 同左 | 同左 |
| `/etc/exports` | 空（`# managed by NAS software`） | 同左 | 同左 | 同左 |
| 数据盘 | 裸盘（无分区/文件系统/挂载） | 同左 | 同左 | 同左 |
| Docker/Podman | 无 | 无 | rootless Podman 预配，无 Docker | 无 |
| ZFS | 无 | zfs/zpool/ZED 就绪，无池 | 无 | 无 |
| 块共享（iSCSI/NVMe-oF） | 无 | 无 | 无 | targetcli/iscsiadm/nvme 就绪；iscsid/open-iscsi STOPPED+disabled；无 target/LUN/ACL 配置，无任何 configfs/nvmet 态 |
| restic/rclone | 无（`install-tools` 按需安装锁定版本） | 同左 | 同左 | 同左 |

golden 构建末段抹掉 machine-id 与 SSH host key 并清空 cloud-init 状态，保证每台节点首启
生成**自己的**指纹。

## 宿主机准备（一次性，需要 root）

依赖：libvirt（含 virsh）、qemu（qemu-system-x86_64 / qemu-img）、dnsmasq、
cloud-image-utils（cloud-localds）、OpenSSH 客户端、python3（install-tools 解压用）、
util-linux（flock，构建锁用）。可选：libguestfs（virt-sysprep）、go（仅 `deploy` 需要）。

```bash
sudo systemctl enable --now libvirtd
# 授权方式 A（推荐，polkit 规则，立即生效、免重新登录）:
sudo tee /etc/polkit-1/rules.d/49-nas-lab.rules >/dev/null <<EOF
polkit.addRule(function(action, subject) {
  if (action.id == "org.libvirt.unix.manage" && subject.user == "$(id -un)") {
    return polkit.Result.YES;
  }
});
EOF
# 授权方式 B: sudo usermod -aG libvirt $(id -un)   （需重新登录后生效）
```

另外：qemu 以 `libvirt-qemu` 用户运行，需要能**穿越**宿主上的项目目录。若项目目录对
组外关闭（如 `770`），补一条仅穿越位的 ACL：

```bash
sudo setfacl -m u:libvirt-qemu:--x <仓库根目录>
```

## 配置

`config.env`（入 git）：项目身份（网络名/网段/域名前缀）、镜像源、默认 profile、deploy
目标。本地私有/宿主机相关覆盖写 `config.env.local`（不入 git）：`NAS_BUILD_TMPDIR`
（/tmp 为 tmpfs 时必设，见仓库 AGENTS.md 工程纪律）等。

## 与 Nexora 原版的差异（迁移适配与问题修复，naslo-0iz）

适配（按 docs/reusable-code.md 资产#58 注记「按单 lab 裁剪」）：

1. **移除 NAS_LAB_ID 多 lab 并行机制**（域名/网络后缀、网段注册表、lab teardown）；
   跨项目并存改为项目级 网络/网段/域名前缀（naslo-lab / 192.168.79 / naslo-）。
2. **deploy 改多目标**：`NAS_BUILD_TARGETS`（naslo-mht4 起默认 `cmd/contentd` + `cmd/nas-manager` + `cmd/nas-helper`，两进程部署形态；此前为 `cmd/nasd` + `cmd/nas-helper`，
   架构 §2 的最小节点运行组合），identity 按 `<二进制名>_sha256` 记录。
3. 场景驱动（tests/vm/drivers）与验收证据（tests/vm-acceptance）属 Nexora 证据轮资产，
   不随迁；killwatch 属场景件，不随迁。

原脚本问题修复（除注明外同步改于 Nexora 原版）：

1. **lib.sh：`die` 先用后定义**——原版日志辅助函数定义在 NAS_LAB_ID 校验之后，非法
   NAS_LAB_ID/网段耗尽时报 `die: command not found` 退出 127 而非给出提示。辅助函数前移。
2. **build-image.sh：`image-build`（auto）不加载 profile 文件**——auto 按 config 级
   golden 构建而非 usage 宣称的「当前 profile 所需」。补 `load_profile "$NAS_LAB_PROFILE"`。
3. **download-image.sh：SHA512SUMS 缺失即删 433MB base 重下**——校验失败可能只是校验文件
   没取到；现在先重取 SHA512SUMS 复验，仍失败才认定镜像损坏。
4. **install-tools.sh：restic 官方 SHA256SUMS 只试第一个源**——首源不可达而备源可达时
   整体失败；改为按序尝试全部候选源。
5. **check-host.sh：补 `flock` 依赖检查**（build-image 构建锁实际依赖它，漏检）。
6. `install-tools.sh` 顶层作用域误用 `local` 的坑位规避（本条仅 naslo 副本涉及的改写）。

## 注意点

- `reset*` 是破坏性命令（删 overlay/数据盘，回到 golden 初始态）。
- `up`/`reset` 带内存预飞：需求 < 1.2× MemAvailable 即拒绝（`NAS_LAB_MEM_OVERRIDE=1` 放行）。
- profile 不同的重定义被护盘拦截：活域存在超出目标档位数据盘（persistent 热插盘）时
  拒绝重定义，避免盘从域定义静默掉掉；安全路径见报错提示。
- `FORCE=1` 重建 golden 影响全宿主以其为 backing 的节点/派生镜像：需 `NAS_BUILD_FORCE_ACK=1`
  显式确认。
- `disk plug/unplug` 使用 `--persistent`（重启后保持）；fixture 节点不带数据盘。
- golden 切换必须 `reset system` 重建 OS 盘，不会被静默替换。
- 首次 `up` 时 builder 走 slirp 出网，apt 速度取决于宿主网络；国内镜像源已在 golden 内
  配置；nas-zfs 构建含 dkms 模块编译，是最慢的一张（预算上限 `IMAGE_BUILD_TIMEOUT`，默认 3600s）。
- 全部 VM 磁盘为 qcow2 稀疏文件，zfs 档 10 块数据盘实际占用按写入量增长。
