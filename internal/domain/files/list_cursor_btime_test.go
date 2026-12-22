//go:build linux

package files

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestListDirCursorIdentityCarriesBtime 钉签发链的 btime 传递(naslo-6tbiy):
// ListDirOrdered 返回的 dirID 必须携带走链目录的 statx 诞生时间——ext4 同号
// 复用下,签发/校验两侧都 0 会让换入目录冒充签发代际(410 不发)。若本宿主
// 文件系统不交付 btime,先以 btimeOfFd 探测,typed skip(诚实缺席)。
func TestListDirCursorIdentityCarriesBtime(t *testing.T) {
	// NASLO_EXT4_PROBE:在指定(如容器内 loop-ext4)文件系统上跑精确链
	// 路,复现 runner 形状(naslo-6tbiy);未设 = 本地默认目录。
	dir := os.Getenv("NASLO_EXT4_PROBE")
	if dir == "" {
		dir = t.TempDir()
	}
	dir = filepath.Join(dir, "list-cursor-btime")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(dir, "probe")
	if err := os.Mkdir(probe, 0o700); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(probe, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := btimeOfFd(fd); !ok {
		_ = unix.Close(fd)
		t.Skip("host fs does not deliver statx btime — replacement observability unavailable here (typed skip)")
	}
	_ = unix.Close(fd)

	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := os.WriteFile(filepath.Join(dir, "sub", string(rune('a'+i))+".txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	page, dirID, err := root.ListDirOrdered("sub", "", 0, 100, ListSortName, ListSortAsc)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(page.Entries))
	}
	if dirID.BtimeNs == 0 {
		t.Fatal("ListDirOrdered returned a directory identity without btime — the cursor incarnation binding cannot observe replacement on this host")
	}
}
