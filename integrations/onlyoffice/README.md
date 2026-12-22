# ONLYOFFICE Document Server(独立部署)

**部署裁决(naslo-wsgw7)**:ONLYOFFICE Document Server(DS)由操作员**独立部署**——Docker、compose 或二进制皆可,**不经 Naslo 的 Manager 编排、没有 apps 行、不走托管安装面**。Naslo 只「连接」:验证实例可达性、共享 JWT 密钥与版本契约后登记实例行;DS 本体的安装、运行、升级、备份都归操作员。

## 快速部署(compose 示例)

`compose.yml` 是一份可直接使用的最小参考(JWT 强制启用)。要点:

```bash
docker compose -f integrations/onlyoffice/compose.yml up -d
# 健康检查就绪后(DS 首次启动需 1~2 分钟):
curl http://<ds-host>:<port>/healthcheck   # 应答 true
```

JWT 是硬前提:DS 侧 `JWT_SECRET` 与 Naslo 连接时填写的「共享 JWT 密钥」必须一致(连接时一次探测同时验证可达性、密钥一致性与版本契约;密钥不符 → `DEPENDENCY_BLOCKED`,错误信息点名 secret does not match)。

## 连接进 Naslo

设置 → 官方集成(admin 门):

- **Document Server 地址**:浏览器与 Naslo 出站都可达的基址(如 `http://nas-host:8888`);
- **共享 JWT 密钥**:与 DS 侧 `JWT_SECRET` 一致;
- **回访基址(可选)**:DS 需要能回访 Naslo(`/api/v1/office/doc`、`/api/v1/office/callback`)。DS 与浏览器在同一网络视图时可留空(按会话请求 Host 推导);DS 在容器里够不到 Naslo 的回环监听时必须显式给出(如 `http://nas-host:443`)。

连接成功后,Files 里 docx/doc/odt/rtf/xlsx/xls/xlsm/ods/pptx/ppt/odp 打开为在线编辑会话;未连接时维持既有轻量只读预览(或下载)。

## 版本契约

`onlyoffice-ds>=8`(JWT 默认强制的现代回调形状;实测基线 DS 10.0.0.169)。契约外版本连接期 typed 拒绝,不因探测成功就宣称兼容。

## 边界

- Naslo 不安装、不托管、不升级 DS(与其他官方集成的托管安装路径无关;本目录没有 compose 之外的编排物)。
- 客户端永远拿不到共享密钥(密封落库;编辑配置 JWT 由 Naslo 服务端签发)。
- 保存是条件覆盖写:编辑期间文件被别处改过 → DS 编辑器如实显示保存失败,绝不静默覆盖。
