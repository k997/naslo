package immich

// compose.go — 本集成的多服务 compose 声明(§6.2/§6.3;策展原文,普通
// Go 生成,不发明编排语言)。形状对上游 v3.2.4 docker-compose.yml 逐字
// 核对后按 Naslo 面裁剪:
//   - 服务集 server / machine-learning / redis / database,服务名与上游
//     一致(server 内建发现默认值指向它们,实机零额外 env 连通);
//   - 宿主发布端口与数据库口令不进 compose 字节——compose 原生 ${VAR}
//     插值,值由安装/升级动词写成同目录 .env(0600:口令是凭据);缺
//     .env 这条 up 必不成,注入始终被引擎可证;
//   - 上游的 env_file: .env 整文件注入改为显式 environment(只注 server
//     与 database 各自需要的变量,不把声明面变量泄进容器 env);
//   - 上游 ML 的 named volume(model-cache)改宿主绑定到应用自有数据
//     目录——DeleteData 的删除范围覆盖全部数据面,不留匿名卷;
//   - 上游的 restart: always 不采纳(生命周期由 NAS 启停面负责);
//   - /etc/localtime 宿主绑定不采纳(Naslo 时区面不经 compose 宿主
//     耦合表达);
//   - 上游各服务不声明 networks(落引擎缺省网络)改为 naslo-6xx.7 的
//     最小隔离模型:四服务全部显式进唯一应用网络(ComposeNetwork,
//     引擎网络名 <project>_app),容器间流量只发生在本网络内,跨应用
//     直达由节点 nftables 默认拒绝(internal/platform/appnet,rootless
//     引擎的转发面在其 rootless netns 内);对外无 LAN/公网发布面(架构
//     §7:后端业务端口不得向 LAN/公网开放,用户 2026-10-06 裁决"选 C"),
//     server 恰一条 127.0.0.1 绑定——nasd 到后端的私有通路(nasd
//     BaseURL 解析恒为 http://127.0.0.1:<port>,见 cmd/nasd/
//     photos_wiring.go),database/redis/ML 不出应用网络。nasd 停止时
//     官方数据入口(nasd 的应用专用 API)不可用且无直连回退,后端可
//     继续运行、不做容器生命周期联动。
//     实证测试见本包 network_isolation_test.go。
//
// 声明不含 privileged/host 网络/设备/socket(§7 权限姿态);External
// Library 恒 :ro。

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"naslo/internal/errs"
)

// MaxBindPathBytes caps a host path entering the compose bytes (与域的
// MaxPathBytes 同预算);bindPathGrammar 同时拒绝会破坏 YAML 双引号标量
// 或借换行注入新行的形状。
const MaxBindPathBytes = 4096

// MaxDBPasswordBytes bounds the database password. 上限是心量不是产品
// 承诺:进入 .env 与容器 env 的标量必须有界。
const (
	MinDBPasswordBytes = 16
	MaxDBPasswordBytes = 128
)

// MaxFolderIDBytes bounds the shared-folder stable ID entering the
// container path segment.
const MaxFolderIDBytes = 64

// dbPasswordRe pins the database-password charset: A-Za-z0-9 only. 这是
// 上游 .env 明示的文法,也正是"进入双引号 YAML 标量 + 容器 env"两个
// 注入面的并集(charset 即注入守卫,fail-closed 在策展渲染处拒绝)。
var dbPasswordRe = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// ComposeNetwork 是应用网络的策展键(naslo-6xx.7 最小隔离模型,四服务
// 共用一张)。引擎按顶层 networks 键生成网络名 <project>_<键>(docker
// compose 5.0.2 config 实测钉死),项目名属引擎命名空间,策展声明不预
// 猜;服务级只进这一张网。隔离实证见本包 network_isolation_test.go。
const ComposeNetwork = "app"

