# 真机验证：Windows 产品二进制（第 3 轮）

## 结论摘要

用项目自己 `dist/` 里已有的 Windows 二进制在真机（`DESKTOP-367AV2G`）上执行，**三项观察**：

1. `status` 走完整启动路径并按正确语义返回：真实 HTTP 尝试 → `portal unreachable … Get "http://10.9.1.3/": EOF`，退出码 1。
2. `status --json` 输出合法 JSON，字段完整。
3. **`config.json` 的访问列表在真机上确实只剩运行账户一项** —— 这是此前只有读码置信度的项，现已实测确认。

## 实测记录

```
> SDAutoLogin-windows-amd64.exe status
portal       : http://10.9.1.3/
reachable    : false
state_known  : false
online       : false
client_ip    : -
account      : -
online_since : -
detail       : portal unreachable at http://10.9.1.3/: Get "http://10.9.1.3/": EOF
exit=1

> SDAutoLogin-windows-amd64.exe status --json
{"portal":"http://10.9.1.3/","state":"unreachable","reachable":false,"known":false,
 "online":false,"clientIp":"","account":"","onlineSince":"","detail":"portal unreachable ..."}

> (Get-Acl config.json).Access
DESKTOP-367AV2G\lanzh : FullControl        # 恰好 1 个 ACE
```

日志行同样正确（`app dir`、`http get http://10.9.1.3/ failed after 5002 ms`），
说明启动路径、日志初始化、门户客户端与状态渲染在真机上端到端工作。

## 新发现的部署约束（值得处理）

**本机已启用 Smart App Control，它会阻断新构建的未签名可执行文件。**

```
> .\SDAutoLogin.exe --help
程序"SDAutoLogin.exe"无法运行: An Application Control policy has blocked this file

HKLM:\SYSTEM\CurrentControlSet\Control\CI\Policy
  VerifiedAndReputablePolicyState = 1     # 1 = Smart App Control 开启
C:\Windows\System32\CodeIntegrity\CiPolicies\Active\  # 另有 WDAC 策略
Get-AuthenticodeSignature → NotSigned
```

判定依据（已做对照实验）：

| 二进制 | 结果 |
|---|---|
| 本次新构建、放在 `%TEMP%` 的产品二进制 | **被阻断** |
| 同一个二进制改名为 `prod-copy.exe` 后 | **仍被阻断**（⇒ 与文件名无关） |
| Go 测试二进制（同一次构建、同样未签名） | **PASS, exit 0** |
| **项目 `dist/` 下已有的产品二进制**（同样 `NotSigned`） | **正常运行，exit 0** |

⇒ 阻断的判据是 Smart App Control 的内容/信誉判定，不是名字或路径：它已放行 `dist/` 里那个（此前多次运行、已有本地信誉），
而拒绝任何它没见过的行为者。这解释了 `dist/` 二进制可跑、而新构建的副本不可跑。

**对本项目的意义**：SAC 在「已签名」与「信誉良好」之间放行，Go 测试二进制因内容形态被放行，
而**未签名的新发布二进制会被拒绝**。若用户机器启用了 Smart App Control（Windows 11 默认在新装机上启用），下载未签名发布可能根本无法运行。建议：
- 在文档的「安装/故障排查」里写明这一现象与解法（右键属性 → 解除锁定并不够；需签名，
  或用户手动关闭 SAC）；
- 发布流程考虑代码签名（当前只有更新链的 ed25519 签名，那是校验**更新**的，不是
  Windows 的 Authenticode 签名，两者解决的不是同一个问题）。

## 未能完成的部分与原因

- **托盘/UI 路径未验证**：`run` 会拉起托盘图标并阻塞，属交互式动作，不适合在用户桌面上
  无人干预地执行。
- **隔离的 `--home` 冒烟没做成**：我用 `$home` 作变量名，而 PowerShell 的 `$HOME` 是 **只读**变量，赋值静默失败，
  命令退回了真实用户目录 `C:\Users\lanzh`。影响已清理（只留下默认 `config.json` 与 434 字节日志，都是我这次产生的，已删除）。
  复现时请改用别的变量名（如 `$datadir`）。
- **新构建的二进制在本机无法执行**，受上述 SAC 策略限制；本轮改用 `dist/` 里已有的二进制完成验证。
  若要在本机验证「刚构建的那一份」，需要关掉 Smart App Control 或对该二进制签名。
## `1.3.0-rc.3` 待真机验证的清单（2026-11-04）

前两轮的记录在上；这一节只列**这一版相对上一轮真机验证之后新增或改变的行为**，按「跑一次就能看出真假」的方式写。拿到 release
页上的 `SDAutoLogin-1.3.0-rc.3-windows-amd64.zip`（解压出 `SDAutoLogin.exe`），**建议放在空目录里跑**，它会在同目录建 `config.json`。

