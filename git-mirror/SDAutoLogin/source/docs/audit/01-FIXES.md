# SDAutoLogin 审查问题修复记录

- 分支：`fix/audit-hardening-2026`（自 `c5d8d5d` 起 49 个提交，经 PR #3 合入 `main`；该分支已删除，
  后续工作以 `main` 为基线）
- 对应审查：`00-SUMMARY.md` 与 A–F 六份分报告；后续三轮见 `04-SECOND-PASS.md`、
  `05-THIRD-PASS.md`、`06-FOURTH-PASS.md`
- 用户确认的范围：全部 S1–S4；按根因分提交；门户保持协议兼容（只加防护）

## 验收门禁（最终状态，全部实测）

```
go build ./...                            → 通过
go vet ./...                              → 通过
CGO_ENABLED=0 GOOS=windows go vet ./...   → 通过
gofmt -l cmd internal tools               → 零输出
TMPDIR=/var/tmp/sda-gate go test -race -count=1 ./...  → 13/13 包 ok
```

## 提交清单（按根因）

| # | 提交 | 内容 |
|---|---|---|
| 1 | `782e55e` | 日志层 `safeLine` 净化（伪造换行/ANSI 失效）；设置页令牌不再入日志与 `msg.stale` 文案；`Server.Addr()` |
| 2 | `ee5c38a` | 门户客户端：显式 `Proxy = nil`、首页同主机重定向上限 3 跳、登录应答状态码、非法 IP 拒发、超限报错、值级脱敏 |
| 3 | `09cb5bf` | 配置写入：拒符号链接、校验父目录属主、临时文件+rename 原子替换、ACL 失败不再丢弃、密码文件类型/尺寸/权限/BOM/歧义、装载路径校验 |
| 4 | `d0a33e6` | 设置服务：`Host` 头校验、`/static/*` 缓存头、`Content-Type` 校验 + `DisallowUnknownFields`、请求体不再能自带 `passwordSource` |
| 5 | `d3a6743` | 服务编排：账号间 300–500 ms 间隔、瞬时失败指数退避（上限 5 分钟、只加 jitter）、`Stop` 明确上界 |
| 6 | `8496c96` | 平台：单实例锁移出共享 `/tmp`、拒绝符号链接、Socket 对端身份校验、OpenWrt 以 root 执行前校验属主与权限、systemd 加固与文档 |
| 7 | `92154b6` | 命令行：未知选项不再回显原始参数、`--save=false` 语义、退出码区分、`--` 终止符、回显关闭失败告知、去除未使用参数 |
| 8 | `00f23d3` | 更新链：安装文件由**已签清单**决定、标签与清单必须一致、显式拒绝降级、`BuildVersion` 缺失即拒绝安装、forge 主机与 https 约束、跨主机重定向拒绝 |
| 9 | `65aae81` | 发布链与文档：签名后再校验、未签名清单判失败、CI 权限收敛与 token 不再进命令行/URL、`.dockerignore`/`.gitignore` 密钥模式、镜像 COPY 白名单、`verify` 顺序文档同步 |

## 覆盖率变化（实测）

| 包 | 审查基线 | 修复后 |
|---|---|---|
| `cmd/SDAutoLogin` | 38.3% | **72.7%** |
| `internal/platform` | 50.7% | **72.0%** |
| `internal/portal` | 80.2% | **87.3%** |
| `internal/service` | 93.8% | **95.1%** |
| `internal/logging` | 79.2% | **84.1%** |
| `internal/update` | 82.9% | **84.1%** |
| `internal/app` | 72.7% | **75.2%** |
| `internal/config` | 90.9% | 86.1% |
| `internal/tray` | 21.7% | 21.7%（未改善） |

`cli.go` 的 `parseOptions` 由 **0% → 100%**——F-01/F-02 就住在那里，此前没有任何测试执行过它。

## 已修复的高危项（S1）

