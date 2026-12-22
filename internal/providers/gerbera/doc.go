// Package gerbera — DLNA/UPnP 媒体服务 Provider(Gerbera):内容源的配置
// 渲染、容器生命周期、观察与文件面管线(naslo-lim.7;docs/architecture.md
// §5.2 2026-10-07 协议选型裁决段;docs/feature-provider-matrix.md §10/§15
// Media P0)。形状照 ftpsftp/s3gateway Provider 逐件裁剪,不抄任何上游源码
// (AGENTS.md 第三方 GPL 纪律:Gerbera 上游只作行为证据)。
//
// 实例形态裁决:Gerbera 以容器形态部署(docker 唯一受支持引擎,naslo-tp9;
// podman 经 providers/container 的 EngineIdentity 探测 typed 拒绝,复用不
// 修改)。容器生命周期(docker run/rm/inspect)是本 Provider 的命令类
// (commands.go),argv 白名单与构造器互钉;SSDP 组播语义实测钉死 host
// network 是发现可达的唯一 docker 网络形态(bridge 不转发组播,DLNA 客户
// 端发现不了——本竖切未逐腿钉 bridge 负腿,host network 是官方镜像的
// 部署姿势,如实登记)。零直接进程动词:没有 gerbera 原生二进制的宿主
// 形态——本票不发明「裸二进制部署」的管理面(qna 无指示)。
//
// Gerbera 自带媒体库/扫描语义:内容源 = Shared Folder 引用,按真实后端
// 语义建模为 import/autoscan directory 条目 + 容器 ro 挂载(§5.2「不预
// 置为文件树协议 binding」)——授权边界 = 已授权内容源集,未挂载的内容
// 对 DLNA 面不存在(实机钉死,见 vertical_test.go)。DLNA 是匿名 LAN 面:
// 没有逐主体凭据/ACL 的产品词(实测 Gerbera 面向 LAN 匿名客户端),授权
// 只活在内容源集合的边界上,本包不发明逐用户授权层。
//
// 实机钉死(原则 9;2026-10-07 于本宿主 docker 29.2.1,镜像
// docker.io/gerbera/gerbera:2.5.0 digest
// sha256:ae15b8ee665d929405c0e634064ad371c3884840a909e5bac96517848ababc32,
// 逐腿证据见 vertical_test.go 断言与本文件逐字引文):
//
//   - CLI 契约:--help 逐字「-p, --port PORT  Port to bind with, must be
//     >=49152」——端口下限 49152 是后端钉的,渲染输入校验同限;
//     --check-config 是纯校验动词(不改状态,CancelSafe)。
//   - 配置 schema:version="2" xmlns http://mediatomb.cc/config/2。未知
//     元素容忍(<server> 内嵌 <naslo managed="true" instance="pin-…"/>
//     过 --check-config——NAS 锚的落点);已知元素上的未知属性容忍
//     (bopt="x" 通过);已知属性的非法值是硬解析错误(recursive="maybe"
//     → "Invalid /config/import/autoscan/directory/attribute::recursive
//     value 'maybe'");截断 XML 硬错误("Start-end tags mismatch")。
//     缺 <name>/<port> 用缺省(check succeeded)——渲染器恒发射二者,
//     缺席在观察面按漂移算(渲染恒发射纪律的读回侧)。
//   - 官方镜像形态:entrypoint 在 config 缺席时自生成(本 Provider 恒
//     先落盘 config 再部署,自生成分支永不触发);缺省 CMD =
//     /bin/sh -c "gerbera --port ${IMAGE_PORT} --config
//     /var/run/gerbera/config.xml"——IMAGE_PORT env 是部署端口的单一
//     注入点,实测 CLI --port 压过 config <port>(config 写 49555、
//     IMAGE_PORT=49494 → "Initialising UPnP with interface: <unset>,
//     port: 49494"):部署 argv 与渲染 config 从同一输入构造,env 与
//     <port> 按构造同值,不承认第二个端口真相。缺省 CMD 以 root 跑
//     gerbera(容器内 id 实测 uid=0;entrypoint 的降权分支只认字面
//     argv[0]="gerbera",sh -c 形态不触发)——官方镜像的部署姿势如实
//     登记。/mnt/content 在镜像内是 -> /content 的符号链接(bind 跟随
//     解析),因此本 Provider 的挂载根用 /naslo/<name>(镜像内不存在的
//     路径,无符号链接/预留名交互面)。
//   - 无配置热加载(实测:运行中改 <name>,description.xml 友好名零
//     变化,日志零 reload 记录;重启后新代际生效)。Apply 回执携带
//     RestartPending,与 ftpsftp 同一诚实形状:文件代际已落盘核验,
//     运行中实例是否服务该代际由重建容器后的观察结算(HOST-006 同族)。
//   - 发现/播放(SSDP/CDS):M-SEARCH 239.255.255.250:1900 应答 200 OK
//     携带 LOCATION http://<ip>:49494/upnp/description.xml;
//     friendlyName = config <name>,UDN = config <udn>(渲染值穿到线
//     上,实测);CDS controlURL = /upnp/control/cds(相对服务器根,
//     不是相对 <URLBase>——文档/直觉不一致处实测定案);autoscan 目录
//     进入 CDS 树;res URL 形如
//     http://<ip>:49494/media/object_id/<id>/res_id/0/group/default/ext/file.mp3,
//     GET 应答 200 + 字节与源文件逐字一致(audio/mpeg)。
//   - 授权边界:未挂载目录的内容不出现在 CDS 树(实测 secret.txt 零
//     出现);对 object id 的直接猜测 404。
//   - 端口冲突真实语义(「实测占用而非臆测」):
//     TCP 声明端口被占 → libupnp 静默漂移端口:「LibUPnP failed to
//     bind to request port! Bound to 49495, requested: 49494」(逐字)
//     ——声明端口永远不服务。因此部署前 TCP 占用核查是硬闸:占用 =
//     typed RESOURCE_CONFLICT 拒绝部署(这是唯一诚实的闸,后端的
//     自身行为在撒谎)。
//     UDP 1900(SSDP 组播)被先绑定的非协作(NO reuseaddr)socket
//     占用 → UPnP init 失败重试循环:「UPNP_E_SOCKET_BIND (-203)
//     … Retrying in N seconds」,进程活着、DLNA 面永不上线;协作
//     (reuseaddr)占用者共存合法(实测 python reuseaddr + gerbera
//     同时持 1900,双方都服务)——同一台宿主多台 UPnP 设备共享
//     1900 是 UPnP 的正常形态。ss/lsof 不暴露 reuseaddr(实测两
//     种占用者在 ss -lunp 输出无区分),所以 UDP 1900 的外部占用
//     是观察事实、不是部署冲突:合法共存与阻塞无法从占用表判定,
//     结算交给部署后的门面观察(诚实 Unknown/Unavailable 携带后端
//     重试证据),绝不臆测判定。
//
// 最低契约逐条对照(§5.2):
//   - 发现/导入:内容源候选 = Shared Folder(域层事实,装配折算);
//     实例登记面见 instance.go(§3.2 身份判据:受控状态目录 ⊕ 铸造
//     UID,plan 落盘标记出示证据)。
//   - 观察:observer.go 三级证据链 + 容器轴 + 端口占用轴——L1 门面
//     (description.xml 取回 + 友好名/UDN 与声明核对);L2 plan/config
//     typed 解析(锚在场 + 键集封闭);L3 plan 字节全等 + config 重
//     渲染比对;容器 docker inspect 状态轴;占用表轴。任一轴 Unknown
//     → Unknown(不可观察≠健康)。
//   - 绑定启停:内容源集合的启停 = plan 提交的渲染输入进出(nfs/sftp
//     先例);容器启停 = deploy/stop 动词(容器形态的进程生命周期)。
//   - 安全配置变更:Apply——渲染→基线重验(ExpectedDigest)→备份→
//     原子写→读回复核→文件面观察;接口绑定(<ip>)与友好名(<name>)
//     是 plan 的安全字段,写面与基线缝都在 control.go。
//   - 实际效果验证:L1 门面 + vertical_test.go 真 SSDP 发现/描述/
//     CDS 遍历/媒体字节拉取(协议级证明),证据逐字在测试断言。
//
// 诚实禁用(「不满足最低契约的管理面诚实禁用」):docker 二进制缺席
// → 命令类不注册,每个动词 typed EXEC_CLASS_UNREGISTERED(诚实缺席);
// 引擎探测判别 podman → typed CONTAINER_ENGINE_UNSUPPORTED(latch,
// naslo-tp9);引擎探测失败(docker 在场但 daemon 不答)→ 容器轴
// Unknown、lifecycle 动词 typed 拒绝(可能自愈,不 latch)。文件面
// (Apply/观察)不依赖引擎,照常服务——禁用的是生命周期管理面,不
// 是观察面。
//
// 竖切口径(票面验收「DLNA 客户端发现并播放授权内容」的替代口径,
// 如实登记):真 DLNA 控点/VLC 不在本测试环境;SSDP NOTIFY/M-SEARCH
// 是 UDP 组播协议,vertical_test.go 以 python 脚本实现 M-SEARCH 发现
// → description.xml 取回 → CDS Browse 遍历 → res URL 字节拉取比对,
// 与真客户端走同一 wire 序列(发现→描述→枚举→取字节),作为「发现
// 并播放」的最低等价;未授权内容不可见钉测同轮。
//
// 参见 docs/architecture.md §3.2/§4/§5.2;docs/feature-provider-matrix.md
// §10/§15;docs/lessons/config-mutation.md。
package gerbera
