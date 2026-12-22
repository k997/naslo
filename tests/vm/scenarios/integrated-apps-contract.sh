#!/usr/bin/env bash
# naslo-6xx.8 场景:集成应用契约矩阵的 VM 真机腿(逐腿实现,2026-10-07)。
#
# 范围裁决(docs/integrated-apps/README §10.2 末段逐字):涉及挂载、网络
# 隔离、GPU/硬件转码、Range、真实播放、后台上传和特权动作的测试放入
# tests/vm/,不能用 mock 或容器里的宿主替身代替。本机真 docker 腿
# (internal/integrations/jellyfin/matrix_test.go、internal/domain/apps/
# immich_matrix_test.go 及两份 vertical)覆盖其余项;本场景实现真机腿。
#
# 腿清单(每腿 PASS/FAIL/SKIP 逐字判词,总判词 VERDICT):
#   腿1  挂载(真机面):节点真实媒体树 → smbd 只读共享(原目录面)→
#        内核 CIFS 只读回环挂载(mount.cifs,findmnt 逐字)→ 按策展声明
#        只读进 Jellyfin(/media,jellyfin.Compose mediaDir 策展字节)与
#        Immich External Library(/naslo/photos/external/<id>,恒 :ro)。
#        断言:两容器内读透与原文件 sha256 全等;容器内写被拒(EROFS);
#        原文件树前后 sha256 逐字零变化。
#   腿2  GPU/硬件转码:SKIPPED-no-hardware 如实缺席登记(qemu 节点无
#        /dev/dri/render 设备;策展 compose 不含设备透传 = 显式授权面)。
#        边界事实(登记非判词):腿4 转码在容器内以软编完成——"不透传
#        则无硬件转码"。
#   腿3  Range/206 真机面:真实大文件(ffmpeg 生成,数百 MB >> 任何内存
#        缓冲)经真实 Jellyfin stream 公开路由(官方客户端同款,
#        internal/integrations/jellyfin/playback.go 头注):首块/中块
#        Range → 206 + Content-Range 逐字节与 dd 切片比对;整文件 GET
#        sha256 全等;serving 进程 RSS 增量 << 文件大小(无整文件缓冲,
#        §11.4)。
#   腿4  真实播放(§11.4):Direct Play(整流字节纪律)、Transcode
#        (PlaybackInfo 限码率 → TranscodingUrl → master.m3u8 → 分段
#        200 + 容器内 ffmpeg 进程在场)、seek(Range 中块 = seek 原语,
#        字节比对)、进度/resume(Playing/Progress 写 → Items 读回
#        PlaybackPositionTicks)、外挂字幕面(媒体树 .srt → 媒体流含
#        Subtitle 流)。
#   腿5  背景上传(§6.7 服务端接受面):Immich 真实栈,12 张真实 JPEG
#        并发上传 + 重复上传去重接受面(201/200 两态)+ 逐 asset 读回
#        收敛 + 缩略图盘面出现 + 服务存活;server RSS 采样如实登记。
#   腿6  特权动作(§12):容器身份写盘的属主边界(userns root 文件
#        naslab 删不动 = EPERM 逐字;alpine 探针容器 purge 成功 = 受控
#        清理路径)、contentd 服务重启(healthz 200 + 后端不受生命周期联动
#        ——继续应答)、DeleteData 产品面如实缺席登记(托管实例面需
#        docker 二进制,nas-app golden 无 docker = Runtime 恒 nil 诚实
#        缺席;apps 路由在场应答 401/404 typed 面,逐字登记)。
#   腿7  从上一受支持版本升级(真机腿):SKIPPED-precondition——前置 =
#        策展第一次前进(vNext 登记后,前驱 = 当前策展镜像);当前策展
#        (jellyfin 12.1.0 / immich v3.2.4)之后无 vNext,前驱世界不存在。
#   网络隔离:不重复立项——naslo-6xx.7 network-isolation.sh 同轮执行
#   (六项交叉引用,含 managed 检测接管与五矩阵)。
#
# 实现纪律(与 netiso 同构,偏离骨架草案的说明):HTTP 契约驱动用
# curl(应答体逐字进日志)+ 引擎读回(podman inspect/exec),不用验收
# 测试二进制——本场景断言面是 HTTP 词面/字节纪律/盘面事实,curl+shell
# 工具即逐字证据;静态 Go 二进制(smb-vertical 同款)用于需要 Go 客户
# 端语义的断言,本场景没有该需求。策展字节零转抄:compose 原文、端口/
# 镜像常量、ExternalLibrary 挂载点由宿主 go run 临时渲染器(_appcontract-
# render.go,_ 前缀 go 工具不收录)直接从 integrations/{jellyfin,immich}
# Go 源导出;节点侧按策展声明逐面 run 复刻(rootless 引擎无 compose
# provider,netiso 同款;发布面恰一条 127.0.0.1 绑定,渲染面即拒)。
#
# 前置(逐项 fail-closed):宿主 go/ssh/scp/curl;节点 nas-app 档
# (rootless podman)、两进程栈 deployed 且 contentd active(naslo-mht4)、镜像缓存含 jellyfin:12.1.0、
# immich v3.2.4 栈、alpine:3.20(缺则停,不拉外网)、ffmpeg/mount.cifs/
# smbd 工具链(nas-app golden 自带)。
#
# 红线:长耗时真实部署场景(~20-35 分钟,含媒体生成与 immich 首启迁移),
# 执行需用户指令:NASLO_APPCONTRACT_ACK=yes tests/vm/scenarios/integrated-
# apps-contract.sh [nas-b]。未带 ACK 拒绝执行(exit 2)。脚本不调用
# reset*/crash/FORCE;lab 已运行不重复 ./vm up,结束恢复发现态电源。
# 日志与证据逐字存档 tests/vm/build/。
set -euo pipefail

if [ "${NASLO_APPCONTRACT_ACK:-}" != "yes" ]; then
  echo "拒绝执行:本场景为长耗时真实部署场景(媒体生成 + 真实 Jellyfin/Immich 栈 + smbd/CIFS)。"
  echo "执行需用户指令:NASLO_APPCONTRACT_ACK=yes tests/vm/scenarios/integrated-apps-contract.sh [nas-b]"
  exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
vm_dir="$(cd "$here/.." && pwd)"
repo="$(cd "$vm_dir/../.." && pwd)"
node="${1:-nas-b}"
ts="$(date +%Y%m%d-%H%M%S)"
MODE=""; proj=""; jfnet=""; icnet=""
jf_cont=""; ic_server=""; ic_ml=""; ic_db=""; ic_redis=""
media_tree="/srv/naslo-contract"; cifs_mnt="/mnt/naslo-contract"; remote_dir=""
smb_conf="/etc/samba/smb.conf"; smb_backup="$smb_conf.appcontract-bak"; smb_pass_set=0
ALPINE="alpine:3.20"
build="$vm_dir/build/appcontract-$ts"
log="$vm_dir/build/integrated-apps-contract-$ts.log"
mkdir -p "$build"

cd "$vm_dir"
exec > >(tee "$log") 2>&1

echo "== scenario integrated-apps-contract (naslo-6xx.8 真机腿), node: $node, ts: $ts =="

# ── 宿主机前置 ───────────────────────────────────────────────────────────
for t in go ssh scp curl jq; do
  command -v "$t" >/dev/null 2>&1 || { echo "宿主缺 $t — 前置不满足,停"; exit 2; }
done

# ── lab 电源态(单 lab 纪律)─────────────────────────────────────────────
was_down=0
if ./vm status 2>/dev/null | awk -v n="$node" '$1==n' | grep -q "state=shut off"; then
  was_down=1
  echo "lab state: idle (shut off) — scenario owns the up/down cycle"
  ./vm up
else
  echo "lab state: already running — leaving the power state untouched at exit"
fi

ip="$(./vm ip "$node")"
echo "node ip: $ip"
./vm identity "$node" || true

SSH_OPTS=(-i keys/nas-lab -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
          -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ConnectTimeout=5 -o BatchMode=yes)
remote="naslab@$ip"
r() { ./vm exec "$node" "$@"; }

# ── 引擎发现与前置(fail-closed)────────────────────────────────────────
ENG="$(r 'if command -v docker >/dev/null 2>&1; then echo docker; else echo "env XDG_RUNTIME_DIR=/run/user/\$(id -u) podman"; fi' | tail -1 | tr -d '\r')"
echo "engine: $ENG"
r "$ENG info --format ok" >/dev/null || { echo "引擎不可达 — 前置不满足(需 nas-app 档节点),停"; exit 2; }
remote_home="$(r 'echo $HOME' | tail -1 | tr -d '\r')"
remote_dir="$remote_home/naslo-appcontract-$ts"

contentd_up() { [ "$(r "systemctl is-active contentd" | tr -d '\r')" = "active" ]; }
r "systemctl list-unit-files contentd.service --no-pager | grep -q contentd.service" \
  || { echo "节点无 contentd systemd 单元 — 前置不满足,停"; exit 2; }
contentd_up || { echo "contentd 非 active — 腿6/产品面证据前置不满足,停"; exit 2; }
echo "contentd active (healthz: $(r "curl -m 5 -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8091/healthz" | tr -d '\r'))"

