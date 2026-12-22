//go:build linux

package files

// writeface_d3mk_test.go — naslo-d3mk delete/move 握手回搬腿的红旗钉测。
//
// 攻击面:认领腿是 RENAME_NOREPLACE(拒覆盖),但回搬腿(rename tmp→base)
// 曾用 flags=0(允许替换)。claim rename 与回搬的窗口内,共享树内的并发写者
// (SMB,staging 命名空间同树可达)以同名 base 新建文件——拒绝腿的回搬会
// 静默 unlink 该新文件、把旧对象放回原名。确定性红:经 fstatatFn 注入缝在
// 认领 rename 与身份证明 fstat 之间向 parent 塞入同名新对象,并注入一种
// 拒绝(证明失败 / dev 越界 / ino 换人 / 目的名被占);断言新对象仍在位、
// 旧对象保留 token 临时名、结果走 (true, err) 未决臂而非静默覆盖。

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// d3mkLeg is one deterministic refusal injection for the proof observation of
// the token temp name: mutate the observed stat (cross-device / stand-in) or
// fail the observation outright.
type d3mkLeg struct {
	name     string
	proofErr error                                // non-nil: the proof fstat itself fails
	mutate   func(st *unix.Stat_t, rootDev int64) // nil: the observation passes through
}

var d3mkLegs = []d3mkLeg{
	{name: "proof-failure", proofErr: errors.New("injected identity-proof failure")},
	{name: "cross-device", mutate: func(st *unix.Stat_t, rootDev int64) { st.Dev = uint64(rootDev) + 1 }},
	{name: "stand-in-object", mutate: func(st *unix.Stat_t, _ int64) { st.Ino++ }},
}

// d3mkArmClaimant plants the concurrent same-name claimant at baseRel inside
// the handshake window (the claim rename landed, the proof fstat of the token
// temp name has not run yet) and applies one refusal leg to that observation.
func d3mkArmClaimant(t *testing.T, dir, baseRel, claimant, tmp string, leg d3mkLeg, rootDev int64) {
	t.Helper()
	baseAbs := filepath.Join(dir, filepath.FromSlash(baseRel))
	real := fstatatFn
	armed := true
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		if armed && name == tmp {
			armed = false
			if err := os.WriteFile(baseAbs, []byte(claimant), 0o600); err != nil {
				t.Fatal(err)
			}
			if leg.proofErr != nil {
				return unix.Stat_t{}, leg.proofErr
			}
			st, err := real(dirfd, name)
			if err != nil {
				return st, err
			}
			if leg.mutate != nil {
				leg.mutate(&st, rootDev)
			}
			return st, nil
		}
		return real(dirfd, name)
	}
	t.Cleanup(func() { fstatatFn = real })
}

// TestD3MKDeleteRollbackNeverOverwritesConcurrentClaimant — deleteAnchored 的
// 三条拒绝回搬腿(fstat 证明失败 / dev 越界 / ino 换人)遇到窗口内并发占名:
// 新对象必须在位、旧对象必须保留 .naslo-del-<token> 名、结果必须是
// (true, err) 未决臂。
func TestD3MKDeleteRollbackNeverOverwritesConcurrentClaimant(t *testing.T) {
	const (
		pinned   = "pinned-object-never-silently-restored"
		claimant = "concurrent-claimant-never-unlinked"
	)
	for _, leg := range d3mkLegs {
		t.Run(leg.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, dir, "work/a.bin", pinned)
			root := openTestRoot(t, dir)
			ps, err := root.probe("work/a.bin")
			if err != nil || !ps.Present {
				t.Fatalf("probe source: %+v err=%v", ps, err)
			}
			token := "d3mk-del-1"
			tmp := deleteTempPrefix + token
			d3mkArmClaimant(t, dir, "work/a.bin", claimant, tmp, leg, root.pin.id.Dev)

			deleted, derr := root.deleteAnchored([]string{"work"}, "a.bin", token, ps.ID)
			if derr == nil {
				t.Fatalf("the refused delete leg returned no error")
			}
			if !deleted {
				t.Fatalf("the refused delete whose restore met the concurrent claimant must take the unresolved arm (deleted=true), got deleted=false err=%v", derr)
			}
			if got, rerr := os.ReadFile(filepath.Join(dir, "work", "a.bin")); rerr != nil || string(got) != claimant {
				t.Fatalf("the concurrent claimant at the base name was silently replaced: %q err=%v", got, rerr)
			}
			if got, rerr := os.ReadFile(filepath.Join(dir, "work", tmp)); rerr != nil || string(got) != pinned {
				t.Fatalf("the pinned object must stay preserved under the token temp name %s: %q err=%v", tmp, got, rerr)
			}
		})
	}
}

// TestD3MKMoveRollbackNeverOverwritesConcurrentClaimant — moveAnchored 的四条
// 回搬腿(前三条同 delete;第四条:证明通过、第二腿 rename 撞目的名 incumbent
// 拒绝)遇到窗口内并发占名:同一断言面。
func TestD3MKMoveRollbackNeverOverwritesConcurrentClaimant(t *testing.T) {
	const (
		pinned    = "pinned-object-never-silently-restored"
		claimant  = "concurrent-claimant-never-unlinked"
		incumbent = "destination-incumbent-never-touched"
	)
	legs := append([]d3mkLeg{}, d3mkLegs...)
	legs = append(legs, d3mkLeg{name: "destination-occupied"}) // proof passes; the second leg refuses
	for _, leg := range legs {
		t.Run(leg.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, dir, "work/a.bin", pinned)
			if err := os.Mkdir(filepath.Join(dir, "out"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, dir, "out/a.bin", incumbent) // the second leg's EEXIST
			root := openTestRoot(t, dir)
			ps, err := root.probe("work/a.bin")
			if err != nil || !ps.Present {
				t.Fatalf("probe source: %+v err=%v", ps, err)
			}
			token := "d3mk-mov-1"
			tmp := moveTempPrefix + token
			d3mkArmClaimant(t, dir, "work/a.bin", claimant, tmp, leg, root.pin.id.Dev)

			_, partial, merr := root.moveAnchoredFor("work/a.bin", "out/a.bin", token, ps.ID)
			if merr == nil {
				t.Fatalf("the refused move leg returned no error")
			}
			if !partial {
				t.Fatalf("the refused move whose restore met the concurrent claimant must take the unresolved arm (partial=true), got partial=false err=%v", merr)
			}
			if got, rerr := os.ReadFile(filepath.Join(dir, "work", "a.bin")); rerr != nil || string(got) != claimant {
				t.Fatalf("the concurrent claimant at the source name was silently replaced: %q err=%v", got, rerr)
			}
			if got, rerr := os.ReadFile(filepath.Join(dir, "work", tmp)); rerr != nil || string(got) != pinned {
				t.Fatalf("the pinned object must stay preserved under the token temp name %s: %q err=%v", tmp, got, rerr)
			}
			if leg.name == "destination-occupied" {
				if got, rerr := os.ReadFile(filepath.Join(dir, "out", "a.bin")); rerr != nil || string(got) != incumbent {
					t.Fatalf("the destination incumbent was disturbed: %q err=%v", got, rerr)
				}
			}
		})
	}
}
