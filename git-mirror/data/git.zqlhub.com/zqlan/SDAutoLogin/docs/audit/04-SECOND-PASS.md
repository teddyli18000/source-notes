# 第二轮对抗性审查（第 5 轮）

> **已被取代。** 本轮的 14 条发现已全部处置；逐条现状看 [`07-COVERAGE-PASS.md`](07-COVERAGE-PASS.md) §3.1 的「处置」列与 [`01-FIXES.md`](01-FIXES.md)。文件状态与阅读顺序见 [`README.md`](README.md)。

基线 `fix/audit-hardening-2026` @ `a97e726`，工作树干净，25 个提交。范围：**全仓全量**，维度：**安全 / 正确性 / 性能 / 可维护性 / 测试缺口**。

方法：按包边界分四条工作流并行审（`config`+`update`+`logging`；`portal`+`service`；`app`+`webui`+`i18n`+`brand`；
`platform`+`tray`+`cmd`+`tools/build`+交付链），关键结论另做一次独立复现（自写探针实测）。**本轮只出报告，不改代码。**

## 证据纪律

每条标 **实测** 或 **读码**。带「独立复现」标签的条目，结论由另一次独立复现确认，
而不是一份陈述。

## 总览

| 编号 | 严重度 | 层 | 一句话 | 复核 |
|---|---|---|---|---|
| T-1 | **P2 中** | config | 已知键的**大小写变体**被当未知键写回，绕过 `rememberPassword=false` | 独立复现 |
| T-2 | **P2 中** | config/cmd | `checkLoaded` 的报错让 `run`/`status` 等**硬退出**；`probeUrls` 只报不修，文案与行为相反 | 独立复现 |
| N-1 | **P2 中** | portal | 值级脱敏**顺序相关**，互为前缀的密码漏尾部到日志/页面 | 独立复现 |
| P-1 | **P2 中** | platform | Windows 自启动读回受 `reg.exe` **控制台代码页**影响；非 ASCII 路径下永不收敛并可抹掉 `--home` | 独立复现（条件面） |
| P-2 | **P2 中** | cmd | 「条目可用」判据用 `parseOptions`，它接受 `status` 等一次性命令 | 独立复现 |
| P-3 | **P2 中** | cmd | 重写条目丢弃本 build 读不懂的实参 ⇒ 降级一次永久丢 `--home` | 采信 |
| **U-2** | **P2 中** | app | `rollEntry()` 在 `bound == nil` 时空指针 panic，全仓无 `recover()` ⇒ 进程直接死 | 独立复现 |
| U-3 | P3 | app/platform | `/api/status` 每 5 s spawn 一次 `reg.exe`（6.68 ms/次） | 采信（实测） |
| N-5 | P3（我认为偏高） | service | `Stop` 超时后旧一轮仍发布状态，覆盖新配置结果 | 采信 |
| N-3 | P3 | service | 「接受但未确认」的登录既不退避也不冷却 | 独立复现 |
| N-6 | P3 | portal | 每次离线检查为一条会被丢弃的 debug 行做 4 MiB 脱敏：145 ms / 27 MB | 独立复现 |
| N-2 | P3 | portal | 脱敏只认两种编码；`%20` 与 HTML 转义整串漏 | 采信（四拼法实测） |
| N-4 | P3 | service | 切换服务类型的**瞬时**拒绝无冷却 | 采信 |
| T-3 | P3 | config | 「文件里有没有秘密」用序列化后子串 `"password":` 判定 | 采信 |
| T-4 | P3 | config | 口令文件是 check-then-use，而 `logging` 已用正确写法 | 独立复现 |
| P-4 | P3 | platform | `SetAutostart` 跟随符号链接写入 | 采信 |
| P-5 | P3 | platform | `quoteArgument` ↔ `splitCommandLine` 对「含空格且以反斜杠结尾」不往返 | 采信 |
| P-6 | P3 | platform | `AutostartEnabled` 把「读不到」当「没开」；12 次/分钟进程创建 | 采信 |
| T-5 | P3 | config | `mergeUnknownKeys` 解码失败时**静默**返回未合并数据 | 采信 |
| N-7…N-10 | P4 | service/portal | 退避上限缩短用户长间隔；`logBackoff` 与注释相反；一条未脱敏错误路径；`LoginResult` 无文档 | 采信 |
| T-6…T-8 | P4 | update | 清单解析双层 `*`；写探测每 6 小时建删文件；`checkForgeAddress` 对端口敏感 | 采信 |
| P-7 | P4 | platform | `reg` 走 PATH（其余外部命令已改绝对路径） | 采信 |