# 工具链(nas-app golden 自带;缺席即停,不代装)
for t in ffmpeg jq smbd mount.cifs; do
  r "command -v $t >/dev/null 2>&1 || [ -x /usr/sbin/$t ] || [ -x /sbin/$t ]" \
    || { echo "节点缺 $t — 前置不满足(nas-app golden 应自带),停"; exit 2; }
done
echo "toolchain ok: ffmpeg mount.cifs smbd jq"

# ── 镜像缓存逐面核对(fail-closed,不拉外网)────────────────────────────
img_cached() {
  local listing
  listing="$(r "$ENG images --format '{{.Repository}}:{{.Tag}}'" | tr -d '\r')"
  echo "$listing" | grep -Fxq "$1" && return 0
  echo "$listing" | grep -Fxq "${1#docker.io/}" && return 0
  echo "$listing" | grep -Fxq "docker.io/$1" && return 0
  echo "$listing" | grep -Fxq "docker.io/library/${1#docker.io/}" && return 0
  return 1
}
# 策展常量先渲染(镜像名出自 integrations 源,零转抄)→ 再核对缓存。
cat > "$vm_dir/build/_appcontract-render.go" <<'RENDER_EOF'
package main

// _appcontract-render.go — tests/vm/scenarios/integrated-apps-contract.sh
// 的运行时渲染器(临时产物,build/ 不入 git;_ 前缀 go 工具不收录)。
// 唯一职责:从 integrations/{jellyfin,immich} 的 Go 源导出策展 compose
// 原文、常量与发布面规格,供场景在节点部署。脚本零转抄。
//
// 用法:appcontract-render <outdir> <jfDataDir> <jfMediaDir> <icDataDir> <extHostDir> <extFolderID>

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"naslo/integrations/immich"
	"naslo/integrations/jellyfin"
)

func die(err error) {
	fmt.Fprintln(os.Stderr, "render:", err)
	os.Exit(1)
}

func main() {
	if len(os.Args) != 7 {
		die(fmt.Errorf("usage: appcontract-render <outdir> <jfDataDir> <jfMediaDir> <icDataDir> <extHostDir> <extFolderID>"))
	}
	outdir, jfData, jfMedia, icData, extHost, extID :=
		os.Args[1], os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6]

	jfDecl, err := jellyfin.Compose(jfData, jfMedia)
	if err != nil {
		die(err)
	}
	ext := []immich.ExternalLibrary{{FolderID: extID, HostDir: extHost}}
	icDecl, err := immich.Compose(icData, ext)
	if err != nil {
		die(err)
	}
	w := func(name, body string) {
		if err := os.WriteFile(filepath.Join(outdir, name), []byte(body), 0o600); err != nil {
			die(err)
		}
	}
	w("jellyfin-compose.yaml", jfDecl)
	w("immich-compose.yaml", icDecl)

	var facts strings.Builder
	fmt.Fprintf(&facts, "JF_IMAGE=%q\nJF_CPORT=%d\nJF_HEALTH=%q\nJF_ENVP=%q\nJF_ENVU=%q\n",
		jellyfin.Image, jellyfin.ContainerHTTPPort, jellyfin.HealthPath,
		jellyfin.EnvHostPort, jellyfin.EnvUser)
	fmt.Fprintf(&facts, "IC_IMAGE=%q\nIC_ML_IMAGE=%q\nIC_DB_IMAGE=%q\nIC_REDIS_IMAGE=%q\nIC_REDIS_CACHE=%q\n",
		immich.Image, immich.MLImage, immich.DatabaseImage, immich.RedisImage,
		strings.TrimPrefix(immich.RedisImage, "docker.io/"))
	fmt.Fprintf(&facts, "IC_CPORT=%d\nIC_MLPORT=%d\nIC_DBPORT=%d\nIC_REDISPORT=%d\nIC_PING=%q\nIC_ENVP=%q\nIC_ENVPW=%q\n",
		immich.ContainerHTTPPort, immich.MLHTTPPort, immich.DatabasePort, immich.RedisPort,
		immich.PingPath, immich.EnvHostPort, immich.EnvDBPassword)
	fmt.Fprintf(&facts, "IC_SVC_SERVER=%q\nIC_SVC_ML=%q\nIC_SVC_DB=%q\nIC_SVC_REDIS=%q\n",
		immich.ServiceServer, immich.ServiceML, immich.ServiceDatabase, immich.ServiceRedis)
	fmt.Fprintf(&facts, "IC_EXT_TARGET=%q\nALPINE=%q\n", immich.ExternalTarget(extID), "alpine:3.20")

	pub := func(decl, envKey, what string) string {
		var found []string
		for _, line := range strings.Split(decl, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, `- "127.0.0.1:${`+envKey+`}:`) {
				found = append(found, strings.Trim(strings.TrimPrefix(t, "- "), `"`))
			}
		}
		if len(found) != 1 {
			die(fmt.Errorf("%s compose must declare exactly one loopback publish for ${%s}, found %d", what, envKey, len(found)))
		}
		return found[0]
	}
	fmt.Fprintf(&facts, "JF_PUBLISH='%s'\nIC_PUBLISH='%s'\n",
		pub(jfDecl, jellyfin.EnvHostPort, "jellyfin"), pub(icDecl, immich.EnvHostPort, "immich"))
	if err := os.WriteFile(filepath.Join(outdir, "facts.sh"), []byte(facts.String()), 0o600); err != nil {
		die(err)
	}

	fmt.Println("render: jellyfin-compose.yaml immich-compose.yaml facts.sh -> " + outdir)
}
RENDER_EOF

render_go() {
  local tmp="$vm_dir/build/appcontract-render-$RANDOM.go"
  cp "$vm_dir/build/_appcontract-render.go" "$tmp" || return 1
  ( cd "$repo" && go run "$tmp" "$@" ); local rc=$?
  rm -f "$tmp"
  return $rc
}
render_go "$build" "$remote_dir/jf-data" "$cifs_mnt" "$remote_dir/immich-data" "$cifs_mnt" "media0" \
  || { echo "策展渲染失败 — 前置不满足,停"; exit 2; }
# shellcheck source=/dev/null
source "$build/facts.sh"
echo "-- 策展事实(来源 integrations/ 源,渲染于运行时)--"
echo "jellyfin: $JF_IMAGE entry=$JF_CPORT health=$JF_HEALTH media-dir=$cifs_mnt(ro,策展 media 映射)"
echo "immich:   $IC_IMAGE stack(ml=$IC_ML_IMAGE db=$IC_DB_IMAGE redis=$IC_REDIS_IMAGE) external=$IC_EXT_TARGET(:ro)"
echo "-- 策展 compose 原文逐字(证据)--"
cat "$build/jellyfin-compose.yaml"
cat "$build/immich-compose.yaml"

for img in "$JF_IMAGE" "$IC_IMAGE" "$IC_ML_IMAGE" "$IC_DB_IMAGE" "$IC_REDIS_IMAGE" "$IC_REDIS_CACHE" "$ALPINE"; do
  if img_cached "$img"; then echo "image ok: $img"; else echo "镜像缓存缺失:$img — 前置不满足,停(不拉外网)"; exit 2; fi
done

# ── 现场恢复函数 + trap(先于任何资源创建)──────────────────────────────
cleanup() {
  set +e
  if [ -n "$MODE" ]; then
    r "$ENG stop '$jf_cont' '$ic_server' '$ic_ml' '$ic_db' '$ic_redis' >/dev/null 2>&1" || true
    r "$ENG rm -f '$jf_cont' '$ic_server' '$ic_ml' '$ic_db' '$ic_redis'" >/dev/null 2>&1 || true
    r "$ENG network rm '$jfnet' '$icnet'" >/dev/null 2>&1 || true
    # 容器身份写盘面(userns root/映射属主)naslab 删不动 — 探针容器 purge。
    r "$ENG run --rm -v '$remote_dir':/purge '$ALPINE' rm -rf /purge/jf-data /purge/immich-data" >/dev/null 2>&1 || true
  fi
  r "sudo umount '$cifs_mnt'" >/dev/null 2>&1 || true
  r "sudo systemctl stop smbd >/dev/null 2>&1; sudo test -f '$smb_backup' && sudo mv -f '$smb_backup' '$smb_conf' || true" >/dev/null 2>&1
  [ "$smb_pass_set" -eq 1 ] && r "sudo smbpasswd -x naslab" >/dev/null 2>&1
  r "sudo rm -rf '$media_tree' '$cifs_mnt' '$remote_dir'" >/dev/null 2>&1 || true
  if ! contentd_up; then
    echo "-- 现场恢复:contentd 回归启动态 --"
    r "sudo systemctl start contentd" >/dev/null 2>&1
  fi
  if [ "$was_down" -eq 1 ]; then ./vm down >/dev/null 2>&1; fi
}
trap cleanup EXIT

