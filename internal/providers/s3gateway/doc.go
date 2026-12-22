// Package s3gateway — S3 网关 Provider:Shared Folder 的 S3 binding 实现
// (naslo-lim.5;docs/architecture.md §5.3 + §5.2;feature-provider-matrix §8)。
// 分层照 smb/webdav Provider 逐件裁剪:renderer(纯渲染)/ observer(三级
// 证据链)/ control(三态回执)/ commands(executil 编译期命令类)/
// instance(身份出示,只读消费 lim.1 登记面)。
//
// ── 选型裁决(naslo-lim.5,2026-10-06;依据 docs/feature-provider-matrix §8
//
//	   与实机可得性)─────────────────────────────────────────────────────
//
//		VersityGW —— 矩阵 P0/A 级:「POSIX → S3 translation gateway」「● 核心
//		用例」;§5.3 逐字裁决「POSIX → S3 gateway 是把已有目录翻译为 S3 API」
//		的直接落点。实机可得性钉死:ghcr.io/versity/versitygw:latest 拉取成功
//		(digest sha256:30292fc2…),镜像内版本逐字「Version : v1.8.0, Build
//		fd04bc1df2656298577b82667a4195c77f8c7563, BuildTime: 2026-09-04T23:11:49Z」。
//		→ 选 VersityGW。
//
//		否决:MinIO OSS legacy(矩阵 D/Legacy,上游仓库已 archive,不再维护;
//		且 mc 客户端镜像在 docker.io 实测连接重置——非选型依据,如实记录);
//		SeaweedFS(C:分布式存储平台,引入整套对象存储系统,非 POSIX gateway);
//		RustFS/Garage(B/C:object store 模型,不是「已有文件树的 S3 翻译」);
//		rclone serve s3(D:官方 Experimental)。矩阵逐字:「若目标是让同一个
//		已有目录同时被 SMB/NFS/S3 使用,应优先验证 VersityGW,而不是先引入
//		完整 object store」。
//
// ── 实机钉死事实(v1.8.0 真容器 + aws-cli 2.37.9 真客户端,竖切测试
//
//	 vertical_docker_test.go 逐字回放;测试数据逐字节来自实机抓取)─────
//
//	- bucket = 网关根下一级子目录(posix help 逐字:「All sub directories
//	  of the top level directory are treated as buckets」);DeleteBucket
//	  = 删除该目录(实机:photos 目录从根消失;S3 语义限空 bucket)。
//	- 符号链接 bucket 默认拒绝(实机:head-bucket 404);--bucketlinks
//	  开启后只认「解析后仍在网关根内」的 symlink;根外 symlink 依旧
//	  404——后端自身拒绝逃逸,§5.2 目录边界由后端与装配共同落实。
//	- 权限 = 真实 S3 语义:角色 user 默认全拒(ListBuckets 返回空集不泄露
//	  存在性;Get/Put AccessDenied 254);授权 = bucket policy(Principal
//	  = access key ID,Action = S3 动作枚举)——ro 集实时拒绝 PutObject、
//	  rw 集放行 Put/Delete;DeleteBucket 未授予即拒绝。权限编辑呈递真实
//	  动作集,不硬套 smb/webdav 的 RW/RO/NONE/DENY(§5.2:多协议权限语义
//	  冲突显示警告,不强行统一)。
//	- 元数据三态:xattr 默认(user.etag/user.content-type/user.checksums,
//	  getfattr 实机取证);--nometa 零 user.* xattr;--sidecar <dir> 外置。
//	  外部 POSIX 写入的对象经 S3 可见、无 xattr(实机 raw XML:ETag 空)
//	  ——§5.3「外部文件修改验证」的诚实证据。
//	- 版本化是选入能力:网关级 --versioning-dir(必须根外;根内目录实测
//	  拒绝启动「failed to init posix backend: the root directory … contains
//	  the directory …」)+ 逐 bucket put-bucket-versioning Enabled(实机:
//	  VersionId 生成、旧版本保留)。与原生 S3 差异如实呈现,不默认开启。
//	- TLS:--cert/--key 网关级;自签证书下 health 经 https 应答 200;明文
//	  打 TLS 端口无应答(curl 000);自签时探测客户端显式跳过核验(探测
//	  配置,装配声明)。
//	- admin 面:独立 admin 端口(--admin-port),REST 形状 = PATCH 方法 +
//	  SigV4 签名(实机 wire 抓取:PATCH /list-users);admin CLI(同一
//	  二进制的 admin 子命令)是受支持接口,本包命令类走 CLI。IAM 状态
//	  持久在 --iam-dir(users.json,形如 {"accessAccounts":{…}},实机:
//	  用户跨网关重启存活)——它是实例持久身份锚(instance.go)。
//	- 进程形态:versitygw 无 daemon 旗标(实机 help 逐字缺席)——前台进程;
//	  宿主形态 = executil.Start 长驻子进程,凭据只走白名单 env
//	  (ROOT_ACCESS_KEY_ID/ROOT_SECRET_ACCESS_KEY、ADMIN_ACCESS_KEY_ID/
//	  ADMIN_SECRET_ACCESS_KEY,全部钉在 help 的 env 名上),argv 永不携带
//	  secret;容器形态属装配层(容器 Provider 先例),竖切测试以测试期
//	  注册的 docker 命令类驱动真容器。
//
// ── 最低协议契约逐条对照(§5.2;§5.3 沿用)────────────────────────────
//   - 发现/导入:属域层(sharing binding 行)+ 装配扫描,不在本包;本包
//     提供渲染/观察/身份词汇。
//   - 观察:observer.go 三级证据链——L1 健康面(GET <health path>,实机
//     200「OK」);L2 真实 S3 协议面探测(进程内 SigV4 客户端,s3client.go:
//     ListBuckets + 逐 binding HeadBucket + GetBucketPolicy 与 plan 策略
//     字节比对;无探测凭据时如实 Unknown——不可观察 ≠ 健康);L3 落盘
//     plan 重发射 digest(渲染→落盘→digest 链,缺席参数不回填)。任一轴
//     Unknown → Unknown。
//   - 绑定启停:control.go Apply(渲染→落盘→读回复核→停旧代→启动→
//     三链观察三态回执)/ Stop(停子进程;完成证明 = 端口重观察,HOST-010
//     同族)。
//   - 换代失败恢复(recovery.go RecoverPreviousGeneration,naslo-1toy.1):
//     换代失败后把 <PlanPath>.bak 的旧服务代恢复到服务态的独立动词——门
//     序:完整影响面验证(管理入口要求 NAS Admin)→ 旧配置自洽重验(备份字
//     节 ≡ 旧声明现渲染,词汇漂移 typed 拒)→ 磁盘基线重验(调用方基线,
//     §4.3)→ 新代退场证明(存活 = 确定性 typed 拒,恢复绝不顺手换代)→
//     端点接管真拨号证明(refused 才可接管;占用/不可判定 = StateUnknown
//     不启动不覆盖,端口证据如实保留)→ 旧 plan 重落盘读回 → 启动 → 三
//     链观察三态。恢复文件 ≠ 恢复服务(1toy 裁决逐字)。
//   - 安全配置变更:渲染入口 typed 拒绝注入形状(bucket 名 = 严格 S3 命名,
//     实机 InvalidBucketName 钉死;路径/端点/动作词全部结构化;值不被
//     「转义」);授权落地面 = bucket policy,观察面逐 binding 比对活体
//     策略字节。
//   - 实际效果验证:L2 的逐 binding 探测 + 策略字节比对 = binding 的实际
//     效果证据;bucket 缺席(404/NoSuchBucket)= 确证负。
//
// ── 诚实边界(与原生 S3 的差异,§5.3「不能仅因目录可读取就宣称具备全部
//
//	 S3 语义」)────────────────────────────────────────────────────────
//	- 无配额强制(posix 后端无 quota 面);对象锁是内部发布锁(.vgwlocks,
//	  条件写),不是 S3 Object Lock 产品语义。
//	- 版本化需网关级目录选入 + 逐 bucket Enable,不是默认语义。
//	- 外部 POSIX 写可见但无 S3 元数据(空 ETag);并发双写的协调是文件
//	  系统语义,不是 S3 一致性语义。
//	- DeleteBucket 删除网关根下的真实目录(binding 的 bucket 目录是
//	  装配准备的非根目录;「删除资源 ≠ 删除数据」由装配层的目录归属
//	  设计承担,本包如实呈现后端行为)。
//	- IAM 用户生命周期:admin CLI create-user 把新用户 secret 放 argv
//	  (工具事实,实机 help 钉死,无 stdin/env 通道)——本包不注册该
//	  命令类,主体(access key)按 §6.1 外部账号纪律只发现(admin
//	  list-users 类)不创建;创建通道等产品裁决 secret 通道后另行落票。
//
// 参见 docs/architecture.md §3.2/§5.2/§5.3;docs/lessons/config-mutation.md;
// docs/feature-provider-matrix.md §8。
package s3gateway