| # | 命令 / 操作 | 期望 | 为什么这一版要单独验 |
|---|---|---|---|
| 1 | `SDAutoLogin.exe version` | `1.3.0-rc.3`（可能带 `+<commit>`） | 版本经 `-X` 注入，交叉编译产物要确认注进去了 |
| 2 | `SDAutoLogin.exe help` | `Exit codes:` 一节列出 **0–7**，「离开校园网」是 **7** | 退出码表在这一版之前重写过 |
| 3 | 校园网内 `status` | `campus: on` 或 `unknown`，退出码 0/1/3 | 不能把「在线」误报成「离开」 |
| 4 | 拔网 / 换手机热点后 `status` | `campus: off`，退出码 **7** | 容器健康检查认这个码 |
| 5 | 启动后看日志（门户只答 http 时） | **不应出现**任何 https 相关 WARN | 新加的提示只在「同一主机也答 https 且证书受信」时才出声 |
| 6 | 启动后看日志（该主机确实也答 https 时） | 一条 WARN，点名仍是 http 的设置项，并说「先确认登录也能走 https 再改」 | 这条提示是本版新增；**不要**为了让它出现去关证书校验（代码里没有 `InsecureSkipVerify`） |
| 7 | 若能看到门户回 `503 + Retry-After` | 日志出现 `the portal asked for … before the next request`，且下一轮真的等那么久 | 上一版之前是 1.1 秒就回去 |
| 8 | 设置页把检测间隔改成 `999999` 保存 | **保存失败**并在输入框旁给提示（不是静默改成 86400） | 这一版之前会静默改写 |
| 9 | 托盘 tooltip | 中文状态行，不是 `dial tcp …` | 状态行做过情境化改写 |
| 10 | 日志文件里搜 `password=` | 零命中（`portalBaseUrl` 里写过凭据时也应为空） | 口令掩码 |

**已知的 Windows 特定坑（遇到不算新缺陷）**：

- **Smart App Control / SmartScreen 可能直接拦掉未签名的 exe**（`VerifiedAndReputablePolicyState=1` 时改名无效）。

  这与更新链的 ed25519 签名解决的是不同问题，根治要 Authenticode：`SDAUTOLOGIN_SIGNING_CERT=<pfx> SDAUTOLOGIN_SIGNING_CERT_PASSWORD=… go run ./tools/build codesign`（无证书时该任务打印 `codesign skipped: no certificate configured` 并 exit 0）。
- **托盘占着日志文件时滚动会失败**，文件会继续增长，属已知边界。

**反馈什么最有用**：任一项失败时给三样——命令、原样输出（含退出码）、对应的 `config.json`
（**抹掉账号密码**）。不需要日志全文。

## `1.3.0-rc.5` 待真机验证的清单（2026-11-04）

上面 `rc.3` 的 10 项里，**1–7、9、10 仍然照做**（命令行、退出码、日志、凭据掩码这一版都没改）。
第 8 项的期望变了，另外新增五项 —— 这一版重做了设置页，是页面行为的第一次真机检验。

拿到 release 页上的 `SDAutoLogin-1.3.0-rc.5-windows-amd64.zip`，解压出 `SDAutoLogin.exe`，**放在空目录里跑**（同目录会建
`config.json`），然后执行 `SDAutoLogin.exe run --settings=127.0.0.1:8088`，用日志里给出的那个带令牌的地址打开页面。

| # | 操作 | 期望 | 为什么这一版要单独验 |
|---|---|---|---|
| 1 | `SDAutoLogin.exe version` | `1.3.0-rc.5`（可能带 `+<commit>`） | 版本经 `-X` 注入 |
| 8′ | 设置页把检测间隔改成 `999999`，**点别处让它失焦** | 输入框当场变红并显示「最长 24 小时」，**不用按保存**；`保存` 按钮同时变成置灰的「部分字段需要先修正」 | 上一版要按保存才拒绝；这一版改了校验时机 |
| 11 | 开着页面按 **Tab** 走一整圈 | 每一个获得焦点的控件都**看得见焦点环**，没有任何一个被底部保存条或顶部标签条压住 | 这一版把保存条改成吸底，曾把底部 57px 内的焦点整条盖住（WCAG 2.4.11），修复后应无遮挡 |
| 12 | 全新目录、**不新增账号**，直接在「高级」里改界面语言 | 页面**立刻**变中文，并提示「语言已切换，其余字段还需修正后才能保存」；`config.json` 只多一个 `language` 字段，`accounts` 仍为空 | 上一版改不了语言（整份保存被「没有账号」拒绝） |
| 13 | 干净页面（不动任何字段）切到「关于」 | 不滚屏就能看到 **退出程序** 按钮，点它弹出确认，确认后程序退出、页面变「程序已退出」 | 上一版它随隐藏的页脚一起消失，`--settings` 下等于退不出去 |
| 14 | Windows 设置里切到**深色模式**，刷新页面 | 整页跟着变深色：卡片、边框、输入框、状态色都协调，没有哪块仍是浅色 | 两套主题的 token 这一版才做到对称定义 |
| 15 | 把窗口缩到很窄（约 480px 宽） | 字段变单列、没有横向滚动条、文字不被截断 | 单列版式的窄屏断点 |

