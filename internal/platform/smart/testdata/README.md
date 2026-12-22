# testdata 来源与 VM 竖切边界(naslo-13e0)

真实盘读回字节。采集:2026-10-13,VM 节点 `nas-b`(tests/vm lab)数据盘
`/dev/sda`(QEMU scsi-hd,virtio-scsi,serial `NASDISK1`,8 GiB pristine),
`sudo -n /usr/sbin/smartctl` 经 `./vm exec` 场景同款通道,只读操作(触发
腿 `-t short` 被设备当场拒绝,未产生任何自检活动)。文件为逐字节捕获,
未加头注;出处记在本 README 与测试注释。

二进制:`smartctl 7.4 2023-08-01 r5530 [x86_64-linux-6.12.107+deb13-amd64]
(local build)`(golden nas-core 自带 smartmontools 7.4-3)。

| 文件 | 采集命令 | 退出码 | 内容 |
| --- | --- | --- | --- |
| `smartctl-info-scsi.txt` | `smartctl -i /dev/sda` | 0 | 完整 info 面:`Vendor: QEMU` / `Product: QEMU HARDDISK` / `Serial number: NASDISK1` / `User Capacity: 8,589,934,592 bytes [8.58 GB]` / `SMART support is: Unavailable - device lacks SMART capability.` |
| `smartctl-info-virtioblk.txt` | `smartctl -i /dev/vda` | 1 | virtio-blk 边界:`Unable to detect device type`(CLI 拒绝形) |
| `smartctl-attributes-empty.txt` | `smartctl -A /dev/sda` | 0 | 属性表节只有表头,零行——QEMU 不提供 SCSI 健康属性 log page |
| `smartctl-attributes-empty.json` | `smartctl --json -A /dev/sda` | 0 | json 信封 exit_status 0,无任何属性键 |
| `smartctl-selftestlog-unsupported.txt` | `smartctl -l selftest /dev/sda` | 4 | `Device does not support Self Test logging` |
| `smartctl-selftestlog-unsupported.json` | `smartctl --json -l selftest /dev/sda` | 4 | json 信封 exit_status 4,无 selftest 键 |
| `smartctl-selftest-trigger-unsupported.txt` | `smartctl -t short /dev/sda` | 4 | `Short offline self test failed [unsupported scsi opcode]` |
| `smartctl-health-ok.txt` | `smartctl -H /dev/sda` | 0 | `SMART Health Status: OK`(SCSI 健康状态可得) |

## 边界与后置裁决(如实)

QEMU `scsi-hd` 无 SMART 能力,本 lab 三块数据盘上:

- **属性表(-A)实得为空节**(exit 0、零行)。真实 ATA/SATA 九列属性表、
  SCSI 健康属性 log page 的词形在本 lab **无实捕字节**——按纪律 9 不凭
  文档/记忆发明行形,属性行解析**后置**:待真盘或带 SMART 模拟的控制器
  捕获落地再扩词形。空节事实由 `smartctl-attributes-empty.*` 字节钉住。
- **selftest 触发/日志被设备确定性拒绝**(exit 4 + `unsupported scsi
  opcode` / `Self Test logging` 缺席)。本轮解析实现覆盖这个实得面:
  触发拒绝是**确定性失败**(设备不支持,不是瞬态,重试无意义);有表
  字节的真实盘词形同样后置,解析器在钉住词形之外 fail-closed。
- **实得且已实现解析的面**:`-i` info 读回(info-scsi 全字段 + virtio-blk
  拒绝形)、`-l selftest` 的 capability-absent 词形、`-t short` 的
  unsupported-opcode 词形;`--json` 两面(属性空节/selftest exit 4 信封)
  以字节与测试钉住。
- 健康面 `-H` 的 `SMART Health Status: OK` 字节在场作证据;JSON 健康面
  (`--json -H -A`)的词形与解析归域侧(既有 internal/domain/system/
  testdata/smartctl_*.json,2026-10-08 双机复钉),本包不重复拥有。

对真实 ATA/SATA 盘(smartctl 经 SAT/ATA 直连,`SMART support is: Available`
形态、编号 selftest 表、九列属性表):本 lab 不可得,解析器对词形之外输入
typed 拒绝(发现即报错,绝不猜行形)——这是**有意的后置裁决**,不是遗漏。
