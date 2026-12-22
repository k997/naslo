package restic

// timeouts.go — 批量命令类的超时装配旋钮(naslo-w3ed2,2026-11-18 代裁决)。
//
// 裁决背景:ClassBackup/ClassRestore/ClassDump 的 Timeout 此前硬编码
// time.Hour,classSpecs 编译期注册,装配层无旋钮——单次合法耗时 >1h 的
// 备份(首量全量/慢 USB/WAN)被 EXEC_TIMEOUT 确定性击杀,永远无法成功。
// 裁决取「装配旋钮」路线:预算经装配传参,默认仍 1h(不放大数字),装配
// 层断言「>0 且不过分小」,非法值 typed 拒绝。
//
// 最小侵入纪律(票面):classSpecs 的编译期注册原样保留——本文件只把三个
// 批量类的 Timeout 变成可覆盖项。argv 白名单、环境白名单、cancel-safety、
// capture 预算等其余形状仍不可改:旋钮只拨时间,不拨语义。
//
// 装配期语义:预算在 RegisterClassesWithTimeouts 内先整体 Validate 再落
// 注册(拒绝 = 零改动,不存在半应用);注册表读回与 CheckClassShape 是
// 写后必观察面。

import (
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// MinBulkClassTimeout 是批量类预算的装配下限(5 分钟)。它不是产品容量
// 承诺,而是「这个旋钮被误拨成秒级」的配置错误闸:低于 5 分钟的 backup/
// restore/dump 预算在任何真实库上都必然超时,配出来只有确定性失败。
const MinBulkClassTimeout = 5 * time.Minute

// ClassTimeouts 是三个批量命令类的装配预算(naslo-w3ed2)。
//
// 为什么是这三个:它们是唯一「合法耗时随数据集线性增长」的类(全量/首量
// 备份、整树恢复、单对象 tar 抽取)。snapshots/ls/catconfig 是元数据读,
// forget 是引用删除,prune/check 有各自的既定预算且不属于本票边界——
// 旋钮刻意不外溢(扩大可配面 = 扩大可配错面)。
type ClassTimeouts struct {
	// Backup 是 ClassBackup 的墙钟预算(默认 1h)。
	Backup time.Duration
	// Restore 是 ClassRestore 的墙钟预算(默认 1h)。
	Restore time.Duration
	// Dump 是 ClassDump 的墙钟预算(默认 1h;Start 面同样按类预算起表,
	// 长抽取走流的调用方需自行保证消费速率)。
	Dump time.Duration
}

// DefaultClassTimeouts 是裁决冻结的默认预算:三个批量类都是 1h——与
// 硬编码时代的可观察行为逐字一致(默认不放大)。
func DefaultClassTimeouts() ClassTimeouts {
	return ClassTimeouts{Backup: time.Hour, Restore: time.Hour, Dump: time.Hour}
}

// Validate 是装配断言(naslo-w3ed2 验收「装配层断言:超时>0、不过分小」):
// 每个字段必须 ≥ MinBulkClassTimeout。零值不是「用默认」的哨兵——装配
// 传参要么给完整值,要么走 DefaultClassTimeouts();一个 0 预算的子进程
// 会被 executil 在 Start 前拒(Class.Timeout 必须为正),那等于把配置
// 错误推迟到运行时,故这里前置 typed 拒绝。
func (c ClassTimeouts) Validate() error {
	for _, axis := range []struct {
		field string
		value time.Duration
	}{
		{"Backup", c.Backup},
		{"Restore", c.Restore},
		{"Dump", c.Dump},
	} {
		if axis.value < MinBulkClassTimeout {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("restic: bulk class timeout %s must be at least %s", axis.field, MinBulkClassTimeout),
				"field", axis.field, "value", axis.value.String(), "minimum", MinBulkClassTimeout.String())
		}
	}
	return nil
}

// withTimeouts 返回套用装配预算的类集合(纯函数:输入 classSpecs 的规范
// 产出,输出副本)。只覆盖三个批量类的 Timeout,其余字段逐字保留——argv
// 白名单与环境白名单不在本旋钮的拨动面内。
func withTimeouts(specs []executil.Class, t ClassTimeouts) []executil.Class {
	out := make([]executil.Class, len(specs))
	copy(out, specs)
	for i := range out {
		switch out[i].Name {
		case ClassBackup:
			out[i].Timeout = t.Backup
		case ClassRestore:
			out[i].Timeout = t.Restore
		case ClassDump:
			out[i].Timeout = t.Dump
		}
	}
	return out
}

// RegisterClassesWithTimeouts 以装配预算注册全部 restic 命令类(naslo-w3ed2
// 的生产装配入口)。语义与 RegisterClasses 一致(按类名幂等;同类名不同
// bin panic;必须在 executil.Seal 之前调用),差异只有两处:
//
//   - 预算先整体 Validate:非法值在触碰注册表之前 typed 拒绝(SCHEMA_INVALID),
//     注册表零改动、无半应用;
//   - 已存在的类会被覆盖为本次装配预算(时间轴是装配事实,后到者胜),
//     但 Bin/argv/env/cancel-safety 等形状仍按既有注册保持——如果已存在
//     的类属于不同 bin,仍按 RegisterClasses 的纪律 panic(绝不静默换 bin)。
//
// 覆盖语义的动机:init() 在 PATH 可解析时按默认预算自注册;装配侧带旋钮
// 显式注册必须能改写预算,否则旋钮在「二进制在 PATH 上」的常见部署里恒
// 不生效。形状不可改是安全边界(白名单),预算可改是本票的产品需求。
func RegisterClassesWithTimeouts(bin string, timeouts ClassTimeouts) error {
	if err := timeouts.Validate(); err != nil {
		return err
	}
	for _, c := range withTimeouts(classSpecs(bin), timeouts) {
		if existing, ok := executil.Lookup(c.Name); ok {
			if existing.Bin != c.Bin {
				panic(fmt.Sprintf("restic: class %q is already registered for binary %q; refusing to keep it silently under %q",
					c.Name, existing.Bin, c.Bin))
			}
			if existing.Timeout != c.Timeout {
				if err := executil.OverrideClassTimeout(c.Name, c.Timeout); err != nil {
					return err
				}
			}
			continue
		}
		executil.Register(c)
	}
	return nil
}
