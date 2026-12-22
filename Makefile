.PHONY: build test test-vertical-syncsftp test-vertical-jellyfin test-race vet fmt fmt-check check clean

# 产品构建链钉死(naslo-ecg1):CGO_ENABLED=0,与部署链一致(tests/vm/
# scripts/deploy.sh 的产品二进制一直是 CGO_ENABLED=0 构建)。理由:仓库
# 唯一 cgo 敏感的运行时依赖是 os/user——CGO=1 时走 libc NSS(看得见
# SSSD/LDAP/mymachines/systemd 源),CGO=0 时纯 Go 只读 /etc/passwd,
# /etc/group。裸 go build 在有 C 编译器的开发机会静默产出 libc NSS 版
# 二进制,与部署二进制的占用判定面漂移且难归因。钉死后 files-only
# 覆盖面缺口由 nsswitch 探测拒绝腿关闭(internal/helper.ReadNSSScope:
# passwd/group 源超出 files 即 typed 拒绝分配)。sqlite 是 modernc 纯 Go
# 实现,无 cgo 依赖;交叉/静态构建因此天然成立。命令行显式
# CGO_ENABLED=1 仍可覆盖(make build CGO_ENABLED=1),那是退出钉死链
# 的显式动作,不属于默认形态。
export CGO_ENABLED := 0

build:
	go build -o bin/ ./cmd/...

# 整包测试预算(naslo-yjua;naslo-wnrf/naslo-fs1e 修订):syncsftp 竖切每
# 用例起真实容器 apk add openssh,jellyfin 三条真容器腿各自供给一整个
# Jellyfin 实例(启动+健康+扫描+索引),两包的慢源都在供给不在断言;两包
# 竖切腿并行后包墙钟从腿之和降为单腿之最,默认 10m 包超时在慢供给下也
# 成立。45m 是整仓墙钟预算(全树总时长本就不止 10m),不是测试内单请
# 求 timeout 的扩展(禁掩盖纪律的边界:供给慢的耗时如实计入,预算只兜
# 误杀不藏真相)。
test:
	go test -timeout 45m ./...

# syncsftp 真实服务器竖切显式入口(naslo-wnrf):只重放本包 3 条真容器腿
# (能力探针/围栏交错/rename 语义),协议行为排查时不用全树跑;线协议与
# 安全面的单元钉测在 wire_test.go,随默认测试走。默认 10m 包预算内绿。
test-vertical-syncsftp:
	go test -v ./internal/providers/syncsftp -run 'TestVerticalSFTP' -count=1

# jellyfin 真容器竖切显式入口(naslo-fs1e):只重放本包 3 条真容器腿
# (深度集成竖切/契约矩阵/playlist+streams+下载),实例行为排查时不用
# 全树跑;契约形状的单元钉测随默认测试走。三腿并行,默认 10m 包预算内绿。
test-vertical-jellyfin:
	go test -v ./internal/integrations/jellyfin -run 'TestJellyfinDeepIntegrationVerticalRealDocker|TestJellyfinContractMatrixRealDocker|TestJellyfinPlaylistStreamsDownloadRealDocker' -count=1

# test-race 与默认测试分道(docs/lessons/persistence.md §7):-race 与
# modernc.org/sqlite 组合有 20-30x 每语句慢化,CI 上单独成 lane,不进 check。
# 本腿显式重开 CGO:race detector 的运行时是 cgo 实现,CGO_ENABLED=0 下
# go test -race 直接拒绝。此腿钉的是并发正确性,不是 NSS 语义(os/user
# 的 files-only 拒绝腿由 fixture 钉测,与本腿正交)——顶部 CGO 钉死
# (naslo-ecg1)只约束产品构建链与默认测试。
# 90m 预算是墙钟校准不是掩盖(naslo-4zxr Phase 5 取证):storage 包默认腿
# 233s,-race 实测 2532s(10.8x)且曾击穿 45m 旧帽(2700s 处 panic,当时正在
# 跑的测试仅执行 1s,栈在 modernc sqlite 正常执行路径——均匀慢化,无挂
# 死);cmd/nasd(已退役,naslo-mht4)同跑 2483s=旧帽 92%。预算只兜误杀不藏真相(顶部 test 目
# 标同款边界)。
# -p 4 是负载隔离不是断言放宽(naslo-b7sb 取证):默认 -p=GOMAXPROCS,
# 12 核机上 12 个 -race 二进制并行把 CPU 打满,三条时敏腿饱和翻红且均非
# data race(全日志 DATA RACE 计数 0),空闲机聚焦复跑恒绿——jellyfin 真
# Docker 腿的产品 15s settle 窗被调度饥饿击穿(OPERATION_UNCERTAIN,15s
# 语义属产品与 playlist_settle_test,不动),observe/operation 的节律钉测
# 同轮已确定性化(根因在各自测试协议,不在负载)。-p 4 取 CI 同款并行度
# (ubuntu-latest 4 vCPU 的默认 -p 即 4,race lane 未见此红);4 个 -race
# 二进制在 12 核上的活跃线程数不再超订,15s 级墙钟窗不再被包级并行饿死。
# 代价是 lane 墙钟变长(串行和/4 ≈ 85m 量级,逐包时长见
# /tmp/naslo-race-final.log);90m 是单测试二进制预算,不受 -p 影响。
test-race:
	CGO_ENABLED=1 go test -race -p 4 -timeout 90m ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