1. **令牌落盘**：全仓 6 个把含 `?token=` 地址写进日志的位置全部清除（`settings.go` 的 `rollEntry` 与 remote-management、`main.go` 无条件首启、`tray_unix.go`、`cli.go` 两处）。新增 `Server.Addr()`（去掉 `/?token=`）与两个回归测试，其中一个断言 stderr 与日志文件都不含令牌。
2. **日志注入**：`logging` 层对整行做统一净化，伪造换行不再能造出第二条日志行，ANSI 失去 ESC 引导字节；普通中英文、路径、URL 一字未改（有逐字对照测试）。
3. **凭据重定向**：`ValidHTTPURL` 拒绝 `#`/控制字符；`LoadConfig` 开始校验并把不合法门户地址与 `accountPrefix` **复位为出厂默认**（即使调用方忽略错误，凭据也不会发往未校验的地址）。
4. **跨模块凭据外泄链**（B-S2-2，本次由 S2 上调 S1）：随第 3 项关闭——主机不再能无约束指向任意地址。
5. **环境代理**：门户客户端显式 `Proxy = nil`；以非回环地址 + 双向对照实测（标准 transport 确被代理拦下、门户客户端直连）。
6. **`/tmp` 单实例锁**：锁文件与套接字移出共享可写目录，拒绝符号链接，socket 校验对端身份。
7. **OpenWrt root 提权链**（本次唯一真实提权链）：包装脚本改为全路径调用工具、校验 `prog_dir`/`prog`/`partial` 的属主与写位、拒绝符号链接、先解压到 `$$` 暂名再 `mv` 就位。其模式位判定算术已单独实测（`drwxrwxr-x`/`drwxr-xrwx` 被正确判为可写而拒绝）。
8. **拼错的口令选项落盘**：未知选项不再回显原始参数值。
9. **一个周期内连发全部账号**：账号间加 300–500 ms 间隔与 jitter（诚实说明：这只消除「一个 RTT 一条」的连发，挡不住恶意门户一次性收走口令，根治在主机信任与 HTTPS）。
10. **降级与版本绑定**：安装哪个文件由**已签清单**的文件名决定，标签必须与清单一致，且显式拒绝非更新版本；`BuildVersion` 取不到即拒绝安装（fail-closed）。旧代码在「更旧的真签名发布」用例下会成功安装，这是被修掉的洞。**2026-10-22 补**：**报告**给用户的版本同样取自已签清单的文件名拼写（`Check.Latest = listed.Tag()`），不再回显未签名 tag——见下一节第 4 条剩下的那一半。

## 刻意未修 / 不可实现（连同理由）

