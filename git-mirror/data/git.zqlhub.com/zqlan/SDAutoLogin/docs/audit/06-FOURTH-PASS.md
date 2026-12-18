# 第四轮对抗性审查（第 7 轮）

> **已被取代（发现）；§10 的处置表仍是那一轮的唯一记录。** 逐条现状看 [`07-COVERAGE-PASS.md`](07-COVERAGE-PASS.md) §3.1 与 §6，刻意不修者看 [`01-FIXES.md`](01-FIXES.md) §刻意未修。索引见 [`README.md`](README.md)。

审查对象：分支 `fix/stty-without-path`，HEAD `23fb901`（`main` = `79fbfc5`，本分支多 6 个提交：`bd89c7d`、`987b150`、
`1a8ad45`、`cdeda85`、`08de6a9`、`23fb901`）。

本轮的题目有两个：**这 6 个提交声称修好的东西是否真的闭合**，以及**上一轮之后剩下的「绿」是否还是可信的绿**。
六名审查者按面与包边界并行切开，第七名独立复现全部 S1/S2/S3，最后合成这份报告。

**本轮只做审查，未改任何产品代码。** 下面「建议修法」一栏全是建议；没有一条被写成「已修」。

**计分**：S1 = **0** ｜ S2 = 2（C-7、F-09）｜ S3 = 12（10 条产品 + 2 条文档）｜ S4 = 35（含交付面 14 条）。合计 49 条；全部
S1/S2/S3 已由第七名独立复现，S4 为分面实测或读码（见 §2 的证据图例）。修复轮之后：**41 条已修、5 条部分、3 条未修**（见§10）；结构性改动与遗留项见 §11。

---

## 0. 总根因：门的枚举维度 ≠ 产品声称的维度

本轮最值钱的发现是一个贯穿三处的机制：

> **门禁枚举的维度（宿主架构 / `targets()` / job 图）与产品声称的维度（README 的平台与选项、文档描述的行为）不是同一个维度。**

三个投影，同一个错配：

1. **`linux/386` 断了两轮**（第三轮发现）。因为验收跑的是 `go build ./...` / `go vet ./...`，
   它们只编**宿主**架构；发布矩阵里却有 386。
2. **darwin 从来没有被构建过**（本轮 C-7）。因为 `targets()` 只含 windows/linux，
   门禁按 `targets()` 遍历；而 README 声明「Tray icon on Windows, Linux and macOS」。
3. **`packages` 不等 `test` 就发布**（本轮 F-09）。因为 CI 的 job 图里没有 `needs:`，
   四个 job 并列；`publish` 的前置条件只有「ref 是 `v*`」。

同一机制在测试里还有一个镜像：**断言测的是「回退值」而不是「该语言的值」**（U-01/U-02/T-06）。`ALL(LangZH)`
在中文缺失时回退英文，于是「中文缺失」对所有测试不可见；把整个中文分支关掉，四个包仍然全绿。

所以本轮的建议是：**产品每声称一个维度，就要有一道门枚举那个维度**（平台 → 构建矩阵含 macOS/BSD；选项 →
命令行的等价性有测试；语言 → 断言读的是该语言的文本；发布 → 发布是测试的下游）。单点修复不解决这个结构问题，下一轮会以第四种形式再出现。

---

## 1. 方法

### 1.1 分工

| 面 | 范围 | 产出 |
|---|---|---|
| 凭据与本地边界 | `internal/config`、`cmd/SDAutoLogin`、`internal/platform` 的 peercred/ACL | C-* |
| 门户协议与登录循环 | `internal/portal`、`internal/service` | P-* |
| 更新链与发布管线 | `internal/update`、`tools/build`、`.gitea/workflows/ci.yml`、`Dockerfile` | F-* |
| 界面与交互契约 | `internal/app`、`internal/webui`、`internal/tray`、`internal/i18n`、`internal/brand` | U-* |
| 测试有效性与门禁 | 全仓变异（36 条） | T-* |
| 文档与交付面 | `docs/`、`README*`、`CHANGELOG*`、`dist/`、git 状态 | D-* |
| 独立复现 | 全部 S1/S2/S3（0 条 S1、2 条 S2、10 条产品 S3 + 2 条文档 S3） | 判定表 |

**复现范围**：本轮所有 S1/S2/S3 都由第七名独立复现（不看分面结论，只看可证伪断言，自己跑命令）。
S4 未做独立复现——正文里以「分面实测」标注，读者不应把它们当成已复核结论。

### 1.2 证据规则

- 每条结论标「实测」或「读码」。**实测**指有人在本机跑过命令并把输出抄进报告；**读码**指推理链完整、
  但缺一次运行。
- 凡「测试守着这条」的地方做**变异**：删掉守卫、把 bug 放回去，看测试是否变红。绿灯不算证据，变红才算。
- 独立复现的判定是三态：**复现**（给出自己的最小命令与输出）/ **未复现**（说明差异，降级或剔除）/
  **只能读码**（标注推理链，不进 S1/S2）。
- 本轮所有构建、测试、变异、二进制运行都在 `/var/tmp/sda-review-*` 副本内；产品仓收尾
  `git status --porcelain` = `?? .agent-teams/`，HEAD 未变。
- 修复轮验收的变异在同一棵**未提交**的补丁树上做：复原一律用写前快照（`cp` 备份后拷回，`cmp` 复核），**不得用
  `git checkout -- <file>`**——那会把文件退回 `23fb901`，整棵树变成「半补丁」状态，后续变异全部退化为 `build failed`（t16 踩过；详见 §11.4）。

### 1.3 环境与纪律

- Go 1.26.8（linux/amd64）；`gofmt`、`dpkg-deb`、`wine64` 可用；**无 `rpm`、无 `bsdtar`、无 root**。
- 测试用短 `TMPDIR`（`/var/tmp/s` 或 `/tmp`）。`TMPDIR=/var/tmp/sda-gate` 实测 socket 路径 103 字节，
  本次未复现假红；但 `sun_path` 上限风险真实存在（路径加长即 `bind: invalid argument`），见附录 A.2。
- 基线：`go test -race -count=1 ./...` → 13 个包 ok；`go run ./tools/build test` → `GATE-EXIT=0`（15 条构建）。

### 1.4 盲区（与结论同等重要）

1. **真实门户不可达**：所有网络结论由 `httptest` 假门户驱动；真实 Dr.COM 是否拒绝第二次登录、
   是否允许并发登录后写覆盖、是否对已在线客户端答 `ret_code=2`，本机无法证明。
2. **Windows 只有 wine**：windows/386 与 windows/arm64 的测试代码从不执行；真机 job 默认 skipped。
3. **darwin/freebsd 只做交叉编译**：基线本身就红（`internal/config` 的 `Getxattr` + systray cgo），
   没有运行过一次。
4. **托盘点击与页面 JS 分支未执行**：无 GUI、无 JS 引擎，相关条目标「仅读码」。
5. **端到端 `tools/build verify` 未跑**：无 root ⇒ 装不了 `rpm`/`libarchive-tools`；
   F-11 的证据是「直接调内部函数的探针 + 读码」，不是一次完整的 verify 红/绿记录。
6. **macOS 的 ioctl 语义未实测**：`TIOCSETA` 在 darwin 经 libc `syscall()`，只做了交叉编译与
   GOROOT 核对。

---

## 2. 总览

级别沿用前几轮（S1 最重；本轮无 S1）。「证据」列：**实测（复现）** = 第七名独立复现；
**实测（分面）** = 该面审查者实测、未独立复现；**读码** = 推理链完整但无运行。建议修法全部**未实施**。

### 2.1 核心面

