// Package testutil 是测试侧共享基建:SQLite 基线克隆与 typed-transient
// retry helper(docs/lessons/testing.md §2)。只被 _test.go 导入,生产代码
// 不得依赖;不依赖任何业务领域包——允许的依赖仅 naslo/internal/sqlite 与
// naslo/internal/errs(工具包站在测试侧,archtest 纪律)。
package testutil
