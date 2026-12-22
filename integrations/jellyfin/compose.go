package jellyfin

// compose.go — 本集成的默认 compose 声明(策展数据,普通 Go 生成,不发明
// 编排语言)。宿主路径在安装/升级时由专用动词解析后传入(应用自有数据目
// 录 = 记录的 data_dir 布局,升级绝不改数据面布局);宿主发布端口不进
// compose 字节——compose 原生 ${JELLYFIN_PORT} 插值,值由动词写成同目录
// .env(6xx.3 注入裁决:声明不兜底默认端口,Install/Upgrade 必写 .env,
// 没有它 up 不成,注入始终被引擎可证)。
//
// 网络隔离(naslo-6xx.7,README §1/§11.3:最小隔离模型——每应用一个
// 显式声明的应用网络,服务只进它;容器间流量只发生在本网络内,跨应用
// 直达由节点 nftables 默认拒绝(internal/platform/appnet,rootless 引擎
// 的转发面在其 rootless netns 内)。缺省网络的"项目名巧合隔离"不是声明,
// 不采纳。对外无 LAN/公网发布面(架构 §7:后端业务端口不得向 LAN/公网
// 开放,用户 2026-10-06 裁决"选 C"):唯一发布绑定 127.0.0.1——那是 nasd
// 到后端的私有通路(nasd BaseURL 解析恒为 http://127.0.0.1:<port>,见
// cmd/nasd/media_wiring.go),LAN 客户端不可达,nasd 停止时官方数据入口
// (nasd 的应用专用 API)不可用且不存在直连回退,后端可继续运行、不做
// 容器生命周期联动。实证测试见本包 network_isolation_test.go)。
//
// 声明不含 privileged/host 网络/设备/socket(§7 权限姿态,见包注释);
// restart 取引擎缺省(no):生命周期由 NAS 启停面负责,引擎不自动拉起。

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

// MaxSharedFolderIDBytes bounds the shared-folder stable ID entering the
// container path segment(§5.5 媒体挂载;与 immich 先例同预算)。
const MaxSharedFolderIDBytes = 64

// sharedFolderIDRe pins the shared-folder ID shape entering a container
// path segment: URL-safe, no separators, no dots-only trickery。
var sharedFolderIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// MaxUserBytes bounds the declared container identity string.
const MaxUserBytes = 32

// userRe pins the container-identity grammar: numeric uid or uid:gid
// (docker 的名字解析走宿主用户库,策展声明只收数字身份——NAS 声明的
// 服务身份是 ID,不是宿主账户名)。
var userRe = regexp.MustCompile(`^[0-9]{1,5}(:[0-9]{1,5})?$`)

// ComposeNetwork 是应用网络的策展键(naslo-6xx.7 最小隔离模型)。引擎
// 按顶层 networks 键生成网络名 <project>_<键>(docker compose 5.0.2
// config 实测钉死),项目名属引擎命名空间,策展声明不预猜;服务级只进
// 这一张网。隔离实证见本包 network_isolation_test.go。
const ComposeNetwork = "app"

// ValidateUser pins the declared container-identity shape (安装/升级动词
// 的准入入口;策展声明以 ${JELLYFIN_USER:?} 承载,见包注释"权限姿态")。
func ValidateUser(u string) error {
	switch {
	case u == "":
		return errs.E(errs.CodeSchemaInvalid, "container user is required", "field", "user")
	case len(u) > MaxUserBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("container user exceeds the %d-byte budget", MaxUserBytes), "field", "user")
	case !userRe.MatchString(u):
		return errs.E(errs.CodeSchemaInvalid,
			"container user must be a numeric uid or uid:gid", "field", "user")
	}
	return nil
}

