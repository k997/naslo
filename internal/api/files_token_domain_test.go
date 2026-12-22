package api

// files_token_domain_test.go — naslo-w5b48 钉测:签名机器的域隔离必须由
// MAC 兑现,不能只靠前缀字符串比对。office 的 ofc1 域内嵌 objectClaims
// (字段名完全重叠,仅多 ac 键),若 MAC 输入不含域词,把 ofc1 token 的
// 前缀改成 otok1 即可通过 files 的 parseObjectToken(json.Unmarshal 忽略
// 多余键)——域隔离名存实亡。修复后域词并入 MAC 输入,改标必拒。

import (
	"strings"
	"testing"
	"time"
)

func TestTokenDomainRelabelRefused(t *testing.T) {
	k := &tokenKey{key: []byte("w5b48-test-key-material-0123456789")}
	now := time.Now()

	// office 域签发一份 claims 形状与 objectClaims 重叠的 token(模拟
	// office.go 的 officeClaims:objectClaims + ac)。
	ofc, err := k.seal(officeTokenPrefix, map[string]any{
		"v": 1, "root": "spc-1", "path": "a/b.txt",
		"dev": 9, "ino": 8, "mt": 1, "sz": 3, "isDir": false,
		"exp": now.Add(time.Hour).UnixNano(), "nonce": "n",
		"ac": "actor-1",
	})
	if err != nil {
		t.Fatalf("seal office: %v", err)
	}

	// 改标:前缀换成 files 的 otok1 域,MAC 原样保留。
	relabeled := objectTokenPrefix + strings.TrimPrefix(ofc, officeTokenPrefix)
	var c objectClaims
	ok, oerr := k.open(objectTokenPrefix, relabeled, &c)
	if ok || oerr != nil {
		t.Fatalf("relabel across domains was accepted (ok=%v err=%v) — the MAC must bind the domain prefix (naslo-w5b48)", ok, oerr)
	}

	// 同域往返不受影响:正常签发/开封照常成立。
	sealed, err := k.seal(objectTokenPrefix, objectClaims{
		V: 1, Root: "spc-1", Path: "a/b.txt",
		Dev: 9, Ino: 8, Mt: 1, Sz: 3,
		Exp: now.Add(time.Minute).UnixNano(), Nonce: "n",
	})
	if err != nil {
		t.Fatalf("seal object: %v", err)
	}
	ok, oerr = k.open(objectTokenPrefix, sealed, &c)
	if !ok || oerr != nil || c.Root != "spc-1" {
		t.Fatalf("same-domain round trip: ok=%v err=%v claims=%+v", ok, oerr, c)
	}
}