---

## 一、最要紧的四条（建议先修）

### T-1 · 大小写变体绕过「不留口令」（回归，R1b 引入）

**证据（实测）**：`"Password":"TOPLEVEL-SECRET"` + `rememberPassword:false`，程序自己保存一次后文件里仍有
`TOPLEVEL-SECRET`；改成小写 `password` 后为 0 次。

大写 `Accounts` 同样：保存后 `Accounts`（含口令）与 `accounts` 并存，口令仍在。`config --show` 显示该账号 → **值确实被采用，不只是残留字节**。

**机制**：`json.Unmarshal` 字段名**大小写不敏感**（值被采用），
`topLevelKeys` 用 `json.Marshal` 得到**规范小写名**（键被判外来）。两者不一致。

**同一函数的第二个洞（实测）**：键集取自「当前值的编码结果」，所以**值为空的已知键**
（`omitempty`）也被判为未知：`{"passwordFile":"","username":""}` 保存后两个键原样写回。

**建议**：`known` 改为大小写不敏感比较；更彻底的是用 `reflect` 扫 `json` tag 得到 **静态**名字集合，替掉「编码当前值」。
三条回归测试（`Password`/`Accounts`/`PortalBaseUrl`）。成本：小。协议兼容：无影响。

### T-2 · 「读得到、跑得动」只在托盘模式成立（推翻既有结论）

**证据（独立实测）**：只有 `probeUrls[0]` 非法、其余全部合法时
```
status  → exit=1
run     → exit=1     ← 服务模式（systemd/OpenWrt/deb 用的就是它）从未启动
对照（probeUrls 合法）→ run exit=124 = 真的跑起来了
文件 sha256 前后一致  ← 报错说「已复位为出厂默认」，但什么都没复位
```
`schemaVersion: 9` + 一个本 build 不接受的值同理：报错写「it runs on the defaults」，
实际 `exit=1`，而 `.old` 仍在（R3 做对了，但它保住的是「退路」，不是「能跑」）。

**为什么重要**：`probeUrls` 里一个非法值 = **每次开机/每次 systemd 重启都起不来**，
且 `probeUrls` 是唯一「只报告不修复」的字段，报错却说是它已被复位。用户唯一出路是手改文件。

**建议**：
1. `probeUrls` 也复位（`CompactProbes` 已有），做到「报告的就是修复的」；
2. 让 `checkLoaded` 返回**可区分**的结果（如 `ErrLoadedWithRepairs`），由 `cmd` 决定
   「继续 + 告警」（与托盘一致）还是「退出」；
3. 文案按实际语义改写。

成本：小。协议兼容：无影响（不动文件格式）。

### N-1 · 值级脱敏顺序相关

**证据（独立复现）**：`maskValues("bad password p@ss2026", ["p@ss","p@ss2026"])` = `"bad password ***2026"` —— 短密码在前，
长密码前缀被吃掉，尾部 4/9 字符漏出。配置顺序反过来则不漏。

**建议**：替换前按长度**降序**排序去重（n ≤ 账号数+1，成本可忽略）。加一条前缀测试。

### P-1 · Windows 读回受代码页影响（R4 引入的潜在回归）

**证据（实测 + 推断，已标注）**：65001 控制台下 `runValueOf` 正确；**936 控制台下同一份含中文的值返回 GBK 字节**（`d3 c3 bb a7`
= 用户），比较结果 `equals=false`。本机 `OEMCP=936`；GUI 二进制无控制台 ⇒ `reg.exe` 新建控制台取 OEMCP。

**为什么重要**：`entry.Program != exe` 恒成立 ⇒ **每次启动都重写自己刚写的条目**（写侧走 UTF-16 是对的，所以永不收敛）。
重写用**本次运行**的实参，于是手动启动（无 `--home`）时会把条目里的 `--home` 抹掉 ⇒ 下次登录用默认目录、账号「消失」。
**这正是第 4 轮收窄 R4 判据要防的后果，被检测机制本身重新打开了。**

