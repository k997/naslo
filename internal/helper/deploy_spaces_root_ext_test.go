package helper_test

// deploy_spaces_root_ext_test.go — 空间挂载根的部署自足链静态钉(naslo-
// bt4m)。外部测试包形态:钉的对象是 storage.DefaultSpacesMountRoot(领域
// 产品词形)与部署字面量的同值,而 helper 的包内测试不得 import storage
// (storage 依赖 helper,包内测试引它会成环)——本包同时引两侧做同值钉。
//
// 钉面:① install.sh 以与 DefaultSpacesMountRoot 逐字同值的字面量预建
// /srv/spaces 并赋服务用户属主(部署自足层——根缺席时 mountpoint.ensure
// 腿 MOUNTPOINT_PARENT_ABSENT typed 拒绝,不代建根);② 三族 init 的
// helper 单元 -mount-root 携带同一根——它是 mount.remove 围栏与
// mountpoint.ensure 白名单的同一部署事实(围栏根缺席 = ensure 动作不注
// 册,诚实缺席,链上恒 ACTION_UNKNOWN typed 拒)。模板拼写漂移在单测层
// 即红,不等 VM。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
)

func readDeploy(t *testing.T, rel ...string) string {
	t.Helper()
	path := filepath.Join(append([]string{"..", ".."}, rel...)...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func requireLine(t *testing.T, what, content string, substrs ...string) {
	t.Helper()
	for _, line := range strings.Split(content, "\n") {
		ok := true
		for _, s := range substrs {
			if !strings.Contains(line, s) {
				ok = false
				break
			}
		}
		if ok {
			return
		}
	}
	t.Fatalf("%s: no line carries all of %v — the deployment must name the spaces mount root its chains and fences use", what, substrs)
}

func TestDeployCarriesSpacesMountRoot(t *testing.T) {
	root := storage.DefaultSpacesMountRoot
	script := readDeploy(t, "scripts", "install.sh")
	requireLine(t, "scripts/install.sh spaces mount root declaration", script,
		"SPACES_MOUNT_ROOT="+root,
	)
	requireLine(t, "scripts/install.sh spaces mount root creation", script,
		"install -d -m 0755", "$SPACES_MOUNT_ROOT",
	)
	if !strings.Contains(script, "0755 $NASLO_USER:$NASLO_USER") {
		t.Fatalf("scripts/install.sh: spaces mount root ownership is not observed as 0755 $NASLO_USER:$NASLO_USER after creation (写后必观察)")
	}
	requireLine(t, "scripts/systemd/nas-helper.service ExecStart", readDeploy(t, "scripts", "systemd", "nas-helper.service"),
		"ExecStart=", "-mount-root "+root,
	)
	requireLine(t, "scripts/runit/nas-helper/run exec", readDeploy(t, "scripts", "runit", "nas-helper", "run"),
		"exec ", "-mount-root "+root,
	)
	requireLine(t, "scripts/openrc/conf.d/nas-helper nas_helper_args", readDeploy(t, "scripts", "openrc", "conf.d", "nas-helper"),
		"nas_helper_args=", "-mount-root "+root,
	)
}
