// Package composeparse — Compose 模型解析的窄适配层(naslo-bvc,naslo-6xx.12
// 采纳;architecture.md §7「Compose 模型解析统一经
// compose-spec/compose-go/v2 窄适配层完成……适配层只承担文件层预检与到
// 内部模型的薄投影,解析失败 typed 拒绝不进入生命周期通道,引擎读回仍是
// 唯一裁决者」)。
//
// # 职责收敛(评估报告 §4 的四条,一条不多)
//
//  1. LoadProject(compose-go 同源解析:YAML → 官方 JSON Schema 校验 →
//     变量插值 → include/extends 递归展开 → profiles 过滤);
//  2. types.Project → 本包自有薄投影(Model/Service:安装预检展示面
//     所需的服务/镜像/端口/卷/依赖/健康子集,按 apps 域消费需要定最小
//     投影面)——compose-go 类型绝不出包,单向映射,不搬运全量 Project;
//  3. 错误归一:全部解析失败折成本仓 internal/errs 词表(词形见
//     errors.go)。compose-go errdefs 判定面粗——schema 校验错误实测
//     不是 errdefs 类型(loader.go 只是 fmt.Errorf 包装
//     schema.Validate),不能依赖 IsInvalidError 单一判定;本层因此
//     不做 errdefs 细分,统一按「声明未被解析器接受」归 SCHEMA_INVALID,
//     逐字携带解析器原因(原因描述的是用户输入自身的形状违规,与
//     jsonx.DecodeStrict 的消息同性质,可安全回显);
//  4. MaxComposeBytes 预算前置(主文件字节封顶,先于任何解析读入)。
//
// # 边界(逐字裁决,不越)
//
//   - 解析 ≠ 运行授权:本包结论只服务导入/安装预检与展示投影;compose
//     行为的唯一裁决是引擎读回(providers/container 现行纪律,写后必
//     观察)——预检通过而引擎拒绝,如实呈现为 FAILED,完整性无损;
//   - 本包不落库、不进生命周期通道、不产生任何盘面持久物(Content
//     模式的解析期临时目录即用即删);
//   - 不做反向导出(compose-go 的 MarshalYAML 无 Naslo 消费方,
//     6xx.12 §1.3 明确不引入);
//   - compose 文件的字节原文纪律不受影响:本包只读,不改写任何源文件
//     (指纹基线仍是源头原文,漂移检测语义不变)。
//
// # 版本锚与升级纪律
//
// go.mod 钉 github.com/compose-spec/compose-go/v2 v2.16.1(2026-10-06
// module proxy 查得的最新 stable);引擎锚 docker compose 5.0.2(本机
// 实测)。compose-go 是 docker compose CLI 自用的解析库(引擎 v5.0.2 锁
// v2.10.1、v5.6.0 锁 v2.16.1,module proxy 实证,见
// docs/audit/compose-go-evaluation.md §1.4)——schema 漂移由上游
// compose CLI 自己承担。升级 docker compose 引擎版本时**同票重采对齐
// 证据**:重跑本包引擎对拍钉测(engine_crosscheck_test.go,真实引擎
// config 渲染 vs 本包投影逐字段比对),结论入票,不凭版本号推断。
//
// 依赖面(6xx.12 §2 实证):1 直接 + 14 间接,全 Apache-2.0/MIT/BSD-3,
// 无 docker/docker、docker/cli、moby、containerd 重量级拖入,无
// GPL/AGPL——与 AGENTS.md 第三方纪律相容(公开 Go 模块的正常依赖引入,
// 上游只作行为证据)。
package composeparse
