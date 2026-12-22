package storage

// space_availability_test.go — 空间可用性折叠验收(naslo-6jw):
//   - MountOfSpace:绑定路径→承载挂载的最深前缀解析(嵌套空间轴归属互
//     不串/根挂载兜底/精确相等/确定性),绑定路径缺席与无承载挂载的空集
//     语义(statfs 缺席以零值入集,不静默剔除);
//   - FoldSpaceAvailability:双轴门后折叠的词表映射、确证 I/O 错误覆盖、
//     空集 NO_OBSERVED_MOUNT、恢复滞回在册语义(wasFalse)。
//
// 全部纯函数钉测:同输入恒同输出,零 IO。

import (
	"testing"
)

// mountsOf 铸一台挂载表的便携手柄(MountPoint 顺序即 mountinfo 顺序)。
func ledgerMounts(mps ...ObservedDeviceMount) []ObservedDeviceMount {
	return mps
}

func mountWithSpace(mp string, avail, total, ifree, itotal int64) ObservedDeviceMount {
	return ObservedDeviceMount{Device: "8:16", MountPoint: mp,
		Space: &ObservedMountSpace{BytesAvail: avail, BytesTotal: total, InodesFree: ifree, InodesTotal: itotal}}
}

func TestMountOfSpaceResolvesDeepestCarrier(t *testing.T) {
	scan := CommittedScan{Mounts: ledgerMounts(
		mountWithSpace("/", 1, 2, 3, 4),
		mountWithSpace("/mnt", 5, 6, 7, 8),
		mountWithSpace("/mnt/pool", 9, 10, 11, 12),
	)}
	cases := []struct {
		name      string
		path      string
		wantAvail int64
		wantFound bool
	}{
		{"nested space carries its own mount", "/mnt/pool/media", 9, true},
		{"exact mount point matches", "/mnt/pool", 9, true},
		{"intermediate mount for sibling path", "/mnt/other", 5, true},
		{"root mount carries stray paths", "/srv/data", 1, true},
		{"root path itself", "/", 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := MountOfSpace(Binding{Path: tc.path}, scan)
			if ok != tc.wantFound {
				t.Fatalf("found = %v, want %v", ok, tc.wantFound)
			}
			if got.BytesAvail != tc.wantAvail {
				t.Fatalf("carrier bytes avail = %d, want %d (deepest-mount attribution)", got.BytesAvail, tc.wantAvail)
			}
		})
	}
}

func TestMountOfSpaceDeterministicOnTie(t *testing.T) {
	// 两个同长承载挂载(ledger 重复行/bind 同点):mountinfo 序首个胜者,
	// 与输入遍历序无关的确定性归因。
	scan := CommittedScan{Mounts: ledgerMounts(
		mountWithSpace("/mnt/a", 100, 200, 0, 0),
		mountWithSpace("/mnt/a", 300, 400, 0, 0),
	)}
	got, ok := MountOfSpace(Binding{Path: "/mnt/a/data"}, scan)
	if !ok || got.BytesAvail != 100 {
		t.Fatalf("tie-break = (%+v, %v), want first mountinfo row (100, true)", got, ok)
	}
}

func TestMountOfSpaceAbsentFacts(t *testing.T) {
	carrier := mountWithSpace("/mnt/pool", 9, 10, 11, 12)
	carrier.Space = nil // statfs 源对该挂载失败
	scan := CommittedScan{Mounts: ledgerMounts(mountWithSpace("/", 1, 2, 3, 4), carrier)}

	got, ok := MountOfSpace(Binding{Path: "/mnt/pool/media"}, scan)
	if !ok {
		t.Fatalf("mount in ledger must resolve even when its statfs is absent")
	}
	if got != (ObservedMountSpace{}) {
		t.Fatalf("absent statfs must project zero-value facts (Unknown, not fabricated), got %+v", got)
	}

	if _, ok := MountOfSpace(Binding{Path: ""}, scan); ok {
		t.Fatalf("empty binding path is the SPACE_NO_BINDING_PATH absence fact: not found")
	}
	if _, ok := MountOfSpace(Binding{Path: "relative/path"}, scan); ok {
		t.Fatalf("non-absolute binding path cannot be carried by any mount")
	}
	noRoot := CommittedScan{Mounts: ledgerMounts(mountWithSpace("/mnt", 5, 6, 7, 8))}
	if _, ok := MountOfSpace(Binding{Path: "/srv/data"}, noRoot); ok {
		t.Fatalf("path carried by no in-ledger mount must resolve nothing (absence, not root fallback)")
	}
}

