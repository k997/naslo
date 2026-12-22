# 官方应用升级中断的操作员恢复指南

本文是官方集成应用(Jellyfin/Immich)跨版本升级中断后的操作员处置指南:升级 journal 的相位与证据解读、恢复资格四形态的逐态处置步骤、数据兼容性确认清单与禁止事项。升级事务机制与版本支持矩阵见 [README.md §10.2](README.md#102-版本支持矩阵跨版本升级);总体边界以 [architecture.md](../architecture.md) 为准;两应用的数据面恢复验证清单见 [jellyfin.md §5.11](jellyfin.md#511-jellyfin-备份与恢复) 与 [immich.md §6.14](immich.md#614-immich-备份与恢复)。

资格词与拒绝文案的唯一事实源是代码:`internal/domain/apps/upgradejournal.go`(相位状态机与恢复裁决矩阵 `AdjudicateRecovery`)、`internal/domain/apps/rollbackofficial.go`(操作员回退入口)、`internal/domain/apps/upgradeofficial.go`(备份绑定与声明还原的执行面)、`internal/domain/apps/jellyfin.go` / `immich.go`(集成钩子)。本文引用的全部拒绝词与证据词逐字取自上述文件,逐字一致是本文的验收标准;代码演进以代码为准。

术语约定:"升级"指跨版本升级(版本支持矩阵内声明的源版本 → 目标版本,布局世代不变);同代际内的声明更新(端口/挂载重声明)不走 journal,不在本文范围。"parked" 指结算列记为 `uncertain` 的 journal——不是终态,保留同目标围栏,由下一次显式动作的只读观察解决,永不静默重放。

## 1. 升级 journal:相位与证据解读

### 1.1 journal 行

一次跨版本升级是一行持久事务记录(Manager 库 `app_upgrade_journals` 表,迁移 v075;一应用同时最多一行活跃 journal)。列含义:

| 列 | 含义 |
|---|---|
| `id` | journal 标识(`upgj-` 前缀) |
| `phase` | 最后完成的相位(停机世界的事实;失败与 parked 不改写相位) |
| `effect_issued` | 已发出且已证完成的效果词(重入按成员判定,不重放) |
| `evidence` | 证据链,行间以 ` \| ` 连接(journal 是事实链,不是日志) |
| `recovery_eligibility` | 恢复资格四词形之一(见 §1.4) |
| `settled_outcome` | 结算三态:`succeeded` / `failed` / `uncertain`(空 = 事务仍在飞) |
| `from_generation` / `to_generation` | 升级两端的声明代际标识(版本支持矩阵的源/目标版本) |

### 1.2 相位与证据行

相位列记录最后完成的相位。每相位一次效果发出、一次证据读回,证据行逐字如下:

| 相位 | 效果 | 证据行(逐字) |
|---|---|---|
| `authorized` | authorize | `version contract frozen; no effect issued` |
| `prepared` | place-files | `compose+.env placed; backup proven before the first new byte` |
| `prepared` | pull-images | `target images pulled per the new declaration; the pull is not the upgrade` |
| `prepared` | snapshot-data | `application-consistent data snapshot taken and verified` |
| `stopped` | stop-old | `old containers stopped; rollback = restore files + old images` |
| `started` | start-new | `new containers started; data migration may have begun` |
| `verified` | verify-new | `contract/isolation/core read-write verified` |
| `settled` | settle | `upgrade settled after observation` |

判读要点:

- 证据链里出现 `data snapshot present but consistency unproven; automatic data restore refused (rollback guarantee refused)`,表示数据快照在场但一致性不可证明:官方应用不声明可证明一致的数据快照(Jellyfin 数据面是运行中持续写入的文件树;Immich 数据库可 dump 但上传文件树没有运行中一致性边界),此时升级没有自动回退资格,须调用方显式接受(`acceptNoRollbackGuarantee`)才能前进。拒绝词:`the application cannot prove a consistent data snapshot; automatic rollback is refused and the upgrade needs the explicit acceptance`(typed 428)。
- `recovery-pending` 是迁移 CHECK 的保留词形,现有裁决不产生该行。

### 1.3 备份绑定事实行

放置新声明前,旧声明(compose.yaml 与 .env)先备份并逐字节读回对账,绑定事实作为一行证据进 journal:

~~~text
declaration backup at <备份目录>: compose.yaml:sha256:<摘要>:size:<字节>:mode:<权限>,.env:sha256:<摘要>:size:<字节>:mode:<权限>
~~~

该行是恢复的对账材料:备份目录路径 + 逐文件 `name:sha256:size:mode`。声明还原(无论自动或手工对账)都以它为准;备份目录在 `<composeRoot>/<uid>/upgrade-backup-<时间戳>/`。

### 1.4 结算三态与恢复资格四词形

结算三态:`succeeded`(终态)/ `failed`(终态)/ `uncertain`(parked,不是终态)。

恢复资格四词形(裁决:不默认回退旧镜像),记在 `recovery_eligibility` 列:

| 资格词 | 含义 |
|---|---|
| `none` | 未发出任何盘面效果(或已成功结算)——只有自身 staging 可清理 |
| `pre-start-rollback` | 新容器未起,声明文件可从已证明备份恢复 |
| `restore-required` | 旧容器已停或停态不可证,恢复 = 旧声明 + 旧镜像重启(需备份一致性证明) |
| `manual-recovery-required` | 新容器已起,数据迁移可能已发生——人工介入,不 downgrade 数据 |

### 1.5 只读观察的四事实

恢复裁决的输入是对当前世界的只读观察(`observeUpgradeWorld`):

| 事实 | 含义 |
|---|---|
| `NewServing` | 新代际容器在服务(按运行中容器的镜像引用 == to_generation 判定) |
| `OldServing` | 旧代际容器在服务 |
| `FilesAreNewGeneration` | 盘面声明文件等于新代际(备份未还原) |
| `DataMigrationPossible` | 新容器是否可能已迁移数据——新代际在服务即可能(启动即可能) |

### 1.6 恢复裁决矩阵

进程在任一窗口中断后,下一次显式动作(重试升级、回退入口)先按 journal 相位 + 只读观察裁决。资格词以**刷新后的判定**为准——世界可能已漂移,失败当时的词不是最终词:

| 相位 | 观察 | 结算 | 资格词 | 证据词(逐字) |
|---|---|---|---|---|
| `verified` | 新代际在服务 | `succeeded` | `none` | `recovery observation: the new generation serves; settled by observation` |
| `verified` | 新代际不在服务 | parked | `manual-recovery-required` | `recovery observation: the new generation does not serve; rollback eligibility is manual (data may have migrated)` |
| `started` | 新代际在服务 | parked | `manual-recovery-required` | `recovery observation: the new generation serves but the upgrade never reached verified; settle by an explicit verify pass` |
| `started` | 新代际不在服务 | parked | `manual-recovery-required` | `recovery observation: the new generation does not serve; manual recovery required (no automatic rollback to the old image)` |
| `stopped` | 新代际在服务 | parked | `manual-recovery-required` | `recovery observation: the new generation serves before the recorded start effect settled; treat as manual (data may have migrated)` |
| `stopped` | 旧代际在服务 | parked | `pre-start-rollback` | `recovery observation: the old generation still serves; the new declaration can be rolled back from the proven backup` |
| `stopped` | 两代际都不在服务 | parked | `restore-required` | `recovery observation: neither generation serves; restore the old declaration and images (restore-required)` |
| `prepared`/`authorized` | 新代际在服务 | parked | `manual-recovery-required` | `recovery observation: a new-generation server is up before the recorded start effect; treat as manual (the effect history is incomplete)` |
| `prepared`(或 `authorized` 且盘面已是新代际) | 无新服务 | parked | `pre-start-rollback` | `recovery observation: no new server; roll back the declaration files from the proven backup (pre-start-rollback)` |
| `authorized` | 未碰盘面 | parked | `none` | `recovery observation: no effect reached the declaration face; only this attempt's staging is reclaimable` |

判读要点:

- 相位停在 `stopped` 而新代际已在服务(start 效果先行落地)与 `started` 同判:`manual-recovery-required`,绝不给 `restore-required` 误导操作员对可能已迁移的数据做旧镜像恢复。
- parked 裁决不移动相位:相位列保留停机世界的事实,只有 `succeeded` 才写 `settled`。

### 1.7 操作员从哪里读这些事实

journal 没有独立 HTTP 读面。相位、资格词与证据链经以下三处呈现:

1. **升级动词的 typed 拒绝**:parked journal 上再次发起升级,先做只读恢复裁决;仍是 parked 则 typed 503 拒绝,拒绝词 `the previous upgrade attempt is parked with an uncertain outcome; it needs an explicit recovery decision before another upgrade`,details 逐字携带 `journalId` / `phase` / `recoveryEligibility`。若观察把 journal 结算为 `succeeded`(verified 后新代际在服务),重试以 typed 409 拒绝,拒绝词 `the previous upgrade attempt settled by observation (the new generation serves); start a new transaction`——终态 journal 不再占用活跃槽,下一次升级开新事务。
2. **回退入口的应答与拒绝**(§2):成功应答逐字段携带 journal 行(含 `evidence` 全文);拒绝时 details 携带当前资格词。
3. **审计行**:动作 `app.upgrade`(admin 经 `GET /api/v1/audit-events` 查询),details 携带 `journal_id` / `journal_phase` / `recovery_eligibility` / `settled_outcome` 事实链。

## 2. 回退入口(pre-start-rollback 的唯一自动结算面)

已接线的操作员回退入口:

~~~http
POST /api/v1/apps/official/{uid}/recovery/rollback
Content-Type: application/json

{"confirmRollback": true}
~~~

admin 专用;确认布尔必给(`false` 或缺席是 typed 428,拒绝词 `rolling back an upgrade requires the explicit separate confirmation`);无 If-Match(回退零 apps 行 CAS 移动,journal 并发由域的结算两段式守卫)。路由与应答投影的权威定义在 `internal/api/officialapps.go`,域动词在 `internal/domain/apps/rollbackofficial.go`——本节只引用,不复述全部行为。

结算链:只读观察裁决(资格词按刷新后的判定)→ 资格词门(**仅 `pre-start-rollback`**)→ 已证备份声明还原(逐文件重算 sha256 复核、放回、读回对账,mode 按记录恢复)→ 观察新代际不在服务 → journal 结算 `failed` + rollback observed(资格词归 `none`)。

- 200 应答是结算后的 journal 行(`journalId` / `phase` / `settledOutcome` / `recoveryEligibility` / `fromGeneration` / `toGeneration` / `evidence` / `updatedAt`)。`settledOutcome` 为 `failed` 是「被回退的那个升级」的事实,不是本动词的失败。
- 入口只还原声明,不启动任何容器。结算后若旧世界本就停机,按正常启停动词把应用拉起(`POST /api/v1/apps/official/{uid}/start`)。
- 入口放回的是已证备份字节:备份是权威,手工编辑过的声明会被备份字节覆盖(声明内容修正属于恢复完成后的正常重声明,不属于恢复)。
- 资格不符是 typed 409,拒绝词见 §3 各态;拒绝不结算,journal 保持 parked。
- 声明还原腿自身的 typed 拒绝(证据缺席/备份被篡改):`apps: the journal records no proven backup facts; restore refuses without provenance`;`apps: the backup <文件名> does not match the digest proven at place time; restore refuses`(details 键 `reason`,值 `BACKUP_DIGEST_MISMATCH`);`apps: the restored <文件名> did not read back as the proven backup`。任一出现即停止:备份材料不可信时不得继续任何恢复动作。

## 3. 逐态处置步骤

### 3.1 pre-start-rollback:调用回退入口

适用两种形态(同一结算链):prepared park(新声明已放置、备份已证明、新容器未起);stopped park 且旧代际仍在服务(旧世界完好)。步骤:

1. 读 journal 事实链(§1.7),确认刷新后的资格词是 `pre-start-rollback`。
2. 调用回退入口(§2),`{"confirmRollback": true}`。
3. 读回应答:journal 结算 `failed` + `none`,evidence 含 `rollback observed: declarations restored from the proven backup at <目录> (<N> files re-verified); the new generation is not serving`;盘面声明回到旧代际。
4. 旧世界本就停机的形态:用正常启停动词拉起应用,按应用文档的恢复验证清单确认服务与数据面正常。
5. 此后同一应用才能开新升级事务。

### 3.2 restore-required:离线手工处置(终态)

**判定事实**:刷新后的资格词是 `restore-required`——journal 相位停在 `stopped`,两代际都不在服务。新容器从未被确认启动,但旧容器也已停;恢复 = 旧声明 + 旧镜像重启。

回退入口对它 typed 409 拒绝(拒绝不结算,journal 保持 parked),拒绝词逐字:

> `the parked journal is restore-required: recovery needs the old declaration and the old generation restarted, which the rollback entry does not serve; dispose per the journal evidence`

「dispose per the journal evidence」即本节:恢复按 journal 证据链离线手工完成,naslo 不服务该腿(集成恢复钩子如实拒绝:`jellyfin rollback requires the operator-facing recovery entry; the journal records the eligibility` / `immich rollback requires the operator-facing recovery entry; the journal records the eligibility`)。

**第一步:记录事实链。** `journalId`、`phase`、`recovery_eligibility` 经拒绝 details 与审计行取得(§1.7);`evidence` 全文(含 §1.3 的备份绑定事实行与逐文件 sha256 对账材料)只在 journal 行上,宿主侧从 Manager 库 `app_upgrade_journals` 表只读读取——拒绝 details 与审计行不携带 evidence 全文。备份目录本身在 `<composeRoot>/<uid>/upgrade-backup-<时间戳>/`,可直接核对在场性;逐文件对账以 evidence 行为准。处置前后留证。

**第二步:数据兼容性确认清单。** 以下全部确认为真,才允许启动旧镜像(见 §4 禁止事项):

1. journal 相位是 `stopped`,且证据链中**没有** `new containers started; data migration may have begun` 行——新容器从未被确认启动;
2. 引擎读回与宿主容器清单(含退出态)确认:不存在备份时间之后创建或启动的新代际容器(判定按镜像引用 == `to_generation`);
3. Immich:数据库卷自备份时间起未被任何新代际 server 容器打开——数据库迁移在 server 容器启动时运行,任何新代际 server 启动都会使该形态判为 `manual-recovery-required`(§1.6),不再适用本节;
4. Jellyfin:配置与库数据自备份时间起未被新代际容器写过(数据面在启动期自行迁移,同上)。

清单任一条不成立:停止本节处置,按 §3.3 处理。

**第三步:恢复旧声明。** 从证据行的备份目录逐文件复核 sha256(对账 `name:sha256:size:mode`),放回 `<composeRoot>/<uid>/`(`compose.yaml` 与 `.env`),文件权限按记录恢复。

**第四步:核对旧代际镜像。** 备份 compose 的 `image:` 引用即旧代际镜像;与版本支持矩阵的源 digest 钉值核对(`integrations/jellyfin/upgrade.go` 的 `FromImageDigest`,`integrations/immich/upgrade.go` 的 `SourceServerDigest` / `SourceMLDigest`)。镜像不在本地时按钉值重新获取,不凭 tag 猜。

**第五步:启动旧代际并读回。** 用恢复后的声明启动;读回观察:旧代际在服务(镜像引用 == `from_generation`)、新代际不在服务;按应用文档的恢复验证清单确认数据面(用户、库/相册、历史、实际读写)可用。

**第六步:结算 journal。** 调用回退入口(§2),`{"confirmRollback": true}`。此时只读观察会裁决为 `pre-start-rollback`(旧代际在服务,§1.6),入口复核备份并放回声明(与第三步同源、逐字节),确认新代际不在服务后把 journal 结算为 `failed` + rollback observed、资格词归 `none`。此后同一应用才能开新升级事务。

**无法完成时**:旧镜像不可得或数据兼容性无法证实的,journal 保持 parked——它如实保留「恢复未完成」的围栏;在此期间同一应用的升级重试被 §1.7 的拒绝词拒绝。该形态保持人工处置(终态),naslo 不把未证实的恢复写成已恢复。

### 3.3 manual-recovery-required:人工裁决,不 downgrade 数据

**判定事实**:新容器已起(`started` 相位之后),或新代际在服务——数据迁移可能已发生(启动即可能)。Immich 的数据库迁移在 server 启动时运行;Jellyfin 的数据面在启动期自行迁移。**旧镜像一旦在新代际启动后运行,读到的可能是已迁移的数据。**

回退入口对它 typed 409 拒绝,且该资格词永不开放自动回退,拒绝词逐字:

> `the parked journal is manual-recovery-required: the new generation started and data migration may have begun; automatic rollback is refused by the no-data-downgrade ruling`

处置原则:

1. **新代际在服务且数据面可用**:收敛到新代际。按应用文档的验证清单(契约体词、自报版本、核心读写)确认新代际健康;数据留在新代际,不做任何旧镜像恢复。
2. **新代际在服务但数据面异常,或新代际不在服务**:禁止直接启动旧镜像。先按应用文档的恢复验证清单判定数据面状态;数据兼容性必须离线人工证实(数据库/数据面的实际形态与旧代际匹配的证据)之后,操作员才可自行决定恢复——naslo 不执行、不保证,也不把结果写成已恢复。
3. **journal 的去留**:资格词 `manual` 的 parked journal 在当前接线没有结算路径——回退入口拒绝,升级重试被 §1.7 的拒绝词拒绝并携带刷新后的资格词。「旧镜像重启 + 旧代际服务证明」的完整恢复腿尚未接线(登记在 `rollbackofficial.go` 文件头);在此之前 journal 保持 parked,如实保留围栏,防止在数据兼容性未证实时静默重放升级。

### 3.4 none:无可回退,清理路径

**判定事实**:未发出任何盘面效果(相位 `authorized`,盘面不是新代际,无新代际服务)。回退入口 typed 409 拒绝,拒绝词逐字:

> `the parked journal records no recovery eligibility: no effect reached the declaration face, there is nothing to roll back`

处置:盘面无可回退之物——没有声明字节被替换,没有容器被停起,只有本次尝试自身的 staging 可清理(证据词 `recovery observation: no effect reached the declaration face; only this attempt's staging is reclaimable`)。journal 保持 parked;parked `none` 行的围栏清除是已登记的遗留项,接线之前操作员没有任何动词可清除该行,期间同一应用的升级重试被 §1.7 的拒绝词拒绝。

## 4. 禁止事项

1. **未经数据兼容性确认,禁止启动旧镜像。** 官方应用不提供可证明一致的数据快照(SnapshotData=false:Jellyfin 数据面是运行中持续写入的文件树,Immich 上传文件树没有运行中一致性边界),且 Immich 的数据库迁移在 server 启动时运行——新代际启动后,旧镜像可能读到已迁移的数据。任何旧镜像启动前,先完成 §3.2 第二步的清单;新代际启动过的形态(§3.3)按该节处置,不适用旧镜像恢复。
2. **不把「结果不明」写成「已恢复」。** 恢复的完成以观察回执为准(旧代际重新在服务、新代际不在服务);观察不到的结局保持 parked,如实呈现。
3. **不在 journal 围栏外重放升级。** parked journal 到终态前,同一应用的升级重试被 typed 拒绝;不得绕过围栏手工开第二个升级事务。
4. **备份是声明还原的唯一权威。** 手工编辑过的盘面声明会被已证备份字节覆盖;声明内容修正属于恢复完成后的正常重声明。备份对账失败(digest 不符/读不回)时停止一切恢复动作。
5. **本指南不发明新裁决。** 资格判定只按代码裁决矩阵(§1.6)与代码拒绝词执行;本文未记载的形态按拒绝词的指引处置,不扩大解释。