| 编号 | 级别 | 位置 | 结论 | 证据 | 建议修法 |
|---|---|---|---|---|---|
| **C-7** | **S2** | `internal/config/protect_other.go:1,83,89` | build tag 是 `!windows`，但 `syscall.Getxattr`/`ENODATA` 仅 linux 有 ⇒ macOS/BSD 上 `internal/config` 不编译，整程序在 darwin 构建不出来；README 却声明支持 macOS，门禁与发布矩阵都看不到 darwin | 实测（复现） | ACL 一段拆成 `protect_linux.go` + 其他 unix 桩（返回 `accessListUnknown` 并如实报告，勿报 `accessListNone`），或 vendor `golang.org/x/sys/unix`；门禁补 darwin/BSD 构建；修正 05/00 的措辞 |
| **F-09** | **S2** | `.gitea/workflows/ci.yml:33,121,171,540`（四个 job）、`:311`（publish 的 `if`） | 发布不等测试：`packages` 与 `test` 无 `needs:`，tag 推上去即 pack→sign→verify→publish，带着红测试的源码照样签 | 实测（复现） | `packages: needs: [test, test-windows-wine]`；publish 再加 `if: needs.test.result == 'success'`；同批补 `concurrency:`/`timeout-minutes` |
| **P-1** | **S3** | `internal/service/service.go:230,966-993,421-465`；`internal/portal/portal.go:581` | `stopLocked` 的等待上限 30s 到期后放弃在途 login；generation 守卫只丢「答复」，收不回请求 ⇒ **当 `httpTimeoutSeconds > 30`（受支持，上限 900）或一轮多请求累计超过 30s 时**，`Restart` 必然给门户发第二次 login POST | 实测（复现） | 给 `portal.Client` 一个 per-run ctx（`get()` 用 `http.NewRequestWithContext`），`stopLocked` 里 cancel；现有 generation 守卫保留在「答复」侧 |
| **F-10** | **S3** | `ci.yml:232-241`、`:311-448`、`:436-444`；`docs/DEPLOYMENT.md:353-365` | 放行判据只要求「HEAD 是 `origin/main` 的祖先」⇒ main 的任一历史提交都能被 tag 并签名；publish 对同名附件先 DELETE 再 upload ⇒ 已发布版本的字节可被旧源码替换，签名仍有效 | 读码（git + 结构） | 判据改成 `git merge-base --is-ancestor origin/main HEAD`（tag 不得落后于 main 尖端）；publish 对已存在的同名附件比对 digest，不同即失败；把「已发布不可变」写进 DEPLOYMENT |
| **F-11** | **S3** | `tools/build/verify.go:221-248`、`:112-114`；`ci.yml:430` | `verify` 从不读 `SHA256SUMS` 的内容（全文无 `ParseChecksums`），publish 用 `dist/packages/*` 盲 glob ⇒ 上传集合 ⊋ 被签名清单集合，release 页上可以有谁都核不了的产物 | 实测（复现，探针+静态） | `verify` 里 `ParseChecksums` 后断言「目录里每个非 `.sig` 文件都在清单里，清单里每个文件都在目录里」；publish 只上传清单点名的文件 |
| **F-12** | **S3** | `tools/build/main.go:431-436`、`:243`、`:54` | 门禁证明「这个 tag 能编译」，不证明「这个 tag 起了作用」，也不编译非宿主架构的任何 `_test.go`：`//go:build linux && 386` 的语法错仍 `GATE-EXIT=0`；`notrayTag` 打错仍绿而六个「无托盘」产物悄悄变成带托盘；`targets()` 删一项也没有测试变红 | 实测（复现） | 每目标补 `go vet`（会编译该架构测试）或 `go test -c -o /dev/null`；加 `go list -tags notray` 的 `tray_other.go` 断言；加 `len(targets())==15` 与目标集合断言 |
| **F-16** | **S3** | `ci.yml:121-122`、`:606-620`、`:166-169`；`cmd/SDAutoLogin/cli_test.go:2479`、`internal/config/passwordfile_test.go:581` | 默认 CI 绿不证明 Windows：真机 job 受 `vars.WINDOWS_RUNNER` 控制默认 skipped；wine job 只编 amd64 并按名跳过两条 ACL/链接测试。**能抓 DACL 变异的测试是存在的**（不跳过时在 wine 下会红），但没人跑它 | 实测（复现） | 与 F-09 合并：真机 job 设为 tag 发布的必要前置，或在发布清单里写成人工签核项；wine 至少补 windows/386、arm64 的 `go test -c` |
| **U-01** | **S3** | `internal/i18n/i18n.go:138,163-171`；`internal/app/page_contract_test.go:350`；`internal/i18n/i18n_web_test.go:60`；`internal/tray/menu_test.go:22` | 「所有失败键中英双语齐全」只守住了英文方向：中文缺失时 `ALL(LangZH)`/`L()` 回退英文，被点名的 `TestEveryRefusalNamesWordingThePageHas` 恒过；把整个中文分支关掉，四个包仍全绿 | 实测（复现） | 给 `i18n` 加直读 `text` 结构的导出判据（如 `BothWording(key)`/`Missing(map)`），所有「双语齐全」类测试改用它；`requireWording` 同源 |
| **U-02** | **S3** | `internal/app/page_contract_test.go:344`；`internal/app/settings.go:1025-1031`；`internal/config/config.go:1530-1579` | 拒绝键扫描有三种绕过形态（`errors:{_:key}`、变量键、含下划线的键），**今天已有两个真实键走的是扫不到的形态**；删掉一个页面真会显示的键（`err.probeInvalid`）后 `go test ./...` 仍全绿 | 实测（复现） | 把拒绝键集中到 `refusalKeys` 变量表并由测试遍历；再加一条源文本扫描收集 `settings.go`+`config.go` 的全部 `err.*` 字面量；正则放宽到 `err\.[A-Za-z0-9_.]+` |
| **U-03** | **S3** | `internal/app/settings.go:1207-1211`；`internal/webui/assets/app.js:910` | `action:"autostart"` 写失败返回 `200 {"ok":false,…}`、无 `error` 键，与同一 handler 其他失败分支的形态（`500` + `error` 键，`settings.go:1077-1165`）不一致；把失败吞掉（`ok := true`）没有任何测试变红 | 实测（复现） | 失败改 `500 {"ok":false,"error":"err.autostartFailed"}` 并补双语；补成功/失败两条测试；把 400/503 的刻意例外写进 `settings.go` 顶部注释 |
| **U-09** | **S3** | `internal/tray/tray_unix.go:28-38`；`cmd/SDAutoLogin/main.go:137-180`；`internal/app/settings.go:488-510` | 无会话总线（含 `-notray` 构建）的兜底路径：日志只写不带令牌的 `Addr()`，页面全部 403；`"opened in the browser"` 是无条件打印的假陈述；第二个实例会「请求打开设置页」并 exit 0，而运行中的那份从不响应（`WaitForSettingsRequest` 只在 `trayReady` 里起） | 实测（复现） | 兜底路径把令牌化地址交出去（无浏览器时打印到 stderr，标注一次性与回收时间），或干脆不启服务并把 `run --settings=ADDR` 写进 stderr；`"opened in the browser"` 改成条件日志 |
| **U-12** | **S3** | `internal/app/appstate.go:143-152,157-183`；`internal/app/settings.go:1132`；`cmd/SDAutoLogin/main.go:557` | `AppState.Reload` = `LoadConfig` → `Update`，`Update` = `Save` →（无锁跨段）→ 换内存 → `Restart`，没有横跨读-改-写的临界区 ⇒ 页面的「reload」与「保存」并发时，reload 会把刚保存的改动静默写回旧值；磁盘与内存可能不一致（真并发实测 2/200 轮），check loop 由 `Update` 在换内存之后 `Restart`，三份可以各持一份（读码） | 实测（复现） | 一把锁覆盖 `LoadConfig`→`Save`→换内存→`Restart`；或保存时比对读入时的字节/版本，过期写入直接拒绝并报给页面 |
| C-8 | S4 | `internal/platform/peeruid_linux.go:102-119` | `/proc/net/tcp` 不读状态列；`TIME_WAIT` 行 uid 内核写 0，若与 ESTABLISHED 行共存，答案由行序决定。未构造出可达绕过（属加固项）；查不到行 ⇒ 拒绝，方向 fail-closed | 实测（分面） | 命中要求 `fields[3]=="01"`（或按 inode 交叉 `fstat`），并改注释 |
| C-9 | S4 | `cmd/SDAutoLogin/password_other.go:52-56` | 「终端没接受回显改变」分支不写回原值。**裁决**：观察可复现，但只在 `confirmEcho` 说谎时才会出现；出厂读者下「写落地 ⇒ 读回落地」，真内核不会在写落地时进入该分支。问题是**该分支不防御「读者本身有 bug」**，不是注释与实测矛盾 | 实测（复现；改判） | `return nil, false` 前加 `_ = writeTermios(fd, saved)`（成本为零） |
| C-10 / D-02 | S4 | `docs/audit/05-THIRD-PASS.md:32` | 05 的 C-6 行仍写「跳过回读这条变异仍是绿的」；`08de6a9` 加可替换 `confirmEcho` 与对应测试后，该变异已能变红 | 实测（分面） | 改 05 措辞；本轮报告即更正载体 |
| C-11 | S4 | `README.md:343` | 「Every setting the page offers can also be set here」对 `rememberPassword` / `jsVersion` 为假；`knownOption` + `options.set` 共 33 个选项名，无这两个；「21 个选项」已过期 | 实测（分面） | 加 `--remember-password=BOOL`（可选 `--js-version`），或把句子改成列出这两个例外 |
| P-2 | S4 | `service.go:448-452,987` | Stop 放弃等待后，旧 login 可能晚于新 login 落地，把会话覆盖回已被删掉的账号；此后循环不纠正（在线就不重登） | 实测（分面） | 与 P-1 同一修法（ctx 取消），修好即消失 |
| P-3 | S4 | `service.go:983-1010` | 同一窗口下若门户拒绝第二次登录（`ret_code=2`「IP 已在线」），面板报 `Error` 而会话在线 | 实测（分面） | 同 P-1；另在错误路径区分「门户说已在线」 |
| P-4 | S4 | `service.go:1391-1405`；`portal.go:495` | 回复不带 `ret_code`（或未知码）的认证失败被当门户故障：条目不进冷却，且同一轮不再试后面的账号 | 实测（分面） | `transient()` 区分「解析到 `result=0` 且有 `msg`、无 `ret_code`」与「完全读不懂的回复」 |
| P-5 | S4 | `portal.go:581-640` | `Retry-After` 仍未尊重：503 + `Retry-After: 120` 时下一轮 1.12s 就回来 | 实测（分面） | `nextBackoff` 取 `max(退避, Retry-After)`；`get()` 不再丢弃响应头 |
| P-6 | S4 | `portal.go:581`；`service.go:384-413` | 01-FIXES 刻意未修 #3 的成本被高估：取消在途请求**不需要** `LoginResult` 字段，只需 `Client` 一个 per-run ctx（`updateCtx` 已是同款） | 读码 | 与 P-1 同一处改动 |
| P-7 | S4 | `service.go:966-971,987-993` | R-2 新增的两处 generation 守卫行为未被任何既有测试钉住：删掉任一处，仓库全套仍 `EXIT=0`；登录前那处有真实差别（自建探针下多一次 login POST） | 实测（复现） | 把「停止落在账号间隔里」与「停止落在 login 在途」补成正式测试 |
| P-8 | S4 | `portal.go:392-403` 与 `:455-461` | 层间政策不一致：`Known=false` 使「无地址也值得一试」的分支从自动路径不可达，只有设置页 `TestLogin` 能走到 | 读码 | 两处取舍二选一，别让注释描述一条自动路径走不到的策略 |
| F-13 | S4 | `verify.go:252,291`；`internal/update/install.go:110` | `verify` 不核任何格式**包内元数据**的版本（只核到文件名）；客户端 `versionIn` 只看 `.zip` 名。今天不可达（值与文件名同源），属纵深缺口 | 实测（分面） | `dpkg-deb -f … Version`、`rpm -qp --qf`、读 `.PKGINFO` 与 `nameVersion(format)` 比对 |
| F-14 | S4 | `ci.yml:35,172,542,123`；`Dockerfile:34,49` | 编译器与基础镜像是浮动 tag（`golang:1.26`、`alpine:3.21`），两次 tag 之间可不同；签名只覆盖产物字节，不覆盖「用什么编的」 | 实测（分面） | 按 digest 固定；或在发布记录里留编译器版本 |
| F-15 | S4 | `vendor/`、`.gitattributes` | vendor 的来源无任何复核：手改 vendor 里任一个 `.go` 没有任何闸会红（`go.sum` 管模块缓存，`go mod verify` 不看 vendor）；`go mod vendor` 重生成与提交内容唯一差异是 `WebView2.h` 的 CRLF→LF | 实测（分面） | CI 加 `go mod vendor && git diff --exit-code -- vendor`，并对 `vendor/**` 处理行尾 |
| U-04 | S4 | `internal/webui/assets/app.js:585,1157-1162,1315` | 页面仍有三处吞掉/错报拒绝：quit 不读答案就写「已退出」；`switchLanguage` 只 `note()` 到控制台；更新按钮用 `err.badRequest` 而非 `toastRefusal` | 读码 | 三处改走 `toastRefusal`；加源文本断言钉住「`api()` 的返回被读过」 |
| U-05 | S4 | `internal/app/settings.go:560-585` 对照 `:822-853` | `/static/` 把没有会话令牌的 `index.html` 也发出去（要会话），与 `servePage`「没有 meta 的页面不服务」的不变量冲突；读者被指过去会看到每个动作都 403 的页面 | 实测（分面） | `assets()` 对 `index.html` 返回 404 或重定向到 `/` |
| U-06 | S4 | `settings.go:903` | `"configured": cfg.HasAccounts()` 是「只比键名」的残留：写死为 `true` 全套仍绿；错了就是新机器永远看不到首运行向导 | 实测（分面） | 照 R-4 的写法补一条 `TestThePageIsToldWhetherAnythingIsConfigured` |
| U-07 | S4 | `internal/webui/assets/index.html:283-284`；`assets_test.go:14` | `data-i18n-ph` 两个键无人校验：指向不存在的键仍绿，页面把键名当占位符显示 | 实测（分面） | 扫描器补 `data-i18n-ph` 正则并比对键存在 |
| U-08 | S4 | `internal/i18n/i18n_web.go:28,137,169,172`；`state_test.go:73` | 字表里 4 个死键；唯一的未使用键扫描只覆盖 `state.` 一族 | 实测（分面） | 删死键；把未使用键扫描推广到全表（排除按构造取的前缀族） |
| U-10 | S4 | `internal/tray/tray_unix.go:213-224,367,437`；`tray_windows.go:489-500` | 未知态点击 `enabled, _ := autostartState()` 丢掉 `known`，语义依赖「未知 = 当作关闭去打开」；语言切换后 Linux 托盘的 `mStatus`/tooltip 滞后一拍 | 读码 | 读 `known` 并显式分支；把状态行放进 `refreshSettings` 的重写列表 |
| U-11 | S4 | `internal/brand/brand.go:73-75` | `brand.Icon(0, …)` → `panic: integer divide by zero`；今日调用点都是常量，属未来计算值的崩溃 | 实测（分面） | `Icon` 开头 `if size < 1 { size = 16 }`，补一条测试 |

### 2.2 交付面（文档与产物）