# fmt-check:gofmt -l 输出非空即失败(CI 同款检查)。扫描面只覆盖源码树:
# 剪掉 .wt/(并行会话 worktree 中间态)、reference/(第三方只读克隆)与
# tests/vm/build/(VM 集成测试运行时产物)——均被 git exclude 排除,不属
# 受检对象(naslo-4y9i)。
fmt-check:
	@out="$$(find . \( -path ./.wt -o -path ./reference -o -path ./tests/vm/build \) -prune -o -name '*.go' -print0 | xargs -0 gofmt -l)"; \
	if [ -n "$$out" ]; then \
		echo "gofmt: unformatted files:"; \
		echo "$$out"; \
		exit 1; \
	fi

check: vet test

clean:
	rm -rf bin/

.PHONY: web-dist-check

# web dist 新鲜度门(naslo-2zq1m):Core 嵌入的前端产物(internal/web/dist,
# go:embed 消费面)是入库工件,web/src 变更后须 npm run build 重建入库
# (web/README.md)。本门把『入库 dist == 当前 web/ 源码的构建输出』钉成
# 机械事实:临时 outDir 重建后与入库 dist 逐字节 diff,任何差异非零退出。
# 2026-10-22/11-22/12-12 三次 web/src 变更未重建 dist 的同根因返工
# (naslo-1fmwv),此前只有『dist 可挂载/Manager chunk 懒加载』两道形状门,
# 没有任何门比对 dist 与源码。需要本机 node_modules(CI 在 npm ci 后调用,
# ci.yml web-test job);不进 make check——Go 构建链不依赖 Node 工具链的
# 既有裁决不动(internal/web/embed.go 头注)。
web-dist-check:
	@out=$$(mktemp -d); log=$$(mktemp); dlog=$$(mktemp); status=0; \
	if ( cd web && npx vite build --outDir "$$out" --emptyOutDir ) >"$$log" 2>&1; then \
		if diff -r "$$out" internal/web/dist >"$$dlog" 2>&1; then \
			echo "web-dist-check: committed internal/web/dist matches a fresh build of web/"; \
		else \
			echo "web-dist-check: internal/web/dist is stale against web/ sources (run 'npm run build' in web/ and commit the result):" >&2; \
			sed -n '1,60p' "$$dlog" >&2; status=1; \
		fi; \
	else \
		echo "web-dist-check: vite build failed:" >&2; tail -n 40 "$$log" >&2; status=1; \
	fi; \
	rm -rf "$$out" "$$log" "$$dlog"; exit $$status

# ---- sqlc 工具链(naslo-3ny;仅新增,不触碰既有目标) --------------------

# 版本固定单点:sqlc 以 go run pkg@版本 调用,不进 go.mod。升级 = 改这里
# + 重跑 gen-sqlc + 提交生成物。v1.31.1 有多字节注释静默截断缺陷
# (naslo-xkn 实证),门禁 internal/sqlite/queries_gate_test.go 在生成前把守
# ASCII-only。
SQLC_VERSION := v1.31.1

.PHONY: gen-migrations gen-sqlc gen-check

# 导出漏斗:Go 迁移注册表(schema 唯一事实源)→ internal/sqlite/schema/
# (sqlc 的 schema 源,机械快照)。
gen-migrations:
	go run ./internal/sqlite/schemadump/cmd/dumpschema

# sqlc 再生成:internal/sqlite/opdb/。生成物入库,手工编辑会被覆盖。
gen-sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION) generate

# 生成漂移门:导出漏斗与 sqlc 全量再生成,与入库产物逐字节比对,任何
# 差异非零退出(CI 已在 ci.yml test job 调用本目标;进程内门禁另有
# schemadump drift 测试与 ASCII 门禁,随 go test 运行)。
gen-check:
	@tmp=$$(mktemp -d); \
	go run ./internal/sqlite/schemadump/cmd/dumpschema "$$tmp/schema" >/dev/null || { rm -rf "$$tmp"; exit 1; }; \
	diff -r "$$tmp/schema" internal/sqlite/schema || { rm -rf "$$tmp"; echo "gen-check: schema export drifted from the migration registry (run make gen-migrations)" >&2; exit 1; }; \
	rm -rf "$$tmp"; \
	before=$$(md5sum internal/sqlite/opdb/*.go | md5sum); \
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION) generate || exit 1; \
	after=$$(md5sum internal/sqlite/opdb/*.go | md5sum); \
	if [ "$$before" != "$$after" ]; then \
		echo "gen-check: generated opdb/ drifted from committed artifacts (run make gen-sqlc and commit)" >&2; exit 1; \
	fi; \
	echo "gen-check: schema export and sqlc output match committed artifacts"

# ---- mobile (naslo-awk; 仅新增,不触碰既有目标) -------------------------

.PHONY: mobile-api-generate mobile-test mobile-analyze mobile-check

# 再生成 mobile/nasd_api/(入库工件):唯一入口是本目标 →
# mobile/tools/regenerate_client.sh(pinned generator + spec 严格校验 +
# 已知缺口登记),手工编辑生成物会被下一次再生成覆盖。diff 审查后随票提交。
mobile-api-generate:
	bash mobile/tools/regenerate_client.sh

# mobile 自检:analyze 0 issue + 全部测试(缝层钉测 + 闭环 widget 测试;
# e2e_nasd_test 无 NASD_E2E_* 环境变量时诚实跳过,不假绿)。
mobile-test:
	cd mobile && flutter test

mobile-analyze:
	cd mobile && flutter analyze

mobile-check: mobile-analyze mobile-test
