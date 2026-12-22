package composeparse

// errors.go — 解析失败的 typed 归一(naslo-bvc;评估报告 §4/§A.2 已记的
// 适配层职责)。设计要点:
//
//   - compose-go errdefs 的判定面粗:schema 校验错误在 loader.go 只是
//     fmt.Errorf 包装 schema.Validate 的普通错误,errdefs.IsInvalidError
//     实测捕不到——所以本层**不做 errdefs 细分**,不 import errdefs:
//     凡是解析器拒绝的声明(未知字段、插值失败、include/extends 不可
//     解析、循环依赖、无 image 无 build)统一归 SCHEMA_INVALID,逐字
//     携带解析器原因。原因描述的是用户输入自身的形状违规,与
//     jsonx.DecodeStrict 的错误消息同性质,可安全回显。
//   - 缺席主文件(NOT_FOUND)与预算越界(PAYLOAD_TOO_LARGE)在本层
//     之前的入口处已各自 typed(stat/预算前置),不进 normalize。
//   - normalize 是唯一出口:errdefs/普通错误都不出包,域层只见
//     internal/errs 词表(评估报告 §4「不向域层泄漏 errdefs」)。

import (
	"fmt"

	"naslo/internal/errs"
)

// normalize 把一次 LoadProject 失败折成 typed SCHEMA_INVALID。path 只进
// details(定位面),不进消息——消息携带解析器原因,已是调用方最需要的
// 信息。
func normalize(path string, err error) error {
	return errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("compose declaration rejected: %v", err),
		"path", path)
}