| 编号 | 级别 | 位置 | 结论 | 证据 | 建议修法 |
|---|---|---|---|---|---|
| D-01 | S3（文档） | `docs/audit/05-THIRD-PASS.md:91-92` | 仍写「按九个目标各编译一次…尚未进 `tools/build test`」；`cdeda85` 已把它做进 `taskTest`（遍历 `targets()` = 15 个目标）。该句由本分支 `1a8ad45` 写下，实现后没回改 | 实测（复现） | 改 05 该段：删「尚未进」、把「九个」改成 15，并指向 `tools/build/main.go:431` |
| D-04 | S3（文档） | `README.zh-CN.md` 命令行章 | 缺英文版有的三段：`--portal`/`--eportal`/`--account-prefix`/`--probe-url` 与「非法值解析期 exit 2」、`--app` 的一次性令牌留在命令行、`-tags webview`。`grep -c -- '--portal'` = EN 1 / ZH 0 | 实测（复现） | 按 `README.md` 补齐中文段落 |
| D-03 | S4 | `README.md:106`、`README.zh-CN.md:93`、`tools/build/main.go:81` | `go run ./tools/build test` 的描述只说 vet+test，未提新增的逐目标编译 | 实测（分面） | 三处同改 |
| D-05 | S4 | `docs/DEPLOYMENT.zh-CN.md` | 完全缺英文第一节「A build with a window of its own」（`-tags webview`，含 Windows/Linux 的 cgo 与 pkg-config 前向）；`grep webview` = EN 5 / ZH 0 | 实测（分面） | 补译该节 |
| D-06 | S4 | 两份 README 的 Project layout 表 | 漏 `internal/update/`（11 包只列 10）与 `packaging/deb/` | 实测（分面） | 补两行 |
| D-07 | S4 | `DEPLOYMENT.md:446,564`（zh:290,393） | 配置示例仍用 `--password=SECRET`，与同文档「秘密不该放 argv」自相矛盾 | 实测（分面） | 改成 `--password-file` 或 systemd `LoadCredential` |
| D-08 | S4 | `dist/` | 不是可发布的单一版本：15 个二进制都是 `23fb901`，但 `dist/packages/*` 全是 tag `4148562`（Oct 14）的产物且缺 `SHA256SUMS.sig`——`verify.go:223-228` 会直接判失败 | 实测（分面） | 按 §6 的六步重建 |
| D-09 | S4 | `CHANGELOG.md`；`ci.yml:353-361` | 只有 `## Unreleased`，无下一版具名节；CI 在 tag 时找不到对应节即拒绝发布 | 实测（分面） | 发布前加具名节 |
| D-10 | S4 | `DEPLOYMENT.md:254` / zh:145 | 暗示 Windows 也有 armv7/mips；实际 `targets()` 的 Windows 仅 3 架构（同文档 `:277` 自述 3 个） | 实测（分面） | 改示例 |
| D-11 | S4 | 两份 DEPLOYMENT 的包名示例 | 固定 `1.0.0`，与当前树及预发布拼写不符（实际 `sdautologin_1.3.0~alpha.2-1_amd64.deb` 等），照抄会 no such file | 实测（分面） | 改成「按下一条命令的输出替换」 |
| D-12 | S4 | `DEPLOYMENT.md:264` | 「mipsle 10.2→8.3 MiB」实际 10.75/8.50 MiB（11272385/8913089） | 实测（分面） | 更新数字 |
| D-13 | S4 | `DEPLOYMENT.md` `--settings` 说明 / zh:121 | 「the log prints」与 `cli.go:1438`（写 `os.Stderr`）及同文档「故意不写进 `logs/app.log`」不一致 | 实测（分面） | 统一为 stderr |
| D-14 | S4 | 两份 DEPLOYMENT 目录 | 都漏了自己第一节（D-05 的 webview 节） | 实测（分面） | 补目录项 |
| D-15 | S4 | 05-THIRD-PASS / 根目录二进制 | 05 说 `--ignored` 只有 3 个产物，实际 4 个（多 `SDAutoLogin.exe`）；根目录两二进制无 commit 戳 | 实测（分面） | 05 改数字；产物按 §6 处理 |
| D-16 | S4 | `dist/config.json`、`dist/logs/app.log` | `dist/` 混着运行期文件；`app.log` 第 9/11 行有修复前版本打印的 settings token（2026-10-21，已过期，accounts 为空） | 实测（分面） | 发布前清掉（§6 第 5 步） |
| D-17 | S4 | `docs/audit/00-SUMMARY.md` | 无指向 04/05 的索引，7 条 S1 全以「开放」口吻陈列（实际已在 01-FIXES 全关），读者无法判断现状 | 实测（分面） | 在 00 里加一行索引与现状说明（本轮只新建本文件，未改 00） |

---

## 3. 分面详述

### 3.1 凭据与本地边界（C）

**C-7（S2）——「已声明的能力在代码上不存在」**

可证伪断言：`syscall.Getxattr`/`syscall.ENODATA` 只在 linux 的 `syscall` 包里，而
`internal/config/protect_other.go` 的 build tag 是 `!windows`。

```
$ cd /var/tmp/sda-review-verify/repo
$ CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./internal/config
internal/config/protect_other.go:83:20: undefined: syscall.Getxattr
$ CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build ./internal/config
internal/config/protect_other.go:83:20: undefined: syscall.Getxattr
internal/config/protect_other.go:89:30: undefined: syscall.ENODATA
$ CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -tags notray -o /dev/null ./cmd/SDAutoLogin
internal/config/protect_other.go:83:20: undefined: syscall.Getxattr      # 只剩这一条
```

`-tags notray` 后 systray 的十几条 cgo 错全部消失，只剩 config 这条 ⇒ **与 cgo 无关、与宿主无关**，
真 macOS 上同样失败。

归因链（每一条都可独立核对）：

1. `README.md:30`「Tray icon on Windows, Linux and **macOS**」；`:496` 给
   `~/Library/LaunchAgents/com.sdautologin.plist`；`:561` 提 macOS keychain ⇒ 文档声明并承诺 macOS。
2. `tools/build/main.go:243 targets()` 只有 windows/linux 15 个目标；`:280` 的 darwin 分支只在
   **darwin 宿主**上跑 `buildFor` ⇒ 发布矩阵不含 darwin。
3. 门禁 `taskTest` 遍历 `targets()`（`main.go:431`）⇒ 结构上永远不会编 darwin。
4. `internal/tray/bus_darwin.go` 存在，`internal/config` 却在 darwin 编不过。
5. `git log --follow internal/config/protect_other.go` → 引入于 `09cb5bf`（2026-10-14，main 上），
   **不是这 6 个提交引入的**（`git diff --stat origin/main..HEAD` 不含该文件）。

**为什么它能一直没被发现**：发布矩阵不含 darwin + 门禁按矩阵遍历 + 本地 `go build ./...` 只编宿主+ 历轮把 darwin 红线归因于
systray cgo（`00-SUMMARY.md:188` 只测了 `./internal/tray` 与 `./internal/platform`，从未跑 `GOOS=darwin ./internal/config`）+ 无 macOS runner。

**要更正的既有陈述（两处，都属「误导性」而非纯假）**：
- `05-THIRD-PASS.md:32`「darwin/freebsd 只证到编译」——本轮新增的 `termios_bsd.go`/`password_other.go` 在 darwin/amd64、
  darwin/arm64、freebsd、openbsd、netbsd、dragonfly 上**确实可编译**（逐一实测），但整棵树在 config 处就停 ⇒ 该句对「新文件」为真、对「程序」为假。
- `tools/build/main.go:279` 注释「The macOS tray needs cgo, so it cannot be cross compiled from here」
  ——实际阻塞点是 config 的 `Getxattr`，不是 cgo；`-tags notray` 已经把 cgo 这条排除掉。

附带（同一次交叉编译发现，级别低于本表）：`password_other.go:64` 的 `syscall.SIGHUP` 在 js/wasm
不存在、`syscall.SIGQUIT` 在 plan9 不存在 ⇒ `termios_other.go:1-13` 声称这些平台「原样编译」不成立。

修法（未实施）：把 ACL 一段拆成 `protect_linux.go` + 其他 unix 的桩（返回 `accessListUnknown`，页面如实说「查不到」，
**不要报 `accessListNone`**），或 vendor `golang.org/x/sys/unix`；门禁补
`GOOS=darwin GOARCH=arm64 go build -tags notray ./cmd/SDAutoLogin` 与 freebsd；同时改 05 与 00 的措辞。

**其余（S4，分面实测）**：

- **C-8**：`peeruid_linux.go:102-119` 只解析 `fields[1]/[2]/[7]`，从不看 `fields[3]`。合成表实测：TIME_WAIT 行（uid 0）在前 →
  `uid=0/true`；ESTABLISHED 行在前 → `uid=1000/true`。

  真实内核上客户端先关后 `/proc/net/tcp` 出现 `0100007F:… 06 … 0`，`SO_REUSEADDR` 复用后该行消失 ⇒未构造出两行共存，
  **不主张可达绕过**，属加固项。正向是 fail-closed（查不到行即拒绝）。
- **C-9**：见 §2.1 与附录 A.1 的裁决。
- **C-10/D-02、C-11**：见 §2.1 与 §4。

### 3.2 门户协议与登录循环（P）

**P-1（S3）——generation 守卫只丢答复，收不回请求（条件式）**

结构：`stopLocked` 的等待上限是 `stopWaitTimeout = 30 * time.Second`（`service.go:230`），注释自认「the portal client has no
context to cancel」（`:444`）；`portal.Client` 的 `get()` 用 `http.NewRequest`，没有 ctx（`portal.go:581`）。因此 Stop
到期放弃后，在途的 login POST 仍在路上。

可达条件（必须一起写，否则结论是错的）：

- 默认 `HTTPTimeoutSeconds = 6`（`config.go:252`）时，单次 login 不可能超过 30s，**Stop 会等它
  结束再返回，不产生第二次 login**；
- 当 `httpTimeoutSeconds > 30`（受支持的配置，上限 `15*60 = 900`，`config.go:196`）时，或一轮内
  多个请求累计超过 Stop 的等待上限时，**Restart 必然发出第 2 次 login POST**。

实测（自建探针，副本 `internal/service/zz_verify_probe_test.go`）：

```
$ TMPDIR=/var/tmp/s go test -count=1 -run TestVerifyStopDuringLoginThenRestartPostsTwice -v ./internal/service/
Stop returned after 501ms; portal received 2 login POSTs: [,0,s0000001@zgyd ,0,s0000002@zgyd]
$ TMPDIR=/var/tmp/s go test -count=1 -run TestVerifyStopWaitsTheShippedBound -v ./internal/service/
shipped stop bound: Stop returned after 30.02s; login POSTs: [,0,s0000001@zgyd ,0,s0000002@zgyd]
```

（第一版把 `stopWaitTimeout` 缩到 500ms；第二版**不改任何测试钩子**，只让门户挂住 login，
`httpTimeoutSeconds=60`——这是配置校验允许的值。两版都给门户发了两次登录，第一次是旧账号，第二次是 `Restart` 后的新账号。）

建议修法（未实施）：`portal.Client` 增加 per-run context（`http.NewRequestWithContext`），`service.startLocked` 里创建、
`stopLocked` 里 cancel——`updateCtx` 已是同款模式。修好后 P-2/P-3 一并消失；现有 generation 守卫仍应保留在答复侧。

**其余（S4）**：

- **P-2/P-3**（分面实测）：同一窗口的两个后果——旧 login 晚于新 login 落地会把会话覆盖回已删账号；
  门户回 `ret_code=2`「IP 已在线」时面板报 Error 而会话在线。都随 P-1 的 ctx 修复消失。
- **P-4**（分面实测）：`transient()` 把「无 `ret_code`/未知码」当门户故障 ⇒ 条目不进冷却，且同一轮不再试后面的账号；2
  账号实测只提交第 1 个。真实 Dr.COM 会回 `ret_code`，所以这条的触发面窄，但分类逻辑本身是错的。
- **P-5**（分面实测）：`Retry-After` 仍未尊重（503 + `Retry-After: 120` → 下一轮 1.12s）。
- **P-6**（读码）：01-FIXES 刻意未修 #3 的成本被高估——取消不需要 `LoginResult` 字段，只需 Client
  的 per-run ctx。
- **P-7**（复现）：删 `service.go:966-969` 或 `:987-991`，仓库全套 `EXIT=0`；自建探针在删前者后
  报 2 次 login POST。两处守卫今天都没有测试钉住。
- **P-8**（读码）：`Known=false` 与「无地址也值得一试」两层政策不一致，后者从自动路径不可达。

**正面**：R-2 之后 `interval` 语义成立（慢门户 + interval=1s 实测每轮开始相距 1.604s，连续两轮同值），
不会退化为背靠背轮询；F-05/F-06/F-07 的守卫仍在（变异全红）。

### 3.3 供应链与发布管线（F）

**F-09（S2）——发布不等测试**

```
$ grep -c "needs:" .gitea/workflows/ci.yml
0
$ grep -n "^  [a-z-]*:" .gitea/workflows/ci.yml
16:  push:   33:  test:   121:  test-windows:   171:  packages:   540:  test-windows-wine:
$ sed -n '305,315p' .gitea/workflows/ci.yml     # publish 的 if 只有 startsWith(github.ref,'refs/tags/v')
$ sed -n '262p;284p;298p' .gitea/workflows/ci.yml
        run: go run ./tools/build packages
        run: go run ./tools/build sign
        run: go run ./tools/build verify
```

`packages` job 本身不含任何 `go test`，四个 job 并列。推一个 `v*` tag、同时把任一测试改红 ⇒
`test` 红，`packages` 照样 pack→sign→verify→publish。修法见总览。

**F-10（S3，只能读码）——任何 main 的祖先提交都能被 tag 并替换已发布字节**