// Compose 渲染本集成的 compose 声明原文。dataDir 是应用自有数据目录
// (必填,config/cache 挂其下);media 是 §5.5 的媒体挂载声明集(可选,
// 空 = 不挂媒体面;每个被选择的 Shared Folder 一张只读绑定,容器内路径
// 由 MediaTarget 按 ID 纯派生——§5.5"Jellyfin 只看到稳定、受控的挂载
// 路径")。输出确定:同输入(含 media 的声明顺序无关,渲染前按 ID 排
// 序),同字节。
func Compose(dataDir string, media []MediaMount) (string, error) {
	if err := bindPathGrammar(dataDir); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("dataDir is outside the bind-path grammar: %v", err), "field", "dataDir")
	}
	seen := make(map[string]bool, len(media))
	for i, m := range media {
		if err := bindPathGrammar(m.HostPath); err != nil {
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("media[%d] HostPath is outside the bind-path grammar: %v", i, err), "field", "media")
		}
		switch {
		case m.SharedFolderID == "":
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("media[%d] SharedFolderID is required", i), "field", "media")
		case len(m.SharedFolderID) > MaxSharedFolderIDBytes:
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("media[%d] SharedFolderID exceeds the %d-byte budget", i, MaxSharedFolderIDBytes),
				"field", "media")
		case !sharedFolderIDRe.MatchString(m.SharedFolderID):
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("media[%d] SharedFolderID must match [A-Za-z0-9][A-Za-z0-9_-]*", i), "field", "media")
		case seen[m.SharedFolderID]:
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("media[%d] SharedFolderID %q is declared twice", i, m.SharedFolderID),
				"field", "media")
		}
		seen[m.SharedFolderID] = true
	}

	// 媒体挂载渲染前按 SharedFolderID 排序:同集合同字节,声明顺序不是
	// 事实(升级时重排声明不产生假漂移)。
	sorted := make([]MediaMount, len(media))
	copy(sorted, media)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].SharedFolderID < sorted[j].SharedFolderID })

	var b strings.Builder
	b.WriteString("services:\n")
	fmt.Fprintf(&b, "  %s:\n", ID)
	fmt.Fprintf(&b, "    image: %s\n", Image)
	// 容器身份是必需插值(:?):缺 .env 这条 up 必不成——NAS 无从删除/
	// 备份的 root 属主数据面不允许经由"忘带身份"复活(实机钉出,见包
	// 注释"权限姿态")。
	b.WriteString("    user: \"${JELLYFIN_USER:?JELLYFIN_USER is required}\"\n")
	// naslo-6xx.7:服务只进显式声明的应用网络(naslo-6xx.7 的最小隔离
	// 模型,见文件头与 ComposeNetwork)。
	b.WriteString("    networks:\n")
	fmt.Fprintf(&b, "      - %s\n", ComposeNetwork)
	fmt.Fprintf(&b, "    ports:\n")
	// naslo-6xx.7(用户 2026-10-06 裁决"选 C"):发布只绑 127.0.0.1——
	// 该面是 nasd→后端的私有通路,不是 LAN/公网入口;官方数据入口是
	// nasd 的应用专用 API,nasd 停止即入口不可用,无直连回退(声明不
	// 兜底 0.0.0.0:LAN 可直连后端 = 绕过 nasd 的回退形态,VM 四腿实测
	// 在场过,见本包 network_isolation_test.go 与票注日志路径)。
	fmt.Fprintf(&b, "      - \"127.0.0.1:${%s}:%d\"\n", EnvHostPort, ContainerHTTPPort)
	b.WriteString("    volumes:\n")
	for _, m := range Mappings() {
		host := ""
		switch m.Name {
		case "config":
			host = filepath.Join(dataDir, "config")
		case "cache":
			host = filepath.Join(dataDir, "cache")
		default:
			return "", errs.E(errs.CodeInternal, "jellyfin: unmapped curated storage mapping "+m.Name)
		}
		mode := ""
		if m.ReadOnly {
			mode = ":ro"
		}
		fmt.Fprintf(&b, "      - \"%s:%s%s\"\n", host, m.Target, mode)
	}
	// §5.5 媒体面:每个被选择的 Shared Folder 一张只读绑定,容器内路径
	// 是 MediaTarget 的纯派生(与库创建的 paths 参数同源,两侧不漂移)。
	for _, m := range sorted {
		fmt.Fprintf(&b, "      - \"%s:%s:ro\"\n", m.HostPath, MediaTarget(m.SharedFolderID))
	}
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
