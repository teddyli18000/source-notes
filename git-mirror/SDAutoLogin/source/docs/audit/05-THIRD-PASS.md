# 第三轮对抗性审查（第 6 轮）

> **已被取代。** 本轮的条目由 [`06-FOURTH-PASS.md`](06-FOURTH-PASS.md) §10 处置、由 [`07-COVERAGE-PASS.md`](07-COVERAGE-PASS.md) §3.1 接手；仍然开着的两处见 [`01-FIXES.md`](01-FIXES.md) §刻意未修。索引见 [`README.md`](README.md)。

在 `main`（`7ee358a`，PR #1–#4 合并后）上做的第三次审查。目标不是重做前两轮的代码审计，
而是**攻击这份仓库对自己的陈述**：文档说的、注释说的、测试名说的，与代码实际做的差在哪里。

## 方法

- 三条并行的审查线，按面切开、互不重叠：① `config` + `cmd`；② `app` + `webui` + `service`；
  ③ `portal` + `update` + `tools/build` + CI。交付面另做一次独立审查（git 状态、发行产物、部署文档）。
- **先跑再看**：每条结论附「实测 / 仅读码」，实测优先。凡「测试守着这条」的地方，
  做**变异**——把守卫删掉、把 bug 放回去，看测试是否变红。绿灯不算证据，变红才算。
- 每条将被采纳的结论都经**另一次独立复核**后才动手；调度前提有两条被实测推翻，记在文末。

## 总览

级别沿用前两轮（S1 最重）。「处置」里的提交号都在 `fix/third-pass-2026` 上。