// folderIDRe pins the shared-folder ID shape entering a container path
// segment: URL-safe, no separators, no dots-only trickery.
var folderIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// ValidateFolderID pins the shared-folder stable ID grammar for every face
// that turns a FolderID into a container path segment. compose 声明面与
// 产品建库面(internal/integrations/immich PhotosCreateLibrary,naslo-6xx.33)
// 共用这一个词表(本正则 + MaxFolderIDBytes,不复制)——漏斗只有一个:
// 不合文法的 ID(含 "../x" 这类经 path.Join 清洗会落到挂载根之外的形状)
// 进不了任何挂载路径派生。
func ValidateFolderID(id string) error {
	switch {
	case id == "":
		return errs.E(errs.CodeSchemaInvalid, "shared folder id is required", "field", "folderId")
	case len(id) > MaxFolderIDBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("shared folder id exceeds the %d-byte budget", MaxFolderIDBytes),
			"field", "folderId")
	case !folderIDRe.MatchString(id):
		return errs.E(errs.CodeSchemaInvalid,
			"shared folder id must match [A-Za-z0-9][A-Za-z0-9_-]*", "field", "folderId")
	}
	return nil
}

// ValidateDBPassword pins the injected database-credential shape (安装/
// 升级动词的准入入口;策展声明以 ${IMMICH_DB_PASSWORD:?} 承载,见包
// 注释"权限姿态")。
func ValidateDBPassword(p string) error {
	switch {
	case p == "":
		return errs.E(errs.CodeSchemaInvalid, "database password is required", "field", "dbPassword")
	case len(p) < MinDBPasswordBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("database password is shorter than the %d-byte floor", MinDBPasswordBytes),
			"field", "dbPassword")
	case len(p) > MaxDBPasswordBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("database password exceeds the %d-byte budget", MaxDBPasswordBytes),
			"field", "dbPassword")
	case !dbPasswordRe.MatchString(p):
		return errs.E(errs.CodeSchemaInvalid,
			"database password must use A-Za-z0-9 only (the charset the upstream .env grammar declares)",
			"field", "dbPassword")
	}
	return nil
}