```
$ git rev-list origin/main | wc -l                                  # 194
$ # 逐提交看它自己的 ci.yml 有没有 is-ancestor 判据
$ for s in $(git rev-list origin/main); do git show $s:.gitea/workflows/ci.yml 2>/dev/null | grep -q is-ancestor || c=$((c+1)); done; echo $c
182                                     # 判据由 04db142 引入，在 main 上
$ git merge-base --is-ancestor 08de6a9 origin/main                  # no
$ git merge-base --is-ancestor HEAD origin/main                     # no
```

判据原文（`ci.yml:232-241`）是 `git merge-base --is-ancestor HEAD refs/remotes/origin/main`，它对 main 的**任一祖先**恒真。
publish 对同名附件先 DELETE 再 upload（`:436-444`）。

`docs/DEPLOYMENT.md:353-365` 只说明「谁」能建 tag，没说「哪个提交」能被 tag，也没说重打 tag 会替换已发布字节。

修法：判据改成 `git merge-base --is-ancestor origin/main HEAD`；publish 对已存在的同名附件比对 digest，不同即失败；把「已发布版本不可变」写进部署文档。

**F-11（S3）——上传集合 ⊋ 被签名清单集合**

```
$ grep -rn "ParseChecksums" tools/build/
tools/build/signing.go:182: ...        # verify.go 全文 0 次
$ sed -n '105,120p' tools/build/verify.go   # 认不出的名字：打印 "? … no format goes by that name" → continue
```

探针（副本 `tools/build/zz_verify_probe_test.go`，往临时 `dist/packages` 注入
`notes.txt` + 当前版本 amd64 deb + 旧版本 mips deb）：

```
--  notes.txt: no format of this build names a file that way, left out of SHA256SUMS
--  sdautologin_1.3.0~alpha.1-1_mips.deb: … left out of SHA256SUMS
SHA256SUMS: <一行> sdautologin_1.3.0~alpha.2-1_amd64.deb
verifyOnePackagePerFormat: nil
the publish glob dist/packages/* would upload 2 file(s) that no SHA256SUMS line names:
  [notes.txt sdautologin_1.3.0~alpha.1-1_mips.deb]
```

`notes.txt` 走 `verify.go:112` 的 default 分支只打印不失败（端到端必绿）；孤儿**真**包会通过
`verifyOnePackagePerFormat`，`dpkg-deb` 也能读真包。修法见总览。

**F-12（S3）——门禁证明什么、不证明什么**

两次门禁实测（都在副本内，`TMPDIR=/var/tmp/s`）：

跑 1——三处真回归同时打入（386 uid 读错字段、darwin 文件类型错、Windows 去掉 `PROTECTED_DACL`）：

```
$ go run ./tools/build test
== test done
GATE-EXIT=0
```

跑 2——三个盲区同时打入（`//go:build linux && 386` 的测试文件语法错、`//go:build windows && 386`
的测试文件语法错、`notrayTag = "notrayy"`、从 `targets()` 删掉 linux/386）：

```
$ go run ./tools/build test
… 13 条 go build（8 base + 5 notray，标签是 -tags notrayy）
== test done
GATE-EXIT=0
$ GOOS=linux GOARCH=386 CGO_ENABLED=0 go vet ./...
internal/platform/zzprobe_386_test.go:5:1: expected declaration, found this      # exit 1
$ GOOS=windows GOARCH=386 CGO_ENABLED=0 go vet ./...
internal/platform/zzprobe_win386_test.go:5:1: expected declaration, found this  # exit 1
$ go list -tags notrayy -f '{{.GoFiles}}' ./internal/tray
[… tray_unix.go …]        # 六个「无托盘」产物变成带托盘
$ go list -tags notray  -f '{{.GoFiles}}' ./internal/tray
[… tray_other.go …]
$ grep -rn "targets()\|notray" --include=*_test.go tools/build/
（空）
```

它抓得到什么（第三轮已证明，本轮复核）：**只在某架构编到的源文件**、**被引用的 cgo 依赖**。它抓不到什么：
**任何非宿主架构的测试文件**、**`-tags` 是否起作用**、**矩阵本身是否被改小**。修法见总览。

**F-16（S3）——默认 CI 绿不证明 Windows（有测试也没人跑）**

```
$ sed -n '121,123p' .gitea/workflows/ci.yml   # test-windows: if: vars.WINDOWS_RUNNER == 'true'
$ sed -n '606,620p' .gitea/workflows/ci.yml   # wine 只编 GOOS=windows GOARCH=amd64；-test.skip 两条
$ sed -n '166,169p' .gitea/workflows/ci.yml   # 真机 job 的 go test ./... 不带 -race
```

决定性实测（把 Windows DACL 变异打进 `internal/config/protect_windows.go`）：

```
$ CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o cfgtest.exe ./internal/config/
$ env -u TMPDIR WINEDEBUG=-all wine64 ./cfgtest.exe -test.count=1 -test.skip '(TestAPasswordFileThatIsALinkIsFollowed|TestThePerUserConfigDirectoryIsMadePrivate)'
PASS                                   # CI 的 wine job 就是这样跑的
$ CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o clitest.exe ./cmd/SDAutoLogin/
$ env -u TMPDIR WINEDEBUG=-all wine64 ./clitest.exe -test.count=1 -test.run TestThePerUserConfigDirectoryIsMadePrivate -test.v
--- FAIL: TestThePerUserConfigDirectoryIsMadePrivate
    cli_test.go:2502: … names 3 accounts, want the one this program runs as
    cli_test.go:2502: … is reachable by an account other than the one this program runs as: S-1-5-18
```

结论要写成「**测试存在，但 CI 按名跳过 + 真机 job 默认关 ⇒ 有测试也没人跑**」，不是「没有测试」。

**其余（S4）**：F-13（不核包内元数据版本）、F-14（浮动编译器/基础镜像）、F-15（vendor 无复核）。

### 3.4 界面与交互契约（U）

**U-01（S3）——「中英双语齐全」只守住了英文方向**

```
# 把 err.openLog 的中文措辞清空（i18n_web.go:233 → {"", "Could not open the log file"}）
$ go test -count=1 -run TestEveryRefusalNamesWordingThePageHas ./internal/app/   # ok
$ go test -count=1 ./internal/i18n/                                              # ok
# 同根补证：把 L() 的 CurrentLang()==LangZH 分支改成恒 false
$ go test ./internal/i18n/ ./internal/app/ ./internal/webui/ ./internal/tray/    # 全 ok
```

`ALL(LangZH)[key]` 在中文缺失时回退英文，测试取到的是非空的英文原文 ⇒ 恒过。修法见总览。

**U-02（S3）——拒绝键扫描已经漏掉真实键**

```
$ # 删掉 i18n_web.go:221 的 err.probeInvalid 整行（config.Validate 真会显示它）
$ go test -count=1 ./...
EXIT=0                                  # 13 个包 ok
$ # 现状里 err.saveFailed/err.newerVersion 走的是扫不到的形态（settings.go:1025-1031）：
$ #   key := "err.saveFailed"; … "errors": map[string]string{"_": key}
$ # 清空 err.saveFailed 的英文：
$ go test -count=1 ./internal/app/ ./internal/webui/   # ok
$ grep -n 'refusalKey' internal/app/page_contract_test.go
var refusalKey = regexp.MustCompile(`"error":\s*"(err\.[A-Za-z0-9]+)"`)
```

**U-03（S3）——autostart 的失败既不上契约也不可证伪**

```
$ # 探针：HOME=/proc/… 后 POST {"action":"autostart","value":true}
autostart write to an unwritable home: status=200 body={"autostart":{"enabled":false,"known":true},"ok":false}
$ # 变异：ok := platform.SetAutostart(req.Value) → ok := true
$ go test ./internal/app/ ./internal/webui/ ./internal/i18n/ ./internal/tray/   # 全 ok
$ grep -rn '"autostart"' internal/app/*_test.go internal/webui/*_test.go
# 只有结构体字段，没有任何 action 请求
```

**U-09（S3）——无总线兜底路径拿不到入口**

```
$ DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent-bus ./sda --home=… &   # 账户已配置
[WARN] no session bus to put a tray icon on (…), running without one
[INFO] settings page on http://127.0.0.1:40551, opened in the browser   # 无令牌；也没真的开浏览器
$ grep -c "token=" log                                                 # 0
$ curl -o /dev/null -w '%{http_code}' http://127.0.0.1:40551/          # 403
$ curl -o /dev/null -w '%{http_code}' http://127.0.0.1:40551/api/bootstrap  # 403
$ ./sda --home=…                                                        # 第二次
another instance is already running… / asking the running instance to open its settings page / exit 0
$ grep -c "for another copy" 第一份的日志                                # 0
```

**U-12（S3）——`AppState` 没有横跨读-改-写的临界区（既有缺口）**

```
$ # 确定性 lost update（副本 internal/app/zz_verify_reload_probe_test.go）
after the page's save: disk=bob memory=bob; after the reload's write: disk=alice memory=alice
LOST UPDATE: bob's save returned nil and is gone from disk and memory
$ # 真并发：Update vs Reload × 200 轮
2 of 200 rounds left the file on disk naming different accounts than AppState
```

`git log --oneline origin/main..HEAD -- internal/app/appstate.go` 为空 ⇒ 本分支未碰，属既有缺口。
页面「reload」（`settings.go:1132`）与保存可并发；SIGHUP（`main.go:557`）同一条路。

**其余（S4）**：U-04（页面三处吞/错报拒绝）、U-05（`/static/index.html` 无 meta 也发）、U-06（`configured` 无值断言）、
U-07（`data-i18n-ph` 无校验）、U-08（4 个死键）、U-10（未知态点击与语言切换滞后）、U-11（`brand.Icon(0)` panic）。

### 3.5 测试有效性（T）

36 条变异：28 变红、5 假绿、2 门禁级假绿、3 弃用。完整矩阵见 §7 与
`/var/tmp/sda-gate/T5-FINDINGS.md`。**结论是「绿的边界在平台之外」，不是「测试少」**：

- 386 的 uid 实现读错字段、darwin 新文件类型错、Windows 去掉 `PROTECTED_DACL`——三处同时打进
  副本后 `go run ./tools/build test` 仍 `GATE-EXIT=0`；
- `targets()` 删一项无测试变红；`notray` 标签打错无测试变红；
- i18n 中文分支关掉全绿；`configured` 写死为 true 全绿；`brand.Icon` 的 0 不 panic 无测试；
- `gofmt` 只在 tag 触发的 CI 里，本地门禁没有格式步骤。

### 3.6 文档与交付（D）

见 §2.2。两个 high 已进总览；其余 14 条在表里。`dist/` 的处理见 §6。

---

## 4. 文档 / 注释 / 测试名 说的 ≠ 代码做的

这一节是本仓历轮最值钱的部分，本轮继续按「原文 → 实际」列出。每条都给文件:行。

1. **`README.md:30`「Tray icon on Windows, Linux and macOS」**——macOS 在 HEAD 上构建不出来
   （`internal/config` 的 `Getxattr`，C-7）。
2. **`tools/build/main.go:279`「The macOS tray needs cgo, so it cannot be cross compiled from here」**
   ——阻塞点是 config，不是 cgo；`-tags notray` 后 cgo 全消失，config 那条还在。
3. **`05-THIRD-PASS.md:32`「darwin/freebsd 只证到编译」**——本轮新增文件确实能编译，整棵树不能；
   句子对新文件真、对程序假。
4. **`05-THIRD-PASS.md:91-92`「按九个目标各编译一次…尚未进 `tools/build test`」**——`cdeda85` 已做进，
   遍历的是 15 个目标（D-01）。这句还是本分支 `1a8ad45` 自己写的。
5. **`05-THIRD-PASS.md:32`（C-6 行）「跳过回读这条变异仍是绿的」**——`08de6a9` 加了可替换
   `confirmEcho` 与 `TestATerminalThatKeptTheEchoIsReportedAsUnhidden` 后已能变红（C-10/D-02）。
6. **`README.md:343`「Every setting the page offers can also be set here」**——`rememberPassword` 与
   `jsVersion` 只有页面能设；`--save` 只能把它打开，没有任何写法能关掉（C-11）。
7. **「所有失败键中英双语齐全」**（项目约定；05 的契约测试被当作它的守卫）——只守住英文方向；
   中文清空全绿（U-01）。
8. **`TestEveryRefusalNamesWordingThePageHas` 这个名字**——它只扫 `settings.go` 里字面量形态的
   `"error": "err.*"`；`errors:{_:key}`、变量键、带下划线的键都扫不到，且已漏掉真实键（U-02）。