| 编号 | 级别 | 位置 | 结论 | 处置 |
|---|---|---|---|---|
| **R-1** | S2 | `internal/app/settings.go` | 会话 cookie 非 HttpOnly、整轮不轮换；浏览器不按端口隔离 cookie ⇒ 回环上任一端口提供的页面都能读走会话 | 已修 `ffab50a` |
| **R-2** | S3 | `internal/service/service.go` | `Stop` 有界等待后旧循环仍在跑，`Restart` 起新一轮 ⇒ 同账号重复登录、面板 Online→Error | 已修 `8cd0755` |
| **R-3** | S3 | `internal/app/settings.go` + `webui/app.js` | `openConfig`/`openLog` 丢弃错误仍回 `200 {"ok":true}`；`tailLog` 把「读不到」答成 `lines:null`；页面四处失败无去处 | 已修 `1e726b8` |
| **R-4** | S3 | `internal/app/page_contract_test.go` | 契约测试只比键名：`rememberPassword` 恒 true、`probeUrls` 恒空、`password` 恒 "" 三处语义破坏全绿 | 已修 `1e726b8` |
| R-5 | S4 | `internal/service/service.go` | 实际周期 = 间隔 + 一轮耗时（实测 100 ms 间隔 + 100 ms 一轮 → 202 ms），README 的「每 15 秒」在慢门户下不成立 | 已修（文档口径）：18 处改成「间隔 = 上一轮结束到下一轮开始」，含两份 README、两份 DEPLOYMENT、两份 CHANGELOG、`--interval`/`--quiet` 的用法行与 `service.go` 里那句注释。**调度一行未动**——固定周期在慢门户上会变成背靠背轮询，反而让 `interval` 不再是请求速率的上界 |
| R-6 | S4 | 同上 | 日志读不到时 `ok:true` + `lines:null`，与「日志是空的」不可区分 | 已修 `1e726b8` |
| R-7 | S4 | `settings.go` + `tray_*.go` | `AutostartState` 的三态只活在 platform，7 个用户可见出口仍是单布尔 | 已修：三处载荷改成 `{enabled,known}`；两个托盘共用 `autostartLine()`，未知时说「（状态未知）」且不画勾；页面用 `indeterminate` 加一行说明；点击仍按「请求打开」处理，结果走既有拒绝路径 |
| **C-1** | S3 | `cmd/SDAutoLogin/cli.go` | `--save` 只要见到 `--password-file` 就把 `rememberPassword` 翻成 true，而这一轮一个秘密字节都没写；旧测试把该行为钉成期望 | 已修 `3d0754a` |
| C-2 | S3 | `internal/config/config.go` | 未知键保留只覆盖顶层：`accounts[]` 内新增字段在下次保存时整段丢失，而 `schemaVersion` 注释正拿它当「不必 bump」的依据 | 已修：注释限定为「只有顶层被保留」；load 期检测 `accounts[]` 里的未知键并经既有 `ErrLoadedWithRepairs` 报出（带账号与键名、不带值、非致命），并断言下次保存确实会丢。**没有**做 `Account` 的保存容器——那会把判据搬进自定义编解码，正是 T-1 那类错误的温床 |
| **C-3** | S3 | `internal/config/protect_other.go` | 「口令文件属主不是本人则不读」零覆盖：整段删掉全包仍绿 | 已修 `4f03f85` |
| C-4 | S4 | `cmd/SDAutoLogin/cli.go` | 裸词原样回显（`unknown command "SECRET"`），与「未知选项只报名字」的理由不一致 | 已修：不再回显裸词；与命令名相近时给 `did you mean "status"?`，否则解释「值漏了选项会落在这里，所以不打印」并列出命令。顺带堵掉 `opts.check` 那句里的第二处回显 |
| C-5 | S4 | `internal/config/config.go` | 注释称未知键值「byte for byte」「escapes and all」，实际被 `MarshalIndent` 重新转义（`&`→`\u0026`） | 已修：两处注释改为「保留的是值不是字节，`MarshalIndent` 会转义 `<`、`>`、`&`」，并新增解码相等 + 盘上出现 `\u0026` 的测试 |
| C-6 | S4 | `cmd/SDAutoLogin/password_other.go` | `stty` 走 PATH，伪装的 `stty` 能让程序以为回显已关闭 | 已修：`stty` 与 `os/exec` 一并删除，回显改由 termios ioctl 直接读写终端——linux 用 `TCGETS`(0x5401)/`TCSETS`(0x5402) 经 `syscall.Syscall6(SYS_IOCTL)`，BSD 族（darwin/freebsd/netbsd/openbsd/dragonfly）用 `TIOCGETA`/`TIOCSETA`，其余平台（plan9/js/aix/solaris/illumos/wasip1）落在 `termios_other.go`，两个函数恒返回错误 ⇒ `ok == false`。`echoOff` 现在的三种结局：读→清 `ECHO`→写→**再读一遍确认**（内核说回显还开着 ⇒ `ok == false`，走 promptPassword 的「cannot hide」告警分支）；`TCGETS` 返回 `ENOTTY`/失败 ⇒ 不是终端 ⇒ `ok == false`；确认通过 ⇒ 返回原样写回保存值的 `restore`。信号处理一行未动（先写回原值再重发信号）。测试：真 pty（`/dev/ptmx` + `TIOCSPTLCK` + `TIOCGPTN` 开 `/dev/pts/N`）断言内核里的 `ECHO` 关/开与 `restore` 逐字段复原，另一条把 `ECHO` 用测试自己的 ioctl 翻转，证明 `readTermios` 报的是内核状态；再加源文本扫描（`password_other.go` 不得出现 `"stty"`、`exec.Command`、`"os/exec"`）。**未证**：darwin/freebsd 只证到编译（本机无法运行），且 `TIOCSETA` 在 darwin 经 libc 的 `syscall()` 走一条未实测的路径；「写入被接受但回显没关」的终端在本机造不出来（非 root，`TIOCSETD` 换 line discipline 一律 EPERM），「跳过回读」这条变异**当时**仍是绿的——**该缺口已由同分支 `08de6a9` 关闭**：`confirmEcho` 成为可替换的变量，`TestATerminalThatKeptTheEchoIsReportedAsUnhidden`（`cmd/SDAutoLogin/termios_linux_test.go`）用一条「接受写入但回显还开着」的假终端让「不回读」变红。第四轮复核见 `06-FOURTH-PASS.md`（C-10） |
| **F-01** | S2 | `.gitea/workflows/ci.yml` | 签名步骤只按 ref 形状放行，无「谁在推」的判据：任何写权限者推 `v*` tag 即用真密钥签名 | 已修 `04db142`（+ 文档指明 tag 保护在服务端） |
| F-02 | S3 | `internal/update/update.go` | 报给用户的 `Latest` 来自未签名 tag；「不一致」用解析值比较，`v1.3.0+任意后缀`/`v1.3`/`v01.3.0` 都算一致 | **已修 `fix/third-pass-2026`**：`Latest` 改取被签名清单的拼写（`listed.Tag()`），tag 只作门槛（不一致仍拒绝、信息仍点名两者）；等价拼写按第 (b) 案**放行并显示签名拼写**——`pack.go` 的归档名就是 tag 去 `v`，`artifact.go` 已按「同一版本各格式拼写不同」建模，按拼写拒绝会误拒真发布。`versionIn` 同时拒绝「同一版本两种拼写」的清单，报告才有唯一拼写。剩余：`-X` 注入的版本仍可自称任意版本（需换二进制），见 01-FIXES 刻意未修 #4 |
| **F-03** | S3 | `tools/build/verify.go` vs `internal/update/install.go` | 「归档里哪个成员是程序」两套判据：verify 顶层精确名，install 第一个大小写不敏感 basename ⇒ 核的可能是没人会安装的成员 | 已修 `a396349` |
| **F-04** | S3 | `tools/build/pack.go` | `writeChecksums` 描述目录现状 ⇒ 旧产物被签进清单；`verify` 不核 deb/rpm/pacman 版本 ⇒ 发布管线报绿而所有副本拒绝更新 | 已修 `72432a5` |
| **F-05** | S3 | `internal/portal/portal.go` | 首页重定向只比 `Hostname()` ⇒ 同主机任意端口的服务都能提供 `wlan_user_ip` | 已修 `70f8844` |
| F-06 | S4 | 同上 | 5xx 的正文仍被当门户页解析并供值 | 已修 `70f8844` |
| F-07 | S4 | 同上 | `wlan_user_mac` 无形状校验就回送门户 | 已修 `70f8844` |
| F-08 | S3 | `ci.yml` + 默认配置 | `test-windows` 默认 skipped；wine job 按名跳过两条 ACL/链接测试 ⇒ 默认 CI 里「配置目录 ACL 私有」没有任何自动化执行 | 开放（需注册 runner） |
| **D-1** | S3 | `internal/app/settings.go` | 设置页 TCP 监听没有对端 uid 校验，而同一仓的 unix socket 侧有 `peerIsThisUser` | 已修 `ffab50a` |
| **D-2** | S3 | `dist/` + `docs/DEPLOYMENT.md` | `dist/` 全是硬化前的二进制（`1.2.0+8b5b1b7`、`1.3.0-alpha.2+4148562`），手册却叫人直接 `install dist/…`；这些二进制的日志里当天仍写明文 session token | 已修文档 `26b8794`；产物本身未删（见下） |
| D-3 | S3 | `docs/DEPLOYMENT.md` | systemd 步骤用 `--password=SECRET`，与 `packaging/systemd/user/sdautologin.service` 自己的告警矛盾 | 已修 `26b8794` |
| D-4 | S4 | `docs/audit/01-FIXES.md` | 「自 `c5d8d5d` 起 9 个提交」——实为 49，且所指分支已在远端删除 | 已修 |
| D-5 | S4 | 仓库根 | 两个空目录 `;` 与 `cd`（某次错误 shell 命令的残留） | 已删 |

