package storage_test

// mountpoint_owner_ext_test.go — 外部测试包(world/竖切钉测)的服务用户
// 属主注入源(naslo-bt4m 生产形状的测试同形:装配从运行身份注入数字 id;
// 内部包的同名变量在 mountpersist_test.go,两包各自持有)。

import "os"

var (
	testMountpointOwnerUID = os.Getuid()
	testMountpointOwnerGID = os.Getgid()
)