func TestFoldSpaceAvailabilityVocabulary(t *testing.T) {
	w := DefaultSpaceWatermarks().WithDefaults()
	newGates := func() (*SpaceGate, *SpaceGate) { return &SpaceGate{}, &SpaceGate{} }

	t.Run("empty set is NO_OBSERVED_MOUNT Unknown", func(t *testing.T) {
		b, i := newGates()
		fold := FoldSpaceAvailability(nil, w, b, i, false)
		if fold.Availability != AvailabilityUnknown {
			t.Fatalf("availability = %s, want Unknown (absence is not health)", fold.Availability)
		}
		if fold.Bytes.Reason != ReasonNoObservedMount || fold.Inodes.Reason != ReasonNoObservedMount {
			t.Fatalf("reasons = %s/%s, want %s on both axes", fold.Bytes.Reason, fold.Inodes.Reason, ReasonNoObservedMount)
		}
	})

	t.Run("healthy facts fold Available", func(t *testing.T) {
		b, i := newGates()
		fold := FoldSpaceAvailability([]ObservedMountSpace{{BytesAvail: 90, BytesTotal: 100, InodesFree: 90, InodesTotal: 100}}, w, b, i, false)
		if fold.Availability != AvailabilityAvailable {
			t.Fatalf("availability = %s, want Available", fold.Availability)
		}
	})

	t.Run("single axis breach stays distinguishable", func(t *testing.T) {
		b, i := newGates()
		fold := FoldSpaceAvailability([]ObservedMountSpace{{BytesAvail: 5, BytesTotal: 100, InodesFree: 90, InodesTotal: 100}}, w, b, i, false)
		if fold.Availability != AvailabilityUnavailable {
			t.Fatalf("availability = %s, want Unavailable", fold.Availability)
		}
		if fold.Bytes.Reason != ReasonBytesWatermarkBreached || fold.Inodes.State != FactTrue {
			t.Fatalf("bytes = %s/%s inodes = %s/%s: single-axis exhaustion must stay attributable",
				fold.Bytes.State, fold.Bytes.Reason, fold.Inodes.State, fold.Inodes.Reason)
		}
	})

	t.Run("confirmed IO errors override healthy axes", func(t *testing.T) {
		b, i := newGates()
		errs := int64(3)
		fold := FoldSpaceAvailability([]ObservedMountSpace{{BytesAvail: 90, BytesTotal: 100, InodesFree: 90, InodesTotal: 100, IOErrors: &errs}}, w, b, i, false)
		if fold.Availability != AvailabilityUnavailable || !fold.IOErrors {
			t.Fatalf("availability = %s ioErrors = %v, want Unavailable/true (confirmed fault beats healthy reading)", fold.Availability, fold.IOErrors)
		}
	})

	t.Run("IO errors beat axis Unknown but zero count does not", func(t *testing.T) {
		b, i := newGates()
		zero, pos := int64(0), int64(1)
		fold := FoldSpaceAvailability([]ObservedMountSpace{{IOErrors: &zero}}, w, b, i, false)
		if fold.Availability != AvailabilityUnknown || fold.IOErrors {
			t.Fatalf("zero error count is a read health fact, not a fault: got %s/%v", fold.Availability, fold.IOErrors)
		}
		fold = FoldSpaceAvailability([]ObservedMountSpace{{IOErrors: &pos}}, w, b, i, false)
		if fold.Availability != AvailabilityUnavailable || !fold.IOErrors {
			t.Fatalf("confirmed errors with unobservable axes must still be Unavailable, got %s/%v", fold.Availability, fold.IOErrors)
		}
	})

	t.Run("unobservable axes fold Unknown not health", func(t *testing.T) {
		b, i := newGates()
		fold := FoldSpaceAvailability([]ObservedMountSpace{{}}, w, b, i, false)
		if fold.Availability != AvailabilityUnknown {
			t.Fatalf("availability = %s, want Unknown (0-total backend != exhaustion)", fold.Availability)
		}
	})

	t.Run("recovery hysteresis rides the on-record flag", func(t *testing.T) {
		healed := []ObservedMountSpace{{BytesAvail: 90, BytesTotal: 100, InodesFree: 90, InodesTotal: 100}}
		b, i := newGates()
		var fold SpaceAvailabilityFold
		for n := 1; n <= w.RecoveryConfirmations; n++ {
			fold = FoldSpaceAvailability(healed, w, b, i, true)
			if n < w.RecoveryConfirmations {
				if fold.Availability != AvailabilityUnavailable || fold.Bytes.Reason != ReasonRecoveryPending {
					t.Fatalf("confirmation %d: = %s/%s, want Unavailable/%s",
						n, fold.Availability, fold.Bytes.Reason, ReasonRecoveryPending)
				}
				continue
			}
			if fold.Availability != AvailabilityAvailable {
				t.Fatalf("confirmation %d (streak full): = %s/%s, want Available",
					n, fold.Availability, fold.Bytes.Reason)
			}
		}
	})
}