**当前触发面**：本机 exe 路径是纯 ASCII（`C:\Users\lanzh`），不触发；
路径含中文（`C:\Users\张三\…`）即触发，在中文 Windows 上很常见。

**建议**：改用 `golang.org/x/sys/windows/registry` 直接读（`x/sys` **已在 vendor**，无需新依赖），消掉「进程能否启动 /
代码页 / stdout 格式」三重耦合，并顺带消掉 P-6 的 ErrDot 第三态与每次 7.4 ms 的进程创建。`autostart_windows.go` 约 30 行。

---

## 二、其余 P3

- **N-5**（运行代际未隔离）：`Stop` 超时后旧一轮仍能 `publish`，把用户刚改完配置看到的状态改回 Error、显示旧门户 IP、并撤销
  `Restart` 承诺的「refused 表清零」。触发只需一次 tick 超过 30 s（3 账号 × 6 s 超时 + 3 次回读）。

  建议给每次 `startLocked` 一个 run id，写回前比较。**不需要动门户契约**（与「无法取消在途请求」是两件事）。
- **N-3**（接受但未确认）：不调 `noteTransientFailure`、不加 `failStreak`、不设冷却 ⇒
  坏门户每 15 s 收一次口令，无上限。建议计入瞬时失败或给独立短冷却。
- **N-6**（145 ms/27 MB 的丢弃日志）：`portal.go:343` 在离线分支**无条件**求值
  `c.cut(body)`；而 `logging.Verbose()` 已存在 ⇒ 加短路，成本 1 行。
- **N-2**（编码形态）：只替换原样与 `QueryEscape`；`%20` 与 HTML 转义整串漏。
  建议补 `PathEscape`/`%20`/HTML 三种变体。
- **N-4**（切换的瞬时拒绝无冷却）：`transient()` 把 `2/3/4/5/6/8…` 全归门户故障，
  「门户忙」时每 15 s 重提一次登录。建议短等待（不要用 1 小时）。
- **T-3**（`holdsSecret` 用子串判定安全底线）：一个更新版本把机密放在别的名字下时，Windows 上 `RestrictToOwner`
  失败会被**静默忽略**，含机密文件照写。建议从模型算：`RememberPassword && 有密码` 或 `len(unknownKeys) > 0`（保守）。
- **T-4**（口令文件 check-then-use）：`Stat` 的 `info` 用于判权限，字节来自之后的
  `Open`。建议照 `logging` 的写法：只打开一次，用 `f.Stat()` 判，`f.Chmod` 作用于句柄。
- **P-2**（我的 R4 判据过窄，**已独立复现**）：`parseOptions` 接受
  `["status"]`/`["run"]`/`["--home=/data","status"]`（`err=nil`，命令在 `rest` 里）⇒一个写成 `exe status` 的条目被判「可用」而放过，登录时跑一条命令就退出。

  建议抽 `trayStartable(opts, rest)` 给 `main` 与 `syncAutostart` 共用。
- **P-3**（重写丢弃读不懂的实参）：降级方向上，更新版本的选项连同 `--home` 被一次性抹掉，再升级回去也不恢复（新 build
  看到「合法条目」不再写）。与第 4 轮的跨版本契约相反——配置有 `schemaVersion` 兜底，自启动条目没有。建议区分「看不懂」与「不能用」：未知选项只 Warn 不重写。
- **P-4**（`SetAutostart` 跟随符号链接写入）：把 `.desktop` 符号链接进 dotfiles 的人，
  开关一次会把目标文件整段覆盖。`config` 层已明确拒符号链接，这是不一致的第二套策略。
