package webdav

// WebDAV 实例身份面(naslo-bv87 装配;docs/architecture.md §3.2)。形状照
// smb/nfs instance.go 裁剪到本形态的真实事实:
//
// 本 Provider 的"真实实例"是进程内监听面(doc.go 形态裁决)——没有宿主
// 配置文件、没有外部服务进程,因此没有 smb/nfs 那种「宿主换了内容」的外
// 部身份争议面。身份的持久事实只有两件:部署声明的监听端点(Assembly
// Config,装配钉进每一代 plan 的 listen 行)与登记面的稳定实例 UID。指纹
// 判据(lim.2:定位物 ⊕ UID)在本形态落为:
//
//	指纹 = sha256(端点标签 "address:port" ⊕ 实例 UID)
//
// 同一部署跨重启同一身份;端点变更 = 不同的监听面 = 不同的登记身份(旧
// 登记行留给实例处置评估显式退场,装配不代答)。AttestInstance 在本包如
// 实缺席:进程内形态拿不出「新鲜外部证据」——live 代际的自证是观察面
// (observer.go L1),不是身份证据;装配层从登记行读回身份复认(见
// cmd/nasd webdavwiring.go),不伪造出示函数。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// ProviderKind 是本 Provider 在实例登记面的类别词(instance.Spec.Provider;
// 与 smb.*/nfs.* 命令空间不相交的小写词,doc.go 命令面注)。
const ProviderKind = "webdav"

// fingerprintScheme 是指纹判据版本前缀:判据演进时换前缀、不重写旧值。
// v1 = 端点标签 ⊕ 实例 UID(装配落地即 lim.2 判据)。
const fingerprintScheme = "webdav-face-v1"

// InstanceFingerprint 出示本实例的身份指纹:sha256(端点标签 ⊕ 实例 UID)。
// 纯字符串规范化(SHA-256),零 IO——端点存在性与 live 代际是观察面的事。
func InstanceFingerprint(address string, port int, instanceUID string) (string, error) {
	if addrErr := validateEndpoint(Endpoint{Address: address, Port: port}); addrErr != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webdav instance fingerprint: %v", addrErr), "address", address, "port", strconv.Itoa(port))
	}
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("webdav instance fingerprint: %v", err), "uid", instanceUID)
	}
	label := net.JoinHostPort(address, strconv.Itoa(port))
	sum := sha256.Sum256([]byte(label + "\x00" + instanceUID))
	return fingerprintScheme + ":" + hex.EncodeToString(sum[:]), nil
}
