package storage

// 五级判定词汇矩阵(移植自旧仓 devicegraph_test.go 的 TestJudgeDeviceScan
// 系列并按新词汇整理):每级裁决恰由设计点名的证据产生,ELIGIBLE 没有
// COMPLETE 覆盖不可达。另含任务点名的两个反例:分区隐藏签名(整盘节点
// 不显签名)与 mirror 成员(同池 GUID 不读成克隆冲突)。

import (
	"testing"
	"time"
)

// testNow 是判定与协调器测试共用的注入时钟。
var testNow = time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)

// blankGraph 是一次 COMPLETE 扫描,带一块空白盘。
func blankGraph() *DeviceObservation {
	return &DeviceObservation{
		ScanID:      "devscan-x",
		Coverage:    DeviceCoverageComplete,
		StartedAt:   testNow.Add(-time.Second),
		CollectedAt: testNow,
		Devices: []ObservedDevice{
			{MajorMinor: "8:0", Name: "sda", DeviceType: "disk", SizeBytes: 8 << 30},
		},
	}
}

// judgementOf 对单盘图的一个变体跑判定。
// judgementOf 对单盘图的一个变体跑判定,取主盘(8:0)的判定行。
// (naslo-hsw 起聚合器节点 md/dm 族也是候选——变体若追加了聚合器节点,
// 判定集是加行的;本助手按主盘身份取行,追加行由各自的钉测断言。)
func judgementOf(t *testing.T, mutate func(g *DeviceObservation)) JudgedDevice {
	t.Helper()
	g := blankGraph()
	mutate(g)
	judged := JudgeCandidates(g)
	for _, j := range judged {
		if j.Device.MajorMinor == "8:0" {
			return j
		}
	}
	t.Fatalf("judged = %+v, want a row for the main disk 8:0", judged)
	return JudgedDevice{}
}