- **P-5**（往返不成立）：含空格且以反斜杠结尾的实参失败（`a b\` → `["a b\""]`）。**「`--home` 是否实际触发」这个结论成立**：
  唯一生产者是 `--home=` + `filepath.Abs`，`Clean` 去掉尾随分隔符，卷根 `D:\` 不含空格——**但成立的理由是路径空间巧合，不是函数正确**。
- **P-6**（`AutostartEnabled` 把「读不到」当「没开」）：`reg.exe` 起不来（ErrDot）时
  返回 false ⇒ 托盘显示未启用，尽管条目在。且 `/api/status` 每 5 s 轮询都 spawn 一次。
- **T-5**（`mergeUnknownKeys` 失败时静默返回未合并数据）：今天是死分支，
  但一旦可达，后果正是 R1b 要防的事被反转。建议 `return nil, err`。

## 三、P4

`N-7`（退避上限把 15 min 缩短为 5 min）、`N-8`（`logBackoff` 与注释相反）、`N-9`（`NewRequest` 失败路径未脱敏）、
`N-10`（`LoginResult` 字段语义无文档，`MaskSecrets` 与 `maskSecrets` 只差大小写）、`T-6`（清单解析双层 `*`、不还原 `\`
转义）、`T-7`（每 6 小时在程序目录建删一次探测文件）、`T-8`（`checkForgeAddress` 对端口敏感）、`P-7`（`reg` 仍走 PATH）。

## 四、明确「不该改」（负面发现同样有价值）

- **更新链的信任根是成立的**，不建议动：两个小文件先从同一 forge 主机取、签名先于解析、装哪个文件由**已签清单**决定、
  标签必须等于清单版本、显式拒降级、归档摘要核对、重定向不得离开主机与 scheme。清单/标签/`browser_download_url` 全不可信时仍装不错东西。
- **性能不是问题（实测）**：`LoadConfig` 36 µs（含两趟解码 + 一次 marshal）；`Save` ≈ 10.5–12.9 ms，**几乎全是两次 fsync**，
  有没有未知键在这个量级里分不出来。不建议为「每次 Save 两趟解码」做优化。
- **JSON 重复键行为一致（实测）**：两趟解码都遵守 last-wins，没有「读一个值、写另一个值」。
- **原子性与崩溃恢复足够**：临时文件 + `Sync` + rename + `syncDir`，失败路径有
  `RLIMIT_FSIZE` 测试钉住。唯一未覆盖的是 SIGKILL 残留 `.tmp`（不建议为此加锁）。
- **`internal/tray` 33.1%**、`singleinst_other.go`、明文凭据、`Retry-After`/取消在途请求：
  既有取舍，不重报。
- **`splitCommandLine` 不模拟 CreateProcess 的未引号路径逐段尝试**：可以不做。
- **Docker/CI 未发现问题**：显式 COPY 白名单 + `**/*.key` 双保险；两个 job 各自声明 `permissions`（test 只 `contents:read`）；
  token 走环境变量而非 URL；`sign` 限定 tag 或 `workflow_dispatch@main`；`verify` 排在 `sign` 之后；deb/rpm 无维护者脚本。

## 五、测试缺口（只列失败路径）

1. 已知键的**大小写变体**过一次 `Save` —— T-1 的唯一回归门，现有未知键测试用的名字
   不与已知键碰撞，正好绕开。
2. `LoadConfig` 返回 error 时**调用点**的行为 —— 没有一条测试问「那程序还能起来吗」，
   而实测答案在 `run`/`status` 与托盘之间是**不对称**的（T-2）。
3. 未知键在**设置页保存路径**（`PageBase()` → decode → `Save`）—— 只测了「载荷不带
   未知键」，没走完整体重写这条真实路径。
4. `probeUrls` 非法时是否被复位 —— 缺这条断言让 T-2 一直没人发现。
5. 两个密码互为前缀（N-1）、转义形态回显（N-2）。
6. `Restart` 发生在 `Stop` 超时之后、旧一轮继续 publish（N-5）。
7. 「接受但永不确认」跨两轮（N-3）、切换的**瞬时**拒绝（N-4）。
8. `nextBackoff` 在 `base > maxBackoff` 时（N-7）、`logBackoff` 的重复行（N-8）。
9. `ParseChecksums` 的二进制模式行、重名行、以 `*` 开头的名字（T-6）。
10. `checkForgeAddress` 在显式端口下（T-8）。
11. **Windows 侧**：`cmd/autostart_test.go` 与 `internal/platform/autostart_test.go` 都是 `!windows` ⇒ `syncAutostart`
    与注册表往返**在 Windows 从未执行**；`autostart_windows.go` 全仓零测试（本轮的探针证明它可测）。尾随反斜杠列无测试（P-5 因此隐身）。
12. `SetAutostart(false)` 只在「文件不存在」上测过；`AutostartEnabled` 的失败语义无测试。

## 六、判定：最薄弱的三处

1. **「哪些键属于我」这个判据有三个版本，彼此不等价**（T-1、T-3）：`json.Unmarshal` 按大小写不敏感决定「值被采用」；
   `topLevelKeys` 按规范名+当前值决定「键属于我」；`holdsSecret` 按序列化子串决定「文件里有没有秘密」。三者任一不一致，
   安全属性就以「看起来正常工作」的方式失效。修法都在「把判据从字符串/字节改成模型或静态集合」，单条 1–5 行。
2. **契约与实现的距离**（T-2）：`checkLoaded` 的注释与报错写「已复位、会继续跑」，实现却是 `return error` + 五个入口
  `return 1`，唯一继续跑的入口正是最不需要它的（托盘，有人看着）。`schemaVersion`/未知键这套机制本身是干净的，
   **唯一被它辜负的场景是「降级后的服务进程」**——那正是 `.old` 存在的理由。
3. **`autostart_windows.go` 把三重耦合塞进一个只读判据**（P-1、P-6）：进程能否启动、
   控制台代码页、stdout 文本格式；而这个判据的**假阴性直接变成一次写操作**。

---

## 七、设置页与界面层（`internal/app` + `webui` + `i18n` + `brand`）

### U-1 · 大小写变体：端到端证据（与 T-1 同一根因）

**这一条把 T-1 从「文件层面」推到「用户操作层面」，因此是本轮最该先修的一条。**

**证据（实测，经设置页）**：文件含大写 `"Accounts":[{"username":"s1","password":"SECRET-A"}]` + `rememberPassword:false` →
`LoadConfig` 读到账号与 `rememberPassword=false` → `POST /api/config`（空口令、`rememberPassword:false`）→ **200** →
保存后文件同时含 `"Accounts"`（**原样带着 `password`**）与 `"accounts"`。对照（规范小写）同一请求 → 口令被删掉。

**为什么这是最该先修的**：`rememberPassword=false` 是用户**显式声明的安全属性**，而设置页是唯一的写入口。`internal/app`
现有一条 `TestASaveFromThePageDoesNotWriteASecretGivenToTheRun` 断言的正是被击穿的那条不变量，但它只在规范拼写下成立 —— **测试守住了自己想到的形状**。

### U-2 · `rollEntry()` 空指针 panic（崩溃，无 recover）

**证据（独立复现）**：`URL()` → `Stop()` → `rollEntry()` ⇒
`PANIC reproduced: runtime error: invalid memory address or nil pointer dereference`；`grep -rn 'recover()' --include=*.go cmd internal tools` → **无命中** ⇒ panic 直接结束进程，托盘随之消失。

**机制**：`open()` = `URL()` 与 `rollEntry()` **两次独立取锁**（`settings.go:280-293`）。夹在中间的
`Stop()`（`reapWhenIdle()` 每 60 s 醒一次、空闲 15 min 后触发，或退出路径）把 `bound` 置空，`rollEntry` 仍去解引用它。

**附带**：同一状态让 `hostAllowed`（`settings.go:442-446`）在 `bound == nil` 时 **返回 true**（fail-open）—— 将来任何让
`bound` 先于请求失效的改动都会**静默关掉 DNS-rebinding 防护**，且没有任何测试守着。

**建议**：`rollEntry` 锁内先判 `if s.bound == nil { return "", errNotServing }`，`open()` 收到就重试一次 `URL()`；
`hostAllowed` 的 `bound == nil` 改为拒绝（没有监听器就不可能有请求，返回 true 只会掩盖错误）。成本 ~8 行 + 2 条测试。

### U-3 · 每次 `/api/status` 轮询 spawn 一个 `reg.exe`

**证据（实测）**：Windows `reg query` 20 次 = 133.7 ms ⇒ **6.68 ms/次**；同一 handler 在 Linux 实测 **13.1 µs/次**。
`app.js:1529` 每 5 s 轮询 ⇒页面开着就一直继续，Windows 上 99.8% 的轮询开销是进程创建。与平台层 P-6 同一根因（spawn `reg.exe`）。

**建议**：本层最小改动是给自启动状态加 30 s TTL 缓存（动作成功后失效），~10 行；彻底做法是 `internal/platform` 改用
`x/sys/windows/registry`（约 10 µs）——但 `registry` 子包**未 vendor**，需 `go mod vendor` 增量，属平台层。

### U-4 · 页面把不同的拒绝压成一条文案，另一处失败完全静默

**证据**：`testEntry`（`app.js:1000-1003`）对**所有**非 2xx 都说「这个账号没有填写密码，或者已被停用」——而 403
实际是「会话失效」、400 是「请求畸形」。`btnReload`（`app.js:1242-1249`）**没有 else 分支**，`reload` 失败时什么都不显示，
`err.loadFailed` 这条文案在页面上从未被使用。

**建议**：抽 `toastRefusal(res, fallbackKey)`：403/0 → `msg.stale`，否则读
`res.data.error`/`errors._`；`btnReload` 补 else。~15 行 JS，无新增 i18n。

### U-5 · 请求可自带 `schemaVersion`，内存/应答与文件长期不一致

**证据（实测）**：发 `{"schemaVersion":99,…}` → 200，应答与运行中配置都说 99，而文件写 `"schemaVersion": 1`。
不触发自锁（`needsNewerBuild` 只在 `unmarshalFrom` 算），只是状态说谎，并把一个合理改进卡住（让页面**提前**置灰保存按钮）。

**建议**：`handleConfig` 解完请求后 `next.SchemaVersion = s.state.Config().SchemaVersion`
（与 `PasswordSource` 同样处理），或 `Save` 成功后回写。2–3 行。

### U-6 · `DisallowUnknownFields` 的判定是大小写不敏感的

**证据（实测）**：`{"nope":1}` → 400；`{"Accounts":[…]}` → 200 且被保存；
`{"accounts":[{"USERNAME":…}]}` → 200；重复 `accounts` 键 → 200（取后者）。

**意义**：与 U-1/T-1 **同一根因** —— `encoding/json` 的匹配语义比「规范键集」宽。
记下来是为了避免下一轮把「加个 `DisallowUnknownFields` 就够了」当防线。建议只改注释。

### U-7 · Go 结构体与 `app.js` 是两份手写字段清单

**证据（读码）**：`collect()` 发 19 个键、`applyConfig()` 读 17 个、Go 侧 18 个 json 字段。新增 Go
字段会被静默保留（页面没有控件），重命名/删除则每次保存都 400，原因只在日志里。**这是本层唯一「改 Go 不红、改前端也不红」的耦合。**

**建议**：在 `internal/app` 加一条交叉校验测试（该包已同时导入 `config` 与 `webui`）：从 `webui.Assets()` 读 `app.js` 取
`collect()` 的键，与 `json.Marshal(*config.Config)` 的顶层键比对，允许显式例外表。~30 行测试，零运行时代价。

### 界面层明确「不该改」（负面发现）

- **会话 cookie 非 HttpOnly / 非 Secure / SameSite=Strict**：~~页面必须用 JS 读它重放 `X-Auth-Token`；回环 + CSP
  `script-src 'self'` + 无内联脚本 + `app.js` 无 `innerHTML` 拼接 ⇒ XSS 面已关掉。既有取舍。

  ~~ **本条第 2 句被第三轮推翻，已改**：浏览器**不按端口隔离 cookie**，回环上任意端口的页面与设置页共享同一个 cookie jar，所以
  CSP 与同源策略关掉的是本站内的 XSS，关不掉另一个端口的页面**直接读走**这个会话、进而驱动 `/api/*`。

  现在：cookie 改 `HttpOnly`，页面改读服务端写进文档的 `<meta name="sdauth">` 取 `X-Auth-Token`（`startSession` / `servePage`
  / `app.js`）；`withOrigin` 按 `Sec-Fetch-Site` 与 `Origin` 拒绝非本站请求；回环监听再按对端 uid 拒绝（Linux 有效，Windows/Darwin 无等价接口，如实跳过）。

  仍然剩下的只有 argv 一条（`--app=<address>` 把 entry token 放进命令行），关法是 `-tags webview` 构建——见 `01-FIXES.md`
  同名小节，那里同时撤掉了「只能抢跑约 100 ms」这个并不成立的上界。
- **一次地址只能开一次**：设计如此。
- **`/api/bootstrap` 带 `schemaVersion` 与全量 config**：实测 10 908 B / 74.9 µs，
  不含存储口令、不含未知键。
- **`Raw` 进载荷并由 `<pre>` 显示**：产品决定；但它把门户侧 N-1 的暴露面从日志
  扩大到**屏幕与截图/粘贴的支持材料**。
- **两个标签页的 lost update**：实测 20 轮 × 4 并发保存，文件始终合法、内存与磁盘 0/20
  分歧；加 ETag 的复杂度大于收益。
- **`tailLog` 每次读整个文件**（≤4 MiB，仅 about 页签打开时）：不值得改。

**界面层实测通过的部分**（值得记录）：`tokenEqual` 恒定时比较、`withHost` 拒绝 `127.0.0.1.evil`、`/static/` 的 `..` 与
`%2e%2e` 全部落空、415/400/403 文案与日志不含口令值、`-race` 全绿。

---

## 八、实施状态（本报告交付后）

按「先修 P2，再挑成本低的 P3」落地 7 组，逐项附可证伪断言（每条都有变异反证或独立复现），
分 7 个提交推送到 PR #2。

| 项 | 状态 | 关键断言 |
|---|---|---|
| T-2 服务模式 | 已修 | 只有非法 `probeUrls` 时 `run` 退出码 1 → **124**（真的起来），文件字节未变；更新版本仍拒写 |
| T-1 / U-1 大小写变体 | 已修 | 键集改为 `reflect` 静态集 + `EqualFold`；4 种变体均不再泄漏口令；真未知键仍保留 |
| U-2 `rollEntry` panic | 已修 | 去掉 nil 守卫立即 panic；`hostAllowed` 改 fail-closed；覆盖率 76.2→76.7% |
| P-1 自启动读回 | 已修 | 改用 `x/sys/windows/registry`，不再 spawn `reg.exe`；vendor 只增该子包，`go.mod`/`go.sum` 零变化 |
| P-2 判据共用 | 已修 | `trayObstacle` 由 `main` 与 `syncAutostart` 共用；`status`/`run`/`--version` 均判非托盘启动 |
| P-3 降级不抹参数 | 已修 | 看不懂的选项只 Warn 不重写；指向别的程序仍重写 |
| N-1 / N-2 / N-6 脱敏 | 已修 | 按长度降序 + 5 种拼法；verbose 关时根本不构造 |
| N-3 / N-4 / N-7 / N-8 节奏 | 已修 | 未确认登录计入退避（会收敛）；瞬时切换 1 分钟；上限 `max(base, maxBackoff)`；WARN 只一次 |
| T-3 / T-4 / T-5 config | 已修 | `holdsSecret` 从模型算；口令文件只打开一次；`mergeUnknownKeys` 失败不再静默 |
| U-3 | **顺带解决** | P-1 换掉 `reg.exe` 后，`/api/status` 的开销从 6.68 ms/次降为微秒级，TTL 缓存不必做 |

**验收（实测）**：gofmt 干净 · `go vet` 双平台干净 · `go test -race` 13/13 ·windows amd64/arm64/386 交叉编译 · **Windows
真实执行 13 个测试包 0 失败** ·覆盖率 config 91.6→**92.6%**、service 95.1→**95.6%**、platform 83.0→**83.2%**、cmd
73.3→**74.8%**、app 76.2→**76.7%**、portal 87.3→**87.8%**。

### 第二轮收尾：全部发现已处理

上面的「仍未做」清单在本轮之后**全部关闭**，合计 12 个提交（分支共 38）：

| 项 | 处置 |
|---|---|
| **U-4** | 页面所有拒绝走同一个 `toastRefusal`：403/连不上 → `msg.stale`，否则 `error` → `errors._` → 调用方兜底；`reload` 失败不再静默（`err.loadFailed` 第一次有了用户可见去处） |
| **U-5** | 请求带来的 `schemaVersion` 在 `handleConfig` 解码后复位为运行值；文件版本仍由 `marshal` 无条件写 `currentSchemaVersion` |
| **U-7** | 新增 `internal/app/page_contract_test.go`：用 **`reflect` 扫 json tag**（不是 `json.Marshal` 零值——后者丢 4 个 `omitempty` 字段）与 `app.js` 的 `collect()`/`applyConfig()` 交叉校验，5 条显式例外；故意改名会红，且给出「缺哪个键/多哪个键」 |
| **N-9** | `NewRequest` 失败路径也走 `maskedError` |
| **P-5** | 尾随反斜杠按 `2n` 加倍；往返表 + **341 个值的性质测试**（字母表 {a, 空格, 反斜杠, 引号} × 长度 0–4） |
| **P-6** | 新增 `platform.AutostartState() (enabled, known)`：区分「没有条目 / 有条目 / 读不出来」；`SetAutostart` 不再把「读不出」当「已是目标状态」 |
| **T-6** | 删掉多余的第二次 `*` 剥离；行首 `\` 明确拒绝并写进错误文案 |
| **T-7** | 可写性探测按 `(dir, 目录 mtime)` 缓存，一次进程只探测一次（mtime 在探测**之后**读——探测本身会移动它） |
| **T-8** | `hostKey` 归一化默认端口；跳转计数注释与代码对齐 |
| **版本纳入被签字节** | `Check` 在报候选版本前先取 `SHA256SUMS` + 验签 + **从清单文件名读版本**，与 tag 不一致即 fail-closed；无任何可校验字节 ⇒ 不报版本且 `Install.Possible=false`。**改前实测**：tag `v9.9.9` + 真实 1.3.0 清单 ⇒ `Latest="v9.9.9"` 直接进托盘与设置页；**改后**同一场景 ⇒ `Newer=false Latest=""`。「不可达」与「拿到但验不过」是两种不同结果。**第三轮更正**：清单文件名里的版本只用于与 tag **比较**，报告给用户的 `Latest` 仍是未签名的 tag；且「不一致」的判据是各段解析后比较，故 `v1.3.0+任意后缀`、`v1.3`、`v01.3.0` 都算一致。见 `05-THIRD-PASS.md` 的 F-02。**第三轮已关掉显示这一半**：`Latest` 改取被签名清单的文件名拼写，tag 只作门槛；仍剩 `-X` 注入的 `BuildVersion` 自证问题 |
| **Windows 测试进 CI** | 新增 `test-windows` job（`runs-on: windows-latest`，不在容器里）。**前提如实**：需要组织注册一个带该标签的 Windows runner，否则该 job 会一直排队 |
| **权威门禁 flake** | `tools/build test` 曾随机红：`internal/config` 的 `RLIMIT_FSIZE=64` 与 go 为「结果可缓存」传入的 `-test.testlogfile` 相撞（EFBIG）。加 `-count=1` 后不再缓存、不再传 testlog；连跑三次全过 |

**最终验收（实测）**：gofmt CLEAN · `go vet` 双平台 clean · `-race` 13/13 ·windows amd64/arm64/386 交叉编译 ·
`go run ./tools/build test` → `== test done` ·**Windows 真实执行 13 个测试包 0 失败**。

覆盖率：config **92.6%** · service **95.6%** · brand 95.6% · portal **89.2%** ·update **86.3%** · logging 84.1% · platform
**84.3%** · app **76.7%** · webui 75.0% ·cmd **74.8%** · i18n 74.4% · tray 33.1% · tools/build 37.4%。

### 仍然开放的（都不是代码问题）

- **Windows runner 注册**：`test-windows` job 已就位，但没有 runner 就一直排队。
- **`-X` 注入的版本**：改它需要**替换二进制本身**，任何自校验都挡不住（二进制可连同校验一起换）。这是「纳入了被签字节」这一项的正确边界，不是遗漏。
- **合并 PR #2**。

### 一条方法论记录

第二轮 6 条 P2 里，**3 条是我上一轮自己造成的**（T-1 的未知键保留、P-1 的读回机制、P-2 的判据）。
它们漏过去的共同原因是**测试只覆盖了想到的形状**：未知键测试用的键名不与已知键碰撞；自启动测试只问「选项合不合法」
而不问「这次调用是不是托盘启动」。所以这一轮的验收统一改成「用另一种方式撞它」——另写探针、跑真二进制看退出码、把 bug 放回去看测试是否变红。
