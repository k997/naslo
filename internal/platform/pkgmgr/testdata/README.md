# testdata 来源(naslo-9bh3 与 naslo-uo7d 真实字节竖切)

apt、dnf4、dnf5、zypper/rpm 族的 probe/query/not-found 真实字节。
apt 采集:2026-10-13,VM 节点 `nas-b`
(tests/vm lab,Debian 13 trixie),经 `./vm exec` 场景同款 ssh 通道,以
naslab 用户执行(无 root)。文件为逐字节捕获,未加头注;出处记在本 README
与测试注释。其他捕获使用下表中的容器镜像;命令输出直接重定向为文件,
没有补写或规范化。

| 文件 | 采集命令 | 退出码 | 方言要点 |
| --- | --- | --- | --- |
| `apt-version.txt` | `apt-get --version` | 0 | `apt 3.0.3 (amd64)` 首行 + Supported modules 块(trixie 3.x 形状,行尾无换行) |
| `dpkg-query-installed.txt` | `dpkg-query -W -f='${Status} ${Version}' smartmontools` | 0 | `install ok installed 7.4-3`,行尾无换行(dpkg-query 真实不补 \n) |
| `dpkg-query-notfound.out` | `dpkg-query -W -f='${Status} ${Version}' naslo-drill-absent-package` 的 stdout | 1 | 空 |
| `dpkg-query-notfound.err` | 同上的 stderr | 1 | `dpkg-query: no packages found matching naslo-drill-absent-package`(notFoundMarker 逐字) |

| 文件 | 采集镜像与命令 | 退出码 | 方言要点 |
| --- | --- | --- | --- |
| `dnf4-version.txt` | `rockylinux@sha256:d7be1c094cc5845ee815d4632fe377514ee6ebcf8efaed6892889657e5ddaaa6`; `dnf --version` | 0 | dnf 4.14.0，Rocky Linux 9 |
| `dnf4-installed.txt` | 同镜像; `dnf list installed dnf`(与生产 argv 一致) | 0 | `Installed Packages` + `dnf.noarch ... @System` |
| `dnf4-notfound.stdout`, `dnf4-notfound.stderr`, `dnf4-notfound.exit` | 同镜像; `dnf list installed naslo-vertical-absent-package`(与生产 argv 一致) | `1`(独立记录) | stdout 为空; stderr `Error: No matching Packages to list` |
| `dnf5-version.txt` | `fedora@sha256:43b29f65a41eb9c35e1cd5323e3bdf3b655c2357a9f4f1ff2f9c2798e5045d80`; `dnf --version` | 0 | dnf5 5.4.3.0，Fedora 44，完整插件版本块 |
| `dnf5-installed.txt` | 同镜像; `/etc/yum.repos.d` 挂载为空目录后执行 `dnf list installed dnf5`(生产 argv) | 0 | stdout 为小写 `Installed packages` + `dnf5.x86_64 ...`；仓库刷新提示在 stderr |
| `dnf5-notfound.stdout`, `dnf5-notfound.stderr`, `dnf5-notfound.exit` | 同镜像; `/etc/yum.repos.d` 挂载为空目录后执行 `dnf list installed naslo-vertical-absent-package`(生产 argv) | `1`(独立记录) | stdout 为空; stderr 含仓库提示和 `No matching packages to list`(小写 packages) |
| `zypper-version.txt` | `opensuse/leap@sha256:79be7751205ea84559990fb76b1bec71e38d6fad41c70a4f6c921b803b58f421`; `zypper --version` | 0 | openSUSE Leap 15.6, zypper 1.14.94 |
| `zypper-installed.txt` | 同镜像; `rpm -q glibc` | 0 | `glibc-2.38-150600.14.46.1.x86_64` |
| `zypper-notfound.stdout`, `zypper-notfound.stderr` | 同镜像; `rpm -q naslo-vertical-absent-package` | 1 | marker 在 stdout; stderr 为空 |

边界(如实):

- dnf5 容器采集时以只读空目录覆盖 `/etc/yum.repos.d`,阻止无网络环境刷新远端元数据;命令行参数与生产 argv 完全一致,仓库提示仍按真实 stdout/stderr 分流保存。

- `deinstall ok config-files`(rc 残留)面:节点上不存在 rc 状态包
  (`dpkg-query -W` 全表核对为 none),未为采集卸载任何包,该形状仍由
  parse_test.go 合成样本守护,等待自然可得的真实字节。
- pacman 不在 apt/DNF/openSUSE 的采集镜像里;其真实二进制竖切由
  `vertical_test.go` 在装有 pacman 的宿主上运行。本 README 中合成矩阵仍只
  作边界补充,不作为 provider 方言证据。