func hasReason(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// TestJudgeDeviceScanVocabulary 钉住五级 typed 判定词汇:每个裁决值恰由
// 设计点名的证据产生,且没有 COMPLETE 覆盖 ELIGIBLE 不可达。
func TestJudgeDeviceScanVocabulary(t *testing.T) {
	// 2026-10-21 设备分类裁决:分类(transport/deviceClass)不进判定——
	// 高级类设备一视同仁可判 ELIGIBLE,分类与判定分开报告。
	t.Run("advanced-class blank disk is eligible", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Transport = "usb"
			g.Devices[0].DeviceClass = DeviceClassAdvanced
		})
		if j.Judgement != DeviceEligible {
			t.Fatalf("judgement = %s reasons %v, want ELIGIBLE (classification is not a refusal)", j.Judgement, j.Reasons)
		}
	})

	t.Run("shared-class blank disk is eligible", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Transport = "iscsi"
			g.Devices[0].DeviceClass = DeviceClassAdvanced
			g.Devices[0].SharedAccess = true
		})
		if j.Judgement != DeviceEligible {
			t.Fatalf("judgement = %s reasons %v, want ELIGIBLE (shared access routes admission, not refusal)", j.Judgement, j.Reasons)
		}
	})

	// 裁决第6条:loop(TYPE=loop)不在候选词表——伪设备根本不产生候选
	// 行;名字正则族(zram/ram/nbd/fd,TYPE=disk)则由 HOST_SPECIAL_DEVICE
	// 排除,两条路都不给伪设备留空白盘资格。
	t.Run("loop device never becomes a candidate", func(t *testing.T) {
		g := blankGraph()
		g.Devices = append(g.Devices, ObservedDevice{
			MajorMinor: "7:0", Name: "loop0", DeviceType: "loop", SizeBytes: 1 << 30,
		})
		judged := JudgeCandidates(g)
		for _, j := range judged {
			if j.Device.Name == "loop0" {
				t.Fatalf("loop device became a candidate: %+v", j)
			}
		}
	})

	t.Run("nbd-style pseudo disk is excluded by name", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Name = "nbd0"
		})
		if j.Judgement != DeviceUnknown || !hasReason(j.Reasons, ReasonHostSpecialDevice) {
			t.Fatalf("judgement = %s reasons %v, want UNKNOWN via %s", j.Judgement, j.Reasons, ReasonHostSpecialDevice)
		}
	})

	// 裁决第7条:zvol(zd*)是池内卷——IN_USE + HOLDER_ZVOL,绝不判空白。
	t.Run("zfs zvol is in use as pool volume", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Name = "zd0"
		})
		if j.Judgement != DeviceInUse || !hasReason(j.Reasons, ReasonHolderZvol) {
			t.Fatalf("judgement = %s reasons %v, want IN_USE via %s", j.Judgement, j.Reasons, ReasonHolderZvol)
		}
	})

	t.Run("eligible blank complete", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {})
		if j.Judgement != DeviceEligible {
			t.Fatalf("judgement = %s, want ELIGIBLE", j.Judgement)
		}
		if !hasReason(j.Reasons, ReasonIdentityBootScopedMajMin) {
			t.Fatalf("reasons %v miss the boot-scoped identity fact", j.Reasons)
		}
	})

	t.Run("eligible with wwn declares hardware identity", func(t *testing.T) {
		// WWN/serial 字段位有数据时,ELIGIBLE 的身份证据升级为硬件事实。
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].WWN = "0x5000cca264eb01d7"
		})
		if j.Judgement != DeviceEligible || !hasReason(j.Reasons, ReasonIdentityWWNSerial) {
			t.Fatalf("judgement = %s reasons %v, want ELIGIBLE via IDENTITY_WWN_SERIAL", j.Judgement, j.Reasons)
		}
		if hasReason(j.Reasons, ReasonIdentityBootScopedMajMin) {
			t.Fatalf("reasons %v carry the boot-scoped caveat despite a WWN", j.Reasons)
		}
	})

	t.Run("in_use mounted descendant", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "ext4"})
			g.Mounts = []ObservedDeviceMount{{Device: "8:1", MountPoint: "/mnt/data", Fstype: "ext4"}}
		})
		if j.Judgement != DeviceInUse {
			t.Fatalf("judgement = %s, want IN_USE", j.Judgement)
		}
		if !hasReason(j.Reasons, ReasonDeviceMounted) {
			t.Fatalf("reasons %v miss DEVICE_MOUNTED", j.Reasons)
		}
	})

	t.Run("system root device", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "ext4"})
			g.Mounts = []ObservedDeviceMount{{Device: "8:1", MountPoint: "/", Fstype: "ext4"}}
		})
		if j.Judgement != DeviceSystem || !hasReason(j.Reasons, ReasonSystemRootDevice) {
			t.Fatalf("judgement = %s reasons %v, want SYSTEM via SYSTEM_ROOT_DEVICE", j.Judgement, j.Reasons)
		}
	})

	t.Run("system boot efi", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "8:2", Name: "sda2", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "vfat"})
			g.Mounts = []ObservedDeviceMount{{Device: "8:2", MountPoint: "/boot/efi", Fstype: "vfat"}}
		})
		if j.Judgement != DeviceSystem || !hasReason(j.Reasons, ReasonSystemBootEFI) {
			t.Fatalf("judgement = %s reasons %v, want SYSTEM via SYSTEM_BOOT_EFI", j.Judgement, j.Reasons)
		}
	})

	t.Run("system swap signature", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "8:3", Name: "sda3", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "swap"})
		})
		if j.Judgement != DeviceSystem || !hasReason(j.Reasons, ReasonSystemSwap) {
			t.Fatalf("judgement = %s reasons %v, want SYSTEM via SYSTEM_SWAP", j.Judgement, j.Reasons)
		}
	})

	t.Run("system control plane covers parent disk", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "ext4"})
			g.ControlPlaneDevices = []string{"8:1"}
		})
		if j.Judgement != DeviceSystem || !hasReason(j.Reasons, ReasonSystemControlPlane) {
			t.Fatalf("judgement = %s reasons %v, want SYSTEM via SYSTEM_CONTROL_PLANE", j.Judgement, j.Reasons)
		}
	})

	t.Run("in_use holder types", func(t *testing.T) {
		for _, tc := range []struct{ typ, want string }{
			{"md", ReasonHolderMD}, {"lvm", ReasonHolderLVM},
			{"dm", ReasonHolderDM}, {"crypt", ReasonHolderCrypt},
		} {
			j := judgementOf(t, func(g *DeviceObservation) {
				g.Devices = append(g.Devices,
					ObservedDevice{MajorMinor: "9:0", Name: "md0", ParentMajorMinor: "8:0", DeviceType: tc.typ})
			})
			if j.Judgement != DeviceInUse || !hasReason(j.Reasons, tc.want) {
				t.Fatalf("type %s: judgement = %s reasons %v, want IN_USE via %s", tc.typ, j.Judgement, j.Reasons, tc.want)
			}
		}
	})

	t.Run("in_use holder above the disk", func(t *testing.T) {
		// sda 是一条 multipath dm 根之下的 path:祖先 holder 同样排除它
		// (多路径未归并 → 拒绝)。
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].ParentMajorMinor = "253:0"
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "253:0", Name: "mpatha", DeviceType: "dm"})
		})
		if j.Judgement != DeviceInUse || !hasReason(j.Reasons, ReasonHolderDM) {
			t.Fatalf("judgement = %s reasons %v, want IN_USE via HOLDER_DM", j.Judgement, j.Reasons)
		}
	})

	t.Run("in_use foreign zfs member", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Fstype = "zfs_member"
		})
		if j.Judgement != DeviceInUse || !hasReason(j.Reasons, ReasonForeignPoolMember) {
			t.Fatalf("judgement = %s reasons %v, want IN_USE via FOREIGN_POOL_MEMBER", j.Judgement, j.Reasons)
		}
	})

	t.Run("unknown signature present", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Fstype = "ext4"
			g.Devices[0].UUID = "uuid-data"
		})
		if j.Judgement != DeviceUnknown || !hasReason(j.Reasons, ReasonSignaturePresent) {
			t.Fatalf("judgement = %s reasons %v, want UNKNOWN via SIGNATURE_PRESENT", j.Judgement, j.Reasons)
		}
	})

	t.Run("unknown uninterpretable signature", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Fstype = "vmfs"
		})
		if j.Judgement != DeviceUnknown || !hasReason(j.Reasons, ReasonUnknownSignature) {
			t.Fatalf("judgement = %s reasons %v, want UNKNOWN via UNKNOWN_SIGNATURE", j.Judgement, j.Reasons)
		}
	})

	// 聚合器候选钉(naslo-hsw 产线真形,纪律 9 出处
	// tests/vm/build/mdadm-vertical-20261007-172815.log 逐字:
	// "sda disk linux_raid_member / └─md0 raid1 ext4 <uuid>"):md/dm 族
	// 节点是候选——按构造 holder(IN_USE,绝不进导入/规划候选),行携带
	// 自己的 fstype/UUID 事实(冗余创建链效应后核验解析聚合设备靠它;
	// util-linux 对 md 阵列的 TYPE 报级别拼写,holderTypeReason 注记)。
	t.Run("aggregator nodes are judged candidates carrying their fs facts", func(t *testing.T) {
		g := blankGraph()
		g.Devices = append(g.Devices,
			// 产线树形:md0 是成员盘的 child(child 指向 parent=成员盘)。
			ObservedDevice{MajorMinor: "9:0", Name: "md0", DeviceType: "raid1",
				ParentMajorMinor: "8:0", SizeBytes: 8 << 30, Fstype: "ext4", UUID: "fs-on-md0"},
		)
		judged := JudgeCandidates(g)
		var agg *JudgedDevice
		for i := range judged {
			if judged[i].Device.MajorMinor == "9:0" {
				agg = &judged[i]
			}
		}
		if agg == nil {
			t.Fatalf("judged = %+v, want a row for the assembled md device 9:0", judged)
		}
		if agg.Judgement != DeviceInUse || !hasReason(agg.Reasons, ReasonHolderMD) {
			t.Fatalf("md0 judgement = %s reasons %v, want IN_USE via HOLDER_MD (own type)", agg.Judgement, agg.Reasons)
		}
		if agg.Device.Fstype != "ext4" || agg.Device.UUID != "fs-on-md0" {
			t.Fatalf("md0 facts = %+v, want the assembled device's own fs identity on its row", agg.Device)
		}
		// 成员盘经级别拼写同样命中 holder(旧词形只有 "md" 命中,级别拼写
		// 在实机上才是主流词形)。
		var member *JudgedDevice
		for i := range judged {
			if judged[i].Device.MajorMinor == "8:0" {
				member = &judged[i]
			}
		}
		if member == nil || member.Judgement != DeviceInUse || !hasReason(member.Reasons, ReasonHolderMD) {
			t.Fatalf("member judgement = %+v, want IN_USE via HOLDER_MD (level spelling raid1)", member)
		}
	})

	t.Run("aggregator is never eligible even blank", func(t *testing.T) {
		g := blankGraph()
		g.Devices = append(g.Devices,
			ObservedDevice{MajorMinor: "9:0", Name: "md0", DeviceType: "raid1", ParentMajorMinor: "8:0", SizeBytes: 8 << 30},
		)
		for _, j := range JudgeCandidates(g) {
			if j.Device.DeviceType == "raid1" && j.Judgement == DeviceEligible {
				t.Fatalf("an assembled device must never be an import candidate: %+v", j)
			}
		}
	})

	t.Run("unknown incomplete coverage blocks eligible", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Coverage = DeviceCoveragePartial
		})
		if j.Judgement != DeviceUnknown || !hasReason(j.Reasons, ReasonCoverageIncomplete) {
			t.Fatalf("judgement = %s reasons %v, want UNKNOWN via COVERAGE_INCOMPLETE", j.Judgement, j.Reasons)
		}
	})

	t.Run("unknown host pseudo device and unobserved size", func(t *testing.T) {
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices[0].Name = "zram0"
			g.Devices[0].SizeBytes = 0
		})
		if j.Judgement != DeviceUnknown ||
			!hasReason(j.Reasons, ReasonHostSpecialDevice) ||
			!hasReason(j.Reasons, ReasonDeviceSizeUnobserved) {
			t.Fatalf("judgement = %s reasons %v, want UNKNOWN via HOST_SPECIAL_DEVICE + DEVICE_SIZE_UNOBSERVED",
				j.Judgement, j.Reasons)
		}
	})

	t.Run("ambiguous clone uuids", func(t *testing.T) {
		g := blankGraph()
		g.Devices = append(g.Devices,
			ObservedDevice{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8 << 30},
			// 两个候选盘之下各有一份携带同一文件系统签名的克隆。
			ObservedDevice{MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16", DeviceType: "part", Fstype: "ext4", UUID: "uuid-clone"},
			ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "ext4", UUID: "uuid-clone"},
		)
		judged := JudgeCandidates(g)
		if len(judged) != 2 {
			t.Fatalf("judged = %d entries, want 2", len(judged))
		}
		for _, j := range judged {
			if j.Judgement != DeviceAmbiguous || !hasReason(j.Reasons, ReasonCloneOrAliasConflict) {
				t.Fatalf("%s: judgement = %s reasons %v, want AMBIGUOUS via CLONE_OR_ALIAS_CONFLICT",
					j.Device.Name, j.Judgement, j.Reasons)
			}
		}
	})

	// 反例一(任务验收):分区隐藏签名。整盘节点自身不显任何签名(分区表
	// 把 zfs_member 藏在分区上),这块盘绝不能读成空白 ELIGIBLE——分区
	// 上的签名是排除依据,同时事实面提升把签名补到候选行上。
	t.Run("partition hidden signature is not a blank disk", func(t *testing.T) {
		g := blankGraph()
		g.Devices = append(g.Devices,
			ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part",
				Fstype: "zfs_member", UUID: "pool-guid-9"},
		)
		judged := JudgeCandidates(g)
		if len(judged) != 1 {
			t.Fatalf("judged = %d entries, want exactly the one disk (partitions never judge on their own)", len(judged))
		}
		j := judged[0]
		if j.Judgement != DeviceInUse || !hasReason(j.Reasons, ReasonForeignPoolMember) {
			t.Fatalf("judgement = %s reasons %v, want IN_USE via FOREIGN_POOL_MEMBER", j.Judgement, j.Reasons)
		}
		if hasReason(j.Reasons, ReasonIdentityBootScopedMajMin) || hasReason(j.Reasons, ReasonIdentityWWNSerial) {
			t.Fatalf("reasons %v carry an ELIGIBLE identity fact on an excluded disk", j.Reasons)
		}
		// 事实面提升:整盘节点的空 fstype 由闭包中唯一签名补齐,消费侧
		// (导入/恢复导入)才能读到 zfs_member。
		if j.Device.Fstype != "zfs_member" {
			t.Fatalf("lifted fstype = %q, want the partition's zfs_member", j.Device.Fstype)
		}
	})

	// 反例二(任务验收):mirror 成员。同一个多设备池的成员盘合法地共载
	// 同一 zfs_member 池 GUID——那是池成员证据(IN_USE/FOREIGN_POOL_MEMBER),
	// 从不是克隆/别名冲突;克隆与成员的区分属于导入时的身份核实。
	t.Run("mirror members share the pool guid without a clone conflict", func(t *testing.T) {
		g := blankGraph()
		g.Devices = append(g.Devices,
			ObservedDevice{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8 << 30},
			ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "zfs_member", UUID: "pool-guid-1"},
			ObservedDevice{MajorMinor: "8:17", Name: "sdb1", ParentMajorMinor: "8:16", DeviceType: "part", Fstype: "zfs_member", UUID: "pool-guid-1"},
		)
		judged := JudgeCandidates(g)
		if len(judged) != 2 {
			t.Fatalf("judged = %d entries, want 2", len(judged))
		}
		for _, j := range judged {
			if j.Judgement != DeviceInUse || !hasReason(j.Reasons, ReasonForeignPoolMember) {
				t.Fatalf("%s: judgement = %s reasons %v, want IN_USE via FOREIGN_POOL_MEMBER",
					j.Device.Name, j.Judgement, j.Reasons)
			}
			if hasReason(j.Reasons, ReasonCloneOrAliasConflict) {
				t.Fatalf("%s: reasons %v carry the false CLONE_OR_ALIAS_CONFLICT on a legal pool member",
					j.Device.Name, j.Reasons)
			}
		}
	})

	t.Run("shared ancestor holder signature is not a clone conflict", func(t *testing.T) {
		// 一个 holder(md 阵列)之下的两块成员盘经由闭包共享 holder 的
		// UUID:那是 holder 证据(已经由 holder 规则排除),不是"同一文件
		// 系统出现在两个候选之下"——克隆/别名规则只读候选自己的数据身份
		// (自身或之下),从不读祖先的。
		g := blankGraph()
		g.Devices[0].ParentMajorMinor = "9:0"
		g.Devices = append(g.Devices,
			ObservedDevice{MajorMinor: "9:0", Name: "md0", DeviceType: "md", UUID: "md-uuid-1"},
			ObservedDevice{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8 << 30, ParentMajorMinor: "9:0"},
		)
		judged := JudgeCandidates(g)
		if len(judged) != 3 {
			t.Fatalf("judged = %d entries, want 3(两成员盘 + md0 聚合器自身——naslo-hsw 起聚合器入候选)", len(judged))
		}
		for _, j := range judged {
			if j.Judgement != DeviceInUse || !hasReason(j.Reasons, ReasonHolderMD) {
				t.Fatalf("%s: judgement = %s reasons %v, want IN_USE via HOLDER_MD",
					j.Device.Name, j.Judgement, j.Reasons)
			}
			if hasReason(j.Reasons, ReasonCloneOrAliasConflict) {
				t.Fatalf("%s: reasons %v carry the false CLONE_OR_ALIAS_CONFLICT via a shared ancestor",
					j.Device.Name, j.Reasons)
			}
		}
	})

	t.Run("two distinct closure signatures are not cherry-picked", func(t *testing.T) {
		// 闭包里有两种不同签名时,事实面保持空单列(不挑拣),但判定面
		// 仍按每个签名如实排除。
		j := judgementOf(t, func(g *DeviceObservation) {
			g.Devices = append(g.Devices,
				ObservedDevice{MajorMinor: "8:1", Name: "sda1", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "ext4", UUID: "uuid-a"},
				ObservedDevice{MajorMinor: "8:2", Name: "sda2", ParentMajorMinor: "8:0", DeviceType: "part", Fstype: "zfs_member", UUID: "pool-guid-2"},
			)
		})
		if j.Judgement != DeviceInUse {
			t.Fatalf("judgement = %s, want IN_USE", j.Judgement)
		}
		if j.Device.Fstype != "" {
			t.Fatalf("lifted fstype = %q, want empty (two distinct signatures, no cherry-pick)", j.Device.Fstype)
		}
		if !hasReason(j.Reasons, ReasonSignaturePresent) || !hasReason(j.Reasons, ReasonForeignPoolMember) {
			t.Fatalf("reasons %v miss both exclusions", j.Reasons)
		}
	})

	t.Run("failed scan judges nothing", func(t *testing.T) {
		g := blankGraph()
		g.Coverage = DeviceCoverageFailed
		if judged := JudgeCandidates(g); judged != nil {
			t.Fatalf("failed scan judged %+v, want no judgeable set", judged)
		}
		if judged := JudgeCandidates(nil); judged != nil {
			t.Fatalf("nil observation judged %+v, want no judgeable set", judged)
		}
	})
}
