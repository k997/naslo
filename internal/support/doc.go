// Package support — support bundle(支持包):注册来源制诊断收集 + 三层脱敏
// + enforced one-shot 下载 grant(naslo-uty.4,M7 系统管理)。
//
// 结构与纪律(docs/lessons/identity-security.md §5,事故 NX-0508①②③,
// 旧仓蓝本 docs/audit/nexora/reports/platform-misc.md §2/§4.2):
//
//  1. 注册来源制:只收显式注册的来源(closure/reader),无文件漫游;
//     逐来源诚实三态 ok/failed/withheld 独立列出——一个来源挂了,
//     包仍有价值,且用户知道缺了什么。
//  2. 结构性无 raw 通道:RedactedField 只持有各 Level 的"形态"字段,
//     Form(level) 是唯一取值方法——类型上不存在返回原文的路径。
//  3. 错误文本是第二数据通道:Build 这个唯一合成点对失败文本正则
//     mask(路径→<path>、IPv4/IPv6→<ip>;路径先跑,避免内嵌点分段被
//     IP 规则肢解)+ lint 结构性兜底:序列化文档中任何 error 字段值
//     仍带 raw 形态 = 整包拒绝(NX-0508③:masking 一次重构就可能丢,
//     lint 拒绝绕不过)。
//  4. 一次性下载 grant(NX-0508②):token 只存 SHA-256;enforced 消费
//     (下载开始即 consumed + payload 释放);拒绝阶梯定序
//     uid→token→consumed→expired(错 token 永不消费 grant);三态
//     Status available/consumed/expired 不互相冒充。
//  5. 容量只计仍持有 payload 的活记录;tombstone 独立 24h 延迟 GC
//     (NX-0508①:把 tombstone 计入容量 = 16 次导出后永久 busy)。
//
// 依赖姿态沿旧仓审计认定的正确形状:support 包零业务领域 import,
// 授权以调用方呈现的事实(actor uid + 注入的授权门)传入,包本身无
// RBAC(architecture.md §12:导出与下载需要授权,由 internal/api 面与
// cmd/nasd 装配接线)。
package support