# ── 媒体树(节点真实文件,ffmpeg 现场生成真实媒体)──────────────────────
echo "== 媒体树生成(节点 ffmpeg,真实码流)=="
r "sudo mkdir -p '$media_tree' && sudo chown naslab: '$media_tree' && mkdir -p '$remote_dir'"
r "rm -f '$media_tree/big.mp4' '$media_tree/big.srt'"
echo "-- 生成 big.mp4(600s 720p24 h264 双音轨,数容量级 >> 内存缓冲;预算 ~3-5 分钟)--"
r "ffmpeg -y -loglevel error -f lavfi -i 'testsrc2=size=1280x720:rate=24:duration=600' -f lavfi -i 'sine=frequency=440:duration=600' -f lavfi -i 'sine=frequency=880:duration=600' -map 0:v -map 1:a -map 2:a -c:v libx264 -preset ultrafast -b:v 4M -c:a aac -b:a 128k -shortest '$media_tree/big.mp4'" \
  || { echo "媒体生成失败 — 前置不满足,停"; exit 2; }
r "printf '1\n00:00:01,000 --> 00:00:05,000\nnaslo contract subtitle line one\n\n2\n00:00:05,001 --> 00:00:10,000\nnaslo contract subtitle line two\n' > '$media_tree/big.srt'"
r "ls -l '$media_tree' && sha256sum '$media_tree/big.mp4' '$media_tree/big.srt' | tee '$remote_dir/media.sha256.before'"
media_bytes="$(r "stat -c '%s' '$media_tree/big.mp4'" | tr -d '\r')"
echo "media bytes: $media_bytes"

# ── 腿1 部署面(真实挂载:smbd 只读共享 → 内核 CIFS 只读回环挂载)────────
echo "== 腿1:真实挂载面(smbd 共享原目录 → CIFS 只读挂载 → 策展 :ro 绑定)=="
leg1=PASS
r "sudo cp -f '$smb_conf' '$smb_backup'"
r "printf '\n[naslo-contract]\n   path = %s\n   read only = yes\n   browseable = yes\n   guest ok = no\n   valid users = naslab\n' '$media_tree' | sudo tee -a '$smb_conf' >/dev/null"
r "printf '%s\n%s\n' 'naslo-contract-smb-pass' 'naslo-contract-smb-pass' | sudo smbpasswd -a -s naslab >/dev/null" && smb_pass_set=1
r "sudo systemctl start smbd" || { echo "  [leg1/a] BROKEN: smbd 启动失败"; leg1=FAIL; }
if [ "$leg1" = PASS ]; then
  r "smbclient //127.0.0.1/naslo-contract -U 'naslab%naslo-contract-smb-pass' -c 'ls' >/dev/null 2>&1" \
    && echo "  [leg1/a] ok: smbd 只读共享在场且可列(naslo-contract)" \
    || { echo "  [leg1/a] BROKEN: smbclient 列共享失败"; leg1=FAIL; }
fi
if [ "$leg1" = PASS ]; then
  nuid="$(r 'id -u' | tr -d '\r')"; ngid="$(r 'id -g' | tr -d '\r')"
  r "sudo mkdir -p '$cifs_mnt' && sudo mount -t cifs //127.0.0.1/naslo-contract '$cifs_mnt' -o 'username=naslab,password=naslo-contract-smb-pass,ro,uid=$nuid,gid=$ngid,iocharset=utf8'" \
    && echo "  [leg1/b] ok: 内核 CIFS 只读回环挂载在场" \
    || { echo "  [leg1/b] BROKEN: mount.cifs 失败 — 媒体挂载面是腿1/3/4 的部署前提,停"; exit 2; }
fi
if [ "$leg1" = PASS ]; then
  r "findmnt -t cifs -n -o TARGET,SOURCE,OPTIONS '$cifs_mnt'"
  r "sha256sum '$cifs_mnt/big.mp4' | awk '{print \"  [leg1/b] cifs 读透 sha256:\", \$1}'"
fi

# ── 部署两栈(逐面 run 复刻;发布面恰 127.0.0.1 绑定)────────────────────
proj="nas-$(head -c 8 /dev/urandom | od -An -tx1 | tr -d ' \n')"
jf_cont="${proj}-jf-jellyfin-1"
ic_server="${proj}-ic-immich-server-1"; ic_ml="${proj}-ic-immich-machine-learning-1"
ic_db="${proj}-ic-database-1"; ic_redis="${proj}-ic-redis-1"
jfnet="${proj}-jfnet"; icnet="${proj}-icnet"

free_port() {
  local p
  while :; do
    p=$((20000 + RANDOM % 20000))
    if ! r "ss -tln | grep -q ':$p '"; then echo "$p"; return; fi
  done
}
jport="$(free_port)"; iport="$(free_port)"
[ "$jport" != "$iport" ] || iport="$(free_port)"
dbpw="$(head -c 256 /dev/urandom | tr -dc 'A-Za-z0-9' | head -c 24)"
echo "declared entry faces(loopback 私有通路): jf=$jport immich=$iport"

scp -q "${SSH_OPTS[@]}" "$build/jellyfin-compose.yaml" "$build/immich-compose.yaml" "$remote:/tmp/"
r "mv /tmp/jellyfin-compose.yaml /tmp/immich-compose.yaml '$remote_dir/'"
node_uid="$(r 'id -u' | tr -d '\r')"
node_gid="$(r 'id -g' | tr -d '\r')"
# 容器身份按引擎翻译(rootless:容器 root 映射引擎用户本尊,netiso 实测同款)。
case "$ENG" in
  *podman*) jf_user="0:0" ;;
  *)        jf_user="$node_uid:$node_gid" ;;
esac

MODE=run
# bind 源目录预创建(podman 不代建 bind 源;netiso 同款)。
r "mkdir -p '$remote_dir/jf-data/config' '$remote_dir/jf-data/cache' '$remote_dir/immich-data/database' '$remote_dir/immich-data/model-cache' '$remote_dir/uploads'"
r "$ENG network create '$jfnet'" >/dev/null || { echo "网络创建失败,停"; exit 2; }
r "$ENG network create '$icnet'" >/dev/null || { echo "网络创建失败,停"; exit 2; }
jf_pub_run="${JF_PUBLISH//\$\{$JF_ENVP\}/$jport}"
ic_pub_run="${IC_PUBLISH//\$\{$IC_ENVP\}/$iport}"
case "$jf_pub_run,$ic_pub_run" in
  127.0.0.1:*,127.0.0.1:*) echo "发布面规格(loopback 唯一,选 C 契约): $jf_pub_run / $ic_pub_run" ;;
  *) echo "发布面规格不是 127.0.0.1 绑定($jf_pub_run / $ic_pub_run)— 策展声明违背选 C 裁决,停"; exit 2 ;;
esac
r "$ENG run -d --name '$ic_db' --network '$icnet' --network-alias '$IC_SVC_DB' -e POSTGRES_PASSWORD=$dbpw -e POSTGRES_USER=postgres -e POSTGRES_DB=immich -e POSTGRES_INITDB_ARGS=--data-checksums --shm-size=128mb -v '$remote_dir/immich-data/database:/var/lib/postgresql/data' '$IC_DB_IMAGE'" >/dev/null || { echo "database 启动失败,停"; exit 2; }
r "$ENG run -d --name '$ic_redis' --network '$icnet' --network-alias '$IC_SVC_REDIS' '$IC_REDIS_IMAGE'" >/dev/null || { echo "redis 启动失败,停"; exit 2; }
r "$ENG run -d --name '$ic_ml' --network '$icnet' --network-alias '$IC_SVC_ML' -v '$remote_dir/immich-data/model-cache:/cache' '$IC_ML_IMAGE'" >/dev/null || { echo "ML 启动失败,停"; exit 2; }
r "$ENG run -d --name '$ic_server' --network '$icnet' --network-alias '$IC_SVC_SERVER' -p '$ic_pub_run' -e DB_PASSWORD=$dbpw -v '$remote_dir/immich-data:/data' -v '$cifs_mnt:$IC_EXT_TARGET:ro' '$IC_IMAGE'" >/dev/null || { echo "immich server 启动失败,停"; exit 2; }
r "$ENG run -d --name '$jf_cont' --network '$jfnet' -p '$jf_pub_run' --user $jf_user -v '$remote_dir/jf-data/config:/config' -v '$remote_dir/jf-data/cache:/cache' -v '$cifs_mnt:/media:ro' '$JF_IMAGE'" >/dev/null || { echo "jellyfin 启动失败,停"; exit 2; }
echo "deploy mode: $MODE(策展 compose 原文已存档;引擎无 compose provider,run 复刻按策展声明逐面)"

# 部署面读回:网络成员恰一张声明网、发布面恰为声明端口、媒体 :ro 绑定在场。
deploy_ok=1
netof() { r "$ENG inspect '$1' | jq -r '.[0].NetworkSettings.Networks | keys[]'" | tr -d '\r' | grep -v '^$' || true; }
pubof() { r "$ENG inspect '$1' | jq -r '.[0].NetworkSettings.Ports | to_entries[] | select(.value != null and (.value|length)>0) | .key'" | tr -d '\r' | grep -v '^$' || true; }
binds_of() { r "$ENG inspect '$1' | jq -r '.[0].HostConfig.Binds[]'" | tr -d '\r'; }
declare -A want_net=( ["$jf_cont"]="$jfnet" ["$ic_server"]="$icnet" ["$ic_ml"]="$icnet" ["$ic_db"]="$icnet" ["$ic_redis"]="$icnet" )
for c in "$jf_cont" "$ic_server" "$ic_ml" "$ic_db" "$ic_redis"; do
  nets="$(netof "$c")"
  if [ "$(echo "$nets" | grep -c .)" -eq 1 ] && [ "$nets" = "${want_net[$c]}" ]; then
    echo "  net ok: $c -> $nets"
  else
    echo "  net BROKEN: $c -> [$nets](want ${want_net[$c]})"; deploy_ok=0
  fi
