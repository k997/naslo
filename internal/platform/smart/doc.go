// Package smart — SMART/smartctl 薄适配(naslo-uty.8,architecture.md
// §10「System 提供 SMART/自检」;docs/lessons 纪律 9「后端行为差异实机
// 钉死」)。
//
// 边界:本包只拥有 smartctl 命令的形状与退出码分类,不拥有产品语义。
// 触发/读回的产品化(自检记录、调度登记、UI 呈现)是调用方的事:
// -t 命令向量从这里发出,`-l selftest` 的原始输出从这里返回;读回解析
// (parse.go)只认真实盘捕获钉住的词形(样本与 VM 边界:本包 testdata/,
// naslo-13e0)——smartctl 输出格式从不按文档发明,词形之外 typed 拒绝。
//
// 退出码分类(本机 smartctl 7.5 逐字实测,2026-10-05;--json 模式信封
// 2026-10-08 双机复钉:7.4 @ Debian 13 VM root / 7.5 @ 开发宿主非 root,
// 样本存 internal/domain/system/testdata/smartctl_*.json):
//   - 0 = 成功;
//   - 1 = 设备参数在 CLI 层被拒("Unable to detect device type" 形);
//   - 2 = 设备打开被拒("Smartctl open device: ... failed: Permission
//     denied" 形);
//   - 其他 = Unknown:smartctl 文档把高位退出码定义为位标志,但本包
//     没实测过的码值一律如实返回 Unknown + 原始码,不发明语义。
//
// 与 hw 包同族纪律:冻结参数向量、Runner seam、无 Run(command string)
// 形状;生产运行需 root(设备 open),非特权下所有设备命令诚实落在
// OpenDenied——这是能力事实,不是包缺陷。

package smart