1. **C-1 明文 HTTP + 密码在 URL query（部分缓解，2026-11-02）**：校园门户即 `http://10.9.1.3:801/eportal/` 且用 GET。按用户要求保持协议兼容，先只做**明确告警**（`credentials are sent in clear text`）。`1.3.0-rc.1` 起加了一层**可行动的提示**：启动时若凭据仍走 http（`eportalUrl` 或 `portalBaseUrl` 任一为 http），就探「凭据被送去」那个地址的 host:port 是否也以 https 应答**且证书受本机信任**；能通才打一条 WARN，点明仍是 http 的设置项，并说清「先确认登录也能走 https 再改」。它不自动切换、不改请求，2 s 期限，失败零输出（自签因此不提示），且没有 `InsecureSkipVerify`——可信根走包级 `httpsHintTrust` seam，另有一条源码扫描测试守着「不许关证书校验」。**收敛仍只有两条路**：门户支持 https，或门户支持 POST 后由配置开关切换。
2. ~~**`Retry-After` 未尊重**~~ —— **已修（2026-11-02，`932ed9c`）**。「`get()` 只回状态码、正文、错误，响应头被丢弃」这个判断成立，但成本估高了：不必动对外契约，`get()` 改成回 `reply{code, body, retryAfter}`，`parseRetryAfter` 认两种形态（秒数；HTTP-date 用 `http.ParseTime` 按本机时钟换算，已经过去的日期等于不等），缺失或读不出来一律当作没有、不报错；`Status.RetryAfter`（门户页与 online_list 取长）与 `LoginResult.RetryAfter`（`json:"-"`，页面 payload 未变）把这个数字交给 service。`nextBackoff` 取 `max(原退避, min(retryAfter, max(maxBackoff, 间隔)))`：它是**下限**不是目标（已经翻倍超过它的等待原样留着），并受 `maxBackoff` 五分钟约束，所以门户说等一周也不会让循环不再问；只在对门户自身故障的四条路径上生效，离校那条路不采纳。实测：第四轮 P-5 记录的 `503 + Retry-After: 120`（base=1 s）当时下一轮 1.12 s 就回来，现在同一场景是 `2m0s`，日志 `the portal asked for 2m0s before the next request, so the next check is in 2m0s`（`TestAPortalThatAsksForTwoMinutesIsWaitedOut`；去掉修复的等价体在默认 5 s 间隔下测得 5.09–5.14 s）。`Retry-After: 3600` 被按在 `5m0s`（`TestARetryAfterPastTheCeilingIsCapped`）；过去日期、读不出来、只对门户自身故障生效，各有一条断言。变异：`max(wait, min(...))` → `wait` 使前两条同时红；删掉解析侧的 `maxRetryAfter` 上界，`parseRetryAfter("31536001")` 由 `8760h0m0s` 变成 `8760h0m1s` 而红（`TestARetryAfterIsReadInEitherOfItsTwoForms`）。此条**不再**与「取消在途请求」捆绑——后者已修，见下一条。
3. ~~**无法主动取消在途门户请求**~~ —— **已修（第四轮，P-1/P-2/P-6）**。原先的判断「`Stop` 只能设有界后放弃、要修得给 `LoginResult` 加字段」把成本估高了：不需要动 `LoginResult`，只需要给 `portal.Client` 一个 per-run 的 `context.Context`（新增 `NewClientWithContext(ctx, cfg)` 与 `(*Client).WithContext(ctx)`，`NewClient(cfg)` 签名保留，所以 `internal/app` 零改动；`get()` 改用 `http.NewRequestWithContext`），并让 `service` 在 `stopLocked` 里**先 cancel 再等**——30 s 的 `stopWaitTimeout` 从此只是「不在 HTTP 请求里」的最后手段。触发条件也记录在案：默认 `httpTimeoutSeconds=6` 时旧代码不触发，用户把它设到 >30 s（上限 900）或一轮多请求累计超过 30 s 时才会。见 `06-FOURTH-PASS.md` P-1/P-2/P-6。
4. **更新显示的版本号（2026-11-02 复核：已绑定，不成立）**：版本经由**被签清单的文件名**进入签名覆盖的字节——`SHA256SUMS` 里每个包/归档的名字都带版本，签名覆盖整份清单；读者侧 `Check.Latest` 与「装哪个文件」都取自已签文件名，未签的 tag 只作一致性闸门，不符即拒并点名两者。复核证据：真产物 + 真公钥下「标签自称 `v9.9.9` / 清单改名不重签 / 换二进制不换签名 / 自制品自称更高版本」四种伪造全部被拒（`internal/update` 与 `tools/build` 各有断言，`/var/tmp/patches/b2-version-audit.md`）。**仍然成立的一点**：运行中副本自报的 `BuildVersion` 无法证明，可自称更高版本从而挡住自己的真更新（拒绝服务自身，无放行能力，无安全影响）；消除需外部信任锚（OS 级代码签名），不在本仓范围。历史：2026-10-22 曾把此条收窄成「已关掉的一半 / 仍剩下的一半」（tag 只作闸门、`-X BuildVersion` 不可证明）——那两半的内容仍然成立，被撤掉的是「版本还没有进入被签字节」这个前提。
5. **镜像/runner 摘要未固定**（E-F6）：本机禁用 docker、无 registry 访问，凭空写摘要会直接打坏 CI。完成方式已写入报告。
6. **Dockerfile 显式 COPY 未实测**：已实现，但禁止 `docker build`，需人工复核一次。
7. **`internal/tray` 覆盖率停在 21.7%**：托盘实现以 Win32 为主，Linux 上无法执行；Windows 侧仍只有 `GOOS=windows go vet` 编译验证。
8. **Windows 专有路径零运行验证**：ACL（`SetNamedSecurityInfo`）、单实例命名对象、控制台回显恢复，均只有读码置信度。
9. **`s.cfg` 无锁读（2026-11-05 收口）**：读的是字段不是指针 —— `Config()` 持锁取当前指针，之后对 `*config.Config`
   的读不再持锁，靠的是**「装进来的配置不再被原地修改」**这条约定：写者一律 `Clone` → 改副本 → `Save` → 持锁装新指针。
   现在这条约定有了可执行的形式：`Config()` 上写了契约（什么被锁保护、为什么之后不用锁），
   `TestAConfigurationHandedOutIsNeverChangedUnderTheReader` 用 8 个读者与 20 轮写入并发地把「读者手里的旧指针不许变」钉住；
   把写入改成原地修改时，该测试在 `-race` 下当场红。原文「未做形式化论证」至此不成立。