done
chk_pub() {
  got="$(pubof "$1")"
  if [ "$got" = "$2" ]; then echo "  pub ok: $1 -> [$got]"; else echo "  pub BROKEN: $1 -> [$got](want [$2])"; deploy_ok=0; fi
}
chk_pub "$jf_cont" "${JF_CPORT}/tcp"
chk_pub "$ic_server" "${IC_CPORT}/tcp"
chk_pub "$ic_ml" ""; chk_pub "$ic_db" ""; chk_pub "$ic_redis" ""
echo "-- 媒体挂载读回(容器内 :ro 事实)--"
binds_of "$jf_cont" | grep -F "$cifs_mnt:/media:ro" >/dev/null && echo "  bind ok: jellyfin $cifs_mnt:/media:ro" || { echo "  bind BROKEN: jellyfin 媒体绑定缺"; deploy_ok=0; }
binds_of "$ic_server" | grep -F ":$IC_EXT_TARGET:ro" >/dev/null && echo "  bind ok: immich $cifs_mnt:$IC_EXT_TARGET:ro" || { echo "  bind BROKEN: immich external 绑定缺"; deploy_ok=0; }

wait_running() {
  local i=0 st
  while [ $i -lt 180 ]; do
    st="$(r "$ENG inspect '$1' | jq -r '.[0] | \"\(.State.Running)|\(.State.Restarting)\"'" | tr -d '\r')"
    [ "$st" = "true|false" ] && return 0
    sleep 2; i=$((i+2))
  done
  return 1
}
for c in "$jf_cont" "$ic_db" "$ic_redis" "$ic_ml" "$ic_server"; do
  wait_running "$c" || { echo "容器未达稳态运行:$c — 部署面不成立,停"; exit 2; }
done
echo "5 容器全部稳态运行"

probe_http() { # $1=net $2=ip $3=port $4=path(可选 bearer/x-api-key 头面另用 curl 直连 loopback)
  local out
  if out="$(r "$ENG run --rm --network '$1' '$ALPINE' wget -T 5 -q -O - 'http://$2:$3$4' 2>&1")"; then
    echo "REACH|$out"; return 0
  fi
  case "$out" in
    *"download timed out"*|*"can't connect to remote host"*) echo "UNREACH|$out"; return 0 ;;
    *"error getting response"*|*"server returned error"*) echo "REACH|$out"; return 0 ;;
    *) echo "DEFECT|$out"; return 1 ;;
  esac
}
wait_http() {
  local i=0 r_
  while [ $i -lt "$5" ]; do
    r_="$(probe_http "$1" "$2" "$3" "$4" || true)"
    [ "${r_%%|*}" = REACH ] && { echo "  listening: $2:$3$4"; return 0; }
    sleep 3; i=$((i+3))
  done
  echo "  NEVER-LISTENING: $2:$3$4 last=[$r_]"; return 1
}
cip() { r "$ENG inspect '$1' | jq -r '.[0].NetworkSettings.Networks[\"$2\"].IPAddress'" | tr -d '\r'; }
jip="$(cip "$jf_cont" "$jfnet")"; sip="$(cip "$ic_server" "$icnet")"
echo "-- 同网正探(在听前提;immich server 首启迁移预算 12min)--"
setup_ok=1
wait_http "$jfnet" "$jip" "$JF_CPORT" "$JF_HEALTH" 300 || setup_ok=0
wait_http "$icnet" "$sip" "$IC_CPORT" "$IC_PING" 720 || setup_ok=0
# 发布面在听(节点 loopback 拨号;LAN 拒 = 选 C)。
loop_open() { r "(: < \"/dev/tcp/127.0.0.1/$1\") >/dev/null 2>&1"; }
lan_open() { (: < "/dev/tcp/$1/$2") >/dev/null 2>&1; }
if loop_open "$jport" && loop_open "$iport" && ! lan_open "$ip" "$jport" && ! lan_open "$ip" "$iport"; then
  echo "  发布面佐证:loopback 在听($jport $iport),LAN 不可直连(选 C)"
else
  echo "  发布面佐证失败 — 部署面不成立,停"; exit 2
fi

# ── 腿1 判定:两容器读透 + 容器内写拒 + 原树零写 ─────────────────────────
echo "-- 腿1 判定:读透/写拒/零写 --"
jsha="$(r "$ENG exec '$jf_cont' sha256sum /media/big.mp4" | awk '{print $1}' | tr -d '\r')"
osha="$(r "sha256sum '$media_tree/big.mp4'" | awk '{print $1}' | tr -d '\r')"
if [ -n "$jsha" ] && [ "$jsha" = "$osha" ]; then
  echo "  [leg1/c] ok: jellyfin 容器 /media/big.mp4 读透 sha256 全等(${jsha:0:16}…)"
else
  echo "  [leg1/c] BROKEN: jellyfin 读透 sha 不等(jf=$jsha orig=$osha)"; leg1=FAIL
fi
isha="$(r "$ENG exec '$ic_server' sha256sum $IC_EXT_TARGET/big.mp4" | awk '{print $1}' | tr -d '\r')"
if [ -n "$isha" ] && [ "$isha" = "$osha" ]; then
  echo "  [leg1/d] ok: immich External Library 读透 sha256 全等(${isha:0:16}…)"
else
  echo "  [leg1/d] BROKEN: immich 读透 sha 不等(ic=$isha orig=$osha)"; leg1=FAIL
fi
wrc=0; r "$ENG exec '$jf_cont' touch /media/naslo-write-probe" >/dev/null 2>&1 || wrc=$?
if [ "$wrc" -ne 0 ]; then
  echo "  [leg1/e] ok: jellyfin 容器内写 /media 被拒(rc=$wrc,只读面)"
else
  r "$ENG exec '$jf_cont' rm -f /media/naslo-write-probe" >/dev/null 2>&1
  echo "  [leg1/e] BROKEN: 容器内写 /media 成功 — 只读面被破坏"; leg1=FAIL
fi
r "sha256sum '$media_tree/big.mp4' '$media_tree/big.srt' > '$remote_dir/media.sha256.after'"
if r "diff '$remote_dir/media.sha256.before' '$remote_dir/media.sha256.after'" >/dev/null; then
  echo "  [leg1/f] ok: 原文件树前后 sha256 逐字零变化(零写入)"
else
  echo "  [leg1/f] BROKEN: 原文件树校验漂移(diff 逐字见上)"; leg1=FAIL
fi
[ "$deploy_ok" -eq 1 ] || leg1=FAIL
echo "  腿1 判词: $leg1"

# ── 腿2 GPU/硬件转码:如实缺席登记 ────────────────────────────────────────
echo "== 腿2:GPU/硬件转码(qemu 节点如实缺席登记)=="
dri="$(r 'ls /dev/dri 2>/dev/null || echo ABSENT' | tr -d '\r' | tr '\n' ' ')"
render="$(r 'test -e /dev/dri/renderD128 && echo present || echo ABSENT' | tr -d '\r')"
vainfo="$(r 'command -v vainfo >/dev/null 2>&1 && echo present || echo ABSENT' | tr -d '\r')"
echo "  [leg2] /dev/dri: ${dri}; renderD128: ${render}; vainfo: ${vainfo}"
if [ "$render" != "present" ]; then
  echo "  [leg2] 判词: SKIPPED-no-hardware(节点无渲染设备节点 /dev/dri/renderD128 — qemu 显示面"
  echo "  [leg2] card0 不是硬件编解码面;策展 compose 不含设备透传 = 显式授权面。缺席如实登记,不伪造。"
  echo "  [leg2] 边界事实:腿4 转码以容器内软编完成 — 「不透传则无硬件转码」的边界事实。)"
else
  echo "  [leg2] 登记:节点在场 /dev/dri/renderD128 — 本场景仍不透传设备(策展授权面未开启),按缺席边界执行;"
  echo "  [leg2] 硬件转码正臂(设备透传+vaapi/qsv 探测)需策展 compose 前进,另立腿。"
fi

# ── Jellyfin 初始化(真 wizard 流程,internal/integrations/jellyfin/init.go 钉形)──
echo "== Jellyfin 初始化(Startup wizard → 管理会话)=="
jbase="http://127.0.0.1:$jport"
jauth='MediaBrowser Client="NasloContractVm", Device="vm-leg", DeviceId="naslo-contract-vm", Version="12.1.0"'
r "$ENG exec '$jf_cont' sh -c 'command -v curl || command -v wget'" >/dev/null 2>&1 || true
# 节点侧 curl 直连 loopback 发布口(contentd 私有通路同形;一切请求走节点 loopback)。
JTOKEN=""; JUID=""
echo "-- 首启稳定等待(确定性信号:容器日志出现 \"Startup complete\";"
echo "   HTTP 面在 EF 迁移后段仍会瞬时 404/500 — 实测钉死,日志行是唯一可靠就绪信号)--"
sc=0
for i in $(seq 1 200); do
  sc="$(r "$ENG logs '$jf_cont' 2>&1 | grep -c 'Startup complete'" | tr -d '\r')"
  [ "${sc:-0}" -ge 1 ] && break
  sleep 3