## 文档声称而实际不成立（本轮最值钱的部分）

1. `01-FIXES.md`「The token of the settings page is on the browser's command line」里的 **「读的人要赢约一百毫秒的抢跑」**：
   不成立。会话活到进程结束，且当时 cookie 还能被脚本读⇒ 抢跑不是上界。那段已重写（`ffab50a`），把「已关掉的暴露面」与「仍留下的 argv 一条」分开写。
2. `04-SECOND-PASS.md` 的「`Check` … **从清单文件名读版本**」：只对**比较**成立，对**报告**不成立（F-02）。已在原表加更正行；
   F-02 已在 `fix/third-pass-2026` 修到「报告也取自清单拼写」，`04` 那段「第三轮更正」里「`Latest` 仍是未签名的 tag」一句随之过时。
3. `04-SECOND-PASS.md`「页面所有拒绝走同一个 `toastRefusal`」：四个调用点当时没有去处（R-3）。
4. `04-SECOND-PASS.md` 的实施状态表：**N-5（即 R-2）既没修，也没列进「仍然开放的」**——
   静默丢单。本轮把它修掉并在此记录。
5. `04-SECOND-PASS.md` 用「改名会红」证明「两边描述同一份配置」：契约测试只比键名（R-4）。
6. `04-SECOND-PASS.md`「P-6 已修」：三态判定确实进了 platform，但没有一个用户可见出口用它（R-7）。
7. `internal/config/config.go` 的 `schemaVersion` 注释（C-2）与未知键「byte for byte」注释（C-5）。
8. `internal/update/install.go` 与 `verify.go` 各自的成员选择注释，都写着「按名字找程序」，
   实际是两套规则（F-03）。

## 仍然开放的（本轮刻意不关）

- **F-02 版本显示（显示部分已修，剩自证部分）**：报给用户的 `Latest` 已改取被签名清单的拼写，等价拼写按第 (b) 案放行（见上表），tag 拼写不再上屏。仍留下的是 `01-FIXES.md` 刻意未修 #4 的后半截——`-X` 注入的 `BuildVersion` 让已装副本能自称任意版本，改它只能换二进制。
- **F-08 Windows 真机 CI**：`test-windows` 已就位，缺一个带该标签的 runner。`vars.WINDOWS_RUNNER` 不设时它 skipped
  而不是永远排队（这是有意选择），代价是默认绿不证明 Windows 代码被执行过。

  第四轮补了一个 `windows-not-run` job：标签没有 runner 时它把「哪两个测试没有跑」写进这次运行的日志，至少不留一个安静的 skipped。
