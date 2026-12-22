package support

import (
	"net/http"

	"naslo/internal/errs"
)

// support 域新增 wire 错误码:一次性下载 grant 的两个终态事实各自
// 表达(NX-0508②:已消费与已过期是不同事实,读面诚实区分,不互相
// 冒充)。两者都是 410 GONE 形:引用的是不再成立的一次性事实。
// 其余拒绝复用既有词汇:错 token=UNAUTHORIZED、未知/他人 grant=
// NOT_FOUND(同一回答,反枚举)、容量占满=SERVER_BUSY、lint 拒绝=
// INTERNAL。
const (
	// CodeGrantConsumed:该 grant 已被成功下载消费过(one-shot 已兑现),
	// payload 已释放,永不二发。
	CodeGrantConsumed errs.Code = "SUPPORT_GRANT_CONSUMED"
	// CodeGrantExpired:该 grant 过了 TTL 未被消费。诚实区分于 consumed
	// ——消费优先于过期定序,consumed 的 grant 永远回答 consumed。
	CodeGrantExpired errs.Code = "SUPPORT_GRANT_EXPIRED"
)

func init() {
	errs.Declare(CodeGrantConsumed)
	errs.Define(CodeGrantConsumed, http.StatusGone, errs.Terminal)
	errs.Declare(CodeGrantExpired)
	errs.Define(CodeGrantExpired, http.StatusGone, errs.Terminal)
}