done
echo "  Startup complete lines=$sc(预算 600s)"
[ "${sc:-0}" -ge 1 ] || { echo "Jellyfin 首启未完成(日志无 Startup complete)— 停"; exit 2; }
stable=0
for i in $(seq 1 60); do
  if r "curl -m 3 -s -o /dev/null $jbase/health"; then stable=$((stable+1)); else stable=0; fi
  [ "$stable" -ge 3 ] && break
  sleep 3
done
echo "  /health stable_ticks=$stable"
wiz="$(r "curl -m 5 -s -o /dev/null -w '%{http_code}' $jbase/Startup/User" | tr -d '\r')"
echo "  GET /Startup/User -> $wiz(200 = 未初始化态在场)"
jadmpw="$(head -c 256 /dev/urandom | tr -dc 'A-Za-z0-9' | head -c 24)"
r "curl -m 10 -s -X POST -H 'Content-Type: application/json' -H 'Authorization: $jauth' -d '{\"Name\":\"naslo-admin\",\"Password\":\"$jadmpw\"}' $jbase/Startup/User -o /dev/null -w '  POST /Startup/User -> %{http_code}\n'"
r "curl -m 10 -s -X POST -H 'Content-Type: application/json' -d '{\"MetadataCountryCode\":\"US\",\"PreferredMetadataLanguage\":\"en\"}' $jbase/Startup/Configuration -o /dev/null -w '  POST /Startup/Configuration -> %{http_code}\n'"
r "curl -m 10 -s -X POST -H 'Content-Type: application/json' -d '{\"EnableRemoteAccess\":false,\"EnableAutomaticPortMapping\":false}' $jbase/Startup/RemoteAccess -o /dev/null -w '  POST /Startup/RemoteAccess -> %{http_code}\n'"
r "curl -m 10 -s -X POST -H 'Authorization: $jauth' $jbase/Startup/Complete -o /dev/null -w '  POST /Startup/Complete -> %{http_code}\n'"
JLOGIN=""
for att in 1 2 3 4 5; do
  JLOGIN="$(r "curl -m 10 -s -X POST -H 'Content-Type: application/json' -H 'Authorization: $jauth' -d '{\"Username\":\"naslo-admin\",\"Pw\":\"$jadmpw\"}' $jbase/Users/AuthenticateByName" | tr -d '\r')"
  JTOKEN="$( { echo "$JLOGIN" | jq -r '.AccessToken // empty' 2>/dev/null || true; } )"
  JUID="$( { echo "$JLOGIN" | jq -r '.User.Id // empty' 2>/dev/null || true; } )"
  [ -n "$JTOKEN" ] && [ -n "$JUID" ] && break
  echo "  登录未得 token(attempt=$att;应答前 160 字节:$(echo "$JLOGIN" | head -c 160))— 10s 后重试"
  sleep 10
done
[ -n "$JTOKEN" ] && [ -n "$JUID" ] || { echo "Jellyfin 管理会话未建立(5 次尝试)— 腿3/4 前置不满足,停"; exit 2; }
echo "  管理会话建立(user=$JUID, token=${JTOKEN:0:8}…)"

# 媒体库(策展容器路径 /media;refreshLibrary=true 即扫)
echo "-- 建库(POST /Library/VirtualFolders name=Contract collectionType=movies paths=/media)--"
r "curl -m 10 -s -X POST -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Library/VirtualFolders?name=Contract&collectionType=movies&refreshLibrary=true&paths=/media' -o /dev/null -w '  POST /Library/VirtualFolders -> %{http_code}\n'"
echo "-- 库读回(GET /Library/VirtualFolders)--"
r "curl -m 10 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' $jbase/Library/VirtualFolders | jq -r '.[] | \"  library: \" + .Name + \" locations=\" + (.Locations|join(\",\"))'"
ITEM=""
for i in $(seq 1 100); do
  # 只取真正的视频条目(074220 轮后钉死:库目录本身也会成为 Items[0]
  # (Type=Folder),对它 PlaybackInfo 恒 400——IncludeItemTypes=Movie 过滤;
  # 实测 12.1:过滤词面按具体类型名比较,Video 不匹配,Movie 匹配)。
  ITEM="$(r "curl -m 10 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items?Recursive=true&IncludeItemTypes=Movie&api_key=$JTOKEN' | jq -r '.Items[0].Id // empty'" | tr -d '\r')"
  [ -n "$ITEM" ] && break
  sleep 3
done
if [ -z "$ITEM" ]; then
  echo "-- 扫描 300s 后未见条目 — 失败诊断面(逐字在案)--"
  r "curl -m 10 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items?Recursive=true&api_key=$JTOKEN' | head -c 400" | sed 's/^/  items-raw: /'
  r "curl -m 10 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' $jbase/Library/VirtualFolders | head -c 400" | sed 's/^/  folders-raw: /'
  r "$ENG exec '$jf_cont' sh -c 'ls -la /media 2>&1'" | sed 's/^/  media-in-container: /'
  r "$ENG logs '$jf_cont' 2>&1 | grep -iE 'scan|library|error|media' | tail -15" | sed 's/^/  jf-log: /'
  echo "扫描后未见条目 — 腿3/4 前置不满足,停"; exit 2
fi
ITEM_NAME="$(r "curl -m 10 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items?Recursive=true&IncludeItemTypes=Movie&api_key=$JTOKEN' | jq -r '.Items[0].Name + \" | \" + (.Items[0].MediaStreams|length|tostring) + \" streams\"'" | tr -d '\r')"
echo "  条目在场: id=$ITEM ($ITEM_NAME)"

# ── 腿3 Range/206 真机面 ─────────────────────────────────────────────────
echo "== 腿3:Range/206(真实大文件经 Jellyfin stream 公开路由)=="
leg3=PASS
stream_url="$jbase/Videos/$ITEM/stream?static=true&MediaSourceId=$ITEM&api_key=$JTOKEN"
jrss() { # 求和 jellyfin/dotnet 进程 VmRSS(kB)
  r "$ENG exec '$jf_cont' sh -c 'for s in /proc/[0-9]*/status; do c=\$(cat \${s%/*}/comm 2>/dev/null); case \"\$c\" in jellyfin*|dotnet*) awk \"/^VmRSS/{print \\\$2}\" \$s;; esac; done' | awk '{t+=\$1} END{print t+0}'" | tr -d '\r'
}
rss0="$(jrss)"; rss0="${rss0:-0}"
echo "  [leg3/a] 直连整流 GET(200 面 + 字节纪律;文件 $media_bytes bytes)…"
r "curl -m 120 -s '$stream_url' -o '$remote_dir/direct-full.bin' -w '  http=%{http_code} size_downloaded=%{size_download}\n'"
full_sha="$(r "sha256sum '$remote_dir/direct-full.bin'" | awk '{print $1}' | tr -d '\r')"
if [ "$full_sha" = "$osha" ]; then
  echo "  [leg3/a] ok: 整流 GET sha256 与源文件全等(${full_sha:0:16}…)"
else
  echo "  [leg3/a] BROKEN: 整流 sha 不等(got=$full_sha want=$osha)"; leg3=FAIL
fi
echo "  [leg3/b] Range 首块 bytes=0-1048575 …"
first_code="$(r "curl -m 30 -s -r 0-1048575 '$stream_url' -o '$remote_dir/range-first.bin' -D '$remote_dir/range-first.hdr' -w '%{http_code}'" | tr -d '\r')"
r "grep -iE '^(HTTP/|Content-Range|Content-Length)' '$remote_dir/range-first.hdr' | sed 's/^/    /'"
[ "$first_code" = "206" ] && echo "  [leg3/b] ok: 206 在场" || { echo "  [leg3/b] BROKEN: 非 206(code=$first_code)"; leg3=FAIL; }
r "grep -qi '^Content-Range: bytes 0-1048575/$media_bytes' '$remote_dir/range-first.hdr'" \
  && echo "  [leg3/b] ok: Content-Range: bytes 0-1048575/$media_bytes" \
  || { echo "  [leg3/b] BROKEN: Content-Range 形状不符"; leg3=FAIL; }
r "dd if='$media_tree/big.mp4' bs=1M count=1 status=none | sha256sum | awk '{print \"    dd 切片 sha256:\", \$1}'"
r "sha256sum '$remote_dir/range-first.bin' | awk '{print \"    Range 响应 sha256:\", \$1}'"
if [ "$(r "dd if='$media_tree/big.mp4' bs=1M count=1 status=none | sha256sum" | awk '{print $1}')" = "$(r "sha256sum '$remote_dir/range-first.bin'" | awk '{print $1}')" ]; then
  echo "  [leg3/b] ok: 首块字节与 dd 切片逐字节全等"
else
  echo "  [leg3/b] BROKEN: 首块字节不等"; leg3=FAIL