9. **`TestAStopDuringACheckDoesNotSignInTwice` 这个名字**——它挂住的是 `online_list`，从不覆盖
   「停在 login POST 里」；两处 generation 守卫删掉任一都全套绿（P-1/P-7）。
10. **`service.go:444` 注释「the portal client has no context to cancel」**——自认的事实，正是 P-1
    的根；注释诚实，代码没跟上。
11. **`settings.go` 其他失败分支的形态（`500` + `error` 键，`:1077-1165`）**——`autostart` 失败返回
    `200 {"ok":false}` 且没有 `error` 键（U-03）。
12. **`password_other.go:52-56`「Nothing to put back - these are the settings it kept」**——对真实读者
    自洽；但它默认「回读不会说谎」，而该分支正是「回读说回显还开着」时进入的（C-9，裁决见附录 A.1）。
13. **`main.go:135` 的 `runFallback` 注释「The page is the only way into such a machine, so it is
    served here」**——服务起了，但地址不带令牌、页面全 403；日志还无条件说「opened in the browser」（U-09）。
14. **`docs/DEPLOYMENT.md:353-365`「the signing step runs only for a tag whose commit is on `main`」**
    ——`is-ancestor` 对任一祖先恒真，历史提交也能被签；文档没说这一点（F-10）。
15. **`docs/DEPLOYMENT.md:311`「one line per file」**——`writeChecksums` 会**有意漏掉**版本不匹配/
    认不出的文件；应写「one line per file of this build」（F-04 残留）。
16. **`00-SUMMARY.md:188`「macOS 连编译都没有…缺口在 systray 后端」**——只测了 tray 与 platform 两个包，
    没测 config；归因不完整（C-7）。

---

## 5. 仍然开放的与刻意不关的

- **F-08 Windows 真机 CI**：`test-windows` 已就位，缺 `vars.WINDOWS_RUNNER` 的 runner。默认 skipped 是有意选择，
  代价是默认绿不证明 Windows 代码被执行过。本轮 F-16 把它对**发布**的含义量化：这是发布门禁的问题，不只是测试覆盖的问题。
- **服务端 tag 保护**：工作流只能挡住「tag 不在 main 上」，挡不住有写权限者在 main 的历史上造 tag；
  「谁」能建 tag 只能在 Gitea 的 Tags/ruleset 里做，`docs/DEPLOYMENT.md` 已写明。
- **01-FIXES #1（明文 HTTP + 密码入 URL query）**：按用户要求保持门户协议兼容，只告警。未变。
- **01-FIXES #2（`Retry-After`）**：本轮 P-5 复核，仍未尊重；未在本轮修。
- **01-FIXES #3（取消在途请求）**：本轮 P-6 把成本重新估了一遍——不需要扩 `LoginResult`，
  只需 Client 的 per-run ctx；仍属刻意未修，因为要动 `portal.Client` 的接口。
- **01-FIXES #4 的版本自证**：`-X` 注入的 `BuildVersion` 让已装副本能自称任意版本；
  根治要把版本纳入被签字节，需要换二进制。
- **S4 的其余项**：C-8、C-9、C-11、P-2/P-3/P-4/P-5/P-7/P-8、F-13/F-14/F-15、U-04–U-08/U-10/U-11、
  D-03、D-05–D-17。每条都有独立的建议修法，未排进本轮。
- **`dist/` 的旧产物与运行期文件**：本轮只审查，不删、不重建（那是发布动作，见 §6）。

---

## 6. 发布前还差六步

当前 `dist/` 不是一个可发布的单一版本（D-08/D-09）。按顺序：

1. **下一版 CHANGELOG 具名节**：`CHANGELOG.md` 现在只有 `## Unreleased`；`ci.yml:353-361` 在 tag
   时找不到对应 `## vX` 段就拒绝发布。
2. **重建 packages**：`go run ./tools/build packages`（15 个目标 + 六种发行形态；当前
   `dist/packages/*` 全是 tag `4148562` 的产物）。
3. **签名**：`SDAUTOLOGIN_SIGNING_KEY=~/.config/sdautologin/signing.key go run ./tools/build sign`
   （生成 `SHA256SUMS.sig`；`sign` 会拒绝与 `publickey.go` 不符的密钥）。
4. **核对**：`go run ./tools/build verify`（需要 `dpkg-deb`、`rpm`、`bsdtar`；本机缺后两者时，
   这一步必须在有工具的机器上做，否则 verify 会报「有包无法读回」）。
5. **清掉运行期文件**：`dist/config.json` 与 `dist/logs/` 不属于发布物（D-16）；
   `git status --ignored` 会看到它们。
6. **打 tag**：从一个在 `main` 上（F-10 修好之前，至少是 main 尖端或其后）的提交打 `v*`；
   并在 Gitea 里配好 tag 保护（谁能建 tag）——这一步不在仓库里。

---

## 7. 假绿清单（test-auditor 的变异结果）

| 编号 | 位置 | 变异 | 期望 vs 实际 | 建议补的断言 |
|---|---|---|---|---|
| T-01 | `main.go:431-436` + `peercred_linux_386.go:35` | 386 的 uid 从 `buf[4:8]` 读成 `buf[0:4]`（pid） | 门禁应红；**实际 `GATE-EXIT=0`**；`GOARCH=386 go test` 才红（`peer uid = 2108916, want 1000`） | 对 386/arm 跑 `go test -c` 或真跑 |
| T-02 | `cmd/SDAutoLogin/termios_bsd.go`（本轮新增） | 文件尾追加类型错 | 门禁应红；**实际 `GATE-EXIT=0`**；`GOOS=darwin go build ./cmd/SDAutoLogin` 在 config 处就停，读不到该文件 | 让 darwin 至少能编到该文件（或单文件 vet） |
| T-03 | `internal/config/protect_windows.go:37` | 去掉 `PROTECTED_DACL_SECURITY_INFORMATION` | 门禁应红；**实际本机绿，wine 下按 CI 名单也绿**；不跳过时 `TestThePerUserConfigDirectoryIsMadePrivate` 红 | 真机 job 变 tag 前置（F-16） |
| T-04 | `main.go:243-270 targets()` | 删掉 linux/386 | 应有测试红；**实际 tools/build 测试全绿** | 断言 15 个目标的完整集合 |
| T-05 | `ci.yml:86-95` | （判据缺口） | `gofmt -l` 只在 tag 触发的 CI 里，本地门禁没有 | 把 `gofmt -l` 并入 `taskTest` |
| T-06 | `i18n.go` `L()` | 中文分支恒 false | i18n 应红；**实际 ok** | `SetLang(LangZH)` 后断言 `L(k) == ALL(LangZH)[k]` 且 `!= ALL(LangEN)[k]` |
| T-07 | `internal/app/payload.go:70` | `Arch()` 恒 `"amd64"` | 应红；**实际 app 全绿** | 断言 status/版本行的 arch 与 `runtime.GOARCH` 一致 |
| T-08 | `portal.go` `looksLikePortal` | 恒 true | 应红；**实际 portal 全绿** | 补自定义 `--probe-url` 返回 200 普通 HTML 的用例 |
| T-09 | 测试环境 | `TMPDIR` 路径过长 | 机制成立：`sun_path` 上限；`/var/tmp/sda-gate` 实测 103 字节 **PASS**，加长到 `/var/tmp/sda-gate-longer-still` 才 `bind: invalid argument` | 在 `listenSettingsSocket` 里对过长路径回退到抽象命名空间，或测试显式用短目录 |

门禁级结论（T-01/T-02/T-03 同打仍绿）见 §3.3 的 F-12 跑 1。

---

## 8. 本轮复核通过 / 未回归（正面结论）

- **05 声称已修的三条供应链项都真的闭合**（第三轮实测、本轮复核）：F-03 成员选择单一判据（`ProgramMember` 被 install 与 verify
  共用，且有「同输入同判」的测试）；F-04 `writeChecksums` 描述的是**这一版**（注入旧版本/垃圾文件会打印 `left out`）；F-02
  `Latest` 取被签名清单的拼写（`listed.Tag()`，有测试）。
- **`cdeda85` 的逐目标编译确实覆盖 15 个目标**，且抓得到「只在某架构编到的源文件」与「被引用的
  cgo 依赖」（第三轮已实测；本轮基线 15 条构建、`GATE-EXIT=0`）。
- **386 的 socketcall 在运行期通过**：`TMPDIR=/tmp GOARCH=386 CGO_ENABLED=0 go test ./internal/platform`
  → ok，`TestSocketPeerUIDNamesThisProcessAtTheOtherEnd` 断言 uid == `os.Getuid()`。
- **R-1（HttpOnly + 令牌轮换）与 R-7（autostart 三态）未回归**：cookie `HttpOnly; SameSite=Strict`、
  入口令牌用掉即失效；同源/CSRF 五种形态全部 403；CSP 与安全头齐全（分面实测）。
- **`interval` 语义成立**：慢门户下每轮开始相距 1.604s，不退化为背靠背轮询。
- **C-1/C-2/C-3/C-5/C-4 的守卫仍在**（删判据会红；`--password-file --save` 不再翻
  `rememberPassword`；裸词不回显）。
- **05 的 F-05/F-06/F-07 守卫仍在**（改 `page=""`、`portalPageKey` 去端口、`validMAC` 恒真 → 全红）。
- **下载路径与签名顺序**：base 主机固定 + 仅 https（回环例外）+ 重定向不换 host/scheme；
  packages → sign → verify 的顺序正确，`sign` 核密钥与 `publickey.go` 一致。
- **Dockerfile / .dockerignore**：COPY 逐项点名，`.git`/`dist/`/`config.json`/`logs/` 不进上下文，
  `**/*.key|pem|p12|pfx` 用的是带 `**/` 的写法，运行期 `USER 65534`。
- **i18n 的 `state.*` 一族被偶然守住**（`state_test.go:60` 比较 zh≠en）——是「偶然」，不是设计。

---

## 9. 附录

### A. 已剔除 / 已改判的候选结论

**A.1 C-9：原文「注释与实测矛盾」不成立，改判 S4 防御性建议。**

可复现的部分：把 `confirmEcho` 换成「说谎的读者」（返回 `saved | ECHO`）后，`echoOff` 返回
`restore=nil, ok=false`，而内核 ECHO 仍是关的：

```
with a reader that lies about the echo: ok=false restore=false kernel ECHO=false
```

但用**出厂读者**实测：

```
with the shipped reader: write cleared ECHO, read back ECHO=false
```

即「写落地 ⇒ 读回落地」；真内核不可能在写落地时让 `back.Lflag&ECHO != 0`。一旦该分支真被触发，终端此刻的 echo 就是开着的——「nothing to put back」自洽。

所以论点是「**该分支不防御读者本身有 bug**」，不是「注释与实测矛盾」；t1 的 pty
实测用的是测试替身（`TestATerminalThatKeptTheEchoIsReportedAsUnhidden` 也是）。保留 S4 建议：`return nil, false` 前写回`saved`，成本为零。

**A.2 T-09：「`TMPDIR=/var/tmp/sda-gate` 会假红」数字不成立，机制成立。**

`/var/tmp/sda-gate` 下实测 socket 路径 103 字节，单跑该测试 **PASS**；把 TMPDIR 加长到 `/var/tmp/sda-gate-longer-still` 后才
`bind: invalid argument`。这是 `sun_path`（含 NUL 107）的**路径长度敏感性**，不是某个目录名。纪律（测试用短 TMPDIR）保留，具体数字修正。

**A.3 「P-1 无条件必然」的措辞被剔除。**

默认 `httpTimeoutSeconds=6` 时 Stop 会等 login 结束，不产生双登录；只有 Stop 放弃等待
（`httpTimeoutSeconds > 30`，或一轮累计超过 30s）时才「必然」。见 §3.2。

**A.4 「wine 下 Windows 无覆盖」的措辞被剔除。**

测试是存在的（`TestThePerUserConfigDirectoryIsMadePrivate`），且在 wine 下不按 CI 名单跳过时会红；
问题是 CI 按名跳过 + 真机 job 默认关。见 §3.3 的 F-16。

**A.5 「门禁抓不到 cgo 泄漏」不成立。**

第三轮实测：被引用的 cgo 依赖会让 arm64 构建报 `undefined: cgoHelper`；只是「存在一个没人引用的
cgo 文件」不会被抓（它被静默丢弃，二进制仍是纯 Go，无害）。

### B. 被推翻 / 修正的前提