## 第四轮（2026-10-23）刻意延后

三条都是本轮**看见了、估过价**的，不是遗漏。前两条**决定不做**，第三条当时缺工具、现在条件已具备而**待做**（见该条）。每条给出可执行的下一步。

1. **Dockerfile 的基础镜像仍是浮动 tag。** `Dockerfile:34` 是 `FROM golang:1.26`、`:49` 是 `FROM alpine:3.21`，
   两次构建之间可能换编译器、换 libc。没有钉成 digest 的原因是本轮 **离线**：取 digest 要问 registry，
   凭空写一个会把镜像构建直接打坏（`docs/audit/06-FOURTH-PASS.md` 的 F-14 记的是同一件事）。下一步：
   ```sh
   docker buildx imagetools inspect golang:1.26    # 取 index digest
   docker buildx imagetools inspect alpine:3.21
   ```
   再把 `FROM` 改成 `FROM golang:1.26@sha256:<index digest>` 与同形的 `alpine`。
2. **CI 容器只钉到补丁版本，未钉 digest。** 四个 job 现在都是
  `container: golang:1.26.9`（`.gitea/workflows/ci.yml:64,215,242,657`）。依据：浮动的 `golang:1.26` 在 2026-10-23 实测内含 **go1.26.9**，
   而准备本轮改动的开发机工具链是 **go1.26.8**——也就是说浮动 tag 已经从源码开发所用的版本漂走了。
   这里钉的是**版本**而不是**不可变性**：tag 仍可被移动到同一补丁的另一个 digest 上，
   但它至少保证「两次发布不会由两个不同补丁版本的编译器编译」。digest 仍未钉，原因写在 CI 的注释里也重复一遍：**不要从 `docker image inspect`
   取 digest**——containerd 镜像存储下它的 `.Id` 是**本平台**（这里是 amd64）的 manifest digest，不是 index
   digest，runner 换成别的架构会直接解析失败；正确的取法就是上面第 1 条的 `buildx imagetools inspect`。
3. **`go run ./tools/build verify` 的端到端跑通（**已做，2026-11-05**）。** 当初的理由是「本机只有
   `dpkg-deb`，缺 `rpm` 与 `bsdtar`」，后来实测 `which dpkg-deb rpm rpmbuild bsdtar` 四条路径全在，工具齐了。
   现在按 `all → packages → sign → verify` 在 `v1.3.0-rc.6` 的树上整目录跑过：四步 exit 0，末行
   `ok 17 file(s) came out byte for byte the same` 与 `== verify done`。三条子判据（清单与目录双向一致、
   `SHA256SUMS.sig` 必在且能验、包内元数据版本与文件名同源）由此得到一次真实覆盖，不再只是单元测试与静态核对。
   **跑的过程里还捞到一条使用约束**：`dist/packages/` 若留着上一版的产物，`verify` 会以
   「同一格式同一架构出现两个版本」拒绝（首次跑就是这样失败的，报 `…-rc.4-…` 与 `…-rc.6-…` 并存）；
   打新版本前必须先清空该目录。这条已写进 `DEPLOYMENT` 的发布步骤。

## 环境与过程说明

- **本次审查早期误判「本机无 Go 工具链」**（实际仅 Windows 侧没有；WSL 侧有 `go1.26.0`）。发现后已在规范检出目录补做全部门禁，但 **B/C/E/F 的部分运行时结论仍停留在静态阅读**。
- `/tmp` 曾是 23 G tmpfs 且 99% 占满（占用主体来自**其他会话**，未删）。所有测试统一改用 `TMPDIR=/var/tmp/sda-gate`，否则可能出现 ENOSPC 假红。
- 提交前清除了两处审查过程泄漏到仓库根的临时产物（游离二进制 `SDAutoLogin`/`SDAutoLogin.exe`，以及一个以脚本正文为文件名的探针残留）。

