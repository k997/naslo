// Package onlyoffice — ONLYOFFICE Document Server(DS)外部实例集成
// (naslo-wsgw7,§4.1 路径 a 的第三个集成):连接操作员独立部署的
// DS,为 Files 面提供 Office 文档的在线编辑会话。
//
// 【产品位置(与 jellyfin/immich 的 connect-existing 并列,不重合)】
// DS 由操作员独立部署(compose/二进制,不经 Manager 编排、没有 apps
// 行;裁决见本票与 integrations/onlyoffice/README.md 的部署面)。Naslo
// 不安装、不托管、不升级 DS——本包只做三件事:
//
//  1. connect/disconnect:验证实例可达性与 JWT 契约(ProbeInstance
//     实测 /command 版本命令,不凭健康端点就宣称兼容),密封共享密钥,
//     登记实例行(恰好一个实例,v081);
//  2. 编辑会话事实:编辑配置的 JWT 签发(SignConfig)与回调验签
//     (VerifyCallback),共享密钥经密封面按需开封,不落明文;
//  3. 能力事实:编辑格式词表(EditFormats)与 documentType 映射,
//     供 Files 能力报告与打开判定(planOpen)投影。
//
// 文件读写的授权与执行不进本包:DS 拿到的下载/回调 URL 由 api 面
// (internal/api/office.go)签发,字节面走 Files 既有读写通道,逐请求
// 判权复用 files.read/files.write 链——本包不成为第二个文件引擎。
//
// 【上游契约(实机钉死,纪律 9)】所有 DS 行为断言对照真实二进制
// onlyoffice/documentserver:10.0.0.169(JWT 启用)实测固定,逐条
// 证据见各符号注记与 contract_test.go 的 fixtures(testdata/ 内的
// 回调 JWT 为实机会话逐字捕获,非构造样本):
//
//   - POST {base}/command,体 {"c":"version"},JWT 经 Authorization:
//     Bearer 头携带;正确密钥 → {"error":0,"version":"10.0.0.169"},
//     缺/错密钥 → {"error":6}(HTTP 恒 200,分诊看 body 的 error);
//   - 回调 POST 打 callbackUrl(查询串逐字保留),Authorization:
//     Bearer 头与体内 token 字段双携带同一 JWT(JWT payload 形如
//     {"payload":<回调体>,"operation":"callback","iat","exp"});
//     status=2(关闭待保存)带 url(DS 缓存文件,含 md5/expires 参)
//     与 filetype;status=6(forsave)同形;status=4(无更改关闭)
//     无 url;status=1(进入编辑)只有 users/actions;
//   - DS 拉取 document.url 时同样携带 Authorization: Bearer
//     (payload {"payload":{"url":...},"operation":"download"});
//   - destroyEditor(最后一个用户断开)即触发 status=2 保存回调。
//
// 依赖方向(archtest (e) 同款):本包不 import 业务域;密封经
// sealer.go 的小接口,持久经 store.go 的 ControlDB(方法集 =
// sqlite.DB,cmd 装配注入)。
package onlyoffice