1. 「darwin/freebsd 只证到编译」——本轮新增的终端文件确实能编译（6 个 BSD 目标逐一实测），
   但整棵树不能；旧句对新文件真、对程序假。
2. 「macOS 红线是 systray 的 cgo」——`-tags notray` 后 cgo 全消失，只剩 `internal/config` 的
   `Getxattr`；归因不完整（`main.go:279` 与 `00-SUMMARY:188` 都是这个口径）。
3. 「所有失败键中英双语齐全」——只守英文方向（U-01）。
4. 「设置页能设的每一项命令行也能设」——`rememberPassword`/`jsVersion` 是例外（C-11）。
5. 「`TMPDIR=/var/tmp/sda-gate` 会假红」——是路径长度问题，不是目录名（A.2）。

### C. 复现命令清单（第三方可直接重跑）

```bash
# 0) 取一份副本（不要在产品仓里改）
git clone --shared /home/zqlan/Developments/SDAutoLogin /var/tmp/sda-review-verify/repo
cd /var/tmp/sda-review-verify/repo
export TMPDIR=/var/tmp/s GOCACHE=/var/tmp/sda-gate/gocache
git fetch origin '+refs/heads/*:refs/remotes/origin/*'

# 1) 基线
go test -race -count=1 ./...                       # 13 包 ok
go run ./tools/build test                          # == test done / GATE-EXIT=0（15 条 go build）

# 2) C-7
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./internal/config
CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build ./internal/config
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -tags notray -o /dev/null ./cmd/SDAutoLogin

# 3) P-1（自建探针，副本内）
go test -count=1 -run TestVerifyStopDuringLoginThenRestartPostsTwice -v ./internal/service/
go test -count=1 -run TestVerifyStopWaitsTheShippedBound -v ./internal/service/    # 约 31s

# 4) P-7（删守卫）
#    删 service.go:966-969 / :987-991 后：
go test -race -count=1 ./...                       # EXIT=0
go test -count=1 -run TestVerifyThePreLoginGuardHasNoTest -v ./internal/service/   # 变异后 2 次 login

# 5) F-10
git rev-list origin/main | wc -l
for s in $(git rev-list origin/main); do git show $s:.gitea/workflows/ci.yml 2>/dev/null | grep -q is-ancestor || c=$((c+1)); done; echo $c
git merge-base --is-ancestor 08de6a9 origin/main; echo $?

# 6) F-11
grep -rn "ParseChecksums" tools/build/
go test -count=1 -run TestVerifyTheSignedListAndTheUploadedSetDiffer -v ./tools/build/

# 7) F-12（门禁跑 1：三处真回归）
sed -i 's/buf\[4:8\]/buf[0:4]/' internal/platform/peercred_linux_386.go
printf '\nfunc deliberateTypeErrorForTheAudit() int { return "not an int" }\n' >> cmd/SDAutoLogin/termios_bsd.go
sed -i 's/|windows.PROTECTED_DACL_SECURITY_INFORMATION//' internal/config/protect_windows.go
go run ./tools/build test                          # GATE-EXIT=0

# 8) F-16
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o cfgtest.exe ./internal/config/
env -u TMPDIR WINEDEBUG=-all wine64 ./cfgtest.exe -test.count=1 \
  -test.skip '(TestAPasswordFileThatIsALinkIsFollowed|TestThePerUserConfigDirectoryIsMadePrivate)'   # PASS
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o clitest.exe ./cmd/SDAutoLogin/
env -u TMPDIR WINEDEBUG=-all wine64 ./clitest.exe -test.count=1 \
  -test.run TestThePerUserConfigDirectoryIsMadePrivate -test.v                                      # FAIL

# 9) U-01/U-02（改字表后跑）
go test -count=1 -run TestEveryRefusalNamesWordingThePageHas ./internal/app/
go test -count=1 ./...
```

（P-1/P-7/U-03/U-12 的探针源码在 `/var/tmp/sda-review-verify/repo` 的 `zz_verify_*_test.go`
与 `/var/tmp/sda-review-verify/probes/`；它们是副本内的文件，不在产品仓。）

### D. 本轮验收命令与输出

```
gofmt -l cmd internal tools               → 空（本轮实跑）
go test -race -count=1 ./...              → 13 个包 ok（本轮实跑）
go run ./tools/build test                 → 15 条 go build；== test done；GATE-EXIT=0
                                             （该任务内含 go vet ./... 与 GOOS=windows go vet ./...）
```

（以上在 `23fb901` 的产品仓上跑；变异实验全部在副本内，产品仓 `git status --porcelain` 收尾为
`?? .agent-teams/`。）

### E. 覆盖声明与盲区

**已覆盖**：六个面（C/P/F/U/T/D）逐条给 `file:line`；全部 S1/S2/S3 由第七名独立复现
（0×S1、2×S2、10 条产品 S3 + 2 条文档 S3）；36 条变异；F-02/F-03/F-04 与 cdeda85 的复核。

**未覆盖 / 无法验证**：真实门户行为（并发登录、`ret_code=2`、HTTPS 支持）；Windows 真机（只有 wine，且 windows/386、arm64
不执行）；darwin/freebsd 运行期（基线即红，只交叉编译）；托盘点击与页面 JS（无 GUI/JS 引擎）；端到端
`tools/build verify`（无 root，缺 `rpm`/`bsdtar`）；`winres/*.syso` 的二进制内容未解码；依赖 CVE 未评估。

### F. 与 01–05 的对照

| 前轮条目 | 本轮结论 |
|---|---|
| 05 F-02 / F-03 / F-04 | **闭合**（第三轮实测，本轮复核；各有测试守着） |
| 05 F-01（签名只按 ref） | 部分闭合：`04db142` 加了「是 main 的祖先」判据，但 F-10 说明它不阻止历史提交；服务端 tag 保护仍开放 |
| 05 F-08（Windows 真机） | 仍开放；本轮 F-16 把「默认 CI 绿不证明 Windows」量化，并给出与 F-09 相同的修法 |
| 05 R-1 / R-7 | 未回归（分面实测） |
| 05 R-2（Stop/Restart 重复登录） | 续集：P-1（login 在途 + 30s 上限）、P-7（守卫无测试） |
| 05 R-4（契约测试只比键名） | 续集：U-01/U-02（中文方向与扫描绕过） |
| 05 C-6（stty） | 已修；其新代码带出 C-9（S4）与 C-10（05 措辞） |
| 05 D-1/D-2/D-3（交付面） | D-01/D-04 是新的两处；D-07 说明「秘密不该放 argv」仍未贯彻到示例 |
| 01-FIXES 刻意未修 #1–#4 | 全部仍成立；P-5/P-6 把 #2/#3 的成本重新估了一遍（#3 比记录的便宜） |
| 00-SUMMARY 的 7×S1 | 按 01-FIXES 已全关；本轮不再重开，只更正其「macOS 归因」一处（C-7） |

### G. 本轮的副作用披露

- 交付面审查者为核对产物自述版本执行了 `dist/` 下 12 个 linux 产物与根目录二进制，各自向
  `dist/logs/app.log`、`logs/app.log` 追加一行启动日志；两个文件均 gitignored，未改任何被跟踪文件。
- 其余五个面与独立复现的所有变异、构建、二进制运行都在 `/var/tmp/sda-review-*` 副本内；
  产品仓零写入，HEAD 与开工一致。

---

## 10. 处置（修复轮验收）

修复轮把 49 条落成 10 个补丁（按面），验收在一份**干净 23fb901 副本**上做：`/var/tmp/fix-verify`（clone 后 checkout
`23fb901`，先把当时的 `06-FOURTH-PASS.md` 作为基线提交）。每个补丁依次 `git apply --check` → `git apply`，全部无冲突；**没有改写任何人的代码**。

### 10.1 补丁应用记录

| # | 补丁 | 变更 | 结果 |
|---|---|---|---|
| 1 | `supply.patch` | 11 files, +1116/−53（`tools/build/`、`.gitea/workflows/ci.yml`） | applied |
| 2 | `creds.patch` | 10 files, +333/−103（`internal/config`、`platform/peeruid_linux.go`、`cmd/password_other.go`） | applied |
| 3 | `portal.patch` | 4 files, +717/−30（`internal/portal`、`internal/service`） | applied |
| 4 | `ui.patch` | 24 files, +1295/−96（`app`/`webui`/`i18n`/`tray`/`brand`、`cmd/main.go`） | applied |
| 5 | `gate-darwin.patch` | 1 file, +56/−1（`tools/build/main.go`） | applied |
| 6 | `term.patch` | 11 files, +258/−131（新增 `internal/term`，`cmd` 侧只剩一行调用） | applied |
| 7 | `acl-win-test.patch` | 1 file, +303（`internal/config/protect_windows_test.go`） | applied |
| 8 | `gate-arch.patch` | 2 files, +64/−17（`tools/build/main.go`、`ci.yml`） | applied |
| 9 | `docs.patch` | 9 files, +623/−88（两份 README、两份 DEPLOYMENT、两份 CHANGELOG、00/01/05） | applied |
| 10 | `docs2.patch` | 6 files, +80/−33（`internal/term`、门禁终态、386 执行前提） | applied |
| 11 | `verify.patch` | 本文件 §10–§13（第 11 个补丁，只动 `06-FOURTH-PASS.md`） | 本轮交付 |

合并后 `git status --short` = 45 个已跟踪条目（41 个修改 + 4 个删除）+ 20 个未跟踪条目
（`internal/term/` 计一个目录条目，另有 `tools/build/` 的 8 个新文件），见 §13。

每个补丁应用后 `git status --short` 的**已跟踪**条目数依次为 3、8、12、31、31、35、35、35、44、44；未跟踪条目（`??`）随
`supply`（`tools/build` 的新文件）、`creds`（ACL 三文件）、`ui`（新测试）、`term`（`internal/term/`）与 `acl-win-test` 增加，最终 20 条。

### 10.2 S2 / S3（12 条）

| 编号 | 级别 | 处置 | 证据 |
|---|---|---|---|
| C-7 | S2 | **已修** | `internal/config` 的 ACL 拆成 `acl_linux.go`（`Getxattr`/`ENODATA`）与 `acl_other.go`（返回 `accessListUnknown`）；`GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./internal/config ./internal/term` → OK；门禁日志含 `darwin/arm64 … ./internal/config`；把 `syscall.Getxattr` 放回 `acl_other.go` ⇒ 门禁红：`== test failed: darwin/arm64 does not build: internal/config` |
| F-09 | S2 | **已修** | `ci.yml:258` `needs: [test, test-windows-wine]`；`packages` 不再与 `test` 并列发布 |
| P-1 | S3 | **已修** | `portal.Client` 带 per-run ctx（`NewClientWithContext`/`WithContext`；`get()` 用 `http.NewRequestWithContext`），`service.startLocked` 建 `runCtx`、`stopLocked` 调 `cancelRun`；`TestARestartWhileALoginIsInFlightLeavesOneLogin` PASS；把 `NewRequestWithContext` 改回 `NewRequest` ⇒ 该测试红：`Stop returned after 30.02s … want the request cancelled` |
| F-10 | S3 | **已修** | 新增 `tools/build/tagcheck.go`（`TAG_COMMIT`/`MAIN_COMMIT`，要求 tag 指向 **main 尖端**），CI 用 `go run ./tools/build taggate`；publish 对同名附件比对 sha256，不同即失败（`ci.yml:540-580`） |
| F-11 | S3 | **已修** | `verify_list.go` 读 `SHA256SUMS` 并核对目录集合；publish 的上传集合改为 `listed=$(sed -n 's/^[0-9a-f][0-9a-f]*  //p' dist/packages/SHA256SUMS)` + `SHA256SUMS`/`.sig`（`ci.yml:520-600`），不再 `dist/packages/*` |
| F-12 | S3 | **已修** | `targets_test.go` 断言 15 个目标与 `notray` 标签（`TestTheTagTheMatrixBuildsWithIsTheTagTheTraySourcesSelectOn`）；门禁对每个目标跑 `go vet ./...`；`notrayTag` 改成 `notrayy` ⇒ `go test ./tools/build/` 红（`targets_test.go:58/124`） |
| F-16 | S3 | **部分** | 新增 `windows-not-run` job（`vars.WINDOWS_RUNNER != 'true'` 时明确打印「这两条测试没有跑」）；但真机 job 仍需 runner，wine 仍按名跳过 `TestAPerUserConfigDirectoryIsMadePrivate`/`TestAPasswordFileThatIsALinkIsFollowed`（`ci.yml:766`），新 ACL 测试在 wine 下也按环境探测 SKIP |
| U-01 | S3 | **已修** | `i18n.MissingBoth()` + `words_test.go` 直读两张表；清空 `err.openLog` 中文 ⇒ `TestEveryKeyTheTableHoldsIsWrittenInBothLanguages` 红（`words_test.go:19`） |
| U-02 | S3 | **已修** | `refusalKeys` 单表 + `refusalLiteral` 扫 `settings.go` 与 `config.go`（`page_contract_test.go:343-420`）；删 `err.probeInvalid` 表项 ⇒ 红：`… is in refusalKeys, which the string table does not hold` |
| U-03 | S3 | **已修** | `autostart` 失败改 `500` + `err.autostartFailed` + `autostart` 载荷（`settings.go:1207-1220`）；测试 `TestAStartupEntryThatCannotBeWrittenIsRefused` / `TestAStartupEntryThatIsWrittenIsAnsweredOK` |
| U-09 | S3 | **已修**（无自动测试） | `runFallback` 的 `announce`：日志只写端口，令牌化地址写 stderr，且注明「one opening」；实测 `DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent-bus` 启动 ⇒ stderr 有 `?token=…`，日志 `settings page on 127.0.0.1:PORT, no tray in this run` 无 `token=` |
| U-12 | S3 | **已修** | `AppState` 加 `writeMu`，`Reload` 与 `Update` 都走 `updateLocked`；`appstate_lock_test.go` 五条；删掉两处 `writeMu` ⇒ `TestTwoSavesAtOnceLeaveOneConfiguration` / `TestAReloadDoesNotPutTheOldTextBack` 立即红 |

