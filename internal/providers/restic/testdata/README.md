# testdata 来源(naslo-9bh3 真实字节竖切)

本目录全部文件为真实二进制输出的逐字节捕获(未加任何头注或改写;本 README
只记出处,不进字节流)。采集:2026-10-13,VM 节点 `nas-b`(tests/vm lab,
Debian 13 trixie),经 `./vm exec` 场景同款 ssh 通道。

二进制:`restic 0.19.0 compiled with go1.26.4 on linux/amd64`
(经 `./vm install-tools nas-b --tools restic` 按 config/artifacts.env 锁定
SHA256 安装;`restic version` 逐字见 `restic-version.txt`)。

演练面:临时演练目录 `/tmp/naslo-restic-drill` + 本地仓库
(RESTIC_PASSWORD=naslo-drill-capture,tag `naslo:drill`),采集后整目录清理,
不触任何在管空间。快照 id(逐字;采集脚本曾因 `set -e` 在 exit-3 轮中断后
续跑重放,不可读轮因此有两枚真实快照):

| 快照 | id | 说明 |
| --- | --- | --- |
| 清洁轮 | `7c305ae12a12f8939c13091871d1da09fb4473447012c110542455f541399e1c` | a.txt 0640 + sub/(sticky 0770)/b.bin 0664 |
| 不可读轮 A | `f45ccd22a3825729594f0e0bb56f68fb48ac6c641061d1e1d72a518465628fb5` | 加入 mode-000 文件后首跑,restic exit 3 |
| 不可读轮 B | `6f54d3937fda491e346762a983a5ad30034abb481bbc02f8b9888f61c505628f` | 续跑重放的同一轮,restic exit 3 |
| root 轮 | `51118a2a04c75ce3940f9320b5d715f3e72db2f2101efced639af79fe1499536` | root 执行备份(读得了 000 内容,000 节点入树) |

| 文件 | 采集命令(stdout) | 退出码 |
| --- | --- | --- |
| `restic-version.txt` | `restic version` | 0 |
| `restic-init.json` | `restic init --json` | 0 |
| `restic-backup.ndjson` | `restic backup --json --tag naslo:drill <drill>/src`(清洁轮) | 0 |
| `restic-backup-unreadable.ndjson` | 同上(不可读轮;000 文件 naslab 不可读) | 3 |
| `restic-backup-unreadable.err` | 同上 stderr 面(`error`/`exit_error` NDJSON 方言) | 3 |
| `restic-backup-root.ndjson` | 同上(root 轮,`--cache-dir <drill>/rootcache`) | 0 |
| `restic-snapshots.json` | `restic snapshots --json`(仅清洁轮时点) | 0 |
| `restic-snapshots-all.json` | 同上(四轮全部;root 读,repo 归属还原后清理) | 0 |
| `restic-ls.ndjson` | `restic ls --json 7c305ae1…`(清洁快照;祖先链 + sticky 节点) | 0 |
| `restic-ls-mode000.ndjson` | `restic ls --json 51118a2a…`(root 快照;mode-000 节点) | 0 |

实机方言要点(测试按这些字节钉):

- `backup --json` 极速小备份不产生 `status` 行,只有 `summary`(真实);
  `summary.snapshot_id` 与 `snapshots` 数组元素 `id` 一致。
- exit 3(部分源不可读)时快照仍然建立,stdout 仍有 `summary`;错误面在
  stderr:逐行 `{"message_type":"error",…}` 与末行
  `{"message_type":"exit_error","code":3,…}`。
- `ls --json` 首行是完整 snapshot 对象(`message_type":"snapshot"`),
  随后节点行先走快照根的祖先链(`/tmp` → `/tmp/naslo-restic-drill` → 根),
  再到作用内容;节点行同时携带 `mode`(Go FileMode 数值,含类型/sticky 位)
  与 `permissions`(Go FileMode.String 逐字),并附 `struct_type` 字段。
- mode-000 常规文件节点:`mode` 键整体缺席(JSON 零值省略),仅
  `permissions":"----------"` 可证明 0 —— lessons 双源词形的实机面;
  该节点只有 root 执行备份才进树(naslab 读不了 000 内容,文件被跳过、
  除非归档失败进 exit-3 error 面)。
- 增量备份快照对象带 `parent` 键(`restic-snapshots-all.json` 后三轮)。

## check --json 损坏形态采集(naslo-q7vq,2026-10-30)

采集:2026-10-30,宿主机本机(与 vertical_test.go 竖切同源的二进制),
`restic 0.19.1 compiled with go1.27.1-X:nodwarf5 on linux/amd64`。演练面:
一次性 `/tmp/naslo-q7vq-exp` 仓库(init → backup 3 小文件单快照 → 逐形态
破坏 → 逐字节还原验证),采集后整目录清理,不触任何在管空间。破坏对象均
为 `data/` 下的 pack(非 config/非 index),先备份原字节再破坏。

| 文件 | 采集命令 | 退出码 | 破坏形态 |
| --- | --- | --- | --- |
| `restic-check-healthy.ndjson` | `restic check --json` | 0 | 无(健康基线) |
| `restic-check-corrupt-flip-readdata.ndjson` | `restic check --json --read-data` | 1 | pack 载荷中部 64 字节翻转 |
| `restic-check-corrupt-flip-readdata.err` | 同上(stderr) | 1 | 同上 |
| `restic-check-corrupt-deleted.ndjson` | `restic check --json`(结构腿) | 1 | 删除一个 pack 文件 |
| `restic-check-corrupt-deleted.err` | 同上(stderr) | 1 | 同上 |

实机方言要点(naslo-q7vq 裁决证据,测试按这些字节钉):

- 损坏轮 restic 一律**非零退出,且 stdout 仍带 `summary` 行**——
  `num_errors>0` 在场;`Check` 在非零退出时必须把该收据带出(否则
  prune.go 结构化「仓库不健康」词不可达),provider.go Check 注释钉有
  全部形态(含:连 config 缺失的 exit 10 轮也带 num_errors=1 summary,
  未入库,过程见票 notes)。
- `broken_packs` 只列可 `restic repair packs` 修复的损坏 pack:字节翻转
  轮 = `[<坏 pack id>]`,删 pack 轮 = `null`——不是所有损坏形态都进
  `broken_packs`,健康裁决只认 `num_errors`/`suggest_repair_index`。
- pack 载荷字节翻转在**结构腿(无 --read-data)不可检**:exit 0、
  `num_errors:0`(引擎装配 readData=false 的既定边界:载荷完整性归
  RESTORE_DRILL 数据腿);删 pack 形态结构腿即可检(`num_errors:2`)。
- 损坏轮 stderr 方言与 backup exit 3 同族:逐行
  `{"message_type":"error",…}` + 末行
  `{"message_type":"exit_error","code":1,…}`
  `"message":"Fatal: repository contains errors"`。