- **服务端 tag 保护**：工作流只能挡住「tag 不指向 `main` 的尖端」——第四轮把判据从「不在 `main` 上」收紧到了这里（`taggate`），
  但挡不住有写权限者直接在尖端造 tag。这件事只能在 Gitea 的 Tags/ruleset 里做，`docs/DEPLOYMENT.md` 已写明。
- **`dist/` 里的旧产物**：本轮只把手册改成「先构建」，没有删文件——那是使用者目录里的东西，由使用者决定。

  `git status --ignored` 显示 `dist/`、`logs/`、根目录的 `SDAutoLogin` 与 `SDAutoLogin.exe`
  **四个**未跟踪产物（第四轮复核为四个；两个根目录二进制早于本分支首个提交，也不带 commit 戳，不是由 task runner 构建的）。

## 验证时发现的构建缺陷（不属于本轮审查，但会让发布失败）

**`linux/386` 编译不过，且这不是本轮引入的。** `internal/platform/singleinst_unix.go` 里对端 uid 的检查用
`syscall.SYS_GETSOCKOPT`，而 32 位 x86 内核没有这个系统调用号——它所有套接字调用都走 `socketcall(2)`。

用 `git archive main` 取基线复现，红点一字不差。发布列表（`tools/build/main.go` 的 `targets()`）里一直有 `linux/386`，
而最近的 tag 早于这项检查，所以**下一个 tag 会在 386 产物上失败**，且不会说明原因。

修法是给该架构它自己的调用形式（`peercred_linux_386.go`，`socketcall` 子号 15），并把「读到的 uid 应当是本进程」写成一条真
socketpair 的测试——`internal/platform` 此前没有任何测试直接验证这件事，一个恒返回 `false` 的实现也能让所有「拒绝对端」
的测试通过。这条测试在 amd64 与本机原生执行的 386 二进制上都通过。

教训：`go build ./...` 与 `go vet ./...` 只编译**当前架构**。核心能力是「一次交叉编译出全部发布目标」（`targets()` = 9
个基础目标 + 6 个 `-notray` = 15 个），那么验收里就必须有一个真的按每个目标各编译一次的步骤。

**这一步已经进 `tools/build test`**（同分支 `cdeda85`，遍历 `targets()`，见 `tools/build/main.go` 的 `taskTest`），
不再是手检清单；当时那句「尚未进」写于 `1a8ad45`，实现落地后没有回改，此处更正。

第四轮又给同一处补了逐目标 `go vet`（F-12）与 darwin/arm64、freebsd/amd64 的 `internal/config` 编译（C-7），见 `06-FOURTH-PASS.md`。

## 两条被推翻的调度前提（方法论记录）

1. **「TCP 上可以复用 `SO_PEERCRED`」——错。** 实测：回环 TCP 两端各自 `getsockopt(SOL_SOCKET, SO_PEERCRED)` 都返回
  `pid=0 uid=-1 gid=-1 errno=0`。照抄 unix socket 的判据会拒绝每一条连接，设置页彻底不可用。改用 `/proc/net/tcp{,6}` 的四元组匹配取 socket owner uid（读不到即拒绝）。
2. **「WSL2 的 localhost 转发从 172.x 进来」——错。** 实测：Windows 侧浏览器访问 WSL 内的 `127.0.0.1` 监听，对端是 `127.0.0.1`、owner uid = **0（root）**。

   所以「只对非回环对端放行」单独修不好 WSL2/docker-proxy/`ssh -L`；判据补成「只对**来自本机回环**的连接问 uid，且本用户或 root
   通过」。root 本来就能直读 `config.json` 与日志，拒它换不来任何安全。

两条都是「照指令字面做会让功能整体失效」，由执行者在实现时用实验发现并打回。记录在此，
因为它们解释了为什么 `peerIsThisUser` 的判据是现在这个样子。

## 验收（本轮末，实测）

```
gofmt -l cmd internal tools               → 空
go vet ./...                              → 通过
CGO_ENABLED=0 GOOS=windows go vet ./...   → 通过
go test -race -count=1 ./...              → 13/13 包 ok
go run ./tools/build test                 → == test done
```

变异行合计 40 条以上（三条审查线的报告里逐条列出），每条都在「删掉守卫 → 测试变红 → 还原后复绿」之间走过一次。
凡本轮新加的断言，都至少有一条变异能让它变红——这是与前两轮不同的验收要求：要的是「测试在守」，不只是「有测试」。