### 10.3 其余产品 S4（21 条）

| 编号 | 级别 | 处置 | 证据 |
|---|---|---|---|
| C-8 | S4 | **已修** | `peeruid_linux.go:134` `if fields[3] != tcpStateEstablished { continue }`；测试 `TestAClosedSocketInTheTableDoesNotNameThePeer`、`TestTwoLiveRowsForOnePairAreRefused` |
| C-9 | S4 | **已修** | `internal/term/echo_other.go` 的 kept-echo 分支也 `writeTermios(fd, saved)`（四处写回）；删掉该行 ⇒ `TestATerminalThatKeptTheEchoIsReportedAsUnhidden` 红：`termios_linux_test.go:220 … the branch that reports the echo as still on did not write the saved settings back` |
| C-10 / D-02 | S4 | **已修** | `05-THIRD-PASS.md:32` 改为「**当时**仍是绿的——该缺口已由同分支 `08de6a9` 关闭」 |
| C-11 | S4 | **已修**（文档） | `README.md:346` / `README.zh-CN.md:313` 改为 33 个选项并列出例外 `rememberPassword`/`jsVersion`；未加 CLI 选项（finding 允许的二选一） |
| P-2 | S4 | **已修** | 同 P-1 的 ctx 取消；`TestARestartWhileALoginIsInFlightLeavesOneLogin` 断言门户会话只留新账号、旧登录 `aborted` |
| P-3 | S4 | **已修** | 同 P-1；`service_test.go:2527` 的 `ret_code=2`「IP 已在线」测试 |
| P-4 | S4 | **已修** | `transient()` 的 `case ""` 改为 `return !res.Parsed`；`TestAnAuthFailureWithoutACodeIsLeftAloneAndTheNextAccountIsTried` PASS；改回 `return true` ⇒ 红：`want the second account tried` |
| P-5 | S4 | **未修** | 全树无 `Retry-After`/`RetryAfter`（`grep -rn` 为空）；属 01-FIXES 刻意未修 #2，本轮未动 |
| P-6 | S4 | **已修** | 取消在途请求由 Client 的 per-run ctx 实现，不需要扩 `LoginResult` |
| P-7 | S4 | **已修** | 新测试四连：`TestARestartWhileALoginIsInFlightLeavesOneLogin`、`TestAStoppedLoopDoesNotSubmitTheNextAccount`、`TestAStoppedLoopDoesNotReadTheLoginBack`、`TestARoundOfAStoppedLoopPublishesNothing` |
| P-8 | S4 | **已修**（读码） | `portal.Login` 的空地址分支改为写明「自动路径到不了这里（`Known=false` 不重登），这是设置页的手动尝试」，两层政策不再是没说清的矛盾 |
| F-13 | S4 | **已修** | `verify_meta.go`：`dpkg-deb -f … Version`、`rpm -qp --qf`、读 `.PKGINFO` 的 `pkgver`，与 `nameVersion(format)` 比对（`verifyPackageVersions`） |
| F-14 | S4 | **未修** | `Dockerfile:34/49` 仍是 `golang:1.26` / `alpine:3.21` 浮动 tag，无 `@sha256` |
| F-15 | S4 | **未修** | 无 `go mod vendor && git diff --exit-code -- vendor` 类检查（`grep vendor tools/build/*.go` 只有注释） |
| U-04 | S4 | **已修** | `app.js` 的 quit / `switchLanguage` / 更新按钮都读答案并走 `toastRefusal`；测试 `TestTheExitButtonDoesNotClaimAQuitThatDidNotHappen`、`TestTheLanguageSwitchReportsARefusedBootstrap`、`TestTheUpdateButtonReadsItsRefusal` |
| U-05 | S4 | **已修** | `settings.go:576` 对 `/static/` 与 `/static/index.html` 直接 404；测试 `TestTheStaticPathsDoNotServeTheDocument` |
| U-06 | S4 | **已修** | `TestThePageIsToldWhetherAnythingIsConfigured`（无账号/有账号/口令文件三态） |
| U-07 | S4 | **已修** | `assets_test.go:22` 的 `placeholderText` 正则 + `TestThePlaceholdersNameKeysTheTableHolds` |
| U-08 | S4 | **已修** | 四个死键已删（`grep acct.custom.hint/status.state/test.title/test.entry` 为空）；`internal/i18n/unused_test.go` 的 `TestEveryKeyIsReachedByTheProgram` 扫全表 |
| U-10 | S4 | **已修** | `internal/tray/menu.go` 的 `autostartLine`/`autostartClick` 都读 `known`；测试 `TestAClickOnAStartupEntryThatCouldNotBeReadWritesIt`、`TestTheStatusLineFollowsTheInterfaceLanguage` |
| U-11 | S4 | **已修** | `downscale` 的 `if factor < 1 { factor = 1 }`；测试 `TestASizeThatCannotBeDrawnIsTheSmallestMark` |

### 10.4 文档与交付（16 条）

| 编号 | 级别 | 处置 | 证据 |
|---|---|---|---|
| D-01 | S3 | **已修** | `05-THIRD-PASS.md:97`：删「尚未进」、写明 15 个目标与 `cdeda85` 的 `taskTest` |
| D-04 | S3 | **已修** | `README.zh-CN.md` 四个选项各 1 次（EN 1/1/1/2、ZH 1/1/1/2），含解析期 exit 2、`--app` 的令牌、`-tags webview` |
| D-03 | S4 | **已修** | 两份 README 的 test 行改为 gofmt/go vet/全部目标/macOS/386/race（`README.md:107`、`README.zh-CN.md:94`） |
| D-05 | S4 | **已修** | 两份 DEPLOYMENT 的 `webview` 各 4 次，中文新增整节「自带窗口的构建」 |
| D-06 | S4 | **已修** | 两份 README 的 Project layout 补 `internal/update/` 与 `packaging/deb/`（`README.md:632/638`、`README.zh-CN.md:545/551`） |
| D-07 | S4 | **已修** | 两份 DEPLOYMENT 的配置示例里已无 `--password=SECRET`（仅剩选项说明行），改用口令文件 |
| D-08 | S4 | **部分** | 新增「`dist/` 里有什么」与六步（`DEPLOYMENT.md:766-810`），写明 packages 是 4148562、缺 `SHA256SUMS.sig`；产物本身未重建（发布动作，越出本轮范围） |
| D-09 | S4 | **部分** | 六步的第 1 步就是写具名 `## v<version>` 节；`CHANGELOG.md` 仍只有 `## Unreleased`（不杜撰版本号） |
| D-10 | S4 | **已修** | `DEPLOYMENT.md:263-269`：Windows 3 架构、Linux 6 架构，共 9 基础 + 6 notray |
| D-11 | S4 | **已修** | 两份 DEPLOYMENT 已无 `1.0.0` 示例（`grep` 为空） |
| D-12 | S4 | **已修** | `DEPLOYMENT.md:275` 改为 10.75 MiB → 8.50 MiB |
| D-13 | S4 | **部分** | 文档侧加注「where that text says the log prints, read the console」（`DEPLOYMENT.md:255`、zh:158）；**帮助文本仍写 `the log prints`**（`cli.go:173`），属未修的代码侧 |
| D-14 | S4 | **已修** | 两份 DEPLOYMENT 目录补三项（webview 节、dist 节、已知限制节） |
| D-15 | S4 | **已修** | `05-THIRD-PASS.md:77-78` 改为四个未跟踪产物（含 `SDAutoLogin.exe`） |
| D-16 | S4 | **部分** | 文档写明 `dist/config.json` 与 `dist/logs/` 不是发布物、六步第 5 步清掉；文件仍在（发布前动作） |
| D-17 | S4 | **已修** | `00-SUMMARY.md:9-11` 新增 04/05/06 索引行 |

### 10.5 汇总

**41 已修 / 5 部分 / 3 未修。**

- 未修（3）：**P-5**（`Retry-After`，01-FIXES 刻意未修 #2）、**F-14**（Dockerfile digest）、
  **F-15**（vendor 复核）。
- 部分（5）：**F-16**（真机 runner 仍缺；wine 仍按名跳过两条 Windows 测试；新增的 `windows-not-run` 把沉默改成明说）、**D-08 /
  D-09 / D-16**（`dist/` 与下一版具名节属发布动作，文档已写清步骤，产物/版本号未动）、**D-13**（文档加了注，`--settings`的帮助文本仍说「日志」）。

---

## 11. 第四轮之后新增的结构性改动与遗留项

这一节记录修复轮里**不是单点修 bug** 的三件事，以及仍未闭合的部分。

### 11.1 ① `internal/term` 抽包与门禁新增的两步（T-02 的结构性解法）

第四轮 T-02 的根因不是「`termios_bsd.go` 写错了」，而是**没有任何编译器读过它**：这些文件在 `cmd/SDAutoLogin` 里，而 `cmd`
在 darwin/BSD 上被 vendored tray 的 cgo 后端挡住，交叉编译在到达它们之前就停了。修复轮把它抽成独立包：

- `internal/term/`（563 行，只用标准库、无 cgo）：`doc.go` 说明为什么必须独立成包；`termios_{linux,bsd,other}.go` 原样搬入；
  `echo_other.go` 是 `EchoOff` 的业务逻辑（读 → 清 `ECHO` → 写 → 回读确认；err 分支与 kept-echo 分支都写回 `saved`；
  信号处理不变；`confirmEcho` 仍是包级 var，测试在包内替换）；`echo_windows.go` 是返回 `nil,false` 的桩（Windows
  的控制台模式仍由 `cmd/password_windows.go` 设置，未改）。
- `cmd/SDAutoLogin/password_other.go` 只剩一行封装
  `func echoOff(stdin *os.File) (restore func(), ok bool) { return term.EchoOff(stdin) }`；四个 `termios_*.go` 与 `termios_linux_test.go` 删除。
- 测试随代码搬入：真 pty 四条（内核 `ECHO` 关/开、`restore` 逐字段复原、非终端拒绝、
  kept-echo 回落）+ `source_scan_test.go`（扫本包全部非测试文件，防止「把 ioctl 删了也绿」）。

门禁因此新增两步（`tools/build/main.go`）：

1. **矩阵外平台的编译**：`outsideTheMatrix = []platformCheck{{"darwin","arm64",{"./internal/config","./internal/term"}},{"freebsd","amd64",{…}}}`（`main.go:303`），
   内层逐个包编译、失败点名平台与包（`main.go:513`）。
2. **386 的测试被执行**：`const archTestPkg = "./internal/platform"`（`main.go:440`），在 per-target build 之后跑
   `CGO_ENABLED=0 GOOS=linux GOARCH=386 go test -count=1 ./internal/platform`（`main.go:534`），失败信息
   `linux/386 does not pass its tests: internal/platform: …`。CI 另有一个只编测试文件的步骤（`ci.yml:144`），把执行留给门禁。