## The token of the settings page is on the browser's command line

`--app` starts a Chromium-family browser as `browser --app=<address>`, and the address carries the one time token. A
process's command line belongs to the machine, not to its owner: on Linux `/proc/<pid>/cmdline` is readable by every local
user, and on Windows the command line is on the process properties page. So a local user who is watching can read the token while the browser starts.

This is the same secret the code already keeps out of the log — `Addr()` exists for exactly that reason, and its comment
says the token lives only in the address handed to a browser. The gap is that the address handed to a browser is argv, which
is *more* visible than the log: the log is 0600 in the owner's directory, argv is readable by the whole machine.

**Not fixed, and not cheaply fixable.** The token has to reach the browser, and the browser reads nothing but its command
line. Moving it into the URL fragment, an environment variable or a redirect changes where it appears but not that it is in
argv; serving the page without a token gives up the only thing that stops another local user from opening it.

**What does close it**: the `-tags webview` build reaches the page through `webview.Navigate`, so the address never leaves
the process. That build was added for another reason (a browser should not have to be installed) and removes this exposure as a side effect.

**What bounds it meanwhile**: nothing did, and this paragraph used to say otherwise. It read "the token is spent by the
first request, so a reader has to win a race of roughly a hundred milliseconds against the browser that was just started,
and the page is on loopback either way". The bound does not exist. A command line is readable for as long as the process
lives, and what a reader gets from it is not a hundred-millisecond window: the entry token is exchanged for a session, the
session lives until the program stops, and a plain `curl` of the address — which sends no browser headers at all — gets the
same session the page gets. An address read out of argv is therefore a way into the whole settings page, read and write, for as long as the run lasts.

Two exposures were being confused here, and the third pass separated them.

**The one that is now closed** is the session being reachable from another page. A browser does not keep one port of
`127.0.0.1` apart from another: every page served from the loopback address shares one cookie jar for a host-only cookie, so
a page on any other loopback port used to be handed this server's session cookie, could read it because it was not
`HttpOnly`, and could drive `/api/*` with it while the settings page was open. What the code enforces now:

- The session cookie is `HttpOnly` and the page no longer reads it. The token it repeats in `X-Auth-Token` is written into a
  `<meta name="sdauth">` tag of the document it is served from, so a script of another page has nothing to read even though
  the browser gives it the same cookie (`startSession`, `servePage`, `internal/webui/assets/app.js`).
- A request that did not come from this page is refused with 403. `Sec-Fetch-Site` must be `same-origin` — or the `none` of a
  navigation the user agent made itself, which is how a handed-out address is opened — and an `Origin` header, which every
  browser write carries, must name this listener's own `http://host:port` (`withOrigin`).
- A loopback listener asks the kernel who is behind a connection that *arrived from this machine*, and serves it only if the
  uid is this user's or root's; a peer it cannot name is refused. Root is served on purpose: it reads `config.json` and the
  log without the page, so refusing it gains nothing, and the forwarders this page is normally reached through run as root -
  measured, not assumed: a browser on the Windows side of WSL2 reaching a listener on `127.0.0.1` inside the distribution
  arrives *from* `127.0.0.1` with **uid 0**, and `docker-proxy` and `sshd` are the same shape. A connection whose peer address
  is not local is served without asking, since a uid on this machine says nothing about a process on another one. On Linux the
  uid comes from the kernel's socket table (`peerChecked`, `platform.TCPPeerUID`, `peerIsLocalAddress`, `peerUIDAllowed`);
  Windows and Darwin have no equivalent and serve every connection, which is stated where the check lives.

**The one that is left is the argv one**, and it is left. A reader of the command line is not a page and sends no headers,
so none of the three guards above speaks to it; on Linux the uid check now keeps *another account* - an account, not root
- from connecting at all, which is a real narrowing, but nothing there stops another process of the same account. What closes
it is unchanged and is still the `-tags webview` build: the page is reached through `webview.Navigate`, so the address never
leaves the process. Until that build is the default, the honest statement is that a browser started with the address in its
command line puts the token where the whole machine can read it, and everything else on this page is about not making that worse.

