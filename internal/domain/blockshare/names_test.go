package blockshare

// names_test.go — target/initiator 名词形钉测（naslo-kl4r）：
//   - iqn/nqn 正则词形（有效形、各非法类）；
//   - 协议派生与不可漂移（iqn→iscsi，nqn→nvme-of，词形外→空）；
//   - 223 字节上限与月份 01-12 复核；
//   - initiator 名必须与目标协议族一致。

import (
	"strings"
	"testing"
)

func TestValidateTargetNameValidForms(t *testing.T) {
	valid := []struct {
		name string
		want Protocol
	}{
		// 最小形：日期 + 单标签反写域。
		{"iqn.2020-01.com", ProtocolISCSI},
		// 多标签域名 + 冒号标识段（RFC 3721 可选段）。
		{"iqn.2003-01.org.linux-iscsi.naslo.x8664:sn.a8675256", ProtocolISCSI},
		// 标识段内的多段冒号在真实名字里常见。
		{"iqn.2016-04.com.example:storage:diskarrays-sn-a8675256", ProtocolISCSI},
		// 单字符标签合法；标签内连字符合法（不首尾）。
		{"iqn.1998-10.a:b", ProtocolISCSI},
		{"iqn.2001-04.io.nas:disk-1", ProtocolISCSI},
		// NQN：标识段必填。
		{"nqn.2014-08.com.example:nvme-disk", ProtocolNVMeOF},
		{"nqn.2014-08.org.nvmexpress:uuid:4c4c4544-0042-5310-8031-b4c04f353532", ProtocolNVMeOF},
		// NQN 标识段内的多段冒号。
		{"nqn.2014-08.com.example:nvme:nvme:disk:sn123", ProtocolNVMeOF},
		{"nqn.1988-02.x:y", ProtocolNVMeOF},
	}
	for _, c := range valid {
		got, err := ValidateTargetName(c.name)
		if err != nil {
			t.Errorf("ValidateTargetName(%q) = %v, want %s", c.name, err, c.want)
			continue
		}
		if got != c.want {
			t.Errorf("ValidateTargetName(%q) derived protocol %q, want %q", c.name, got, c.want)
		}
	}
}

func TestValidateTargetNameInvalidForms(t *testing.T) {
	invalid := []string{
		"",                                     // 空
		"   ",                                  // 纯空白
		"iqn",                                  // 只有前缀
		"IQN.2020-01.com",                      // 前缀必须小写
		"Iqn.2020-01.com",                      // 同上
		"iqn.2020-1.com",                       // 月份段必须两位
		"iqn.202001.com",                       // 缺分隔
		"iqn.2020-00.com",                      // 月份 00 在数值域外
		"iqn.2020-13.com",                      // 月份 13 在数值域外
		"iqn.20-01.com",                        // 年份段必须四位
		"iqn.2020-01",                          // 缺域名段
		"iqn.2020-01.",                         // 空标签
		"iqn.2020-01..com",                     // 空标签
		"iqn.2020-01.com:x y",                  // 标识段字符集外（空白）
		"iqn.2020-01.com:x_y",                  // 标识段字符集外（下划线）
		"iqn.2020-01.-com",                     // 标签以连字符开头
		"iqn.2020-01.com-",                     // 标签以连字符结尾
		"iqn.2020-01.-",                        // 同上（单字符标签）
		"nqn.2014-08.com.example",              // NQN 标识段必填
		"nqn.2014-08.org.nvmexpress.discovery", // well-known discovery NQN 无标识段——落在词形外
		"nqn.2014-8.com:x",                     // 月份段必须两位
		"nqn.2014-08..com:x",                   // 空标签
		"eui.02004567A425690D",                 // 产品词形只支持 iqn/nqn
		"naa.6001405e2e9f8f3b",                 // 同上
		"https://example.com/disk",             // 完全词形外
	}
	for _, name := range invalid {
		if p, err := ValidateTargetName(name); err == nil {
			t.Errorf("ValidateTargetName(%q) = %q, want typed rejection", name, p)
		}
	}
}

func TestValidateTargetNameLengthCap(t *testing.T) {
	// 223 字节上限：iSCSI 名与 NQN 的共同上限（RFC 3720 / NVM Express
	// Base Spec）。基名 223 字节恰好合法，224 字节 typed 拒绝。
	base := "iqn.2020-01.com.example:" + strings.Repeat("a", 223-len("iqn.2020-01.com.example:"))
	if len(base) != 223 {
		t.Fatalf("fixture length %d, want 223", len(base))
	}
	if _, err := ValidateTargetName(base); err != nil {
		t.Errorf("223-byte name rejected: %v", err)
	}
	over := "iqn.2020-01.com.example:" + strings.Repeat("a", 224-len("iqn.2020-01.com.example:"))
	if len(over) != 224 {
		t.Fatalf("fixture length %d, want 224", len(over))
	}
	if _, err := ValidateTargetName(over); err == nil {
		t.Error("224-byte name accepted, want typed rejection")
	}
}

func TestProtocolOf(t *testing.T) {
	if got := ProtocolOf("iqn.2020-01.com:x"); got != ProtocolISCSI {
		t.Errorf("ProtocolOf(iqn…) = %q, want iscsi", got)
	}
	if got := ProtocolOf("nqn.2014-08.com:x"); got != ProtocolNVMeOF {
		t.Errorf("ProtocolOf(nqn…) = %q, want nvme-of", got)
	}
	if got := ProtocolOf("eui.02004567A425690D"); got != "" {
		t.Errorf("ProtocolOf(eui…) = %q, want empty", got)
	}
	if !ProtocolISCSI.Valid() || !ProtocolNVMeOF.Valid() {
		t.Error("protocol vocabulary must accept both words")
	}
	if (Protocol("nvme")).Valid() || (Protocol("iscsi ")).Valid() {
		t.Error("protocol vocabulary must reject foreign words")
	}
}

func TestValidateInitiatorProtocolFamily(t *testing.T) {
	// 同族：iSCSI target 收 IQN，NVMe-oF subsystem 收 NQN。
	if err := ValidateInitiator("iqn.1998-10.com.example:host-a", ProtocolISCSI); err != nil {
		t.Errorf("iqn initiator on iscsi target rejected: %v", err)
	}
	if err := ValidateInitiator("nqn.2014-08.com.example:host-a", ProtocolNVMeOF); err != nil {
		t.Errorf("nqn initiator on nvme-of target rejected: %v", err)
	}
	// 跨族：词形拒绝，不是运行时才发现的错误。
	if err := ValidateInitiator("nqn.2014-08.com.example:host-a", ProtocolISCSI); err == nil {
		t.Error("nqn initiator accepted on iscsi target, want typed rejection")
	}
	if err := ValidateInitiator("iqn.1998-10.com.example:host-a", ProtocolNVMeOF); err == nil {
		t.Error("iqn initiator accepted on nvme-of target, want typed rejection")
	}
	// 词表外协议是内部词表破坏（不可达分支的防线）。
	if err := ValidateInitiator("iqn.1998-10.com.example:host-a", Protocol("scsi")); err == nil {
		t.Error("unknown protocol accepted, want typed rejection")
	}
}