门禁日志（`/var/tmp/fix-verify-gate.log`）里能逐行看到它们：

```
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./internal/config
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./internal/term
  CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build -o /dev/null ./internal/config
  CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build -o /dev/null ./internal/term
  CGO_ENABLED=0 GOOS=linux GOARCH=386 go test -count=1 ./internal/platform
ok      sdautologin/internal/platform   0.496s
```

**残留**：门禁只编译 darwin/BSD 的 `internal/config` 与 `internal/term`，不构建整个 darwin 程序（tray 后端仍要 cgo 与 macOS
主机）；macOS 的 ioctl 语义仍未运行过。这是「让平台代码被编译器读到」的完整解法，不是「macOS 全量可构建」的证明。

### 11.2 ② `--settings` 的帮助文本仍把输出去向说成日志（未修）

D-13 本轮只修了文档侧：`DEPLOYMENT.md:255` / zh:158 加了注「where that text says the log prints,
read the console」。但**代码侧没改**：

```
$ TMPDIR=/var/tmp/s go run ./cmd/SDAutoLogin help | sed -n '144,149p'
  --settings=ADDR     also serve the settings page on ADDR, for example
                      127.0.0.1:8088 or 0.0.0.0:8088, so a machine with no tray
                      and no display can still be configured from a browser.
                      The address to open, token and all, is the one the log
                      prints; the bare port is refused
```

`cli.go:173` 仍是 `the log prints`，而实际输出走 `os.Stderr`（`cli.go:1438` 的 `fmt.Fprintf(os.Stderr, …)`），
且同文档自己说「故意不写进 `logs/app.log`」。DEPLOYMENT 的引用块逐字引用了这段帮助，所以两处一起错。

修法是一行：`the log prints` → `the console prints`，并把引用块同步。**本轮未修**（它不在文档补丁的范围里），留给下一个代码提交。

### 11.3 ③ macOS/BSD 上 ACL 判据是 `unknown`，不是「已私有」

`internal/config/acl_other.go` 返回 `accessListUnknown`（`:21`），不是 `accessListNone`：两件事不同——「这里没有访问列表」与「有，但本程序读不到」。

`acl_state.go:21-23` 的注释与 `protect_other.go:88` 的 `case accessListUnknown` 让报告说「无法确认」，而不是「已限制为本人」。所以：

- macOS/BSD 上 `config.json` 与口令文件的保护**仍只有 `0600` 与属主判据**（读路径的属主检查不依赖 ACL）；
- 页面/日志不会声称「已私有」，它说读不到；
- 这与 C-8 的 `accessListUnknown` 语义一致，也是为什么修 C-7 时不能简单让 `acl_other.go` 返回
  `accessListNone`——那会把「不知道」说成「没有」，正是第四轮反复抓的那类错误。

### 11.4 ④ 变异纪律：未提交补丁树上的复原

t16 在补丁树上用 `git checkout -- <file>` 复原：那会把文件退回 `23fb901`，整棵树立刻变成「半补丁」状态——后续每个变异都退化成
`build failed`，看起来像「变异没被抓住」，实际是被测的树已经不成立。本轮验收的纪律：

1. 变异前 `cp <file> /var/tmp/mut-snap/<name>`，复原时 `cp` 拷回；
2. 复原后 `cmp` 快照与文件，并重跑 `go build ./...` / `gofmt -l`（本轮 §13 的最终树就是这样复核的）；
3. **不用 `git checkout --`、不用 `git stash`**；除了把 06 原文作为基线的唯一一次提交之外，补丁树本身
   不 commit——它没有可回退的提交。
4. 另一条同族教训（t18）：`if err := f(); false && err != nil` 不能「关掉」调用，初始化语句照样执行；
   要验证「没有这一步」，必须整段删掉并 `grep` 确认删干净。

### 11.5 仍未闭合的清单

见 §10.5：未修 3（P-5、F-14、F-15），部分 5（F-16、D-08、D-09、D-13、D-16）。加上 §11.2 的
帮助文本（D-13 的代码侧）与 §11.1 的「darwin 全量构建仍未证明」，这些是第五轮可以直接接手的入口。

---

## 12. 提交信息草稿与拆分建议

仓里的提交信息风格是「一句祈使句标题 + 段落正文」，没有前缀（`fix:`/`feat:`）。下面先给一份
**合并提交**的草稿（如果按一个提交落），再给按面的拆分。

### 12.1 合并提交草稿（英文）

```
Close the fourth pass, and make the gates enumerate what the program claims

The fourth pass found 49 things; this change closes 41 of them and takes the
structural cause seriously: the gate enumerated the host's architecture and
targets(), while the program claims macOS, 33 options, both languages and a
publishing order. Three projections of the same mismatch are closed here - the
386 build that was only compiled, the macOS packages no compiler ever read, and
a release that did not wait for its tests.

What changed, by surface:

- Gate and supply chain: per-target go vet and build, darwin/arm64 and
  freebsd/amd64 compile internal/config and internal/term, the 386 tests are
  executed on the machine running the gate, the tag must name the tip of main,
  verify reads SHA256SUMS and checks package metadata, publish uploads exactly
  the signed list and refuses to change published bytes.
- Credentials and the local boundary: the ACL code is split into a Linux file
  and an honest unknown, the /proc/net/tcp row must be ESTABLISHED, and the
  terminal echo goes through internal/term so the BSD files are compiled.
- Portal loop: the client carries the run's context, so a stop cancels a login
  in flight rather than leaving it to land after the restart; an answer with no
  ret_code is the portal refusing the account, not the portal being down.
- Interface contract: missing wordings are read from the table's own entries,
  the refusal-key scan sees errors._ and variables, autostart failures answer
  500 with a key, the static index is not served, and every writer takes the
  same write lock.
- Documents: both languages say 33 options, the macOS/BSD and dist/ limits are
  written down, and the release is six named steps.

Closes: C-7, C-8, C-9, C-10, C-11, P-1, P-2, P-3, P-4, P-6, P-7, P-8, F-09,
F-10, F-11, F-12, F-13, U-01, U-02, U-03, U-04, U-05, U-06, U-07, U-08, U-09,
U-10, U-11, U-12, D-01, D-02, D-03, D-04, D-05, D-06, D-07, D-10, D-11, D-12,
D-14, D-15, D-17.
Still open: P-5 (Retry-After), F-14 (floating base images), F-15 (vendor
review), F-16 (Windows runner), D-08/D-09/D-16 (dist/ and a named changelog
section are release-time), D-13 (the help text still says "the log prints").
```

### 12.2 建议拆分（5 个提交，顺序有依赖）

`term.patch` 必须先于 `gate-arch.patch`（后者引用 `internal/term`），所以「凭据与本地边界」排在「门禁与供应链」之前；`docs`
最后。按这个顺序拆，每个提交应当都能单独 build；本轮只对最终合并树跑了全门禁，没有逐提交验证。

| # | 提交主题（英文） | 包含补丁 | 关闭 |
|---|---|---|---|
| 1 | `Hold the settings files to their owner on every system this builds for` | `creds` + `term` + `acl-win-test` | C-7, C-8, C-9, T-03 |
| 2 | `Build and test every platform the program claims, and publish only after the tests` | `supply` + `gate-darwin` + `gate-arch` | F-09, F-10, F-11, F-12, F-13, T-01, T-02（F-16 部分） |
| 3 | `Let a stop take back the login it started` | `portal` | P-1, P-2, P-3, P-4, P-6, P-7, P-8 |
| 4 | `Make every refusal reach the page, and the page read it` | `ui` | U-01…U-12 |
| 5 | `Say what the program does, in both languages, and what dist/ is not` | `docs` + `docs2` + `verify` | D-01…D-17, C-10, C-11 |

每个拆分提交的正文可按 §12.1 对应段落裁剪；第 5 个提交的正文应包含 §11.2 的「帮助文本仍未修」
与 §11.3 的「ACL 是 unknown」，避免读者把文档修当成了代码修。

---

## 13. 验收命令与输出（修复轮，实测）

副本：`/var/tmp/fix-verify`（clone → `git checkout 23fb901` → 06 基线提交 → 10 个补丁）。
`TMPDIR=/var/tmp/s`。

```
$ TMPDIR=/var/tmp/s go build ./...
BUILD-OK
$ TMPDIR=/var/tmp/s go vet ./...
VET-OK
$ gofmt -l cmd internal tools
（无输出）
$ TMPDIR=/var/tmp/s go test -race -count=1 ./...
… 14 行 ok（winres 无测试）
TEST-EXIT=0
$ TMPDIR=/var/tmp/s go run ./tools/build test
== test: format, vet and build every published target, the systems outside the matrix and the 386 tests, then test under the race detector
  gofmt -l cmd internal tools
  go vet ./...
  15 个目标各自：GOOS=… GOARCH=… CGO_ENABLED=0 go vet ./...
  15 个目标各自：GOOS=… GOARCH=… CGO_ENABLED=0 go build -o /dev/null ./cmd/SDAutoLogin
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./internal/config
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./internal/term
  CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build -o /dev/null ./internal/config
  CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64 go build -o /dev/null ./internal/term
  CGO_ENABLED=0 GOOS=linux GOARCH=386 go test -count=1 ./internal/platform
ok      sdautologin/internal/platform   0.496s
  go test -race -count=1 ./...
== test done
GATE-EXIT=0
$ for p in darwin/arm64 freebsd/amd64; do GOOS=${p%/*} GOARCH=${p#*/} CGO_ENABLED=0 go build -o /dev/null ./internal/config ./internal/term; done
darwin/arm64: OK
freebsd/amd64: OK
```

变异抽检 13 条，11 条变红、1 条按环境 SKIP（T-03）、1 条本机无法变异（F-09，CI 不在本机运行）：

| 条目 | 变异 | 结果 |
|---|---|---|
| C-7 | `acl_other.go` 里放回 `syscall.Getxattr` | 红：`darwin/arm64 does not build: internal/config` |
| F-09 | （无本地 CI） | 不可变异；结构证据：`needs: [test, test-windows-wine]` |
| F-12 | `notrayTag = "notrayy"` | 红：`go test ./tools/build/` 的 `targets_test.go:58/124` |
| C-9 | 删掉 kept-echo 分支的 `writeTermios(fd, saved)` | 红：`termios_linux_test.go:220`（"did not write the saved settings back"） |
| P-1 | `NewRequestWithContext` → `NewRequest` | 红：`Stop returned after 30.02s … want the request cancelled`；2 次 login |
| P-4 | `case "": return !res.Parsed` → `return true` | 红：`want the second account tried` |
| U-01 | 清空 `err.openLog` 中文 | 红：`words_test.go:19` |
| U-02 | 删 `err.probeInvalid` 表项 | 红：`page_contract_test.go:379` |
| U-12 | 去掉两处 `writeMu` | 红：`TestTwoSavesAtOnceLeaveOneConfiguration` / `TestAReloadDoesNotPutTheOldTextBack` |
| T-06 | `L()` 的中文分支恒 false | 红：`words_test.go:49`（多条） |
| T-01 | 386 uid `buf[4:8]` → `buf[0:4]` | 红：`== test failed: linux/386 does not pass its tests` |
| T-02 | `internal/term/termios_bsd.go` 尾加类型错 | 红：`== test failed: darwin/arm64 does not build: internal/term` |
| T-03 | 去掉 `PROTECTED_DACL_SECURITY_INFORMATION` | wine 下 **SKIP**（环境探测：可继承 ACE 未到达新建文件）；测试存在，真 Windows 上会在 `SE_DACL_PROTECTED` 断言处失败 |

变异复原全部用写前快照（`cmp` 复核过 11 个文件），最终树 `go build ./...` / `go vet ./...` /
`gofmt -l` 再次通过。

副本收尾 `git status --short`：45 个已跟踪条目（41 个 ` M` + 4 个 ` D`）+ 20 个未跟踪条目（`??`，
`internal/term/` 计一个目录条目，另有 `tools/build/` 的 8 个新文件）；没有 commit、没有 push、没有动 `dist/`。

> 说明：产品仓的 `docs/audit/06-FOURTH-PASS.md` 仍是第四轮原文；**本轮对它的修改是第 11 个补丁
> `verify.patch`**（§10–§13），应用后得到本文件。主仓 HEAD 未变。
