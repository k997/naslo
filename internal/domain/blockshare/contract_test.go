package blockshare_test

// contract_test.go — Provider 缝的消费者合同钉测（naslo-kl4r）：域侧
// 以参照实现（blocksharetest.MemBackend）走一遍完整合同，钉住本域
// 对 Backend 的全部依赖面。本文件是外层测试包（blockshare_test），
// 与 blocksharetest 合同套件同用一份「正常变体」的域类型——未来
// LIO/nvmet Provider 的竖切测试在同一套件上复验（blocksharetest
// 包文档）。

import (
	"testing"

	"naslo/internal/domain/blockshare"
	"naslo/internal/domain/blockshare/blocksharetest"
)

func TestBackendConsumerContract(t *testing.T) {
	blocksharetest.RunProviderContract(t, func() blockshare.Backend {
		return blocksharetest.NewMemBackend()
	})
}