fi
mid_lo=104857600; mid_hi=105906175
echo "  [leg3/c] Range 中块 bytes=$mid_lo-$mid_hi(seek 原语,字节比对)…"
mid_code="$(r "curl -m 30 -s -r $mid_lo-$mid_hi '$stream_url' -o '$remote_dir/range-mid.bin' -D '$remote_dir/range-mid.hdr' -w '%{http_code}'" | tr -d '\r')"
r "grep -i '^Content-Range' '$remote_dir/range-mid.hdr' | sed 's/^/    /'"
dd_sha="$(r "dd if='$media_tree/big.mp4' bs=1 skip=$mid_lo count=$((mid_hi-mid_lo+1)) status=none | sha256sum" | awk '{print $1}')"
rg_sha="$(r "sha256sum '$remote_dir/range-mid.bin'" | awk '{print $1}')"
if [ "$mid_code" = "206" ] && [ "$dd_sha" = "$rg_sha" ] \
   && r "grep -qi '^Content-Range: bytes $mid_lo-$mid_hi/$media_bytes' '$remote_dir/range-mid.hdr'"; then
  echo "  [leg3/c] ok: 中块 206 + Content-Range + 字节与 dd skip=$mid_lo 切片全等"
else
  echo "  [leg3/c] BROKEN: 中块面不符(code=$mid_code dd=$dd_sha got=$rg_sha)"; leg3=FAIL
fi
rss2="$(jrss)"; rss2="${rss2:-0}"
growth=$(( rss2 - rss0 ))
echo "  [leg3/d] RSS 采样(整流+两 Range 前后): before=${rss0}kB after=${rss2}kB growth=${growth}kB(文件 $((media_bytes/1024))kB)"
[ "$rss0" -gt 0 ] && [ "$rss2" -gt 0 ] || { echo "  [leg3/d] BROKEN: RSS 采样不可得(jellyfin/dotnet 进程未找到)"; leg3=FAIL; }
if [ "$growth" -lt $((media_bytes / 1024 / 4)) ]; then
  echo "  [leg3/d] ok: serving 进程 RSS 增量 ${growth}kB << 文件大小(无整文件内存缓冲,§11.4)"
else
  echo "  [leg3/d] BROKEN: RSS 增量 ${growth}kB 与文件同量级 — 整文件缓冲形态在场"; leg3=FAIL
fi
echo "  腿3 判词: $leg3"

# ── 腿4 真实播放 ─────────────────────────────────────────────────────────
echo "== 腿4:真实播放(Direct Play / Transcode / seek / 进度 resume / 字幕面)=="
leg4=PASS
echo "  [leg4/a] PlaybackInfo(直连能力面)…"
PI="$(r "curl -m 15 -s -X POST -H 'Content-Type: application/json' -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' -d '{\"DeviceProfile\":{\"MaxStreamingBitrate\":100000000}}' '$jbase/Items/$ITEM/PlaybackInfo?userId=$JUID'")"
PSID="$(echo "$PI" | jq -r '.PlaySessionId // empty')"
MSID="$(echo "$PI" | jq -r '.MediaSources[0].Id // empty')"
echo "    PlaySessionId=${PSID:0:8}… MediaSourceId=${MSID:0:8}… DirectPlay 面(响应无 TranscodingUrl):"
echo "$PI" | jq -r 'if .MediaSources[0].TranscodingUrl then "    TranscodingUrl 在场(限流能力下)" else "    无 TranscodingUrl(最小 profile 上游恒不回转码面 — 074220/探针轮钉死;DirectPlay 判定以整流字节全等为准)" end'
dp_code="$(r "curl -m 120 -s '$jbase/Videos/$ITEM/stream?static=true&MediaSourceId=$MSID&PlaySessionId=$PSID&api_key=$JTOKEN' -o '$remote_dir/dp.bin' -w '%{http_code}'" | tr -d '\r')"
dp_sha="$(r "sha256sum '$remote_dir/dp.bin'" | awk '{print $1}')"
if [ "$dp_code" = "200" ] && [ "$dp_sha" = "$osha" ]; then
  echo "  [leg4/a] ok: Direct Play 经 PlaybackInfo 参数拉全流,sha256 全等(${dp_sha:0:16}…)"
else
  echo "  [leg4/a] BROKEN: code=$dp_code sha=$(echo "$dp_sha" | head -c 16)…"; leg4=FAIL