**这一版页面换了一套布局**（单列 + 顶部标签 + 分组卡片）。若你觉得「哪儿看着不对」，最有用的反馈是
**截图 + 窗口宽度 + 浅色还是深色**，比文字描述准。


## `1.3.1` 待真机验证的清单（2026-11-09）

内容等于 `1.3.0` 加三处修复。上面 `rc.5` 那一章的 15 项**全部照做**，版本号一栏改成
`1.3.1`；`1.3.0` 那一章的第 16、17 项（Tab 走一圈、长按 Enter）仍然要做；另加两项
`1.3.1` 才有的行为。

拿到 release 页上的 `SDAutoLogin-1.3.1-windows-amd64.zip`。

| # | 操作 | 期望 | 为什么这一版要单独验 |
|---|---|---|---|
| 18 | 用**两个不同的 `--home`** 各起一个副本 | 两个都能跑，互不干扰；日志里各自的 app dir 不同 | `1.3.1` 之前，单实例的汇合名字到处一样，第二个目录的副本会被第一个拦住 —— 这是缺陷，不是提示问题 |
| 19 | 在同一个 `--home` 上再起第三个 | 被拒，且提示里写着**占着它的那个副本的目录与 config.json 路径**；Windows 上还给「从托盘关掉」这条出路（命名 mutex 报不出持有者 pid） | 同上；顺带确认提示指向的是真实存在的东西 |

**先把它解压到本地磁盘再运行**（例如 `%LOCALAPPDATA%\Temp\sdcheck\`）。

> 这条不是洁癖：从 `\\wsl.localhost\…` 这类网络/共享路径直接运行同一个 exe，Windows 会命中
> **旧的映像缓存** —— 实测同一个文件（md5 一致）从共享路径跑报 `1.3.0-rc.4+651e5d7`，复制到
> 本地磁盘再跑报 `1.3.0-rc.6+427e954`。差的是版本号，会让人以为发错了包。

| # | 操作 | 期望 | 为什么这一版要单独验 |
|---|---|---|---|
| 16 | 在设置页按 Tab 走一整圈 | 每个获得焦点的控件都看得见焦点环，没有哪个被底部的保存条或顶部标签条压住 | 保存条是吸底的，`rc.5` 曾把窗口底部 57px 内的焦点整条盖住（WCAG 2.4.11），`rc.6` 修的 |
| 17 | 打开退出确认框后**按住 Enter 不放** | 确认框停在那里，程序**不退出**；松开后再按一次才退出 | `rc.6` 之前，长按的重复按键会落在一打开就获得焦点的「确定」上，一次按键就能退出程序 |

已有实例在跑时，第 16、17 项要注意：**先关掉托盘里的旧实例**，否则单实例守卫会让新解压的这份直接退出
（日志里写「another instance is already running」）。


### 这台机器上验不了托盘的原因（2026-11-09 实测，写给下一个人）

想在这台 Windows 上开托盘，会连撞两堵墙，都是**环境**而不是程序：

1. **Smart App Control 是开着的**（`VerifiedAndReputablePolicyState = 1`）。新解压的
   `SDAutoLogin-1.3.1-windows-amd64.exe` 复制到本地磁盘后直接运行报
   `Permission denied` —— 签名之前它进不去。旧的、已被本机认可的副本可以跑，
   但它不是这一版。**所以清单里的「复制到本地磁盘」还不够**：要么先给发布签名，
   要么在这台机器上关掉 SAC 再验。
2. **能跑的那份旧副本（`1.3.0-rc.6`）没有出现托盘窗口，也没留任何解释。**
   实测：进程在跑、检查循环在跑、日志只有 `running in the background … press Ctrl+C to quit`；
   用 `FindWindow("SDAutoLoginTrayWnd")` 查窗口句柄为 0，而代码里 `a.create()` 失败时
   会打印 `creating the tray icon: … falling back to background mode` —— **日志里没有这一行**。
   两种可能，都没被证实：旧副本的托盘路径与当前代码不同；或者窗口在某些会话里建不出来却不报错。
   **这条要在没有 SAC 的机器上重验一次**，再决定是缺陷还是环境。


## `1.3.2`（2026-11-09）：只换了图标

要求与上面 `1.3.1` 那一章完全相同，只有一处可见差别：**托盘图标、窗口图标与
`winres/icon.ico` 现在是「圆章里一支胡萝卜 + 两道信号弧」**。顺带修了图标的两个老毛病
（边缘彩色描边、大尺寸下长弧画成点串）。

与清单相关的只有一件事：解压后 `SDAutoLogin.exe` 的图标应当是一支胡萝卜；如果仍是
挂锁，说明拿到的是旧包。