// Compose 渲染本集成的多服务 compose 声明原文。dataDir 是应用自有数据
// 目录(必填;data/database/model-cache 三张宿主面都落其下,§6.2);
// external 是用户选择的 External Library 只读挂载(§6.2.2;可选,空 =
// 整块缺席)。输出确定:同输入(含 external 的声明顺序无关),同字节。
func Compose(dataDir string, external []ExternalLibrary) (string, error) {
	if err := bindPathGrammar(dataDir); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("dataDir is outside the bind-path grammar: %v", err), "field", "dataDir")
	}
	seen := make(map[string]bool, len(external))
	for i, e := range external {
		if err := bindPathGrammar(e.HostDir); err != nil {
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("external[%d] HostDir is outside the bind-path grammar: %v", i, err), "field", "external")
		}
		switch {
		case e.FolderID == "":
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("external[%d] FolderID is required", i), "field", "external")
		case len(e.FolderID) > MaxFolderIDBytes:
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("external[%d] FolderID exceeds the %d-byte budget", i, MaxFolderIDBytes),
				"field", "external")
		case !folderIDRe.MatchString(e.FolderID):
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("external[%d] FolderID must match [A-Za-z0-9][A-Za-z0-9_-]*", i), "field", "external")
		case seen[e.FolderID]:
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("external[%d] FolderID %q is declared twice", i, e.FolderID), "field", "external")
		}
		seen[e.FolderID] = true
	}

	// External Library 渲染前按 FolderID 排序:同集合同字节,声明顺序
	// 不是事实。
	sorted := make([]ExternalLibrary, len(external))
	copy(sorted, external)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].FolderID < sorted[j].FolderID })

	var b strings.Builder
	b.WriteString("services:\n")

	fmt.Fprintf(&b, "  %s:\n", ServiceServer)
	fmt.Fprintf(&b, "    image: %s\n", Image)
	b.WriteString("    networks:\n")
	fmt.Fprintf(&b, "      - %s\n", ComposeNetwork)
	fmt.Fprintf(&b, "    ports:\n")
	// naslo-6xx.7(用户 2026-10-06 裁决"选 C"):发布只绑 127.0.0.1——
	// nasd→后端私有通路,不是 LAN/公网入口;官方数据入口是 nasd 的应用
	// 专用 API,nasd 停止即入口不可用,无直连回退(声明不兜底 0.0.0.0:
	// LAN 可直连后端 = 绕过 nasd 的回退形态,VM 四腿实测在场过)。
	fmt.Fprintf(&b, "      - \"127.0.0.1:${%s}:%d\"\n", EnvHostPort, ContainerHTTPPort)
	b.WriteString("    environment:\n")
	fmt.Fprintf(&b, "      DB_PASSWORD: \"${%s:?%s is required}\"\n", EnvDBPassword, EnvDBPassword)
	b.WriteString("    depends_on:\n")
	fmt.Fprintf(&b, "      - %s\n", ServiceRedis)
	fmt.Fprintf(&b, "      - %s\n", ServiceDatabase)
	b.WriteString("    volumes:\n")
	fmt.Fprintf(&b, "      - \"%s:/data\"\n", dataDir)
	for _, e := range sorted {
		fmt.Fprintf(&b, "      - \"%s:%s:ro\"\n", e.HostDir, ExternalTarget(e.FolderID))
	}

	fmt.Fprintf(&b, "  %s:\n", ServiceML)
	fmt.Fprintf(&b, "    image: %s\n", MLImage)
	b.WriteString("    networks:\n")
	fmt.Fprintf(&b, "      - %s\n", ComposeNetwork)
	b.WriteString("    volumes:\n")
	fmt.Fprintf(&b, "      - \"%s/model-cache:/cache\"\n", dataDir)

	fmt.Fprintf(&b, "  %s:\n", ServiceRedis)
	fmt.Fprintf(&b, "    image: %s\n", RedisImage)
	b.WriteString("    networks:\n")
	fmt.Fprintf(&b, "      - %s\n", ComposeNetwork)
	// 上游 v3.2.4 逐字的 redis 健康门(字符串形式 = CMD-SHELL;策展
	// 原文,实机观测见 apps 的 immich_vertical_test)。
	b.WriteString("    healthcheck:\n")
	b.WriteString("      test: redis-cli ping | grep -q PONG || exit 1\n")

	fmt.Fprintf(&b, "  %s:\n", ServiceDatabase)
	fmt.Fprintf(&b, "    image: %s\n", DatabaseImage)
	b.WriteString("    networks:\n")
	fmt.Fprintf(&b, "      - %s\n", ComposeNetwork)
	b.WriteString("    environment:\n")
	fmt.Fprintf(&b, "      POSTGRES_PASSWORD: \"${%s:?%s is required}\"\n", EnvDBPassword, EnvDBPassword)
	fmt.Fprintf(&b, "      POSTGRES_USER: %s\n", DatabaseUser)
	fmt.Fprintf(&b, "      POSTGRES_DB: %s\n", DatabaseName)
	b.WriteString("      POSTGRES_INITDB_ARGS: --data-checksums\n")
	b.WriteString("    shm_size: 128mb\n")
	b.WriteString("    volumes:\n")
	fmt.Fprintf(&b, "      - \"%s/database:/var/lib/postgresql/data\"\n", dataDir)
	// naslo-6xx.7:顶层声明唯一应用网络(引擎网络名 <project>_app;
	// 缺省 default 网络不出场)。
	b.WriteString("networks:\n")
	fmt.Fprintf(&b, "  %s: {}\n", ComposeNetwork)
	return b.String(), nil
}

// bindPathGrammar pins the host-path shape that may enter the compose
// bytes: absolute, bounded, and free of the characters that would break a
// YAML double-quoted scalar or smuggle a newline (fail-closed —— 路径形状
// 在策展渲染处拒绝,不靠 YAML 转义兜底)。
func bindPathGrammar(p string) error {
	switch {
	case p == "":
		return errors.New("path is empty")
	case strings.ContainsRune(p, 0):
		return errors.New("path contains NUL")
	case !filepath.IsAbs(p):
		return errors.New("path must be absolute")
	case len(p) > MaxBindPathBytes:
		return fmt.Errorf("path exceeds the %d-byte budget", MaxBindPathBytes)
	case strings.ContainsAny(p, `"\\`):
		return errors.New("path must not contain quote or backslash")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return fmt.Errorf("path contains control byte %q", r)
		}
	}
	return nil
}