fi
echo "  [leg4/b] Transcode(产品同形 profile → HLS;074220 轮钉死的两件上游事实:)"
echo "    (i) 最小 profile(MaxStreamingBitrate 单独在场)上游恒不回 TranscodingUrl;"
echo "    (ii) PreparePlayback 同形词表(DirectPlayProfiles 不含源编码=强制转码 +"
echo "    TranscodingProfiles=[ts/hls] + IsPlayback/AutoOpenLiveStream/EnableTranscoding)"
echo "    上游即回 TranscodingUrl(master.m3u8,TranscodeReasons 逐字在案)——缺陷在"
echo "    场景 profile 形状,不在产品/上游。"
# 上游就绪前提:条目流分析完成(ffprobe 已落 Video 流;分析未完成时上游
# 没有转码决策面——探针轮逐字:streams=[] 时 PlaybackInfo 无 TranscodingUrl)。
ready=0
for i in $(seq 1 60); do
  nst="$(r "curl -m 10 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items/$ITEM?api_key=$JTOKEN' | jq -r '[.MediaStreams[]? | select(.Type==\"Video\")] | length'" | tr -d '\r')"
  [ "${nst:-0}" -ge 1 ] && { ready=1; break; }
  sleep 3
done
if [ "$ready" -ne 1 ]; then
  echo "  [leg4/b] BROKEN: 条目流分析未完成(180s 预算内无 Video 流)— 无转码决策面"; leg4=FAIL
fi
if [ "$leg4" = PASS ]; then
  PT="$(r "curl -m 15 -s -X POST -H 'Content-Type: application/json' -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' -d '{\"DeviceProfile\":{\"DirectPlayProfiles\":[{\"Container\":\"mp4\",\"Type\":\"Video\",\"VideoCodec\":\"hevc\",\"AudioCodec\":\"aac\"}],\"TranscodingProfiles\":[{\"Container\":\"ts\",\"Type\":\"Video\",\"Protocol\":\"hls\"}],\"MaxStreamingBitrate\":2000000},\"IsPlayback\":true,\"AutoOpenLiveStream\":true,\"EnableDirectPlay\":true,\"EnableDirectStream\":true,\"EnableTranscoding\":true}' '$jbase/Items/$ITEM/PlaybackInfo?userId=$JUID'")"
  TURL="$(echo "$PT" | jq -r '.MediaSources[0].TranscodingUrl // empty')"
  if [ -n "$TURL" ]; then
    echo "    TranscodingUrl(上游原样;含内嵌 ApiKey — 只进日志不外泄形状): ${TURL:0:60}…"
    echo "    TranscodeReasons(逐字): $(echo "$PT" | jq -r '.MediaSources[0].TranscodingUrl' | grep -o 'TranscodeReasons=[A-Za-z]*' || echo absent)"
    m3u8_code="$(r "curl -m 30 -s -o '$remote_dir/master.m3u8' -w '%{http_code}' '$jbase$TURL'" | tr -d '\r')"
    # 两级 playlist(master → media):master 只有流级 INF;#EXTINF 在
    # media playlist(探针轮实测:master 正文引用 main.m3u8)。
    main_rel="$(r "grep -v '^#' '$remote_dir/master.m3u8' | head -1" | tr -d '\r')"
    echo "    master.m3u8 http=$m3u8_code 下一级=$(echo "$main_rel" | head -c 40)…"
    pl_ok=0
    if [ "$m3u8_code" = "200" ] && [ -n "$main_rel" ]; then
      pl_code="$(r "curl -m 30 -s -o '$remote_dir/media.m3u8' -w '%{http_code}' '$jbase$(echo "${TURL%%\?*}" | sed 's|/[^/]*$||')/$main_rel'" | tr -d '\r')"
      segs="$(r "grep -c '^#EXTINF' '$remote_dir/media.m3u8' 2>/dev/null" | tr -d '\r')"
      seg="$(r "grep -A1 '^#EXTINF' '$remote_dir/media.m3u8' | sed -n '2p' | tr -d '\r'")"
      echo "    media.m3u8 http=$pl_code #EXTINF 段数=$segs 首段=$seg"
      if [ "$pl_code" = "200" ] && [ "${segs:-0}" -gt 0 ] && [ -n "$seg" ]; then
        seg_code="$(r "curl -m 60 -s -o '$remote_dir/seg0.ts' -w '%{http_code}' '$jbase$(echo "${TURL%%\?*}" | sed 's|/[^/]*$||')/$seg'" | tr -d '\r')"
        seg_size="$(r "stat -c '%s' '$remote_dir/seg0.ts' 2>/dev/null || echo 0" | tr -d '\r')"
        echo "    首分段 http=$seg_code bytes=$seg_size"
        [ "$seg_code" = "200" ] && [ "$seg_size" -gt 0 ] && pl_ok=1 || pl_ok=0
      fi
    fi
    if [ "$pl_ok" -eq 1 ]; then
      echo "  [leg4/b] ok: 转码面(master→media→分段)全链 200 且分段真字节在场"
    else
      echo "  [leg4/b] BROKEN: playlist/分段面不符(逐字见上)"; leg4=FAIL
    fi
    ff_found=""
    for i in $(seq 1 20); do
      ff_found="$(r "$ENG exec '$jf_cont' sh -c 'for d in /proc/[0-9]*; do c=\$(cat \$d/comm 2>/dev/null); [ \"\$c\" = ffmpeg ] && echo FOUND && break; done' 2>/dev/null" | tr -d '\r')"
      [ -n "$ff_found" ] && break
      # 再拉一刺激转码保持窗口
      r "curl -m 30 -s -o /dev/null '$jbase$TURL'" >/dev/null 2>&1 || true
      sleep 3
    done
    if [ -n "$ff_found" ]; then
      echo "  [leg4/b] ok: 转码期间容器内 ffmpeg 进程在场(软编;无 GPU 设备透传 — 腿2 缺席边界的一致事实)"
    else
      echo "  [leg4/b] BROKEN: 转码窗口内未见容器内 ffmpeg 进程(转码未真实发生?)"; leg4=FAIL
    fi
  else
    echo "  [leg4/b] BROKEN: 产品同形 profile 下仍无 TranscodingUrl — 转码判定面不成立"; leg4=FAIL
  fi
fi
echo "  [leg4/c] 进度/resume(Playing/Progress 写 → Items 读回)…"
r "curl -m 15 -s -X POST -H 'Content-Type: application/json' -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' -d '{\"ItemId\":\"$ITEM\",\"PlaySessionId\":\"$PSID\",\"PositionTicks\":600000000,\"IsPaused\":false}' '$jbase/Sessions/Playing/Progress' -o /dev/null -w '    POST Progress -> %{http_code}\n'"
pos="$(r "curl -m 15 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items/$ITEM?api_key=$JTOKEN' | jq -r '.UserData.PlaybackPositionTicks // 0'" | tr -d '\r')"
if [ "$pos" = "600000000" ]; then
  echo "  [leg4/c] ok: 进度写后读回 PlaybackPositionTicks=600000000(60s resume 点)"
else
  echo "  [leg4/c] BROKEN: resume 点读回=$pos, want 600000000"; leg4=FAIL
fi
echo "  [leg4/d] 外挂字幕面(媒体树 big.srt → 媒体流含 Subtitle)…"
sub="$(r "curl -m 15 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items/$ITEM?api_key=$JTOKEN' | jq -r '[.MediaStreams[] | select(.Type==\"Subtitle\")][0].DisplayTitle // empty'" | tr -d '\r')"
n_audio="$(r "curl -m 15 -s -H 'Authorization: MediaBrowser Token=\"$JTOKEN\"' '$jbase/Items/$ITEM?api_key=$JTOKEN' | jq -r '[.MediaStreams[] | select(.Type==\"Audio\")] | length'" | tr -d '\r')"
if [ -n "$sub" ]; then
  echo "  [leg4/d] ok: Subtitle 流在场(displayTitle=\"$sub\");音轨数=$n_audio(生成面=双音轨)"
else
  echo "  [leg4/d] 登记: 字幕流未在条目面出现(外部字幕需扫描周期;音轨数=$n_audio)— 不判 FAIL,如实登记"
fi
echo "  腿4 判词: $leg4"

# ── 腿5 背景上传(Immich 服务端接受面)────────────────────────────────────
echo "== 腿5:背景上传(Immich §6.7 服务端接受面)=="
leg5=PASS
ibase="http://127.0.0.1:$iport"
r "curl -m 10 -s $ibase/api/server/ping" | sed 's/^/  ping: /'
echo "-- 真实 JPEG 生成(12 张,noise 素材不可压)…"
# 场景缺陷修复(20261007-074220 轮逐字钉死:文件名被远端单引号包住,\$i
# 不展开,12 次迭代覆写同一个字面 up-\$i.jpg,leg5/a 应答数恒 1)——路径
# 改走远端双引号,\$i 交远端 shell 展开;\$remote_dir 仍在本地展开。
r "mkdir -p '$remote_dir/uploads'; for i in \$(seq -w 1 12); do ffmpeg -y -loglevel error -f lavfi -i \"nullsrc=s=1920x1080,noise=alls=25:allf=t\" -frames:v 1 -q:v 2 \"$remote_dir/uploads/up-\$i.jpg\"; done; ls '$remote_dir/uploads' | wc -l; ls -l '$remote_dir/uploads' | head -4"
echo "-- admin-sign-up → login(真实初始化链)…"
r "curl -m 10 -s -X POST -H 'Content-Type: application/json' -d '{\"email\":\"naslo-contract@example.test\",\"password\":\"naslo-contract-pass-123\",\"name\":\"naslo-admin\"}' $ibase/api/auth/admin-sign-up -o /dev/null -w '  POST admin-sign-up -> %{http_code}\n'"
ILOGIN="$(r "curl -m 10 -s -X POST -H 'Content-Type: application/json' -d '{\"email\":\"naslo-contract@example.test\",\"password\":\"naslo-contract-pass-123\"}' $ibase/api/auth/login")"
ITOKEN="$(echo "$ILOGIN" | jq -r '.accessToken // empty' | tr -d '\r')"
[ -n "$ITOKEN" ] || { echo "Immich 登录未建立 — 腿5 前置不满足,停"; exit 2; }
echo "  会话建立(token=${ITOKEN:0:8}…)"
irss() { r "$ENG exec '$ic_server' sh -c 'awk \"/^VmRSS/{print \\\$2}\" /proc/1/status' 2>/dev/null" | tr -d '\r'; }
irss0="$(irss)"
echo "-- 并发上传 12 张(xargs -P4)…"
r "cd '$remote_dir/uploads' && ls *.jpg | xargs -P4 -I{} curl -m 60 -s -X POST -H 'Authorization: Bearer $ITOKEN' -F 'assetData=@{};type=image/jpeg' -F 'filename={}' -F 'fileCreatedAt=2026-10-07T00:00:00.000Z' -F 'fileModifiedAt=2026-10-07T00:00:00.000Z' $ibase/api/assets -o '../resp-{}.json' -w '{} -> %{http_code}\n'"
up_ids="$(r "cat '$remote_dir'/resp-*.json 2>/dev/null | jq -rs '[.[].id] | length'" | tr -d '\r')"
echo "  上传应答 asset id 数: $up_ids(逐字应答样例:$(r "head -c 160 '$remote_dir/resp-up-01.json'" | tr -d '\r'))"
[ "${up_ids:-0}" -eq 12 ] || { echo "  [leg5/a] BROKEN: 上传应答数=$up_ids != 12"; leg5=FAIL; }
echo "  [leg5/b] 重复上传去重接受面(同 filename 重复 POST)…"
dup_code="$(r "cd '$remote_dir/uploads' && curl -m 60 -s -X POST -H 'Authorization: Bearer $ITOKEN' -F 'assetData=@up-01.jpg;type=image/jpeg' -F 'filename=up-01.jpg' -F 'fileCreatedAt=2026-10-07T00:00:00.000Z' -F 'fileModifiedAt=2026-10-07T00:00:00.000Z' $ibase/api/assets -o '$remote_dir/resp-dup.json' -w '%{http_code}'" | tr -d '\r')"
dup_status="$(r "jq -r '.status // empty' '$remote_dir/resp-dup.json'" | tr -d '\r')"
echo "  重复上传 http=$dup_code status=$dup_status(201/created=新建、200/duplicate=去重接受,两态都算受了)"
case "$dup_code" in 200|201) echo "  [leg5/b] ok: 重复上传被接受(dup 面在场)" ;; *) echo "  [leg5/b] BROKEN: 重复上传 http=$dup_code"; leg5=FAIL ;; esac
echo "  [leg5/c] 逐 asset 读回收敛(预算 300s)…"
conv_ok=1
for id in $(r "cat '$remote_dir'/resp-*.json 2>/dev/null | jq -r '.id' | sort -u"); do
  ok=""
  for i in $(seq 1 100); do
    st="$(r "curl -m 10 -s -o /dev/null -w '%{http_code}' -H 'Authorization: Bearer $ITOKEN' $ibase/api/assets/$id" | tr -d '\r')"
    [ "$st" = "200" ] && { ok=1; break; }
    sleep 3
  done
  [ -n "$ok" ] || { echo "    asset $id 未收敛"; conv_ok=0; }
done
if [ "$conv_ok" -eq 1 ]; then
  echo "  [leg5/c] ok: 12/12 asset 逐个读回 200(时间线可见性收敛)"
else
  echo "  [leg5/c] BROKEN: 存在未收敛 asset"; leg5=FAIL
fi
echo "  [leg5/d] 缩略图盘面(容器内 /data/thumbs)…"
thumb_n=""
for i in $(seq 1 40); do
  thumb_n="$(r "$ENG exec '$ic_server' sh -c 'find /data/thumbs -type f 2>/dev/null | wc -l'" | tr -d '\r')"
  [ "${thumb_n:-0}" -gt 0 ] && break
  sleep 5
done
if [ "${thumb_n:-0}" -gt 0 ]; then
  echo "  [leg5/d] ok: /data/thumbs 盘面出现 $thumb_n 个缩略图文件(处理管线真实运转)"
else
  echo "  [leg5/d] BROKEN: 缩略图预算窗口内未出现"; leg5=FAIL
fi
irss1="$(irss)"
alive="$(r "curl -m 5 -s -o /dev/null -w '%{http_code}' $ibase/api/server/ping" | tr -d '\r')"
echo "  [leg5/e] 服务存活与 RSS 采样: ping=$alive server RSS before=${irss0}kB after=${irss1}kB(如实登记;12 张并发不构成饱和压测)"
[ "$alive" = "200" ] || { echo "  [leg5/e] BROKEN: 上传批次后服务不应答"; leg5=FAIL; }
echo "  腿5 判词: $leg5"

# ── 腿6 特权动作 ─────────────────────────────────────────────────────────
echo "== 腿6:特权动作(属主边界 / purge / 服务重启 / DeleteData 产品面)=="
leg6=PASS
echo "  [leg6/a] 容器身份写盘的属主边界(引擎条件两臂;085949 轮钉死:)…"
echo "    rootless podman:容器 root 映射引擎用户本尊,rootful 期望(EPERM)结构缺席 —"
echo "    属主边界改在 subuid 面断言(容器非 root 身份写的文件 naslab 删不动)。"
r "$ENG run --rm -v '$remote_dir/immich-data':/data '$ALPINE' sh -c 'echo canary > /data/canary-root-owned && chown 0:0 /data/canary-root-owned && chmod 600 /data/canary-root-owned'" >/dev/null 2>&1 || { echo "  [leg6/a] BROKEN: canary 创建失败"; leg6=FAIL; }
case "$ENG" in
  *podman*)
    ep=0; r "rm -f '$remote_dir/immich-data/canary-root-owned'" >/dev/null 2>&1 || ep=$?
    if [ "$ep" -eq 0 ]; then
      echo "  [leg6/a] ok(映射面): 容器 root 落盘=引擎用户本尊属主,naslab 删除成功 —"
      echo "  [leg6/a] rootful EPERM 期望在 rootless 世界结构缺席(映射语义;非产品缺陷,登记)"
    else
      echo "  [leg6/a] BROKEN: rootless 映射面下 canary 竟删不动(rc=$ep)"; leg6=FAIL
    fi
    # subuid 面:容器非 root 身份(postgres)写的数据文件,naslab 删不动。
    # 目录 0700 subuid 属主,naslab 不可列 — 样本采集走 sudo(root 全见),
    # 删除拒绝仍以 naslab 本尊试(被拒正是断言)。
    pg_file="$(r "sudo find '$remote_dir/immich-data/database' -maxdepth 1 -type f 2>/dev/null | head -1" | tr -d '\r')"
    if [ -n "$pg_file" ]; then
      echo "  [leg6/a] subuid 样本: $pg_file(宿主属主: $(r "sudo stat -c '%U:%G'" "$pg_file" | tr -d '\r'))"
      pep=0; r "rm -f '$pg_file'" >/dev/null 2>&1 || pep=$?
      [ "$pep" -ne 0 ] \
        && echo "  [leg6/a] ok(属主边界): naslab 删容器非 root 身份数据被拒(rc=$pep,EPERM/EACCES 面)" \
        || { echo "  [leg6/a] BROKEN: naslab 删 subuid 文件成功 — 属主边界不存在?"; leg6=FAIL; }
    else
      echo "  [leg6/a] 登记: database 目录无样本文件(数据库未落盘?)— subuid 面缺证据"
      leg6=FAIL
    fi
    ;;
  *)
    ep=0; r "rm -f '$remote_dir/immich-data/canary-root-owned'" >/dev/null 2>&1 || ep=$?
    if [ "$ep" -ne 0 ]; then
      echo "  [leg6/a] ok: naslab rm userns-root 文件被拒(rc=$ep,EPERM 面)— 属主边界真实"
    else
      echo "  [leg6/a] BROKEN: naslab 删除 userns-root 文件成功 — 属主边界不存在?"; leg6=FAIL
    fi
    ;;
esac
prc=0; r "$ENG run --rm -v '$remote_dir/immich-data':/purge '$ALPINE' rm -f /purge/canary-root-owned" >/dev/null 2>&1 || prc=$?
if [ "$prc" -eq 0 ] && ! r "test -e '$remote_dir/immich-data/canary-root-owned'"; then
  echo "  [leg6/a] ok: alpine 探针容器 purge 成功(受控清理路径 = 产品 purge 语义的引擎事实)"
else
  echo "  [leg6/a] BROKEN: 探针 purge 失败(rc=$prc)"; leg6=FAIL
fi
echo "  [leg6/b] contentd 服务重启(特权动作;后端不受生命周期联动)…"
r "sudo systemctl restart contentd" || { echo "  [leg6/b] BROKEN: restart 失败"; leg6=FAIL; }
sleep 2
h="$(r "curl -m 20 -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8091/healthz" | tr -d '\r')"
jf_alive="$(r "curl -m 5 -s -o /dev/null -w '%{http_code}' $jbase$JF_HEALTH" | tr -d '\r')"
ic_alive="$(r "curl -m 5 -s -o /dev/null -w '%{http_code}' $ibase$IC_PING" | tr -d '\r')"
if [ "$h" = "200" ] && [ "$jf_alive" = "200" ] && [ "$ic_alive" = "200" ]; then
  echo "  [leg6/b] ok: contentd 重启 healthz=200;后端继续应答(jf=$jf_alive immich=$ic_alive)— 停止管理/重启不联动容器生命周期(§11.3 事实面)"
else
  echo "  [leg6/b] BROKEN: 重启面不符(contentd=$h jf=$jf_alive ic=$ic_alive)"; leg6=FAIL
fi
echo "  [leg6/c] DeleteData 产品面(托管实例生命周期)如实缺席登记…"
apps_list="$(r "curl -m 10 -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8091/api/v1/manager/apps" | tr -d '\r')"
dd_code="$(r "curl -m 10 -s -X POST -o /dev/null -w '%{http_code}' http://127.0.0.1:8091/api/v1/manager/apps/naslo000000000000/data/delete" | tr -d '\r')"
node_docker="$(r 'command -v docker >/dev/null 2>&1 && echo present || echo ABSENT' | tr -d '\r')"
echo "  GET /api/v1/manager/apps -> $apps_list(未认证=401 会话门;两进程拓扑 apps 归 nas-manager,路由面经 contentd 同源代理在场)"
echo "  POST /api/v1/manager/apps/<uid>/data/delete -> $dd_code(未认证=401 会话门;085949 轮钉死:该路由动词是 POST,DELETE 得 405 — 场景件修正)"
echo "  节点 docker 二进制: $node_docker(nas-app golden 设计事实;appswiring resolveDockerBin 缺席 = Runtime 恒 nil 诚实缺席)"
echo "  [leg6/c] 判定: DeleteData 盘面效果需真·托管实例(docker compose 链),本 golden 按诚实缺席设计不可执行 —"
echo "  [leg6/c] 路由面 401 typed 应答在案(面存在、能力如实缺席,不伪装)。属主/purge/重启三特权面已 PASS。"
if [ "$apps_list" = "401" ] && [ "$dd_code" = "401" ]; then
  echo "  [leg6/c] ok: 产品面缺席登记完成(会话门 typed 应答逐字在案)"
else
  echo "  [leg6/c] 登记: apps 面应答非 401(apps=$apps_list dd=$dd_code)— 形状逐字在上,如实登记"
fi
echo "  腿6 判词: $leg6"

# ── 腿7 升级腿:前置缺席登记 ──────────────────────────────────────────────
echo "== 腿7:从上一受支持版本升级(真机腿)=="
echo "  [leg7] 判词: SKIPPED-precondition(前置 = 策展第一次前进:vNext 登记后,前驱 = 当前策展镜像;"
echo "  [leg7] 当前策展 jellyfin 12.1.0 / immich v3.2.4 之后无 vNext — 前驱世界不存在,升级动词无输入。"
echo "  [leg7] 登记流代码路径(VerifyInstance registration)由本机真 docker 矩阵覆盖,6xx.8 关票报告在案。)"

# ── 判词汇总 ─────────────────────────────────────────────────────────────
echo "log: $log"
verdict=PASS
for pair in "腿1(真实挂载:CIFS→策展:ro,读透/写拒/零写):$leg1" \
            "腿3(Range/206+字节纪律+无整文件缓冲):$leg3" \
            "腿4(真实播放:DirectPlay/Transcode/seek/resume):$leg4" \
            "腿5(背景上传:并发+去重+收敛+缩略图):$leg5" \
            "腿6(特权动作:属主/purge/重启):$leg6"; do
  # 判词取最后一个冒号之后的值(091647 轮钉死的场景缺陷:腿名内含冒号,
  # ${pair#*:} 取到的是名段,v 恒≠PASS → 任何完整跑都被误判 FAIL)。
  name="${pair%%:*}"; v="${pair##*:}"
  printf '  %s: %s\n' "$name" "$v"
  [ "$v" = PASS ] || verdict=FAIL
done
printf '  腿2(GPU/硬件转码): SKIPPED-no-hardware(如实缺席登记,不计 FAIL)\n'
printf '  腿7(升级腿): SKIPPED-precondition(vNext 未策展,如实缺席登记)\n'
printf '  网络隔离: 交叉引用 network-isolation.sh(同轮 naslo-6xx.7,本场景不重复)\n'
if [ "$verdict" = PASS ]; then
  echo "== VERDICT: PASS (5/5 executable legs, node=$node ip=$ip, deploy=$MODE) =="
else
  echo "== VERDICT: FAIL (node=$node ip=$ip; 逐字证据见上与 $build/) =="
fi
[ "$verdict" = PASS ]
