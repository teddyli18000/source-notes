# 第五轮对抗性审查（第 8 轮）：覆盖 × 性能 × 稳定性 × 安全 × 便捷 —— 汇总与终裁

- **基准**：`521e8d8`（`46daff8` 代码 + `521e8d8` 文档，闸门/降级功能落地：40 文件 +3945/−92）
- **对象**：本轮新增的「离开校园网 = 廉价预检 + 长退避 + 可中断等待」与「降级标注 + 一键重试 + 有限次回搬」
- **五面报告**：`/var/tmp/rev-coverage/FINDINGS.md`（CV）、`/var/tmp/rev-perf/FINDINGS.md`（PF）、
  `/var/tmp/rev-stability/FINDINGS.md`（ST）、`/var/tmp/rev-security/FINDINGS.md`（SE）、`/var/tmp/rev-usability/FINDINGS.md`（UX）
- **本文件**：汇总与终裁。只写这一份；不改产品代码、不改前六轮记录。
- **复现环境**：WSL2 / Ubuntu 24.04 / go 1.26.8 linux/amd64；`TMPDIR=/var/tmp/s07`；
  副本 `/var/tmp/verify07`（`git archive 521e8d8`）；二进制 `/var/tmp/s07/sda`。
- **复验环境的两条陷阱（2026-11-02 补）**：① **`GOPROXY=https://goproxy.cn`**——本机默认的 `proxy.golang.org` 取模块 i/o
  timeout，`go run ./tools/build …` 会卡在取依赖上而不是报编译错；② **`TestTheSourcesCarryTheVersionOfTheLatestTag` 在有无 tag
  时行为不同**：树里有 tag 时它要求 `payload.Version == 最新 tag`（`git describe --tags --abbrev=0`，只看可达 tag），
  所以「升了版本、还没建 tag」的树**必红**，而 `git clone --no-tags` 的副本因 `t.Skip` 显绿。回报里必须两说并存，否则会把落地顺序问题读成回归。
- **处置轮（2026-10-30）**：§7.1 的五条门槛与一批 S3/S4 已修（五份补丁，见 §8）。
  本文件的 §3 总表因此多了一列「处置」；§8 是本轮处置记录，附录与盲区顺延为 §9/§10。
- **第二轮修复（2026-10-30）**：第一轮留下的「部分 / 未修」里能在本仓内闭合的 13 条已收口（七份补丁，见 §8.7）。§3 的处置列与
  §8.2 的清单已按第二轮改写，处置曾为 **43 已修 / 1 部分 / 6 未修 / 1 通过 / 2 信息**；剩下 7 条连同「为什么留」原样保留。
- **末三条修复（2026-11-01）**：上面 7 条里最后三条可闭合的已收口——**PF-1、CV-03、PF-6**（三份补丁，见 §8.8）。

  处置现为 **46 已修 / 1 部分 / 3 未修 / 1 通过 / 2 信息**；**CV-02 仍是「部分」**（路由已接、判据未收窄，§8.8
  写明为什么这是有意的），剩下 3 条是 **PF-5 / ST-5 / ST-7**（各自的「为什么留」不变）。
- **CV-02 收窄（2026-11-02）**：上面唯一的「部分」已收口——判据的地址半边只认「通往门户那条路由的源地址」，拿不到（问不到路由、
  或源地址是内核还没定下的链路本地/未指定/回环）才回退枚举全部接口地址（四份补丁，见 §8.9）。

  处置现为 **47 已修 / 0 部分 / 3 未修 / 1 通过 / 2 信息**（53 条）；同批把版本升到 `1.3.0-beta.1`，`dist/` 的重打与「版本跟 tag 走」的落地顺序一并记在 §8.9。

---

## 0. 本轮结论一句话

**功能成立、没有 S1、没有新的信任边界、门禁与其他产品行为没有回归；但「离开校园网」这件事在三条
出口上被说错或做错——`status`（连带自带的容器健康检查）、状态行、唤醒节奏——再加上一处「上限不是上限」
的承诺不符，这五点是发布前必须收口的；其余 40 余条按用户损失排在后续波次。**

具体地：`status` 永远说不了「这台机器只是离开了校园网」，而它正是官方 Dockerfile 的健康检查，于是离开校园网 = 容器永久
`unhealthy`；中文界面上那句最关键的说明是英文，且配了网段时状态词与它下面的说明互相矛盾；「离开时每 10 分钟问一次」
在接口会抖的环境（Docker/VPN/WSL/扩展坞）里退化成每事件一轮（本机实测 45 秒 18 轮、其中 17 轮由事件触发），
最坏情况下还会在门户忙时把每次抖动变成一次登录提交。

> **处置轮补记（2026-10-30）**：上面五条门槛已全部落地并复验（§8）。本节的结论保持审查当时的原样，
> 作为「发现」的证据；「现在是什么状态」以 §3 的处置列与 §8 为准。

---

## 1. 方法

### 1.1 分工与自审披露

| 面 | 报告 | 审查者 | 是否自审 | 本次汇总的处置 |
| --- | --- | --- | --- | --- |
| 一 · 功能覆盖（声称 × 实现 × 边界） | CV-01…10 | 未参与实现 | 否 | 全部采信 |
| 二 · 性能（每轮开销、watcher、退避数学、日志与载荷） | PF-1…9 | 未参与实现 | 否 | 全部采信；PF-9 的一处引用更正（附录 A.2） |
| 三 · 稳定性（长跑、生命周期、状态污染、时钟） | ST-1…12 | **t3（闸门服务层）实现者** | **是** | 逐条读码复核；ST-2 本轮实测；ST-1 的机制由 CV-06 从另一入口独立确认 |
| 四 · 安全（新配置面、预检、页面动作） | SE-1…5 | **t4/t7（页面/托盘/i18n）实现者** | **是** | 逐条读码复核；SE-1/SE-2/SE-3 由本轮**独立重跑** |
| 五 · 便捷性（发现成本、等价性、错误可行动性、恢复） | UX-01…23 | 未参与实现 | 否 | 全部采信；5 条 S2 由本轮**独立重跑** |

两面的审查者是本人实现的模块，必须写在报告最前面：**自审给出的「没有问题」只能当线索，不能当证据**。本轮对此做了两件事——(a)
五条 S2 全部由终验独立复现（§2.3）；(b) 对自审面里最关键的两条 S3（ST-1 的登录风暴、SE-1 的闸门静默失效）
用另一面的入口重新走了一遍：CV-02/UX-14 从「覆盖」与「便捷」两个入口独立得到同一结论，SE-2 由本轮自己跑出了口令进日志。

### 1.2 证据规则与「复现」的含义

每条结论必须带三种标记之一：

- **实测（审查者）**：审查者在自己的副本里跑出过该行为，命令与输出在各自 FINDINGS 的复现节；
- **实测（本轮）**：本汇总阶段在 `/var/tmp/verify07` **重新跑出来**，命令与输出在附录 B；
- **读码**：只由源码与文档推出，没跑过。

一处纪律：**「本轮复现」不是重跑别人的探针**，而是用最小的、独立构造的输入再问一遍同一个问题
（例如 CV-06 用注入源，UX-14 用 `127.0.0.0/8` + 拒连门户，SE-2 用带 userinfo 的门户 URL）。

### 1.3 环境与纪律

- 五面各自 `git archive 521e8d8` 到 `/var/tmp/rev-*`，**主仓只读**；本轮复现另建 `/var/tmp/verify07`。
- 开工与收工的主仓状态：开工时 `git status --porcelain` 只有 `?? .agent-teams/`；收工时多出本轮
  **唯一**的写入 `?? docs/audit/07-COVERAGE-PASS.md`（`git diff --stat` 为空，见附录 C）。
- 本机限制（所有面共有）：WSL2、无桌面会话、无真实校园网门户、无 Windows/macOS 机器、无 suspend。
  逐条后果见 §10。

### 1.4 五面各自的盲区摘要

五份报告都自报了盲区，汇总后不重复处只记一次：真门户协议、Windows/macOS 的 watcher 与托盘、
浏览器渲染、MIPS 设备的单次唤醒成本、8 小时真实挂起、Docker 守护进程本身。完整清单见 §10。

---

## 2. 总览

### 2.1 五个面的数字

| 面 | 发现数 | S1 | S2 | S3 | S4 | 通过/信息项 | 自审 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 覆盖 CV | 10 | 0 | 1 | 4 | 5 | — | 否 |
| 性能 PF | 9 | 0 | 0 | 2（PF-2、PF-4） | 7（含 3 条信息） | — | 否 |
| 稳定 ST | 6 条发现 + 6 条通过 | 0 | 0 | 1 | 5 | ST-6/8/9/10/11/12 | **是** |
| 安全 SE | 5 | 0 | 0 | 1 | 4 | — | **是** |
| 便捷 UX | 23 | 0 | 4 | 10 | 9 | — | 否 |
| **合计** | **53** | **0** | **5** | **18** | **30** | 6 通过 | — |

- 五面独立给出的 S1 都是 0。本轮复核同意：没有阻断级问题，没有数据/凭据损失的新路径。
- S2 只有 5 条，全部落在两个面上（CV-06；UX-01/02/03/04），也全部由本轮独立复现。
- 原始级别里有 1 条要改（CV-09 的 ① 由其作者撤回）、2 条要降（PF-5、SE-4 见附录 A），
  合并后级别以 §3 总表为准。

### 2.2 合根（同根因跨面合并）之后的 14 条主线

| 主线 | 标题 | 合并的编号（各面视角） | 合并后级别 |
| --- | --- | --- | --- |
| **R-1** | `status` 与容器健康检查说不了「离开校园」 | CV-01（容器）、CV-05（脚本）、UX-03（脚本）、UX-04（容器） | **S2** |
| **R-2** | 状态行：状态词与判据不符 / 解释行是英文 / 前缀重复 | UX-01（英文）、UX-02（矛盾）、CV-07（措辞）、UX-13=ST-2（重复） | **S2** |
| **R-3** | 唤醒路径没有节流，也不尊重已增长的退避 | CV-06（频率）、PF-2（周期源）、ST-1（登录风暴）、UX-12（实测轮数） | **S2** |
| **R-4** | 判据的第二半（网段/地址）不设防，且与路由无关 | CV-02、CV-03、CV-04、SE-1、UX-14 | S3 |
| **R-5** | 「上限」不是上限（抖动在封顶之后） | PF-4（实现）、UX-07（实测 12m25s）、PF-3（爬升曲线，信息） | S3 |
| **R-6** | 静默的修复：数字被改写却不说 | UX-05（页面）、UX-06（手改）、PF-5（构造路径） | S3 |
| **R-7** | 改完配置后「何时生效 / 失败在哪儿」不可见 | UX-09、UX-10、UX-11 | S3 |
| **R-8** | 降级/离开在副入口的呈现（托盘、通知、快照） | ST-3、UX-08、UX-15、UX-16、UX-17 | S3 |
| **R-9** | 新增日志与载荷的卫生 | SE-2（口令入日志）、SE-3（本机地址）、SE-5（55 KB 一行）、PF-7（体积与保留） | S4 |
| **R-10** | 定时器、挂起与 watcher 的空闲成本 | CV-09（②③，①已撤回）、ST-5、PF-6 | S4 |
| **R-11** | 两套退避计数的单向污染 / 残留连接 | ST-4、ST-7 | S4 |
| **R-12** | 覆盖边界：IPv6、更新检查、预检的额外请求 | CV-08、CV-10、PF-1 | S4 |
| **R-13** | 同一事实的多种写法（文案与文档一致性） | UX-18、UX-19、UX-20、UX-21、UX-23 | S4 |
| **R-14** | 信息项与非缺陷 | SE-4、UX-22、PF-8、PF-9 | 信息 |

### 2.3 S1/S2 逐条复现（本轮，同一台机器、同一份 521e8d8）

复现全部在 `/var/tmp/verify07` + `/var/tmp/s07/sda` 上做，命令与完整输出见附录 B。

| 编号 | 最小复现 | 本轮结果 | 判定 |
| --- | --- | --- | --- |
| **UX-03**（S2） | `sda status --home home-away --json`（门户拒连＝离开）与 `sda status --home home-unconf --json`（无配置＝未配置） | 两次都是 `{"state":"unreachable",…}`、`exit 1`，字段只有 `portal,state,reachable,known,online,clientIp,account,onlineSince,detail`——**没有** `offCampus`/`configured`/`degraded` | **复现** |
| **UX-04**（S2） | `Dockerfile:73-74` 的 `HEALTHCHECK … CMD [… "status"]` + 上一条的 `exit 1` | 离开时 `status` 恒 `exit 1`（Docker 语义＝unhealthy，3×60 s 后标记）；同页 DEPLOYMENT 自己写着「status 不走闸门，离开时 exit 1」 | **复现**（Dockerfile 读码 + status 实测） |
| **UX-02**（S2） | 门户可答（`python3 -m http.server 18080`）+ `--campus-cidr=203.0.113.0/24` | 日志 `campus gate: portal answered=true, addresses inside=false, on campus=false`；`/api/status` = `offCampus`，而 `/api/bootstrap` 的 `i18n["state.offCampus"]` = `无法连到门户（可能不在校园网）`——同一屏两句话互相打脸 | **复现** |
| **UX-01**（S2） | 同上但 `--language=zh`、门户拒连 | `lang=zh`、pill 中文、`status.message` 是英文：`not on the campus network: the portal at http://127.0.0.1:1/ did not answer (Get "…": dial tcp 127.0.0.1:1: connect: connection refused), checking again in 12s` | **复现** |
| **CV-06**（S2） | (a) 注入源：`svc.networkEvents` 每 40 ms 送一个事件，`offCampusCheckSeconds=600`；(b) 真机：`run` 45 s，接口事件来自宿主 | (a) **10 个事件 ⇒ 10 轮**（`checks 1 → 11`，`online_list=0`, `logins=0`）；(b) 45 s **18 轮，其中 17 轮由 `the network changed` 触发**，而每轮的消息都写着 `checking again in 11m32s` | **复现** |

同一批命令里又复现了 5 组 S3/S4（不是验收要求，但让总表的「实测」标记有据）：UX-14/CV-02/SE-1（`127.0.0.0/8` ⇒ `Error` 而非
`Off campus`，同一行日志还打出了本机地址，即 SE-3）、SE-2（口令在日志里出现 **7** 次，而 error 是 `probeuser:***`）、
UX-07/PF-4（实测最长 **729 s**，配置 600 s）、UX-13/ST-2（`this machine is not on the campus network: not on the campus network: …`）、UX-06（`offCampusCheckSeconds=1 → 5s`、`preferredMoveLimit=-1 → 3`，警告只点名 `campusCIDRs[0]`）。

---

## 3. 总表

「证据类型」：**实测(本轮)** = 本汇总重新跑过；**实测(审查者)** = 该面报告里跑过；**读码** = 静态阅读。
「与 01–06」：新发现 / 已知（前轮已登记且未修）/ 已修仍存在 / 信息。

### 3.1 发现（53 条）

| 编号 | 级别 | 合根 | 位置 | 结论 | 证据类型 | 建议修法 | 与 01–06 | 处置 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| CV-01 | S3 | R-1 | `Dockerfile:73-74`；`DEPLOYMENT.md:336,749-750` | 官方健康检查就是 `status`，离开校园网 ⇒ 容器永久 unhealthy | 实测(本轮) | 健康检查换判据，或 `status --campus` | 新发现（同文件 F-14 已知未修，相邻行） | 已修（wave2；第二轮把「离开」的码从 4 挪到 7，健康检查随之 `[ $? -eq 7 ]`） |
| CV-02 | S3 | R-4 | `campus.go:117-142`、`:49` | 地址半边是「本机任一地址」，命中即判「在校、门户故障」 | 实测(本轮) | 钉住命中接口的源地址；报告实际地址 | 新发现 | **已修**（第三轮 §8.8 把源地址接到路由上；**第四轮 §8.9 收窄判据**——只有通往门户那条路由的源地址算，另一条本机地址命中不再算在网；问不到路由、或源地址是内核还没定下的链路本地/未指定/回环时回退枚举全部接口地址，这是「网络切换那一秒」的宽限。第四轮之后**该措辞已一并修正**：离校句改成 `no address this machine would reach the portal from is in the campus ranges`（主语是「去往门户所用的地址」，不是「本机」），`internal/app` 的 `wordNotInRanges`、`internal/i18n` 的 `sit.offCampusNotInRanges` 与两处措辞测试同步；三种情形各有子测试（另一条卡在网段内时旧句为假、新句为真）。「报告实际地址」仍按设计不做） |
| CV-03 | S3 | R-4 | `campus.go`、`portal.go:592-640` | 地址集合与「到门户的路由」无任何联系（多网卡/热点/VPN） | 读码 | 同 CV-02；快照带「门户经哪个地址可达」 | 新发现 | 已修（第三轮 §8.8：路由已接，地址半场先问 `net.Dialer.Dial("udp", portalBaseUrl 的 host:port)` 的源地址；快照那一列按设计不做） |
| CV-04 | S4 | R-4 | `config.go` 默认空；`campus.go:120` | 空 `campusCIDRs` 时判据只剩门户可达，运行期从不提示这正是空转来源 | 实测(审查者) | 启动一条一次性 INFO | 新发现 | 已修（第二轮 left-cfg：`CampusRangeNotice()` + 启动一条 INFO） |
| CV-05 | S3 | R-1 | `cli.go:1590-1629` | `status`/`--json` 分不开「离开 / 门户故障 / 未配置」 | 实测(本轮) | `--json` 加 `campus`、`configured` | 新发现（撞首轮 F 的退出码约定） | 已修（wave2；第二轮：`campus` 三值不变，「离开」的码 4→7） |
| CV-06 | **S2** | R-3 | `service.go:642-651` | 事件把长退避打回「每事件一轮」，无速率上限 | 实测(本轮) | 事件路径加最小间隔/去抖 | 新发现 | 已修（wave1） |
| CV-07 | S4 | R-2 | `i18n.go:48`、`campus.go:54-71` | 状态词用另一状态的判据措辞，快照串自相矛盾 | 实测(本轮) | 拆 `offCampus.portalDown` / `.notInRanges` | 新发现 | 已修（wave3） |
| CV-08 | S4 | R-12 | `config.go:287`、`campus.go:83` | IPv6-only 部署里「第一半」永不成立 | 读码 | 文档写明门户地址族前提 | 新发现 | 已修（第二轮 left-docs：写明门户是 v4 地址这个前提） |
| CV-09 | S4 | R-10 | `service.go:621-650`、快照时间字段 | 计时器正确；墙上时钟字段会失真（①「唤醒即到期」已撤回） | 实测(审查者)+读码 | 页面 `Math.max(0,…)` | 部分撤回（附录 A.1） | 已修（第二轮 left-ui：②③ 用单调时钟计数、夹 ≥0，页面优先用计数） |
| CV-10 | S4 | R-12 | `service.go:767-769` | away 轮仍可能发一次更新检查，文档没写 | 读码 | 文档加一句，或挪到闸门后 | 新发现 | 已修（docs） |
| PF-1 | S4 | R-12 | `campus.go:83`、`portal.go` | 校园网内每轮多一次整页 GET（预检与读取同 URL） | 实测(审查者) | 同轮复用预检响应 | 新发现 | 已修（第三轮 §8.8：预检页同一轮复用，校园网内一轮 3→2 次请求；离校仍只读 512 B，整页读取留在预检自己的 2 s 预算内） |
| PF-2 | S3 | R-3 | `netchange.go:21`、`netchange_periodic.go`、`service.go:642` | 周期退化源把 10 分钟打回 30 秒，而页面仍写「还要等 4m9s」 | 实测(审查者) | 源事件区分「真变化 / 到点」 | 新发现 | 已修（wave1） |
| PF-3 | S4 | R-5 | `service.go:1978`、`campus.go:163` | 从间隔爬到上限要 7 轮 / 26–32 分钟 | 实测(审查者) | 无需修（设计；作分母） | 信息 | 信息（设计，不修） |
| PF-4 | S3 | R-5 | `service.go:1996`、`:250` | 抖动加在封顶之后 ⇒ 上限超 25%（600 s → 750 s；5 min → 6m15s） | 实测(本轮,729 s) | 抖动移到 clamp 之前，或改文档 | 新发现 | 已修（wave1） |
| PF-5 | S4 | R-6 | `service.go:1982`、`campus.go:147` | 未 normalize 的 Config ⇒ 上限塌成间隔，长退避静默消失（产品路径不可达） | 读码 | 加一条 Debug/警告 | **降级**（附录 A.3） | 未修（信息级） |
| PF-6 | S4 | R-10 | `netchange_linux.go:29` | watcher 空闲 +3 goroutine / +1 fd / 0.1% 一个核（3.6 CPU 秒/小时） | 实测(审查者) | 读超时放宽或分平台 | 新发现 | 已修（第三轮 §8.8：netlink 改阻塞读，空闲 30 s 实测 0 tick / 1.58 ms；代价是 `internal/platform` 包测试 0.02 s → 32 s，已接受） |
| PF-7 | S4 | R-9 | `log.go:19,286,291,274` | verbose 在校园网 327 KiB/h（7.7 MiB/天），4 MiB 单备份只留约 25 小时 | 实测(审查者) | 多留一份或文档写明保留时长 | 新发现 | 已修（第二轮 left-docs：8 MiB 上限 + 约 25 小时保留） |
| PF-8 | S4 | R-14 | `app.js:1723`、`payload.go` | 页面/托盘未加每轮开销（988 ns/op、1.2 KiB、托盘与基线逐行相同） | 实测(审查者) | — | 信息 | 通过（复核） |
| PF-9 | S4 | R-14 | `tools/build`、门禁 | 门禁热缓存 15.7–17.7 s、冷缓存 73 s；386 步骤跑 platform 全部测试 | 实测(审查者) | 合并 vet/build、并行目标 | 信息（所引「82 秒」无出处，附录 A.2） | 信息 |
| ST-1 | S3 | R-3 | `service.go:642-651` | 事件绕过已增长的故障退避：链路抖动 + 门户忙 ⇒ 每次抖动一次登录（1.5 s 5 次） | 实测(审查者) | 事件路径先看 `backoffWait` | 新发现（与 CV-06 同根） | 已修（wave1） |
| ST-2 | S4 | R-2 | `service.go:759`、`campus.go:62` | 离开日志把「不在校园网」说两遍 | 实测(本轮) | `reason()` 只留原因 | 新发现（与 UX-13 同条） | 已修（wave1） |
| ST-3 | S4 | R-8 | `service.go:740-775` | 离开期快照把服务字段整组置零（`preferredRefusals` 显示 0，内部计数完好） | 实测(审查者) | 带上 `prev` 的这几个字段 | 新发现 | 已修（wave1） |
| ST-4 | S4 | R-11 | `campus.go:176-183` | 一次离开轮清零 `transientStreak`，`away↔error` 交替把故障退避钉在间隔 | 实测(审查者) | 不清 streak，只清 `backoffWait` | 新发现 | 已修（wave1） |
| ST-5 | S4 | R-10 | `service.go:629` | 挂起后首轮可能迟至「剩余等待」（不连打、不永不醒） | 读码+实测(审查者) | 可不改；或加兜底唤醒 | 新发现（与撤回后的 CV-09 合并） | 未修（已接受） |
| ST-7 | S4 | R-11 | `service.go:488`、`portal.go:220` | Stop 后残留一条 HTTP 池化连接（≤90 s 自关，不随轮数增长） | 实测(审查者) | 可不修；或 `CloseIdleConnections` | 新发现（信息） | 未修（信息，已接受） |
| SE-1 | S3 | R-4 | `config.go:1734,1691`、`campus.go:63-74` | `0.0.0.0/0`、`::/0`、`127.0.0.0/8` 全被接受且零提示 ⇒ 闸门静默失效 | 实测(本轮) | 三面各 WARN 一次 / 前缀 0 与回环命中 | 新发现 | 已修（wave2） |
| SE-2 | S4 | R-9 | `portal.go:609,628,636` | 三条新预检日志绕过既有 `safeURL` 掩码，URL 里的口令每轮进日志 | 实测(本轮,7 次) | 改用 `c.safeURL(...)` | 新发现 | 已修（wave1） |
| SE-3 | S4 | R-9 | `campus.go:137` | Debug 级打印本机接口地址（新增的个人数据） | 实测(本轮) | 只记网段 | 新发现 | 已修（wave1） |
| SE-4 | S4 | R-14 | `portal.go:592-640` | 预检是「GET 任意可配置 URL」的盲探原语，但不是新能力类别 | 实测(审查者) | 启动 WARN + 文档写信任锚 | 新发现（作者已自我限定，附录 A.4） | 已修（第三轮 left-cfg2：`CampusRangeWarnings()` 增查「门户主机不在任何网段内」——IP 直比、域名解析后逐个比、解析失败只 Debug；读盘/`--save`/页面三处复用同一条 WARN） |
| SE-5 | S4 | R-9 | `config.go` `Summary()` | 约 4000 条网段 ⇒ 启动时一行 55 KB | 实测(审查者) | 只写条数 + 前几条 | 新发现 | 已修（wave2） |
| UX-01 | **S2** | R-2 | `service.go:759-775`、`app.js:774`、i18n 表 | 中文界面里唯一的解释行是英文，还含 Go 网络错误 | 实测(本轮) | 结构化 reason + i18n 键 | 新发现 | 已修（wave3） |
| UX-02 | **S2** | R-2 | `i18n.go:48`、`campus.go` `reason()` | 配了网段且门户可达时，状态词与同屏说明矛盾 | 实测(本轮) | 拆两个状态词 | 新发现 | 已修（wave3） |
| UX-03 | **S2** | R-1 | `cli.go` `cmdStatus`、`payload.go` | `status`/`--json` 分不清三种情形，`--json` 无降级字段 | 实测(本轮) | `--json` 加 `campus`/`configured` | 新发现 | 已修（wave2；第二轮：`campus` 三值不变，「离开」的码 4→7） |
| UX-04 | **S2** | R-1 | `Dockerfile:70-74` | 自带 HEALTHCHECK 把「离开校园网」判成永久 unhealthy | 实测(本轮) | 换健康判据并同步文档 | 新发现 | 已修（wave2；第二轮：健康检查判据改 `[ $? -eq 7 ]`） |
| UX-05 | S3 | R-6 | `index.html:110`、`config.go:1659,575` | 页面把越界值静默改小（999999 → 86400、200 OK），CLI 却 exit 2 | 实测(审查者) | `Validate` 加上界 + `max` 属性 | 新发现 | 已修（第二轮 left-cfg：页面 500 拒绝越界值，与命令行同义） |
| UX-06 | S3 | R-6 | `config.go:572-585,1272-1322` | 手改 `=1` → 5 s、`-1` → 3，警告一字未提；只有坏 CIDR 被点名 | 实测(本轮) | 把 clamp 记进 `repaired` | 新发现 | 已修（wave2） |
| UX-07 | S3 | R-5 | `service.go:1978-1996`、help/README/CHANGELOG | 「最长等待」实测被顶破 25%（600 s → 12m25s） | 实测(本轮,729 s) | 四处措辞统一或抖动前置 | 新发现 | 已修（wave1+docs） |
| UX-08 | S3 | R-8 | `service.go:1822-1833` | 用户**主动**切走的运营商被说成「已降级」并劝回 | 读码 | 只在真回退时置 `Degraded` | 新发现 | 已修（第二轮 left-ui：`Degraded` 改为本进程自己那一次回退的记录） |
| UX-09 | S3 | R-7 | `cli.go:1878-1886`、README/DEPLOYMENT | headless 无法「一键回退」；`login` 的 4/5/6 不在退出码表 | 实测(审查者)+git | 文档补三步 + 退出码表 | **已修仍存在（部分）**，见附录 D.2 | 已修（第二轮 left-exit：退出码表 0–7 齐备，撞码消除） |
| UX-10 | S3 | R-7 | `main.go:594-602`、`tray_unix.go:186-192`、`settings.go:1201` | 重载失败只进日志（Unix 托盘无任何反馈） | 实测(审查者) | 托盘通知 + 文案加「看日志」 | 新发现（02 U-4 的相邻入口） | 已修（wave3） |
| UX-11 | S3 | R-7 | `cli.go` `config updated` / `saved to` | `--save` 写完不提示「运行中的服务需重载」 | 实测(审查者) | 检测到另一实例时加一行 | 新发现 | 已修（第二轮 left-exit：`--save` 之后一行 reload 提示） |
| UX-12 | S3 | R-3 | `netchange_linux.go:106-124`、`service.go:642-648` | 任何接口事件都结束长等待（70 s 22 条事件；160 s 55 轮） | 实测(本轮,17/18) | 过滤/合并窗口 | 新发现（与 CV-06/ST-1 同根） | 已修（wave1） |
| UX-13 | S3 | R-2 | `service.go:759-761` + `campus.go` | 日志把「不在校园网」说两遍 | 实测(本轮) | 同 ST-2 | 新发现（与 ST-2 同条） | 已修（wave1） |
| UX-14 | S3 | R-4 | `campus.go` `addressInCampusRanges` | 广域网段（`10.0.0.0/8`、`127.0.0.0/8`）让闸门永不判离开 | 实测(本轮) | 保存时警告 + 文档 | 新发现（与 CV-02/SE-1 同根） | 已修（wave2） |
| UX-15 | S4 | R-8 | `tray_unix.go:389-394` | 降级登录的桌面通知只说「Signed back in」 | 读码 | 用 `degraded.now` 文案 | 新发现 | 已修（wave3） |
| UX-16 | S4 | R-8 | `labels.go:18-20`、`tray_unix.go:400-427` | 托盘菜单状态行只有 `Status: <state>`，降级只在 tooltip | 读码 | 状态行附降级摘要 | 新发现 | 已修（wave3） |
| UX-17 | S4 | R-8 | `tray_unix.go:146-158` | 三个新设置不在托盘（与原设计一致，但没人说明） | 读码 | 文档写明「托盘只覆盖常用项」 | 新发现 | 已修（第二轮 left-docs：文档写明托盘覆盖范围；菜单仍不加项） |
| UX-18 | S4 | R-13 | help / cli.go / i18n_web / README / CHANGELOG | `preferredMoveLimit` 五套说法，「超时算不算」只有页面说清 | 实测(审查者) | 统一为「门户拒绝的次数（超时不计）」 | 新发现 | 已修（第三轮 left-docs4：README 两处正文与默认值表改成「门户拒绝的次数」，`sign-ins may be spent` 归零） |
| UX-19 | S4 | R-13 | `config.go:124`、`README.md:511`、`Summary()` | `campusCIDRs` 默认值三种写法（`null` / `[]` / `""`） | 实测(审查者) | 新建时写 `[]`，三处对齐 | 新发现 | 已修（第二轮 left-cfg：`normalize` 归一为 `[]`，新建文件写 `[]`） |
| UX-20 | S4 | R-13 | `README.md:364-373` | README 命令行块落后于 `help`/DEPLOYMENT（新选项句仍旧） | 实测(审查者) | 三句照抄 help | 新发现 | 已修（第三轮 left-docs4 + left-docs5：`--preferred-move-limit` 整段与 `--off-campus-interval` 折行都对齐到 `help` 实输出，行首锚定 diff 为空） |
| UX-21 | S4 | R-13 | `service.go:761`、`app.js:769-780` | 离开提示是快照不是倒计时（11m52s 十二分钟不变） | 读码+实测 | 传 `nextCheckAt`，页面算 | 新发现 | 已修（第二轮 left-ui：改成「不超过 X」的上界措辞，不做倒计时） |
| UX-22 | S4 | R-14 | `protect_other.go:86-90`、DEPLOYMENT | ACL unknown 只在启动日志里，没有下一步 | 读码 | 补一步可做动作（`ls -le`） | **已知**（06 §11.3） | 已修（第二轮 left-docs：预期行为 + `ls -le` / `setfacl -b` 可做一步） |
| UX-23 | S4 | R-13 | `i18n_web.go:146-148` | `campusCIDRs` 的 hint 不解释「什么情况下需要填」 | 实测(审查者) | 补一句场景 | 新发现 | 已修（第二轮 left-cfg：hint 补「什么时候需要填」+ 措辞测试） |

### 3.2 通过项（复核通过 / 非缺陷）

| 编号 | 面 | 结论 | 证据 |
| --- | --- | --- | --- |
| ST-6 | 稳定 | Stop/Start ×100 无增长；三个 await 点 Stop 都 0 s 返回、不发布、watcher ~100 ms 退净 | 实测(审查者) |
| ST-8 | 稳定 | 长退避期间热重载**立即**生效（11 ms）；`Restart` 不清 `offCampusStreak`，但新上限会钳住 | 实测(审查者) |
| ST-9 | 稳定 | 离开期间日志 3.2 B/轮，4 MiB 轮转不发生 | 实测(审查者) |
| ST-10 | 稳定 | Trigger + 事件同时到达 ⇒ 背靠背两轮；在线时零重复登录 | 实测(审查者) |
| ST-11 | 稳定 | `.old` 在读配置处清理，早于单实例检查与服务启动 | 实测(审查者) |
| ST-12 | 稳定 | 更新安装不自我 exec，旧进程只有一个 watcher | 读码 |
| PF-8 | 性能 | 页面/托盘未加每轮开销 | 实测(审查者) |
| SE-「页面侧」 | 安全 | 新动作只接受条目列出的服务类型；403 三重校验对新字段原样生效；无 HTML sink | 实测(审查者) |
| CV-「检查过无问题」 | 覆盖 | systemd/procd 不会把长等待当卡死；代理一致；手动 Trigger 不绕闸门；`-notray` 行为一致；无账号不产生误导状态 | 实测+读码 |

---

## 4. 分面详述（按合根主线）

### R-1（S2）`status` 与容器健康检查说不了「离开校园」

**合并**：CV-01（容器）、CV-05（脚本）、UX-03（脚本）、UX-04（容器）。同一个根：
`status` 走的是「问门户」而不是「问闸门」，而新功能把「离开校园网」定义成一个**正常状态**。

**本轮实测**：离开（门户拒连）与未配置（默认黑洞门户）两次 `status --json` 的 `state` 都是 `unreachable`、退出码都是 1、
字段集合完全相同（附录 B.1）。而同一台机器上 `run` 的内部状态是 `offCampus`，`/api/status` 里也有——**程序知道，`status` 说不出**。

**为什么这是 S2 而不是 S3**：它让自动化得出错误结论，而且**产品自带的 Dockerfile
就把这个错误结论变成了健康判定**（`HEALTHCHECK … CMD ["…","status"]`，3 次 × 60 s 后 unhealthy）。

`depends_on: service_healthy`、k8s 探针、监控全部翻红——与本功能「离开是正常」的叙事正好相反。
这是本轮唯一一条「产品自己的两个部件互相矛盾」的发现。

**修法（三选一，按代价从低到高）**：
1. `Dockerfile` 的健康检查改成「进程在跑 + 配置可读」，并在 DEPLOYMENT 里说明「按会话状态判健康的
   镜像不适合会离开校园的笔记本」——一行 Dockerfile + 一段文档，不改代码语义；
2. `status --json` 增加 `campus: "on"|"off"|"unknown"`（跑一次 2 s 预检，与 `run` 同判据，不登录），
   健康检查改成 `status --json | jq '.campus != "off"' ` 之类；
3. 新增 `status --campus`（只做预检、不查会话），退出码 0/1 两值。
建议先做 1（发版不阻塞），把 2 排进下一波（脚本作者真正需要的是它）。

### R-2（S2）状态行：状态词与判据不符 / 解释行是英文 / 前缀重复

**合并**：UX-01、UX-02（两条 S2）+ CV-07、UX-13=ST-2（两条 S4/S3）。**根**是同一个：快照的 `Message` 是一条**英文、
非结构化**的串，由 `gate.reason()` 拼出来；而 `state.offCampus` 的文案是**写死的一种判据**（「无法连到门户」）。判据有两半，出口只有一句话。

**本轮实测**（一趟命令拿到两条）：
- 配网段 + 门户可答 ⇒ pill 是「无法连到门户（可能不在校园网）」，notice 是「门户答了，只是地址不在
  网段」——同屏自相矛盾（UX-02）；
- `--language=zh` 时 notice 是英文并带 `dial tcp … connection refused`（UX-01）；
- 同一行日志把「不在校园网」说了两遍（UX-13/ST-2）。

**用户损失**：这是主力用户（中文校园网用户）在**唯一一个需要解释的场景**里读到的全部内容。
状态词错 ⇒ 去查门户；解释行英文 ⇒ 读不懂，以为程序坏了。

**修法**：把 `reason()` 拆成结构化结果（`offCampus.portalDown` / `offCampus.notInRanges` + 参数），页面/托盘用 `t()` 渲染，
`Message` 只留给日志；日志行去掉重复前缀。约 3 个新 i18n 键 + 一处 JSON 字段。**这是本轮性价比最高的修复**。

### R-3（S2）唤醒路径没有节流，也不尊重已增长的退避

**合并**：CV-06（S2，频率）、ST-1（S3，登录风暴）、PF-2（S3，周期源把 10 分钟打回 30 秒）、
UX-12（S3，用户视角的 55 轮）。四处指向同一段代码：`service.go:642-651` 的 `case <-events:`。

**本轮实测**：
- 注入源 10 个事件 ⇒ **10 轮**（配置等待 600 s，`online_list=0`、`logins=0`，协议面没受害，
  但「10 分钟一次」的承诺不成立）；
- 真机 45 s ⇒ **18 轮、17 轮由事件触发**，每一轮的消息都写着 `checking again in 11m32s`。

**最坏方向**（ST-1，自审面，本轮未复现但机制清楚）：会话 down + 门户忙（`ret_code=3` 不进冷却）+ 链路抖动 ⇒
每次抖动提交一次登录（1.5 s 5 次），而当时故障退避已是 3m11s。校园门户普遍对连续失败登录限速，这条会把「门户忙」升级成「账号被锁」。

**根因不止「没节流」**：事件通道在语义上是「链路可能变了」，而循环把它读成「可以再问一次门户了」。
PF-2 的周期退化源说明这个歧义还有第二个受害者：没有通知的机器（BSD、订阅失败的 Windows/macOS）
每 30 s 被叫醒一次，`offCampusCheckSeconds` 根本达不到，而页面仍在说「还要等 4m9s」。

**修法（一处可同时压掉四条）**：在 `case <-events:` 里分三种情况——(a) `backoffWait > 0`（故障退避已增长）⇒ 只跑廉价预检，
不提交登录；(b) 距上一轮 < 1–3 s ⇒ 记一行 Debug 丢弃；(c) 其余 ⇒ 立即跑一轮。再加一步把「真变化」与「到点」
在源契约上分开（PF-2），周期源只允许把定时器提前到 `now`。

### R-4（S3）判据的第二半不设防，且与路由无关

**合并**：CV-02、CV-03、SE-1、UX-14（四条独立报告同一机制）+ CV-04（另一端：空网段）。根：`addressInCampusRanges` 用
`net.InterfaceAddrs()` 取**全部**地址，与「到门户的那条路由」没有任何代码联系；而 `campusCIDRs` 的校验只看语法。

**本轮实测**：`--campus-cidr=127.0.0.0/8` + 门户拒连 ⇒ `campus gate: address 127.0.0.1 is inside 127.0.0.0/8` /
`addresses inside=true, on campus=false` ⇒ 状态是 `Error: portal unreachable…`（门户故障退避），**不是** `Off campus`（长退避）。

用户按「校园网是 10.x」写 `10.0.0.0/8` 是很自然的做法，结果功能静默消失；`0.0.0.0/0`、`::/0` 同样（SE-1）。而另一方面，
多网卡/热点/VPN 时「任一地址命中」会把不在校园网的会话判成在校内，甚至**经热点提交登录**。

**为什么保持 S3 而不是升到 S2**：默认配置（空网段）不受影响；受害前提是用户写了过宽网段或多网卡
拓扑。但它是本轮**最容易踩中**的配置陷阱，修复极便宜。

**修法**：
1. 三面（加载/保存/命令行）各一条警告：前缀长度为 0 的网段、命中本机回环/链路本地地址的网段、以及「配了网段但门户 host
   不在任何网段内」（SE-4 也提了这条）——**只警告不拒绝**（拒绝会变成另一种悄悄不生效）；
2. 预检钉住命中网段那个接口的源地址（`net.Dialer{LocalAddr}`），命中但门户从该地址不可达才是
   「在校、门户故障」的真证据；
3. 文档的判据表补一句「第二行的前提是网段确实能区分校园内」；页面 hint 补「门户能从校外访问时才需要填」。
4. CV-04：空网段时启动一条一次性 INFO（`campusCIDRs is empty, so the portal answering is the whole campus test`）。

### R-5（S3）「上限」不是上限

**合并**：PF-4（实现 + 实测序列）、UX-07（用户视角的 12m25s / 745 s）、PF-3（爬升曲线，信息）。
根：`growWait` 先 clamp 再加 25% 抖动。

**本轮实测**：配置 600 s，45 s 的运行里出现 `checking again in 12m9s`（**729 s**，+21.5%），
与其他两面的 745 s 一致。

**为什么是 S3 而不是 S4**：`offCampusCheckSeconds` 这个名字与 help 的 "the longest wait"、CHANGELOG 的 "stops at ten
minutes" 都是承诺；实测违反 25% 会让「我设的就是最长」的推理出错（电量、流量、下次回来的预期）。而对业务本身没有正确性影响。

**修法**：把抖动移到 clamp **之前**（`min(ceiling, wait*(1+fraction))`），或四处措辞统一为
「上限再加最多 25%」。前者更符合字段名，后者更便宜——两者都做最好，至少做后者（否则发版即不符）。

### R-6（S3）静默的修复：数字被改写却不说

**合并**：UX-06（手改被改写）、UX-05（页面静默改小）、PF-5（构造路径上限塌成间隔，降级）。根：`checkLoaded` 的「已修复」
机制只覆盖一部分键（portal/eportal/probe/prefix/campusCIDRs/accounts），数字类的 clamp 走 `normalize` 时不留痕。

**本轮实测**：`offCampusCheckSeconds=1, preferredMoveLimit=-1, campusCIDRs=["nope"]` ⇒ `config --show` 显示
`offCampusCheck=5s preferredMoveLimit=3 campusCIDRs="nope"`；警告只点名 `campusCIDRs[0]`，两个数字一字未提。

**修法**：把两处 clamp 记进 `checkLoaded` 的 repaired 列表（「offCampusCheckSeconds=1 was raised
to 5 in memory」）；页面 `Validate` 加上界 + `max="86400"`，与命令行一致。

### R-7（S3）改完配置后「何时生效 / 失败在哪儿」不可见

**合并**：UX-09（headless 回退）、UX-10（重载失败只进日志）、UX-11（`--save` 不提示重载）。
根：**程序知道、用户不知道**在「写配置」这条路径上的投影。

- `login` 在服务运行时 exit 6（单实例锁），而 help 的退出码表只有 0–3，文档也没写 headless 回退；
- 坏 JSON + SIGHUP ⇒ 只有一行 `[ERROR]`，旧配置继续跑，托盘/页面没有提示；
- `--save` 只打印 `config updated: …`，不提「运行中的服务还在用旧值」。

**修法**：DEPLOYMENT 增加「headless 回退三步」（`--set-isp` / 编辑 `isps` 顺序 → `systemctl reload` 或 `kill -HUP` →
下一轮自动回搬）；`--save` 检测到另一实例时多打一行；托盘失败走一次 `platform.Notify`；`err.loadFailed` 文案加「see the log」。

### R-8（S3）降级/离开在副入口的呈现

**合并**：UX-08（手动切换被称降级）、ST-3（离开期快照丢字段，横幅会闪）、UX-15（通知不提降级）、
UX-16（托盘菜单不显示）、UX-17（托盘无新设置）。

根有两处：`Degraded` 由「`isp != isps[0]`」推出，而**手动切换不经过拒绝**（UX-08，S3，读码）；离开分支只写
`State`/`Message`，把整组服务字段留成零值（ST-3）。UX-15/16/17 是同一叙事的三个副入口。

**修法**：`Degraded` 只在「首选真的被拒/走过列表」时置位，手动切换用中性文案；离开分支把上一轮的服务字段带过来；
通知与托盘菜单各用一行 `degradedLine` 的短版；文档写明「托盘覆盖常用项，完整设置在页面」。

### R-9（S4）新增日志与载荷的卫生

**合并**：SE-2（口令入日志，实测 7 次）、SE-3（本机地址）、SE-5（55 KB Summary）、PF-7（体积与保留）。

**为什么单列**：这是本轮唯一「新代码让日志比以前更不该被分享」的一组。SE-2 尤其刺眼——error 是掩码的（`probeuser:***`），
日志行不是。**一行改动**（改用 `c.safeURL(...)`），建议随发版一起修，成本等于零。

其余：SE-3 改成只记网段；SE-5 的 `Summary()` 只写条数 + 前几条；PF-7 在文档写明「verbose 常开约保留一天」。

### R-10（S4）定时器、挂起与 watcher 的空闲成本

**合并**：CV-09（②③保留，①撤回）、ST-5（挂起后首轮迟至剩余等待）、PF-6（watcher 0.1% 一个核）。

三面结论一致且互补：计时器走单调时钟（不连打、不永不醒），墙上时钟字段会让页面「N 秒前」失真（`Math.max(0,…)` 即可）；
watcher 的空闲成本是 100 ms 读超时带来的 3.6 CPU 秒/小时，笔记本无所谓，MIPS 路由器上要另算。**本条不需要在发版前动**，
但若做，读超时放宽到 500 ms 能立刻降一个数量级。

### R-11（S4）两套退避计数的单向污染 / 残留连接

ST-4：离开轮清零 `transientStreak`，`away↔error` 交替会把「真的坏掉的门户」钉在检测间隔上敲；单向（反方向已实测无污染）。
ST-7：Stop 后残留一条 HTTP 池化连接，90 s 自关，不随轮数增长——**不要**给测试加「Stop 后 goroutine/fd 必须回基线」的断言，那会 flaky。

### R-12（S4）覆盖边界：IPv6、更新检查、预检的额外请求

CV-08（IPv6-only 校园网里第一半永不成立——文档应写明「本项目对接的门户是 v4 地址」）、CV-10（away 轮仍可能查更新，文档没写）
、PF-1（校园网内每轮多一次整页 GET，可复用预检响应）。三条都不影响正确性，属于「说清楚」或「顺手优化」。

### R-13（S4）同一事实的多种写法

UX-18（`preferredMoveLimit` 五套说法）、UX-19（`campusCIDRs` 默认值三种写法）、UX-20（README 命令行块落后 help）、
UX-21（离开提示是快照不是倒计时）、UX-23（hint 不说「何时需要填」）。共同根因：**同一个事实写在五个地方，没有单一来源**。
修法不必逐条：把 README 块改成 `help` 的节选、把三处的新选项句子照抄、把默认值写法统一成 `[]`。

### R-14（信息）信息项与非缺陷

SE-4：预检确实是「盲探 host:port」的原语，但既有 `probeUrls` 与 `eportalUrl` 早已在同一信任锚下，
不构成新能力类别（作者自己限定）；UX-22：ACL unknown 是 06 §11.3 的已知遗留，本轮只补「可做一步」；PF-8：
页面/托盘未加每轮开销；PF-9：门禁成本（热 15.7–17.7 s / 冷 73 s）值得留，优化空间在合并 vet/build 与并行目标。

---

## 5. 跨面主线（三条贯穿全局的根因）

1. **「程序知道、用户不知道」**（R-1、R-2、R-7）。新功能引入了两个内部真相（on/off campus、退避状态），
   但出口只有一条英文串和一个写死的状态词；`status` 干脆没接上。证据：同一台机器，服务说 `offCampus`，`status` 说
   `unreachable`，页面 pill 说「连不到门户」，日志说「不在校园网」——四种说法，四种含义。

2. **「一个判据，两半实现，只有一半设防」**（R-4）。判据是「门户可达 **且** 地址在网段内」，第一半有 2 s 超时、有告警、
   有退化路径；第二半是对 `net.InterfaceAddrs()` 的朴素 `Contains`，没有校验、没有警告、没有路由概念。于是「写错一行 CIDR」=「功能静默消失」。

3. **「时延与承诺」**（R-3、R-5）。文档承诺两个数字：离开时「10 分钟一次」、配置项是「最长等待」。前者被事件路径（无节流、
   周期源混同）打破，后者被抖动位置打破。两者都是**实现与措辞各自独立演化**——这也是为什么两条的修法都有一半是「改文档」。

---

## 6. 仍然开放的与刻意不关的

前六轮留下、本轮复核仍然成立的（不是本轮新发现，列在这里以免被当成已修）：

| 项 | 出处 | 本轮状态 |
| --- | --- | --- |
| 明文 HTTP + 口令入 URL query | 01-FIXES #1（用户要求保持门户协议兼容） | 未变；本轮预检那条路径**不带凭据**，且离开时不再提交登录，方向正确 |
| `Retry-After` 未尊重 | 01-FIXES #2 / 06 P-5 | **已修（2026-11-02，`932ed9c`），与 01-FIXES #2 同口径**：`parseRetryAfter` 认秒数与 HTTP-date，`nextBackoff` 取 `max(wait, min(retryAfter, waitCeiling(base)))`。重算：`go test -count=1 -run Retry ./internal/portal/ ./internal/service/`（3+4 条）与 `go test -count=1 -run TwoMinutes ./internal/service/`（1 条）→ 8 条全 PASS |
| 取消在途请求 | 01-FIXES #3 / 06 P-6 | **已修（第四轮 P-1/P-2/P-6），与 01-FIXES #3 同口径**：`NewClientWithContext`/`WithContext`/`NewRequestWithContext`，`stopLocked` 先 `cancelRun()` 再等。重算：`go test -count=1 -run Cancelled ./internal/portal/`（1 条）与 `go test -count=1 -run Stop ./internal/service/`（10 条）→ 11 条全 PASS |
| 版本号显示可伪造 | 01-FIXES #4 | 未变 |
| `--settings` 帮助文本仍说「日志」 | 06 §11.2 / D-13 代码侧 | **已修（2026-11-04）**：帮助改成「printed to the console (standard error) and never to logs/app.log」，与 `cli.go` 那行 `fmt.Fprintf(os.Stderr, …)` 逐字对得上；新增两条测试（一条扫帮助措辞、一条扫源码里打印点必须走 `os.Stderr` 且不含 `logging`），把旧措辞改回去时八条断言全红。两份 DEPLOYMENT 里那段兜底注已随之删除，`log prints` 在两份指南里零命中。 |
| macOS/BSD ACL 判据是 `unknown` | 06 §11.3 / C-8 | **仍在**（本轮 UX-22 只是补「可做一步」） |
| Dockerfile digest / vendor 复核 / `dist` 与版本节 | 06 §10.5（F-14、F-15、D-08/D-09/D-16） | 未变；**CV-01/UX-04 就落在 F-14 的同一文件相邻行** |
| Windows 真机 runner | 06 §5（F-08） | 未变；本轮 §10 的盲区与之同源 |

本轮**没有**新增「刻意不关」项：53 条里没有一条被判定为「接受现状」。

---

## 7. 按用户损失排序的待办与发版门槛

> **处置轮补记**：§7.1 的五条已全部修掉（§8.1），§7.3「必须放宽的声称」中的两条
> 因为代码改成真上限而**作废**（原措辞现在成立，不是放宽）；其余两条改为按新出口重写。
> 本节保留原始排序与判断，作为「当时为什么这么排」的记录。

### 7.1 前五条（按「谁在什么情形下损失什么」排序）

| # | 主线 | 谁/何时损失什么 | 最小修法 | 门槛 |
| --- | --- | --- | --- | --- |
| 1 | **R-1** `status`/健康检查 | 容器与监控用户：每天离开校园网就让容器永久 unhealthy，`depends_on: service_healthy` 与告警全红，误以为程序坏了 | Dockerfile 换判据（一行）+ 文档一段；`status --json` 加 `campus` 排下一波 | **发版前必须** |
| 2 | **R-2** 状态行 | 中文用户：唯一解释行是英文且带 Go 错误；配网段时状态词与说明互相打脸 | 拆两个状态词 + 3 个 i18n 键；结构化 `reason()` | **发版前必须**（状态词部分；结构化可缓） |
| 3 | **R-3** 唤醒无节流 | 笔记本/容器/多网卡用户：承诺的「10 分钟一次」不成立（实测 45 s 18 轮）；门户忙 + 抖动时连续提交登录，可能触限速/锁号 | `case <-events:` 三种情况（见 R-3），约 15 行 | **发版前必须** |
| 4 | **R-4** 网段判据不设防 | 按常识写 `10.0.0.0/8` 的用户：功能静默消失，状态看起来像门户故障；多网卡时可能经热点提交口令 | 三面各一条 WARN + 文档一句（不做路由改造） | **发版前必须**（只做警告） |
| 5 | **R-5** 上限不是上限 | 按 600 s 规划电量/回访的用户：实测最长 12m25s；help/README/CHANGELOG 三处承诺不符 | 四处措辞统一（或抖动弹到 clamp 前） | **发版前必须**（只改文档也成立） |

### 7.2 可以带病上网的

- **R-6 静默修复**（UX-05/06、PF-5）：会造成「我设的 1 秒怎么变成 5 秒」的困惑，但不影响功能正确性；
  `checkLoaded` 的 repaired 机制已经存在，一行一条。
- **R-7 恢复路径**（UX-09/10/11）：headless 用户多走几步（改 `isps` 顺序 + SIGHUP），能恢复；
  文档补三步即可，不必改代码。
- **R-8 副入口呈现**（UX-08/15/16/17、ST-3）：托盘用户要多看一处，横幅会闪一下；修法是文案级。
- **R-9 日志卫生**：SE-2 建议**顺手改一行**（口令入日志，成本为零）；其余（SE-3/5、PF-7）可以缓。
- **R-10 / R-11 / R-12 / R-13**：全部 S4，不阻塞；其中 CV-08（IPv6）与 CV-10（更新检查）建议只在
  文档里补一句，避免下一位用户得出错误预期。

### 7.3 必须放宽的声称（文档降级，而不是修代码）

| 声称 | 出处 | 现实 | 建议措辞 |
| --- | --- | --- | --- |
| 「最长等待」= `offCampusCheckSeconds` | `help`、README、CHANGELOG | 实测最多 +25%（600 → 745 s） | 「上限，另加最多 25% 的随机量」 |
| 「离开时每 10 分钟问一次」 | README「The wait away…」、DEPLOYMENT | 定时器上是；接口事件会提前唤醒（本机 45 s 17 次） | 「定时器的上界；本机网络一变就提前检查」 |
| 「每轮只做一次廉价预检」 | DEPLOYMENT | away 轮还可能查一次更新（CV-10） | 「预检之外，到点的更新检查照常」 |
| `status` 能回答「是否在线」 | DEPLOYMENT 退出码表 | 离开与故障都是 1 | 明说「`status` 不回答『是否在校园网』」 |

---

## 8. 本轮处置（2026-10-30）

五份补丁叠在 `521e8d8` 上，按 `fix-verify → fix-wave1 → fix-wave2 → fix-wave3 → fix-docs` 的顺序先逐份 `git apply --check`
再 apply：**5/5 无冲突**，合计 **44 个文件**——37 个已有文件改 +2235/−277，另 7 个是新文件（`status_campus.go`、
`status_campus_test.go`、`situation.go`、`situation_test.go`、`campus_warnings.go`、`wave2_test.go`、`verify_rpm_test.go`）。

| 补丁 | 面 | 文件 | 关掉的主线 |
| --- | --- | --- | --- |
| `fix-verify` | 交付（tools/build） | 3 | 本轮之外的 rpm 断言（§8.3） |
| `fix-wave1` | platform / service / portal | 13 | R-3（唤醒节流）、R-5（上限）、R-9 的三条日志、ST-3/ST-4 |
| `fix-wave2` | cmd / config / Dockerfile | 8 | R-1（status 与健康检查）、R-4（网段警告）、R-6、SE-5 |
| `fix-wave3` | app / i18n / tray / webui | 14 | R-2（状态行）、R-8（副入口呈现）、R-7 的一处 |
| `fix-docs` | 六份文档 | 6 | 收回被修复推翻的声称、补上新的出口与前提 |

### 8.1 修了什么：**27 已修 / 8 部分 / 15 未修 / 1 通过 / 2 信息**（53 条）

> 这一节记的是**第一轮当时**的处置。第二轮的 13 条收口见 §8.7，当前状态以 §3.1 的「处置」列为准。

| 主线 | 关掉或降级的编号 | 落在 | 复验证据（本轮实测） |
| --- | --- | --- | --- |
| R-1 | **CV-01、CV-05、UX-03、UX-04** | wave2 | `status` 多出 `campus: on/off/unknown` 与退出码 4；`Dockerfile` 的健康检查变成 `status \|\| [ $? -eq 4 ]`。四个 home 的退出码：off→4、on→1、unknown→1、未登录→3 |
| R-2 | **CV-07、UX-01、UX-02、UX-13、ST-2** | wave3 + wave1 | `app.Situation` 把「一句话」拆成情境词 + 下一步，页面药丸/notice/托盘菜单/tooltip 同源，程序原文折进 `<details>`；离开行「不在校园网」只说一遍 |
| R-3 | **CV-06、PF-2、ST-1、UX-12** | wave1 | 源契约拆成 `(changes, ticks, stop)`：周期源只发 ticks、不触发轮；wake 路径两条闸（退避期只做廉价预检、2 s 内的连发丢弃） |
| R-4 | **SE-1、UX-14**（CV-02 降为部分） | wave2 | `CampusRangeWarnings()` 在三条入口（读盘/`--save`/页面）各一条 WARN，`0.0.0.0/0`、`127.0.0.0/8` 仍能保存 |
| R-5 | **PF-4、UX-07** | wave1 + docs | 抖动改向下取（`spreadDown`）并 clamp 到间隔；1000 次抽样 min=450 s / max=600 s ⇒ 配置值现在是**真上限**，文档里「+25%」的句子随之收回 |
| R-6 | **UX-06**（UX-05 降为部分） | wave2 | `normalize` 的每次修正经 `noteRepair` 进 `ErrLoadedWithRepairs` 与 `Save` 的 warnf：`1→5`、`-1→3`、`999999→86400` 都有原值/新值 |
| R-7 | **UX-10**（UX-09、UX-11 降为部分） | wave3 + docs | `err.loadFailed` 点名 config.json 与下一步；Unix 托盘重载失败多一次 `platform.Notify`；DEPLOYMENT 新增「改一台在跑的服务的设置」三步 |
| R-8 | **ST-3、UX-15、UX-16**（UX-08 降为部分） | wave1 + wave3 | 离开期快照 `carrySessionFields` 不再清零；降级登录发一次 `balloon.fellBack`；托盘菜单/ tooltip 走同一个 `SituationLine` |
| R-9 | **SE-2、SE-3、SE-5** | wave1 + wave2 | 预检三行改 `c.safeURL`（且 `safeURL` 现在遮 URL 自带的口令）；gate 日志不再打印本机地址；`Summary()` 前 4 条 + `(+N more)` |
| R-11 | **ST-4** | wave1 | 离网轮只清 `backoffWait`，不再清 `transientStreak` |
| R-12 | **CV-10**（文档侧） | docs | 写明「离开轮到期时 `checkForUpdates` 照常」 |

### 8.2 没修什么：15 条未修 + 8 条部分

> 同样是**第一轮当时**的清单：下面的 8 条「部分」里 CV-02 仍是部分，UX-05 / UX-08 / UX-09 / UX-11 /
> UX-19 / UX-20 中的多数已在第二轮关掉（§8.7），未修表里的 CV-04 / UX-23 / PF-7 亦已关掉。

**部分（8）**——修了症状或修了一半，另一半是产品决策或下一波（第一轮当时；到第三轮只剩 CV-02、UX-18、UX-20，见 §8.7；**2026-11-02 后为 0，最后一条 CV-02 见 §8.9**）：

- **CV-02**：只加了警告，判据仍是「本机任一地址命中」；源地址没有钉到通往门户的那个接口。
- **UX-05**：页面把 `999999` 存成 `86400` 时现在会在日志里说出原值/新值，但**回包仍然成功**，
  页面不拒绝（要拒绝需要新的 `err.*TooLarge` 键）；命令行仍是 exit 2——有意的不对称。
- **UX-08**：呈现改成陈述事实（「会话当前在 X，条目首选是 Y」），`Degraded` 仍由 `isp != isps[0]` 推出。
- **UX-09**：DEPLOYMENT 写了 headless 回退三步，但 `login` 的 4/5/6 仍不在 `help` 的退出码表里，
  而且 **4 现在与 `status` 的「离开校园」同码**——同一张表里一个数字两种含义（见 §8.4 的遗留）。
- **UX-11**：文档写了「`--save` 只写文件」，程序仍不提示「运行中的副本需要 reload」。
- **UX-18**：页面/README 统一到「被拒次数」，`help` 仍是 “how many sign-ins may be spent”。
- **UX-19**：文档写清三种写法，新建的 `config.json` 仍写 `"campusCIDRs": null`。
- **UX-20**：README 的正文与默认值表同步了，**命令行代码块没同步**（仍是 “while this machine is off
  the campus network”，也没有 `--campus-cidr` 的判据句）——本轮用 `grep` 实测确认。

**未修（15）**——第三列原样是第一轮的「谁接手」；标「第二轮已修」的已由第二轮关掉，
标「末轮已修」的由 2026-11-01 的第三轮关掉（§8.8），**现仍开着的 3 条是 PF-5 / ST-5 / ST-7**：

| 编号 | 为什么留 | 谁接手 |
| --- | --- | --- |
| CV-03 | 要把预检的源地址钉到路由上（`Dialer.LocalAddr`），是判据的结构改动 | **末轮已修**（§8.8：UDP 取源地址，不发包） |
| CV-04 | 空 `campusCIDRs` 的启动提示没加（文档已写） | **第二轮已修**（left-cfg：一行 INFO） |
| CV-08 | 文档仍只说「IPv6 网段同样写法」，没写「本项目的门户是 v4 地址」这个前提 | **第二轮已修**（left-docs） |
| CV-09②③ | 墙上时钟字段会让页面「N 秒前」失真，未动 | **第二轮已修**（left-ui） |
| UX-17 | 三个新设置仍不在托盘菜单，文档也没写「托盘只覆盖常用项」 | **第二轮已修**（left-docs） |
| UX-21 | 离开提示仍是快照（「还有 11m52s」不会减） | **第二轮已修**（left-ui：改成上界措辞） |
| UX-22 | ACL `unknown` 仍只在启动日志里，没有可做的一步 | **第二轮已修**（left-docs） |
| UX-23 | 页面 `campusCIDRs` 的 hint 仍是「留空会怎样」，没写「什么时候需要填」 | **第二轮已修**（left-cfg） |
| PF-1 | 校园网内每轮仍多一次整页 GET（未复用预检响应） | **末轮已修**（§8.8：一轮 3→2 次请求） |
| PF-5 | 未 normalize 的 Config 下上限塌成间隔（产品路径不可达，信息级） | — |
| PF-6 | watcher 的空闲成本（100 ms 读超时）未改 | **末轮已修**（§8.8：阻塞读，空闲 30 s 0 tick） |
| PF-7 | verbose 日志的保留时长没写进文档 | **第二轮已修**（left-docs） |
| ST-5 | 挂起后首轮可能迟至「剩余等待」，按设计接受 | — |
| ST-7 | Stop 后残留一条池化连接（90 s 自关），按信息接受 | — |
| SE-4 | 预检作为「盲探原语」的信息项：只建议了「门户 host 不在网段内时 WARN」 | **第三轮已修**（left-cfg2） |

### 8.3 本轮之外的处置：`verify` 的 rpm 断言（环境相关，已修）

这条**不是本次功能引入的**，是「本机装了 rpm 6 之后才暴露」的环境相关缺陷：

- **症状**：`tools/build verify` 的 rpm 判据原来是四条固定字符串（`Header SHA256 digest: OK` 等），而 rpm 6 已不再打印 SHA1/MD5 那两行 ⇒ 对完好的包判红。

  同一类 bug 的第二处：`packageVersionOf` 用 `runTool`（stdout + stderr 合并）取版本，rpm 以普通用户跑时的
  `error: can't create transaction lock …` 警告被当成「包里的版本」。
- **处置**：判据改成逐行解析（至少一条 header + 一条 payload 摘要，任何一条结论不是 OK 就判红，
  签名行不算摘要）；值读取新增 `runToolOut`（只取 stdout，stderr 进 error），rpm 与 deb 两处改用它。
- **本轮实测**（不采信实现方自述）：本机 `rpm --version` = `RPM version 6.0.1`；重打包 + 签名后 `go run ./tools/build verify`
  **exit 0**，`15 package(s) checked, 0 left unchecked`、`ok 12 package(s) name the version they carry inside them`、`ok 17 file(s) came out byte for byte the same`，连跑两次结果相同（幂等）。
- **一处没守住的**：`TestAWarningIsNotTheValue` 直接驱动 `runToolOut` 本身，**不覆盖调用点**。

  把 `packageVersionOf` 的 rpm 分支改回 `runTool`（也就是原缺陷的形状）时该测试**仍然绿**；抓它的是端到端 `verify`（exit 1，报
  `…says it is version error: can't create transaction lock …`）。

  也就是说：helper 有牙，**接线没有单元牙**。建议下一波补一条「用会打警告的替身 rpm 驱动 `packageVersionOf`」的测试——这正是
  t19 自己在判据侧已经做过的事（`TestTheRpmCheckItselfReadsWhatRpmPrints`）。

### 8.4 反证：6 个变异，6 个红，全部按写前快照还原

写前 `cp` 快照、跑完 `cp` 还原、md5 逐字节比对（**不用** `git checkout --`）。脚本 `/var/tmp/t21-mut/mutate.py`。

| # | 变异 | 被抓住的断言 | 输出 |
| --- | --- | --- | --- |
| ① | `wakeOnNetworkChange` 去掉「退避期只做廉价预检」 | `TestANetworkChangeDuringTheFailureBackoffOnlyLooks` | `a change during the failure wait made 2 cheap look(s)… read the session 1 time(s), want none: the portal is what is failing` |
| ①b | 同函数去掉「2 s 内连发丢弃」 | `TestANetworkChangeJustAfterARoundIsDropped` | `a change 1s after the last round ran 2 more round(s), want it dropped as part of the same burst` |
| ② | `nextOffCampusWait` 的 `spreadDown` 改回 `spreadUp` | `TestTheAwayBoundIsTheLongestWait` | `the longest draw is 12m29.85s, above the configured bound 10m0s` |
| ③ | `statusExitCode` 去掉 `campus == campusOff` 分支 | `TestStatusExitCodeKeepsItsOldAnswersAndAddsTheAwayOne` | `away and the portal silent: exit code = 1, want 4`（另两情形 3→4 同样红） |
| ④ | 预检三行改回 `c.cfg.PortalBaseURL` | `TestThePreCheckLogDoesNotPrintThePasswordInTheAddress` | `the password in the portal address reached the log` |
| ⑤ | `packageVersionOf` 的 rpm 值读取改回 `runTool` | 单元层**不红**；端到端 `verify` 红 | `verify exit 1: …aarch64.rpm says it is version error: can't create transaction lock …`（见 §8.3） |

两条关于 ① 的补充，因为它们决定了「登录风暴」到底由谁挡住：两条闸是**互补**的，不是冗余——去掉「退避期」那条，
`TestAFlappingLinkDoesNotRepeatTheLogin` 仍然绿（2 s 间距已经把连发挡在外面），红的是「退避期不该读会话」那条；去掉「间距」
那条，风暴测试仍绿（退避期已经不看门户），红的是「同一次抖动不该跑两轮」那条。**登录风暴由退避闸守住，
抖动合并由间距闸守住**，两个断言各守一半，缺一条都不是「随便删一条还能过」。

### 8.5 提交拆分与逐提交可构建

按面拆成六个提交，顺序与补丁一致（后一个依赖前一个的上下文，但文件集互不重叠）：

| # | 提交主题 | 内容 | 单独构建 |
| --- | --- | --- | --- |
| C1 | `verify: judge the rpm digests rpm actually prints` | `tools/build/`（3 文件） | ✅ 在 `521e8d8` 上单独 apply + `go build ./...` + `go vet` 通过 |
| C2 | `gate: a network change is not a licence to ask the portal again` | platform / service / portal（13 文件） | ✅ 同上 |
| C3 | `status: answer whether this machine is on the campus network` | cmd / config / Dockerfile（8 文件） | ✅ 同上 |
| C4 | `say what happened in the reader's language, and keep one screen consistent` | app / i18n / tray / webui（14 文件） | ✅ 同上 |
| C5 | `docs: take back what the fixes made untrue` | 六份文档 | ✅（无代码） |
| C6 | `docs: record the fifth pass and what this round disposed of` | 本文件 | ✅（无代码） |

两条结论都用 `git worktree` 实测：**累积**上每个提交（C1…C5）都能 `go build ./...` + `go vet ./...` +
`gofmt -l` 干净；**单独**把每份补丁贴在 `521e8d8` 上也能各自构建（四个代码补丁的文件集互不重叠，
wave3 不依赖 wave2 的新符号）。因此按面拆提交不会产生「中间提交编译不过」的历史。

### 8.6 复验环境与两个假红成因（写下来给下一位）

- **副本必须是真 clone**：`git clone` 后 `git checkout 521e8d8`，`git rev-parse HEAD`
  = `521e8d86fe559286d7e360443a17cdae917f6d2c`。

  `-X` 注入的 Commit 取自 HEAD，`git archive` 造的树哈希不同⇒ 重打包的 exe 字节不同 ⇒ `verify` 的「packing everything again」
  会报 windows zip `came out different`。
- **重打包之后还要重新签名**：`packages` 只写 `SHA256SUMS`，而 `verify` 第一步就校验 `SHA256SUMS.sig`。

  原定顺序（clone → packages → verify）少了一步，实际要 `packages` → `sign`（`SDAUTOLOGIN_SIGNING_KEY` 取
  `~/.config/sdautologin/signing.key` 的内容）→ `verify`，否则红在签名而不是包。两者叠加正好能造出「包其实全对」的假红。
- **打包可复现的定论（2026-11-02 终验）**：**同输入 + 同一 Git 工作区状态重打是可复现的**（同输入 5/5 sha256 全同，
  本轮两轮完整重打 `dist/` 36/36 文件亦全同）；**不可复现的只有「同一份源码 + 不同工作区状态」**——`usr/bin/SDAutoLogin` 的
  buildinfo 带 `build vcs=git` / `vcs.revision` / `vcs.modified`，模块版本是伪版本 `v1.3.0-beta.2.0.<时间戳>-<12 位>+dirty`，
  工作区一脏（改任意一个**被跟踪**文件，哪怕它不进包）即翻转；`-X` 注入的 `Commit` 则跟着 HEAD 动。

  `tools/build/main.go` 的 `buildFor` 加 `-buildvcs=false` 之后 buildinfo 只剩 `mod sdautologin (devel)`（无 `vcs.*`），
  干净树打 → 弄脏 → `verify` 仍 `ok 17 file(s) came out byte for byte the same` 且 `dist/` 逐字节没变；去掉这一行，
  同一场景立刻 `came out different the second time`（报哪个文件随机，map 迭代）。

  ⚠️ 做这个实验时弄脏的文件必须 **不进包**（如 `docs/audit/01-FIXES.md`）；改 `README.md` 会真的改压缩包成员与 deb/rpm 的内容，那是内容变了，不是不可复现。

### 8.7 第二轮修复（2026-10-30）：7 份补丁、13 条收口、6 个变异

第一轮留下的「部分（8）+ 未修（15）」里，能在本仓内闭合的 13 条由第二轮关掉，其余 10 条原样保留
（理由见 §8.2）。这一节是第二轮的账：补丁、组合、门禁、端到端、变异、剩下的、以及提交拆分。

**补丁与顺序**（基准 `e3cea10`，即 `e3cea10a11d96c3f982dfe188a506e5a92bf1c12`）：

| # | 补丁 | 面 | 触及路径 | md5 | 关掉的编号 |
| --- | --- | --- | --- | --- | --- |
| 1 | `left-exit` | cmd / Dockerfile / 文档 | 12 | `a763038d…` | UX-09、UX-11，并把 UX-18 的 `help` 侧统一 |
| 2 | `left-cfg` | config / app / i18n | 8 | `c9ca93ba…` | UX-05、UX-19、CV-04、UX-23 |
| 3 | `left-ui` | service / webui | 8 | `f8449918…` | UX-08、UX-21、CV-09②③（+ UX-05 的 `max` 属性） |
| 4 | `left-docs` | README / DEPLOYMENT 中英 | 4 | `1026bc32…` | CV-08、PF-7、UX-17、UX-22 |
| 5 | `left-docs2` | DEPLOYMENT 中英 | 2 | `eb3abc30…` | 非编号项：OpenWrt「明细默认开着」的错句（出厂 `quiet=1` ⇒ 明细**关**） |
| 6 | `left-docs3` | README / DEPLOYMENT 中英 | 4 | `512b71fd…` | 非编号项：被 `left-cfg` 推翻的 8 处句子（`null`→`[]`、两入口都拒） |
| 7 | `left-help` | cli / 新测试 / DEPLOYMENT | 3 | `f7473309…` | 非编号项：`help` 的区间数字改为从常量渲染，与 `config` 同源 |

**组合**（真 clone，不是 `git archive`：`git clone` 后 `git rev-parse HEAD` = `e3cea10…`，`git status --porcelain` 为空）：
按上表顺序**先逐份 `git apply --check` 再 apply，7/7 零冲突**。

合计 29 个路径：23 个已有文件 +1218/−200，另 6 个新文件 954 行（`exit_codes_test.go` 366、`option_ranges_test.go` 218、
`form_bounds_test.go` 133、`campus_settings_test.go` 125、`reading_age_test.go` 64、`campus_ranges_wording_test.go` 48）。

**门禁与 `-race`**（在 `/var/tmp/ver-left-wt`，`TMPDIR=/var/tmp/sda-gate`）：

- `gofmt -l cmd internal tools` **空**（仓库自有文件；`vendor/` 里 9 个文件的格式差异在基准上就存在）。
- `go vet ./...` 空。
- `go test -count=1 ./...`：**14 个包全 ok**，无 `FAIL`。
- `go test -race -count=1 ./...`：**14 个包全 ok**（独立跑一次）。
- `go run ./tools/build test` ⇒ **`== test done`**、exit 0：格式 → 本机 vet → **15 个目标各自 vet**（含 windows/386 与 6 个
  linux `-notray`）→ 15 次 `go build` → darwin/freebsd 的 `config`/`term` → linux/386 的 `platform` 测试 → 全仓 `-race`。

**端到端（不靠单元测试的四处）**：

- 越界数字，两个入口都拒：`config --interval=999999` ⇒ **exit 2**，stderr
  `--interval takes a number of seconds from 5 to 86400, and "999999" is not one`；`--timeout=100000` ⇒ exit 2，同一句式的 `2 to 900`；`--interval=86400 --off-campus-interval=86400 --timeout=900` ⇒ exit 0（上界本身是可用的值）。
- 新建 `config.json` 写 `"campusCIDRs": []` 而不是 `null`（`grep -n campusCIDRs` 实测）。
- 空网段的一次性 INFO：`run` 的 stderr 里出现
  `[INFO] campusCIDRs is empty, so the portal answering is the whole campus test: …`，同一行在配了网段时不出现（单元测试另有一对断言）。
- `docs/DEPLOYMENT.md` 的 usage 引用块与这一版 `SDAutoLogin help` **逐字节相同**：`help` 的 stdout 去掉两行 banner 后 228 行，
  与文档 108–335 行的 md5 同为 `509c7151…`（`diff` 空）。

  这一块被 `left-exit`、`left-docs`、`left-help` 三份先后重生成，**以最后应用的 `left-help` 为准**。

**变异 6 条，6 条全红，全部按写前快照还原**（`cp` 快照 + `cp` 还原，不用 `git checkout`；
脚本 `/var/tmp/ver-left-logs/mutate.py`，每条的 md5 三次一致）：

| # | 变异（还原后的文件） | 被抓住的断言 | 其余连带红 |
| --- | --- | --- | --- |
| 1 | `status_campus.go`：`exitOffCampus` 7 → **4**（撞回登录的「拒绝」码） | `TestTheTwoCommandsGiveNoNumberTwoMeanings` | `TestTheUsageExplainsEveryExitCodeTheBuildAnswers`、`TestTheUsageNamesTheAwayExitCodeAndTheCampusField`、`TestTheHealthCheckCountsBeingAwayAsHealthy` |
| 2 | `settings.go`：页面越界值回 **200** 而不是 500 | `TestASaveRefusesANumberOutsideTheRange` | — |
| 3 | `service.go`：`recallFallback` 退回「非首类型即降级」 | `TestASessionTheReaderSwitchedIsNotReportedAsAFallback` | `TestAFallbackIsForgottenOnceTheSessionHasMoved`、`TestAFallbackEndsWithTheSessionItDescribes` |
| 4 | `service.go`：`secondsSince` 去掉 `ago <= 0` 的夹取 ⇒ 读数可为负 | `TestTheAgeOfTheReadingIsCountedOnTheMonotonicClock`（`-60`，want 0） | — |
| 5 | `appstate.go`：删掉空网段那条 INFO | `TestTheStartupLineSaysTheCampusTestIsThePortalAlone` | — |
| 6 | `cli.go`：`maxHTTPTimeoutSeconds` 15×60 → **10×60**（help 的区间与 `config` 脱钩） | `TestTheUsageNamesTheSameRangesTheConfigurationHolds` | `TestParseOptionsRefusesASettingOutsideItsRange` |

第 5 条只红在 `internal/app`：`internal/config` 的 `TestCampusRangeNoticeNamesWhatAnEmptyRangeListMeans`
守的是那条句子本身，删掉接线的变异它不是该抓的那一层 —— 两层各守一半，与 §8.3 记的「helper 有牙、接线没有单元牙」是同一类分工。

**`packages → sign → verify` 重打并校验**（同一 clone，`SDAUTOLOGIN_SIGNING_KEY` 取
`~/.config/sdautologin/signing.key` 的**内容**）：

- `go run ./tools/build packages` ⇒ exit 0，15 个包（4 deb、4 rpm、4 ipk、2 pacman、3 zip）+ `SHA256SUMS`。
- `go run ./tools/build sign` ⇒ exit 0，`ok SHA256SUMS.sig checks out against SHA256SUMS, key 4328792c`。
- `go run ./tools/build verify` ⇒ exit 0：`SHA256SUMS` 覆盖 15 个文件且摘要全对；9
  个包各自用自己的工具判过（`dpkg-deb`/`rpm`/`bsdtar`/`unzip`），`15 package(s) checked, 0 left unchecked`；`ok 12 package(s) name the version they carry inside them`；再打一遍 `ok 17 file(s) came out byte for byte the same`（幂等）。`-X …Commit=`
  取自 HEAD，与 §8.6 记的假红成因一致：副本必须是真 clone。

**剩下 7 条（1 部分 + 6 未修），理由不变**（这是第二轮结束时的账；其中 CV-03 / PF-1 / PF-6 已在 2026-11-01 的第三轮关掉，见
§8.8；CV-02 在 2026-11-02 的第四轮收窄，见 §8.9——此后这份账只剩 3 条未修）：

- 部分：**CV-02**（判据仍是「本机任一地址」，源地址没钉到路由）。
- 未修：**CV-03**（预检源地址要接 `Dialer.LocalAddr`）、**PF-1**（未复用预检响应）、**PF-5**（信息级，产品路径不可达）、
  **PF-6**（watcher 100 ms 读超时）、**ST-5**/**ST-7**（按设计/按信息接受）。

第三轮又关掉三条：**UX-18**（README 两处正文与默认值表统一到「门户拒绝的次数」）、**UX-20**（`--preferred-move-limit` 整段与
`--off-campus-interval` 折行都对齐到 `help` 实输出）、**SE-4**（`CampusRangeWarnings()` 增查「门户主机不在任何网段内」）。

**提交拆分建议（第二轮 7 份补丁 → 5 个提交）**：

| # | 提交 | 内容 | 单独构建 |
| --- | --- | --- | --- |
| R1 | `status: give the away answer a number of its own` | `left-exit`（12 路径：cmd、Dockerfile、CHANGELOG、README、DEPLOYMENT） | ✅ 单贴 `e3cea10` 后 `go build`/`go vet`/`go test ./...` 全绿 |
| R2 | `config: refuse a number outside the range instead of repairing it` | `left-cfg`（8 路径） | ✅ 同上（单贴可 apply，构建与测试全绿） |
| R3 | `service: the fallback is this run's own, and the reading has an age` | `left-ui`（8 路径） | ✅ 同上 |
| R4 | `docs: the premises, the log's reach, and what this round made untrue` | `left-docs` + `left-docs2` + `left-docs3`（10 路径，纯文档） | ✅ 纯文档，构建无关；`left-docs3` **不能**单贴（见下） |
| R5 | `help: render the option ranges from the constants` | `left-help`（3 路径） | ⚠️ 单贴可 apply，但 `go vet`/`go test` 红：见下 |

两条实测出来的耦合，写在这里免得下一个人拆错：

- **`left-docs3` 不能单独 apply**（`error: patch failed: docs/DEPLOYMENT.md:367`）：它的上下文里有
  `left-exit` 重写的退出码块与 `left-cfg` 改过的拒绝语义，所以只能排在 R1、R2 之后（随 R4 一起）。
- **`left-help` 不能单独成为一个可绿的提交**：单贴在 `e3cea10` 上 `go build` 干净、`go vet` 却红（`option_ranges_test.go:143: undefined: usageText`
  —— 那个 helper 在 `left-exit` 的 `exit_codes_test.go` 里）；只加 `left-exit` 后 `go vet` 干净、`go test`
  仍红（`checkIntervalSeconds: no upper bound was found` —— 探测靠 `left-cfg` 才有的上界）。即 R5 依赖 R1 + R2，这正好也是它在真实历史里的位置。

累积结论（`git clone` 到 `e3cea10` 后逐份 apply，每一步都实测）：**7 个前缀各自 `gofmt` 空、`go vet ./...` 干净、`go build ./...`
干净、`go test ./...` 14 个包全 ok**，所以按 R1→R5 提交不会有「中间提交编译不过」或「中间提交测试红」的历史。

### 8.8 末三条修复（2026-11-01）：3 份补丁、3 条收口、6 个变异

第二轮之后还开着 7 条（1 部分 + 6 未修）。其中三条能在本仓内以**不改变任何一轮判定结果**的方式闭合，第三轮把它们关掉：
**PF-1、CV-03、PF-6**。**CV-02 仍是「部分」**，理由见下面的口径 2——写在这里，因为它是这轮唯一一条「刻意不关满」的。

**补丁与顺序**（基准 `2538690`，即 `253869054129e9869efad5eb18da1f6861f3d51d`）：

| # | 补丁 | 面 | 触及路径 | md5 | 关掉的编号 |
| --- | --- | --- | --- | --- | --- |
| 1 | `last-pf1` | portal / service | 5 个：`portal.go`、`portal_test.go`、`service/campus.go`、`service/service.go`、`service/service_test.go` | `1f63b7d6…` | **PF-1** |
| 2 | `last-cv02` | service | 2 个：`service/campus.go`、`service/service_test.go` | `decc60d5…` | **CV-03**（并把 CV-02 剩下的一半说清） |
| 3 | `last-pf6` | platform | 2 个：`netchange_linux.go`、`netchange_linux_test.go` | `b501ca59…` | **PF-6** |

三份的基线不全是 `2538690`：`last-cv02` 的基线是 **`2538690 + last-pf1`**（它改的 `campusGateOf`
是 pf1 重排过的：「先地址后半场请求」），`last-pf6` 与另两份**零文件重叠**、单独基于 `2538690`。

**组合**（真 clone，不是 `git archive`：`git clone` 后 `git rev-parse HEAD` = `253869054129e9869efad5eb18da1f6861f3d51d`，
`git status --porcelain` 为空）：按 `last-pf1 → last-cv02 → last-pf6` 的顺序**先逐份 `git apply --check` 再 apply，3/3
零冲突**（`Checking patch …` 全部通过，没有一份需要 `--3way`）。

合计 **7 个文件、+1281/−95**——portal 2 个（+401/−10）、service 3 个（+621/−42）、platform 2 个（+259/−43）。

**门禁与 `-race`**（组合树 `/var/tmp/final-verify`，`TMPDIR=/var/tmp/sda-gate`）：

- `gofmt -l cmd internal tools` **空**（7 个改动文件单独跑也是空；`vendor/` 里 9 个文件的格式差异
  在基准上就存在）。
- `go test -count=1 ./...`：**14 个包全 ok**，`winres` 无测试，无 `FAIL`。
- `go run ./tools/build test` ⇒ **`== test done`**、exit 0：格式 → 本机 vet → **15 个目标各自 `go vet ./...`**（共 16 次 vet，
  含 windows/386 与 6 个 linux `-notray`）→ 19 次 `go build -o /dev/null`（15 目标 + darwin/freebsd 的 `config`/`term`）→
  linux/386 的 `internal/platform` 测试 **31.011 s** → 全仓 `-race -count=1 ./...` **14 个包全 ok**（`internal/platform`
  32.034 s，`internal/service` 15.453 s）。

  门禁整体比第二轮慢约 30 s，慢的全在 `internal/platform` 那 30 s 测量窗上（见口径 4）。
- `-race` 是门禁的最后一步，另用 `go test -race -count=1 ./internal/portal ./internal/service ./internal/platform` 单独确认过三处改动都在 race 检测下干净。

**端到端（`packages → sign → verify` 重打并校验）**（同一 clone；`SDAUTOLOGIN_SIGNING_KEY` 取
`~/.config/sdautologin/signing.key` 的**内容**）：

- `go run ./tools/build packages` ⇒ exit 0：15 个包（4 deb、4 rpm、4 ipk、2 pacman、3 zip）+ `SHA256SUMS`
  （15 行）。
- `go run ./tools/build sign` ⇒ exit 0，`ok SHA256SUMS.sig checks out against SHA256SUMS, key 4328792c`，
  `SHA256SUMS.sig` 1612 字节。
- `go run ./tools/build verify` ⇒ exit 0：`SHA256SUMS.sig` 对得上；`SHA256SUMS` 覆盖 15 个文件且摘要全对；`15 package(s) checked, 0 left unchecked`；再打一遍 `ok 17 file(s) came out byte for byte the same`。

  `-X sdautologin/internal/app.Commit=2538690`、`Version=1.3.0-alpha.2`（与 §8.6 记的假红成因一致：副本必须是真 clone）。

**变异 6 条，6 条全红**（每条都是「删掉修复」的形状；写前 `cp` 快照、跑完 `cp` 还原，不用 `git checkout`，三个被改文件的 md5
与快照逐一相同：`portal.go` `73fabcb1…`、`campus.go` `e021ef46…`、`netchange_linux.go` `fb2ec964…`）：

| # | 变异 | 被抓住的断言 | 原文 |
| --- | --- | --- | --- |
| ① | `portal.go` `homePageOf`：复用分支改成 `if false && prefetched.reusable()`（等于删掉复用） | `TestQueryStatusFromPageAsksForThePageOnce`；`TestACampusRoundAsksForThePortalPageOnce`（2 个子用例） | `portal_test.go:2054: the portal page was asked for 2 times in one round, want once`；`service_test.go:2952: the portal page was asked for 2 times in one round, want once: the page the pre-check read is the page the session is read off` |
| ② | `portal.go` `Page.reusable()`：删掉 `p.whole`（半页也复用） | `TestAPageThatWasNotReadWholeIsFetchedAgain`、`TestAPagePastTheLimitIsFetchedAgainAndRefused` | `portal_test.go:2122: a page cut off at the pre-check's deadline (0 bytes) was offered to the round as the page`；`portal_test.go:2185: a page past the read limit was offered to the round as the page` |
| ③ | `campus.go`：`addressesInRanges(addrs, ranges, source)` → `addressesInRanges(addrs, ranges, nil)`（路由问了但不用，判据退回纯枚举） | `TestTheAddressHalfIsPinnedToTheRouteToThePortal` 的 3 个子用例 + `TestTheCampusGateLogSaysWhichNetworkTheAddressHalfFound` | `want the route's own address to be the one inside the range`（`{InRange:true Routed:false SourceInRange:false …}`）；`want the answer to come from the other address and to say so`；`want a machine away from the campus network`；`no line says the route's address is in none of the ranges and another one is:`（只剩 `an address of this machine is inside 10.9.0.0/16`） |
| ④ | `campus.go`：路由拿不到时直接 `return campusAddresses{InRange: false}`（把「问不到路由」判成「不在网段」） | `…/a route that cannot be found falls back to every address` | `service_test.go:4211: found = {InRange:false Routed:false SourceInRange:false Matched:<nil>}, want the enumeration's answer: the route's failure is not a verdict` |
| ④b | 同一变异的另一种写法：`return campusAddresses{Routed: true, InRange: false}`（还声称答案来自路由） | 两个回退子用例都红 | 上一条 + `and_the_fallback_answers_the_way_it_did_before_when_no_address_is_in_a_range`：`found = {InRange:false Routed:true …}, want the enumeration's answer and no route` |
| ⑤ | `netchange_linux.go`：读循环换回 100 ms 收超时（每轮 `SetReadDeadline(now+100ms)`，超时当「没有事」） | `TestLinuxNetworkChangesCostsNothingWhileTheNetworkIsQuiet` | `30s of an idle subscription: 2 clock ticks of processor time, 28.658977ms by the threads' own clock` ⇒ `an idle subscription spent 2 clock ticks (20ms) …` + `… 28.658977ms …`（两条断言各红一次） |
| ⑥ | `netchange_linux.go`：`context.AfterFunc(ctx, …)` 改成 `context.AfterFunc(context.Background(), …)`（只 cancel 不 close） | `TestLinuxNetworkChangesEndsWithItsContext` | `netchange_linux_test.go:72: 3 goroutines are still running 5s after every watcher was stopped, 2 before any was started` |

两条关于 ④ 的补充，因为它们是这组断言的**分辨力边界**，下一位不该以为「子用例都守得住」：

- ④ 的字面写法只红**一条**子用例：`and the fallback answers the way it did before when no address is in a range` 期望的就是
  `{InRange:false, Routed:false}`，与这条变异的输出重合，所以它抓不到它——它守的是「回退时别把 Routed 说成 true」那一半。④b 才让两条都红。
- ⑤ 与 ⑥ 是**互补**的，不是冗余：⑤ 只守空闲开销（换成阻塞读后 Stop 路径不变，⑥ 的断言在 ⑤ 下仍绿），⑥ 只守「取消 ctx
  也要结束读」（`TestLinuxNetworkChangesSubscribesAndStops` 在 ⑥ 下仍绿，因为 stop 自己会 close）。删掉任一条修复，另一条断言不会替你变红。

**四条处置口径**（这一节的口径，不是推测）：

1. **PF-1 已修**。校园网内一轮的请求数 **3 → 2**（预检页 + `online_list`），离开校园网仍只读预检的那 **512
   B**（`precheckReadLimit`，值未变，抽成常量）。

   守住的边界：整页读取花的是**预检自己的 2 s 预算**（`campusProbeTimeout`），没有挪用 `httpTimeoutSeconds`；预算用完只得半页 ⇒
   `Page.reusable()` 说不 ⇒ 这一轮退回原来那次请求，**最坏等于改动前的成本与耗时**。

   预检在 `withPage` 时补发 get 相同的 `Accept-Language`，URL/User-Agent/同一轮相同，
   有测试逐字段比对（`TestThePageThePreCheckReadIsTheOneTheFetchWouldHaveAskedFor`）。
2. **CV-03 记「已修」（路由已接），CV-02 记「部分」（判据未收窄）**。地址半场先问「通往门户那条路由的源地址」：
   `net.Dialer{Timeout: 1s}.Dial("udp", portalBaseUrl 的 host:port)` 取 `LocalAddr`。

   选 UDP 而不是真连接，是因为真连接每轮向门户发一个 SYN，而这个程序只是在判断自己在哪个网；UDP connect 只解析名字 + 问内核要源地址，**不发包**。

   问 `portalBaseUrl` 而不是 `eportalUrl`，因为 SE-4 的 `CampusRangeWarnings()` 就是拿 `portalBaseUrl` 说「门户在网段外」，两处必须描述同一个网络。

   **判据有意没收窄**：源地址不在网段、但另一条本机地址在 ⇒ **仍算在网**（`addressesInRanges` 里 `firstAddressInRanges`
   那一支），Debug 里点明「route 的地址不在网段内、但另一条本机地址在内，所以仍判在网，和问路由之前一样」。理由：
   把判据改窄会在插上第二张网卡/开场热点的瞬间把机器判成离开、直接停止登录——这正是这一轮要防的方向的反面。

   **因此本补丁不改变任何一轮的判定结果**，改变的是判定来源与它能说清的那句话；**收窄只需删掉 `firstAddressInRanges`
   那一支**（`addressesInRanges` 里第二处调用），留到下一轮单独做。

   **（2026-11-02 更新：这一半已按「留到下一轮」在 §8.9 收窄。口径 2 原样保留——它是第三轮当时的判断与理由，
   也是第四轮必须加宽限的原因：删掉那一支之后，网络切换的那一秒会直接判成离开。）**
3. **「报告实际地址」与「快照带『门户经哪个地址可达』」都记「按设计不做」，不记「未修」**。
   既有测试 **`TestTheCampusGateLogNamesNoLocalAddress`** 明令 gate 日志**不得打印本机地址**（第四轮 SE-3 的隐私决定），
   页面显示本机地址会与它直接冲突，而这轮没有足够理由推翻它。

   所以日志报的是 **网段名 + 是路由地址还是另一条地址命中**，不报地址值；`campusAddresses` 里也**不保留源地址字段**，
   从结构上防止以后有人顺手打出来。CV-02 的修法列里「报告实际地址」只做到「说清是哪一半」——这是**有意**的。
4. **PF-6 已修**，并记下两件事。

   ① 实测：空闲 30 s 阻塞读 **0 tick / 1.581082 ms**（线程 schedstat on-CPU 求和；实现方另报 0.60–1.81 ms，7 次含 `-race`），
   换成 100 ms 轮询的同一条断言是 **2 tick / 28.658977 ms**；`Stop` 退出 **66.9 µs**（`-race` 下 153 µs 量级），断言上限 **100 ms**（旧测试只有 5 s 兜底）。

   ② **代价**：`internal/platform` 包测试 **0.02 s → 32 s**（30 s 测量窗），门禁约慢 30 s。

   这是**接受的**取舍：那 30 s 是唯一能证明「常驻开销真的消失」的断言，两侧余量各约 5 倍（polling 20–30 ms vs 上限 10 ms；空闲 1.6 ms vs 上限 10 ms）。

   **darwin 不动**，三条理由原样记在这里：① 本机无 macOS，`internal/platform` 不在门禁 `outsideTheMatrix` 里，
   改它等于交付**无法编译/运行验证**的代码；② `PF_ROUTE` 是特权 socket，非 root 上大多直接退化到 30 s 周期源；③ 本项动机是 MIPS
   路由器/OpenWrt（`targets()` 里 6 个 linux `-notray` 目标），全在 linux。

   契约未动：三值、`changes` 容量 1 不 close、stop 幂等、返回前 goroutine 已退出；订阅失败仍退化到 `periodicNetworkChanges`（只发 ticks）。

**剩下 1 部分 + 3 未修**（清单见 §8.2）：部分仍是 **CV-02**（判据未收窄，口径 2；**2026-11-02 已在 §8.9 收窄，此项此后为 0
部分**）；未修是 **PF-5**（信息级，产品路径不可达）、**ST-5**（挂起后首轮，按设计接受）、**ST-7**（残留池化连接，
按信息接受）。这三条的理由不变，理由始终是**按判断不该改**。

**提交拆分建议（3 份补丁 → 3 个提交 + 1 个文档提交）**：

| # | 提交 | 内容 | 单独构建 |
| --- | --- | --- | --- |
| S1 | `portal: read the page once a round, off the pre-check's own budget` | `last-pf1`（5 个路径：portal ×2、service ×3） | ✅ 单贴 `2538690`：`go build ./...`、`go vet ./...` 干净、`gofmt -l cmd internal tools` 空（`/var/tmp/final-wt-c1`） |
| S2 | `service: pin the address half to the route the portal is reached over` | `last-cv02`（2 个路径：`service/campus.go`、`service/service_test.go`） | ⚠️ **不能单贴 `2538690`**：`error: patch failed: internal/service/campus.go:81`——它改的 `campusGateOf` 是 S1 重排过的。S1+S2 前缀 `go build`/`go vet` 干净、`./internal/service ./internal/portal` 测试全绿 |
| S3 | `platform: block on the netlink socket instead of polling it` | `last-pf6`（2 个路径） | ✅ 单贴 `2538690`：build/vet/gofmt 干净，`GOOS=darwin GOARCH=arm64 go vet ./internal/platform` 也干净（`/var/tmp/final-wt-c3`） |
| S4 | `docs: record the last three of the fifth pass` | 本文件 | ✅ 纯文档 |

三条实测出来的耦合，写在这里免得下一个人拆错：**S2 依赖 S1**（补丁上下文里有 `campusGateOf` 的重排，不是可选顺序）；**S3 与
S1/S2 零文件重叠**，可以先推、也可以后推，`git apply --check` 在 `2538690 + S1 + S2` 上同样通过；累积结论（真 clone 到
`2538690` 后逐份 apply，每一步实测）：**三个前缀各自 `gofmt` 空、`go vet ./...` 干净、`go build ./...` 干净**，所以按
S1→S2→S3 提交不会有「中间提交编译不过」的历史。

### 8.9 CV-02 收窄（2026-11-02）：4 份补丁、最后一条「部分」收口、4 个变异、切换窗口实测

**为什么这时候收窄，以及收窄怎么不把切换那一秒变成「离开」**。口径 2（§8.8）当时拒收窄的理由是：删掉 `firstAddressInRanges`
那一支之后，插第二张网卡 / 开场热点的瞬间机器会被判成离开、直接停止登录。第四轮把这件事拆成两件互不干扰的事：

- **收窄**只管「问到了就只认问到的」：源地址**是真实地址**、且不在任何网段内 ⇒ 明确判不在校园网，
  另一条本机地址命中不再翻案；
- **宽限**只管「问不到」：问不到路由（URL 无 host、端口 0、解析失败、Dial 失败）**以及**内核还没
  定下地址的三种源地址——链路本地（`169.254.0.0/16`、`fe80::/10`）、未指定（`0.0.0.0`、`::`）、
  回环（`127.0.0.0/8`、`::1`）——都算「这个问题没被回答」，回退枚举全部接口地址，只记 Debug。

两者合起来才是这次要的那个性质：**稳态判据不再被另一张网卡误导，而切换那一秒仍然照常登录**。
宽限无状态（不看上一轮、不设窗口），因此没有新的长期状态可以出错。

**四份补丁与顺序**（基准 `156c16a`，**真 clone**，不是 `git archive`：`-X …Commit=` 取 HEAD，
`git archive` 造的树会让 `verify` 的重打包比对假红，见 §8.6）：

| # | 补丁 | 面 | 触及路径 | md5 | 内容 |
| --- | --- | --- | --- | --- | --- |
| 1 | `cv02-narrow` | service | 2 个：`campus.go`（+70/−50）、`service_test.go`（+161/−52） | `0c45addc…` | 收窄：问到源地址就只以它为准 |
| 2 | `cv02-grace` | service | 2 个：`campus.go`（+60/−9）、`service_test.go`（+134/−0） | `b0f6fac6…` | 宽限（方案 A）：`unsettledSourceKind` 三类算「问不到」 |
| 3 | `version-bump` | app / 文档 | 5 个：`payload.go`、`CHANGELOG.md`、`CHANGELOG.zh-CN.md`、`docs/DEPLOYMENT.md`、`docs/DEPLOYMENT.zh-CN.md`（+51/−35） | `e73eb01e…` | 版本升到 `1.3.0-beta.1` |
| 4 | `version-bump-assets` | packaging / winres | 4 个：`packaging/openwrt/Makefile`（+1/−1）、三个 `winres/rsrc_windows_*.syso` | `95e993b8…` | 另两份版本拷贝（OpenWrt `PKG_VERSION`、Windows 资源） |

按 `cv02-narrow → cv02-grace → version-bump → version-bump-assets` 的顺序**先逐份 `git apply --check` 再 apply，4/4
零冲突**，合计 **11 个文件、+473/−143**，且组合树与远端已落地的同一个改动（`d5c6a81`，`git diff d5c6a81` **为空**）逐字节相同——两份独立产物互为交叉校验。

三条实测出来的顺序约束，写在这里免得下一个人拆错：

- **`cv02-grace` 不能单贴 `156c16a`**：它的基线是 `156c16a + cv02-narrow`（`--check` 在裸基线上红在
  `campus.go:221`、`service_test.go:2962`），因为窄化那一支正是它要包起来的上下文。
- **`version-bump` 与 `version-bump-assets` 必须同进**：`tools/build`
  的两条一致性测试（`TestTheOpenWrtPackageNamesTheSameVersion`、`TestTheWindowsResourcesCarryTheVersionOfTheSources`）
  把三份版本拷贝钉在一起，只贴前一份时 `go test ./tools/build` 红这两条——版本号不是「一个文件的常量」。
- **`version-bump` 与两份 CV-02 补丁零路径重叠**：可以拆成两个提交、两条历史，互不依赖。

**切换窗口实测**（自己写的量尺 `/var/tmp/window-test/zz_verify_window_test.go`，不重用实现方的测试：
在可控的 `outboundAddress` 缝上逐种源地址问一次判据，再实际跑一轮 `tick()`）：

| 路由给的源地址 | 枚举到的本机地址（网段 `10.9.0.0/16`） | InRange | Routed | SourceInRange | Matched |
| --- | --- | --- | --- | --- | --- |
| `169.254.13.7`（链路本地） | `10.9.2.7`、`172.20.10.4` | true | false | false | `10.9.0.0/16` |
| `0.0.0.0`（未指定） | 同上 | true | false | false | `10.9.0.0/16` |
| `127.0.0.1`（回环） | 同上 | true | false | false | `10.9.0.0/16` |
| 问不到（Dial 失败） | 同上 | true | false | false | `10.9.0.0/16` |
| `10.9.2.7`（真实，在网段内） | `172.20.10.4` | true | true | true | `10.9.0.0/16` |
| `172.20.10.4`（真实，网段外） | `10.9.2.7` | **false** | true | false | `<nil>` |
| `172.20.10.4` | `203.0.113.9` | false | true | false | `<nil>` |

`Routed=false` 是「回退枚举」的机器可读标记，`Routed=true && SourceInRange=false` 是收窄本身。同一份量尺
走真实一轮（`campusCIDRs=127.0.0.0/8`，枚举里有一条 `127.0.0.5`）：

| 路由给的源地址 | 一轮之后 | `online_list` | 登录提交 |
| --- | --- | --- | --- |
| `169.254.13.7` / `0.0.0.0` / `127.0.0.1` / 问不到 | `Online`（signed in …） | 2 | **1** |
| `172.20.10.4`（真实，网段外） | `Off campus` | 0 | 0 |

即：三种「内核还没定」的源地址与「问不到」等价，切换那一秒**不停登录**；而问到真实地址却不在网段时，
收窄生效、一轮不发请求。

**门禁与 `-race`**（组合树 `/var/tmp/verify-cv02`，`TMPDIR=/var/tmp/sda-gate`，`GOPROXY=https://goproxy.cn`）：

- **带 tag 的树**：`go run ./tools/build test` 走完格式 → 16 次 vet → 19 次 cross build → linux/386 `internal/platform` → 全仓
  `-race`，**只红一条**：`--- FAIL: TestTheSourcesCarryTheVersionOfTheLatestTag`（`version_test.go:51: the sources carry version "1.3.0-beta.1", the latest tag names "1.3.0-alpha.2"`）。

  这是**环境约束，不是回归**：树的**可达** tag 仍是 `v1.3.0-alpha.2`（`v1.3.0-beta.1` 这个 tag 名此时已被另一条提交占用）。
- **`git clone --no-tags` 的同一棵树**：`go run ./tools/build test` ⇒ **`== test done`、exit 0**，`-race -count=1 ./...` **14
  个包全 ok**（`internal/platform` 32.040 s、`internal/service` 16.669 s、386 的 `internal/platform` 31.018 s）。
- **一次假红与它的定性**：第一遍门禁红在 linux/386 的 `TestLinuxNetworkChangesCostsNothingWhileTheNetworkIsQuiet`（`an idle subscription spent 12.904499ms of processor time in 30s`，上限 10 ms）。

  **不是回归**：并发跑同一包的单测连跑 2 次都绿，同一棵树在 `--no-tags` 门禁里也绿，且该断言守的是 PF-6 的空闲开销、
  与本次改动零路径重叠——这是**共享机器负载**顶破 5 倍噪声余量的一次抖动。下一位遇到它，先看机器上还有谁在跑。

**变异 4 条，4 条全红**（每条都按写前 `cp` 快照、跑完 `cp` 还原，**不用** `git checkout`；还原后
`campus.go` `09c8adfa…`、`service_test.go` `ed55c4dc…`、`payload.go` `27ec11b9…` 与快照逐一相同）：

| # | 变异 | 被抓住的断言 | 红的样子 |
| --- | --- | --- | --- |
| ① | `addressesInRanges`：源地址不在网段时**再查一遍枚举**（收窄回退成宽松） | `TestTheAddressHalfIsPinnedToTheRouteToThePortal`（a second card inside a range does not keep …）、`TestALocalOrUnspecifiedSourceAddressIsTreatedAsNoRouteAtAll`（a real address that is not in a range is still away）、`TestTheCampusGateLogSaysWhichNetworkTheAddressHalfFound`（route's address is outside … another inside） | `want a machine away from the campus network` 等 |
| ② | `addressInCampusRanges`：问不到路由直接 `return campusAddresses{Routed: true}`（不回退） | `TestARoundWithNoRouteToThePortalIsAnsweredByTheAddressesOfThisMachine`（an address inside a range keeps the round running）、`…IsPinnedToTheRouteToThePortal`（a route that cannot be found falls back to every address；and the fallback answers …）、日志那条 | 切换瞬间被误判离校、0 次登录 |
| ③ | `unsettledSourceKind` 恒返回 `""`（删掉宽限） | `TestARoundWithAnUnsettledSourceAddressFallsBackToTheAddressesOfThisMachine`（an address inside a range keeps …）、`TestALocalOrUnspecified…`（a source that says nothing about the route …）、日志那条 | 三种源地址都变成「问到」⇒ 判离校 |
| ④ | `payload.Version` 改回 `"1.3.0-alpha.2"` | `TestTheOpenWrtPackageNamesTheSameVersion`、`TestTheWindowsResourcesCarryTheVersionOfTheSources`（3 个 syso） | `names version "1.3.0-beta.1", the sources carry "1.3.0-alpha.2"`；`… does not carry the version the sources name` |

④ 顺带实测出一条**分辨力边界**，写下来免得下一位只跑一条测试：树里有 `v1.3.0-alpha.2` 的 tag 时，
改回 `alpha.2` 会让 `TestTheSourcesCarryTheVersionOfTheLatestTag` **变绿**（它只比「源码 vs 最新 tag」），
抓住这次回退的是钉住另外两份拷贝的那两条一致性测试——**版本号不能只靠 tag 测试守**。

**端到端重打（`packages → sign → verify`）**（同一 clone；`SDAUTOLOGIN_SIGNING_KEY` 取 `~/.config/sdautologin/signing.key`
的**内容**）：三步全 exit 0，`ok SHA256SUMS.sig checks out against SHA256SUMS, key 4328792c`、`15 package(s) checked, 0 left unchecked`、`ok 12 package(s) name the version they carry inside them`、`ok 17 file(s) came out byte for byte the same`。

**但产物里的版本串是 `1.3.0-alpha.2`**——15 个包与三个 Windows zip 全带 `alpha.2`。原因是 `version` 跟 **可达 tag** 走，而基准树的可达 tag 还是 `alpha.2`：

| 树 | 可达的最新 tag | `go run ./tools/build version` |
| --- | --- | --- |
| `156c16a` + 四份补丁（有 tag） | `v1.3.0-alpha.2` | `1.3.0-alpha.2`（deb `1.3.0~alpha.2`、rpm `1.3.0-0.1.alpha.2`、pacman `1.3.0alpha.2`） |
| 同一棵树，`git clone --no-tags` 副本 | 无 | `1.3.0-beta.1`（回退到 `payload.Version`） |
| `d5c6a81`（同一份内容）+ tag `v1.3.0-beta.1` | `v1.3.0-beta.1` | `1.3.0-beta.1` ✔ |

所以**发布顺序是硬约束**：`提交 → 在同一个提交建 v1.3.0-beta.1 → 门禁 → dist 重打重签`。先重打 dist、后建 tag，产物会带着
`alpha.2` 发出去而门禁全绿——这条不是缺陷，是顺序，但它的代价是「发错版本号」。建 tag 属落地步骤（`d5c6a81` 上已建，重打产物为 `1.3.0-beta.1`）。

**两条残留，都不是「没时间」而是「按判断留」**：

1. **用户可见那句离校话曾因收窄而字面不成立 —— 第四轮后续已修**。

   当时 `reason()` 写 `not on the campus network: no address of this machine is in the campus ranges (…)`，
   在「门户经另一张网卡出去、那张卡不在网段、而本机确实有一条地址在网段内」这个**正是 CV-02 描述**的场景里是假的。

   现改为 `no address this machine would reach the portal from is in the campus ranges` —— 主语是「去往门户所用的地址」，
   不是「本机」；`would` 让「问不到路由而回退枚举」的第三种情形也为真。

   同步面：`internal/service/campus.go` 的 `routeOutOfRanges`、`internal/app/situation.go` 的 `wordNotInRanges`、
   `internal/i18n` 的 `sit.offCampusNotInRanges` 与 `.hint`（中英四条）、以及 `internal/tray` 两个测试固件。三情形各有子测试，
   其中「另一条卡在网段内」那条同时断言旧句为假、新句为真，防止测试空转。
2. **宽限不覆盖「切换中途内核给的是一个真实但非校园的地址」**（热点 / VPN 抢默认路由的那几秒）：那仍判
   离开。要盖住它需要方案 B（接口类型、路由度量或短暂状态机），本轮选的是无状态的方案 A。

**总数自检**（按 §3.1 逐行数）：表仍是 **53 条**（CV 10 + PF 9 + ST 6 + SE 5 + UX 23），本轮只有 CV-02 换类，所以 **47 已修
/ 0 部分 / 3 未修 / 1 通过 / 2 信息 = 53**。

开工前预设的「未修 4」不成立：53 条里没有第二条能从别的类退到「未修」（`47+0+4+1+2 = 54 ≠ 53`）。两条残留（措辞、
宽限不覆盖真实但非校园的地址）写进 CV-02 那一行与本节的「两条残留」，**不另立第 54 条**——它们是同一机制在同一行里的边界，
不是新发现。若后续要单列成条目，公式随之变成 `54 = 47 / 0 / 4 / 1 / 2`。

**提交拆分建议（4 份补丁 → 4 个提交）**：

| # | 提交 | 内容 | 单独构建 |
| --- | --- | --- | --- |
| C1 | `service: the address half is the route to the portal, and a route not yet settled is asked again` | `cv02-narrow` + `cv02-grace`（2 个路径） | ⚠️ 两份必须同进：只贴 `cv02-narrow` 时「切换那一秒」的行为缺宽限（能编译、能过测试，但那不是要交付的语义） |
| C2 | `release: name this one 1.3.0-beta.1` | `version-bump` + `version-bump-assets`（9 个路径） | ⚠️ 两份必须同进（三份版本拷贝被 `tools/build` 钉住）；单独构建绿，单独过测试红 |
| C3 | `docs: CV-02 narrowed, and what the narrowing costs` | 本文件 | ✅ 纯文档 |
| — | 落地顺序 | 提交 → 同一提交建 `v1.3.0-beta.1` → 门禁 → dist | 有 tag 的树上 `go test ./...` 要求源码版本 == 最新 tag（见上表） |

C1 与 C2 零路径重叠，先后均可；C2 之后必须紧跟建 tag，否则门禁的红是**预期的**（见上）。

### 8.10 A 条收口、B 条复核不成立、`1.3.0-beta.2` 落地（2026-11-02）

**A `Retry-After`（`932ed9c`）**：`get()` 交出响应头（`reply{code, body, retryAfter}`），`nextBackoff` 取
`max(原退避, min(retryAfter, max(maxBackoff, 间隔)))`，只对门户自身故障的四条路径生效。

`503 + Retry-After: 120` 由 1.12 s 变 `2m0s`；`3600` 被 `maxBackoff` 按在 `5m0s`。

**变异 4 条、4 条红，写前 `cp` 快照、跑完 `cp` 还原**：删 `max(…)` 取大（`TestAPortalThatAsksForTwoMinutesIsWaitedOut` 与
`TestARetryAfterPastTheCeilingIsCapped` 同红，5.09 s / 5.60 s）、
畸形值当有效（`TestARetryAfterThatCannotBeReadChangesNothing` 与 `TestAReplyWithoutAUsableRetryAfterAsksForNothing`）、
删调度侧 `min`（封顶失效，`1h0m0s`）、删解析侧 `maxRetryAfter`（`parseRetryAfter("31536001")` 变 `8760h0m1s`）。

**日志锚点不能单独当证据**：删掉取大之后 `the portal asked for 2m0s before the next request` 仍逐字出现，只有尾句由
`so the next check is in 2m0s` 变 `in 5s` —— 引用日志行要么连尾句一起引，要么按整行匹配。

**B「版本号是否已被签名保护」：复核后不成立，未改一行代码**。绑定载体是被签 `SHA256SUMS` 里的**文件名**（名字由
`releaseVersion.nameVersion` 按本次版本拼出，签名覆盖整份清单），读者侧 `Check.Latest` 与「装哪个文件」都取自已签文件名，未签 tag 只作一致性闸门。

真产物 + 真公钥（`4328792c`）下四种伪造（标签自称 `v9.9.9`、清单改名不重签、换二进制保签名、自制品自称更高版本）全部被拒；
发布侧两条 dist 变异（改清单里一个版本字节、换 zip 保签名）分别被验签与摘要拦下。证据 `/var/tmp/patches/b2-version-audit.md`。

残留只剩「运行中副本自报的 `BuildVersion` 不可证明」，无放行能力（自伤式降级，不是放行漏洞）。⇒ **下一轮不要重开此条**，`01-FIXES` 第 4 条已按此改写。

**版本与 dist**：`0c45aa6`（`payload.Version`、CHANGELOG 中英、两份 DEPLOYMENT 各 15 处、openwrt Makefile、三个
`winres/*.syso`），tag `v1.3.0-beta.2` 打在 `0c45aa6` 上，本地 `v1.3.0-beta.1` 已删——同一提交挂两个 tag 时
`git describe --tags --abbrev=0` 会选 beta.1，包名与 `-X` 注入的版本静默退回。

重打：清 `dist/packages/*beta.1*` → `packages` → `sign`（key `4328792c`）→ `verify` =
`15 package(s) checked, 0 left unchecked`、`12 package(s) name the version they carry inside them (1.3.0~beta.2-1, 1.3.0-0.1.beta.2, 1.3.0beta.2-1)`、`ok 17 file(s) came out byte for byte the same`。

内嵌版本另由二进制自证：`dist/SDAutoLogin-linux-amd64 version` = `1.3.0-beta.2+0c45aa6`；Windows 包内 exe 的 buildinfo 是
`mod sdautologin v1.3.0-beta.2`（不是伪版本）。

**重打的三个坑（复验必踩）**：① `packages` **不**重建带托盘的 Linux 根目录二进制（它只建 `-notray` 变体；Windows
那几个它建），`dist/` 根下 6 个带托盘 Linux 二进制会留在上一批——本次实测残留 `SDAutoLogin 1.3.0-beta.1+2d1768b`，
必须再跑一次 `go run ./tools/build all`；② 旧包在场时 `verify` 的原文是 `… is a rpm at version 1.3.0-0.1.beta.1 and … is one at version 1.3.0-0.1.beta.2, both for x86_64: a release carries one package per format and architecture`（不是摘要错，
别顺着摘要方向查）；③ buildinfo 的模块版本跟着 tag 走，tag 不在 HEAD
时重打会记成伪版本（`v1.3.0-beta.1.0.20261102015243-2d1768b`），`verify` 的逐字节比对就会假红。

**落地顺序**：提交 → **同一提交**建 `v1.3.0-beta.2` → 门禁 → `all` + 清包 → `packages → sign → verify`，
同一环境一次做完，中间不 commit、不移 tag。

### 8.11 收尾终验（2026-11-02）：Authenticode 钩子 + 打包可复现性定论、两补丁组合、3 个变异、dist 两轮重打

**两份交付的组合**（真 `git clone` 后 `git checkout d4435f5`，HEAD = `d4435f5`）：

| # | 补丁 | 基准 | 面 | md5 |
| --- | --- | --- | --- | --- |
| 1 | `cooldown-authenticode.patch` | `d4435f5` | `tools/build/codesign.go`（新）+ `codesign_test.go`（新）+ `main.go`（注册）+ `pack_win.go`（`windowsBuildSet`/`archiveName`）+ README / DEPLOYMENT 中英 | `d3759d25c1b193c5ac28cbff4174a16e` |
| 2 | `repro-buildvcs.patch` | `d4435f5` | `tools/build/main.go` 的 `buildFor`，1 行（`-buildvcs=false`） | `f2a5d4c1b021395ec301f5121be7c60c` |

按 `1 → 2` 顺序 `git apply --check` 两份全过、无冲突（第 2 份 hunk 偏移 1 行，落在 `packages` 注册之后）。

组合后 `go run ./tools/build test`（gofmt → 本机 vet → 15 目标 vet → 15 目标 build → outsideTheMatrix → linux/386 测试 →
`go test -race -count=1 ./...`）**EXIT 0**。

**无证书路径**：没有任何 `SDAUTOLOGIN_SIGNING_CERT*` 的树上 `go run ./tools/build codesign` =
`codesign skipped: no certificate configured` + 一行提示 + **exit 0**。

`codesign` 不在 `all`（`taskAll` 只 build）、也不在 `packages` 的五个格式里，所以 `all` / `packages` / `sign` / `verify`
的行为与打补丁前一致；`go run ./tools/build test` 的 15 目标矩阵也不经过它。

**三个变异，三个红**（写前 `cp` 快照，跑完按 sha256 校验还原成 `OK`）：

| # | 变异 | 红在哪 |
| --- | --- | --- |
| ① | 删掉「无证书就跳过」分支，改成 `return fmt.Errorf("no certificate configured")` | `TestCodesignIsQuietWithoutACertificate`：`a build with no certificate configured failed: no certificate configured` |
| ② | `printable()` 把 `/p` 的值从 `***` 换成真口令 | `TestThePasswordOfTheCertificateIsNotPrinted` 同时红两处：口令逐字出现在日志里、`/p ***` 断言不成立（日志把 `correct-horse-battery-staple-4f9a` 原样打印出来） |
| ③ | 去掉固定 mtime（Windows 压缩包头 `Modified: pkgEpoch` → `time.Now()`） | `TestTheGoldenLayoutOfAWindowsArchive`：三行 mtime 由 `1577836800` 变 `1793597470`。这是**既有**的 golden 断言；`codesign` 的重打包复用同一个 `windowsZip`，因此继承同一条确定性保证 |

**③ 的另一半——确定性变量是 Git 状态，不是 mtime**：同一个「干净树打 → 弄脏 → `verify`」场景，`-buildvcs=false`
在不在结论相反：去掉它 → `verify failed: sdautologin_1.3.0~beta.2-1_i386.deb came out different the second time`（报哪个文件随机）；带上它 → `ok 17 file(s) came out byte for byte the same` 且 `dist/` 36 个文件跨树状态逐字节没变。

buildinfo 直接自证：无 flag 是 `mod sdautologin v1.3.0-beta.2.0.20261102053331-615e64b3c012+dirty` + `build vcs=git` +
`vcs.modified=true`；有 flag 只剩 `mod sdautologin (devel)`。⇒ 定论见 **§8.6 第三条**，最小修法就是这 1 行。

**dist 两轮重打**（顺序 `all → packages → sign → verify`，清 `dist/packages/*beta.2*` 之后；`packages` 不重建带托盘的 Linux
二进制，只跑它会留下上一版）：第一轮 `15 package(s) checked, 0 left unchecked`、`ok 17 file(s) came out byte for byte the same`，第二轮同样全绿，且**两轮之间 `dist/` 36 个文件 sha256 全同（幂等）**。

同一顺序在**主仓**也跑了两轮（也是 36 个产物文件、两轮全同），主仓 `dist/` 因此与 `d4435f5`
一致（`dist/SDAutoLogin-linux-amd64 version` = `1.3.0-beta.2+d4435f5`）。

`verify` 排在 `sign` 之后在这里是安全的：重打得到字节相同的 `SHA256SUMS`，`writeChecksums` 只在清单字节变化时才删签名。

**配了证书时必须反过来**（`verify → codesign → sign`）：`verify` 的重打会重建 exe、打掉 Authenticode 签名，这正是 `codesign`
不并进 `packages`/`all` 的原因。

⚠️ 主仓 `dist/` 是在**没有** `-buildvcs=false` 的树上重打的：树的 Git 状态再动一次（提交、改被跟踪文件）它就又旧了，`verify`
会先报一次假红——所以第 1 份补丁应该先落地，落地之后 `dist/` 才真正与树状态解耦。

**提交拆分建议**（本轮未 commit、未建 tag）：

| # | 提交 | 面 | 文件 |
| --- | --- | --- | --- |
| 1 | `build: stop stamping VCS state into the release binaries` | 确定性（1 行） | `tools/build/main.go`（`buildFor`） |
| 2 | `build: sign the Windows binaries when a certificate is configured` | 代码 + 测试 | `tools/build/codesign.go`、`tools/build/codesign_test.go`、`tools/build/main.go`（`tasks`/`taskOrder` 注册）、`tools/build/pack_win.go` |
| 3 | `docs: write down how the Windows binaries are signed, and in which order` | 文档 | `README.md`、`docs/DEPLOYMENT.md`、`docs/DEPLOYMENT.zh-CN.md` |
| 4 | `docs: record the reproducibility verdict` | 文档 | `docs/audit/07-COVERAGE-PASS.md`（§8.6 第三条 + 本节） |

1 与 2 的 `tools/build/main.go` 改动落在不同 hunk（`taskOrder`/`tasks` 与 `buildFor`），可各自单独提交：
两份补丁**各自单独**贴在 `d4435f5` 上跑 `go run ./tools/build test` 也都是 EXIT 0（三个 worktree 实测：只有 1 / 只有 2 / 1+2）。

## 9. 附录

### A. 剔除、更正、降级的候选

**A.1 CV-09 的 ① 撤回（作者自撤，本轮采纳）**「睡眠数小时唤醒后等待立即到期」是错的：Go 在 Linux 上按 `CLOCK_MONOTONIC` 计
deadline，该时钟**不含** suspend 时间（含它的是 `CLOCK_BOOTTIME`）。作者的 SIGSTOP 探针只对应「进程停摆」，不是系统挂起。

正确结论是 ST-5（挂起后首轮迟至「剩余等待」）。**处理**：CV-09 只保留 ②（计时器不受墙上时钟影响）与
③（`CheckedAt`/`OnlineSince` 会失真），级别 S4。

**A.2 PF-9 的一处引用更正** PF-9 写「与仓库文档里的『约 82 秒』同一档」。在 `521e8d8` 上
`grep -rn "82" --include=*.md`（README / CHANGELOG / docs，含 `docs/audit/`）**没有**任何「约 82 秒」的门禁耗时声称。

**处理**：删掉该对比；PF-9 的测量本身（热 15.7–17.7 s、冷 73.15 s、CPU 238%）保留，级别 S4（信息）。

**A.3 PF-5 降级**「未 normalize 的 Config ⇒ 上限塌成间隔」在产品路径上不可达：`LoadConfig → normalize` 会补 600 s，
`--off-campus-interval` 也走同一条路；`NewService` 的调用点都拿的是加载后的配置。**处理**：级别降为 S4
信息项（仍留在总表里，但不进 §7 的用户损失排序），保留「加一条 Debug」的建议。

**A.4 SE-4 保持信息项** 作者自己就把结论限定为「不是新增能力类别」。本轮复核同意：预检的目标、`probeUrls` 的目标、
凭据的目标都只由 `config.json` 决定，能写配置的人本来就能拿走口令。**处理**：不进前 5，建议只做「配了网段而门户 host 不在网段内时 WARN」与文档写明信任锚。

**A.5 CV-03 与 UX-14 的关系** 两条不是重复：CV-03 是「地址集合与路由无关」（多网卡/VPN 的误判方向），UX-14
是「过宽网段让闸门永不判离开」（配置陷阱方向）。合根到 R-4，但保留两条编号，因为修法不同（前者要路由/源地址，后者只要警告）。

**A.6 未能复现的项：无** S1 五面都是 0；S2 五条全部复现（§2.3）。S3/S4 中本轮动手试过的 7 组（UX-14、SE-1、SE-3、SE-2、
UX-07、UX-13/ST-2、UX-06）全部按报告描述复现。**没有一条被剔除为「不成立」。**

### B. 复现命令与输出（本轮）

环境：`/var/tmp/verify07`（`git archive 521e8d8`），`TMPDIR=/var/tmp/s07`，
`XDG_RUNTIME_DIR=/var/tmp/s07/rt`（本机单实例锁被其他会话占用）。

**B.1 UX-03 / UX-04（`status` 分不开三种情形；健康检查就是 `status`）**

```sh
$ ./sda status --home home-away --json       # 门户 127.0.0.1:1（离开）
{"portal":"http://127.0.0.1:1/","state":"unreachable","reachable":false,"known":false,
 "online":false,"clientIp":"","account":"","onlineSince":"",
 "detail":"portal unreachable at http://127.0.0.1:1/: …connect: connection refused"}
EXIT=1

$ ./sda status --home home-unconf --json     # 无 config.json（未配置，默认 10.9.1.3）
{"portal":"http://10.9.1.3/","state":"unreachable","reachable":false,"known":false,
 "online":false,"clientIp":"","account":"","onlineSince":"",
 "detail":"portal unreachable at http://10.9.1.3/: …context deadline exceeded"}
EXIT=1

$ grep -n HEALTHCHECK -A 3 Dockerfile
73:HEALTHCHECK --interval=60s --timeout=15s --start-period=10s --retries=3 \
74-     CMD ["/usr/local/bin/SDAutoLogin", "--home=/data", "status"]
```

字段集合里没有 `offCampus`、`configured`、`degraded`——三种情形是同一份答案。

**B.2 UX-02 + UX-01（同一屏的两句话）**

```sh
$ python3 -m http.server 18080 --bind 127.0.0.1 &
$ ./sda run --home home-p2 --account=u1:p1 --save --settings=127.0.0.1:18767 \
    --portal=http://127.0.0.1:18080/ --eportal=http://127.0.0.1:18080/eportal/ \
    --campus-cidr=203.0.113.0/24 --interval=5 --timeout=2 --language=zh --no-log
[DEBUG] campus gate: portal answered=true (<nil>), ranges=["203.0.113.0/24"],
        addresses inside=false, on campus=false

$ curl -b cookies http://127.0.0.1:18767/api/status | jq '.status.state, .status.message'
"offCampus"
"not on the campus network: no address of this machine is in the campus ranges (203.0.113.0/24), checking again in 12s"

$ curl -b cookies http://127.0.0.1:18767/api/bootstrap | jq '.lang, .i18n["state.offCampus"]'
"zh"
"无法连到门户（可能不在校园网）"
```

门户**答了**（`portal answered=true`），状态词却说「无法连到门户」——UX-02；同一个 `lang=zh`
的页面里 message 是英文——UX-01。

**B.3 CV-06（事件驱动一轮一个）**

```go
// /var/tmp/verify07/internal/service/zz_probe07_test.go（跑完即删）
svc.networkEvents = func(context.Context) (<-chan struct{}, func()) { return events, func() {} }
cfg.CheckIntervalSeconds, cfg.OffCampusCheckSeconds = 600, 600   // 门户页拒连 ⇒ away
// … svc.Start(); 等一轮；再送 10 个事件，每个间隔 40 ms …
```
```
PROBE07 state after the first round=Off campus; configured wait=600s;
         checks 1 -> 11 after 10 events (10 rounds added); online_list=0 logins=0
```

真机（同一台 WSL，宿主在增删接口）45 s：

```
$ timeout -s TERM 45 ./sda run --home home-ev     # interval 60 s, offCampusCheck 600 s
checks: 18   event-driven: 17   （每轮消息都写 checking again in 11m32s）
```

**B.4 S3 抽验（一并发现在同一批命令里）**

```sh
# UX-14 / CV-02 / SE-1：127.0.0.0/8 命中 lo ⇒ 判成「门户故障」而不是「离开」
$ ./sda run --home home-lo --campus-cidr=127.0.0.0/8
[DEBUG] campus gate: address 127.0.0.1 is inside 127.0.0.0/8
[DEBUG] campus gate: portal answered=false (…connection refused), ranges=["127.0.0.0/8"],
        addresses inside=true, on campus=false
[INFO]  status: Error: portal unreachable at http://127.0.0.1:1/: …

# SE-2：门户 URL 带 userinfo 时，口令进日志而 error 是掩码的
$ ./sda run --home home-sec --portal='http://probeuser:probeSECRETpw@127.0.0.1:1/portal' …
$ grep -c probeSECRETpw run-sec.log
7
[DEBUG] portal pre-check: http://probeuser:probeSECRETpw@127.0.0.1:1/portal did not answer …:
        Get "http://probeuser:***@127.0.0.1:1/portal": … connection refused

# UX-07 / PF-4：配置 600 s，实测最长 729 s（12m9s）
$ grep -o "checking again in [0-9hms]*" run-ev.log | … | sort by seconds
n=54 max=729s min=61s

# UX-13 / ST-2：日志把「不在校园网」说两遍
[INFO] this machine is not on the campus network: not on the campus network: the portal at
       http://127.0.0.1:1/ did not answer (…); the next cheap check is in 5s

# UX-06：手改的数字被静默改写
$ ./sda config --show --home home-bad      # 文件里 offCampusCheckSeconds=1, preferredMoveLimit=-1
… offCampusCheck=5s preferredMoveLimit=3 campusCIDRs="nope" …
[WARN] the configuration was repaired in memory …: campusCIDRs[0]="nope" is not an address range …
       （两个数字一字未提）
```

### C. 本轮验收命令与输出

```sh
$ cd <repo> && git status --porcelain
?? .agent-teams/
?? docs/audit/07-COVERAGE-PASS.md          # 本轮唯一写入

$ git diff --stat                                # 空：没有改任何被跟踪文件

# 总表 53 行，与五面的发现数之和一致（只数 §3.1 那一节）
$ awk '/^### 3\.1 发现/,/^### 3\.2/' docs/audit/07-COVERAGE-PASS.md \
    | grep -cE '^\| (CV|PF|ST|SE|UX)-[0-9]+ \|'
53

# 五面 59 个编号（53 条发现 + 6 条通过）一个不缺
$ for id in $(printf 'CV-%02d ' 1 2 3 4 5 6 7 8 9 10) $(printf 'PF-%d ' 1 2 3 4 5 6 7 8 9) \
             $(printf 'ST-%d ' 1 2 3 4 5 6 7 8 9 10 11 12) $(printf 'SE-%d ' 1 2 3 4 5) \
             $(printf 'UX-%02d ' 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23); do
      grep -q "| $id |" docs/audit/07-COVERAGE-PASS.md || echo "MISSING $id"; done
（无输出）
```

复现用的探针（`zz_probe07_test.go`）写在 `/var/tmp/verify07` 里，跑完即删，**不进仓库**。

### D. 与前六轮（01–06）的对照

**D.1 归类统计**

| 关系 | 条数 | 说明 |
| --- | --- | --- |
| **新发现** | 51 | `docs/audit/01–06` 里搜不到对应编号或等价描述；其中 5 条（CV-01、CV-05、UX-03、UX-04、SE-4）是「新功能撞上既有约定」，修法可以只改文档 + 一个新出口 |
| **已知（前轮登记、仍未修）** | 1 | UX-22（06 §11.3 的 ACL `unknown`）；它是 53 条里唯一一条前轮记录过的 |
| **已修仍存在** | 1 | UX-09 的退出码子项，见 D.2 |
| **（级别调整，仍属上表 51 条）** | 3 | CV-09①（撤回）、PF-5（降级为信息）、SE-4（保持信息项）——改的是级别，不是关系 |
| **信息项（不改代码也不改文档也算完成）** | 4 | PF-3、PF-8、PF-9、SE-4 |

**D.2 唯一的「已修仍存在」（附 git 证据）**

UX-09 的子句「`login` 的 4/5/6 不在 help 的退出码表里」：

```sh
$ sed -n '/^Exit codes:/,/^$/p' cmd/SDAutoLogin/cli.go     # 只列 0、1、2、3
$ grep -n "loginAlreadyRunning" cmd/SDAutoLogin/cli.go      # 6 存在，且被返回
$ git log --oneline -S "loginAlreadyRunning" -- cmd/SDAutoLogin/cli.go
92154b6 Read a boolean option for what it says, and keep a secret off the disk
$ git log --format='%h %ad %s' --date=short -1 92154b6
92154b6 2026-10-14 Read a boolean option for what it says, and keep a secret off the disk
$ git log --oneline -S "Exit codes" -- cmd/SDAutoLogin/cli.go
3b152f7 Fix the leaks, the race, and the reports that were not true
$ git merge-base --is-ancestor 3b152f7 92154b6 && echo yes
yes
```

即：第一轮（`01-FIXES` #7「退出码区分」）在 `92154b6` 引入了 4/5/6，而 `help` 的 `Exit codes:` 段是更早的 `3b152f7` 写的、
**之后从未更新**。这是本轮唯一一条「某轮声称修过、但只修了实现没修文档」的遗留。

**D.3 与 06 的开放清单对账**

06 §10.5 的「未修 3 + 部分 5」在本轮全部复核：P-5（`Retry-After`）仍开放、F-14/F-15 仍开放、D-13 的代码侧仍开放（§6 表）、D-08/D-09/D-16 属发布动作未动。

本轮**没有**把其中任何一条误记为已修，也没有重复报告——除 CV-01/UX-04 落在 F-14 的同一文件相邻行（健康检查 vs digest），
这一点在 D.1 里按「新发现（撞既有约定）」计。

**D.4 上一轮（06）与本轮的方法差异**

06 是「六个面 + 一个第七人独立复现」，49 条；本轮是「五个面 + 一个汇总终裁」，53 条。两次的共同点：每一面都自带复现命令、都在副本里做、主仓只读。

差别有两点值得记下：(a) 本轮两面是自审，因此把「独立复现」的预算集中用在 S1/S2 上（5/5 复现）；(b)
本轮第一次出现「产品自己的两个部件互相矛盾」这一类（Dockerfile vs 闸门），下一轮的面划分应该显式包含「交付物 × 运行时行为」。

---

## 10. 本轮没覆盖到的

这里是下一轮可以直接接手的入口：

1. **没有 Windows / macOS 真机**。`NotifyIpInterfaceChange`（Windows）与 `PF_ROUTE`（darwin）只做了读码；本轮的 watcher
   生命周期、事件投递、Stop 退净全部是 linux netlink 的结论。

   三平台在「订阅失败退化为周期源」这一点上共享代码，行为面被 PF-2 覆盖，但**平台特有的失败模式**（macOS 非 root 的 EPERM、
   Windows 的 `CancelMibChangeNotify2` 竞态）没有实测。
2. **没有真实校园网门户（Dr.COM）**。全部证据基于本机 `httptest` 桩与 `python3 -m http.server`；真门户的 `ret_code`、重定向、
   「门户可从校外访问」这一现实分布没有验证——而 R-4 与 CV-04 的严重性取决于这个分布。
3. **没有长跑实测机**。8 小时真实挂起、连续数周运行、真实 MIPS 路由器上的 CPU 与功耗，全部是
   读码 + 进程冻结代理 + 外推。PF-7 的「约 25 小时保留」是每轮字节数 × 频率算出来的。
4. **没有容器运行时**。UX-04 的 `unhealthy` 由 `Dockerfile` 语义 + `status` 退出码推出，
   没有真的 `docker inspect` 一次（本机无 Docker 守护进程）。
5. **没有多网卡 / 热点 / VPN 的真实拓扑**（需要 root 改路由）：CV-03 是读码 + 用 `127.0.0.0/8`
   构造的最小同构，不是真实场景。
6. **没有浏览器渲染**：页面结论来自 HTTP 响应、DOM 元素、i18n 表与脚本断言，没有截图，
   没验 CSP、可访问性、窄屏布局。
7. **托盘没有桌面会话**：菜单项与 tooltip 的结论是读码 + `go test ./internal/tray`。
8. **未审的面**（沿用 06 的边界）：Dr.COM 协议本身、更新链签名实现、Windows 托盘的 Win32 调用、
   vendor 与供应链。
9. **时间盒与交叉复核的边界**：五面单日并行，每面一位审查者。本轮只对 5 条 S2 与 6 条 S3 做了独立复现；其余 S3/S4
   采信审查者的证据，**没有二次复现**。两面是自审（稳定性、安全），已在 §1.1 披露。

### 8.12 `1.3.0-rc.1`：C-1 的可行动提示、模板化的版本升、dist 两轮（2026-11-02）

发布点 `7b6bac3`，tag `v1.3.0-rc.1`；两个提交：`2a96f3d`（`internal/app` 的 https 提示）、`7b6bac3`（版本升，9 文件含三个 `winres/*.syso`）。

门禁 `== test done`；`all → packages → sign → verify` 在同一干净窗口跑两轮，`15 package(s) checked, 0 left unchecked`、`ok 17 file(s) came out byte for byte the same`；产物自报 `1.3.0-rc.1+7b6bac3`。

**C-1 的这次改动只做提示，不做协议切换**，六条边界写进了代码与测试：不自动切换、不改请求；`context.WithTimeout(2s)`
是唯一期限；只探同一主机；已配 https 时不探；**没有 `InsecureSkipVerify`**（可信根走包级 `httpsHintTrust` seam，另有一条源码扫描测试守）；失败零输出。

**一处设计教训值得留档**：初版把「决定探哪里」与「决定文案说哪些设置」分成两个函数、各读一遍配置，于是出现「页面已 https、
登录仍 http」这种最该提示的组合**静默不提示**，而文案函数明明会把 `eportalUrl` 列出来。

修法是合成单个 `httpsFindingFor(cfg)` 一次读出 `{target, stillHTTP, credentials}`，
并用表驱动断言「探针目标来自的那个设置必在输出列表里」——**建议与触发必须同源，不能各读一次配置**。

**版本升的模板（可复用）**：`version` 跟**可达 tag** 走，所以顺序是「提交 → 同一提交建 tag → 门禁 → 打 dist」；
打包前删掉旧版本的 tag（否则 `git describe` 可能挑错的那个），并清 `dist/packages/*<旧版本>*`；`winres/*.syso` 里是
**UTF-16LE** 字符串，核对要用 `strings -el`（普通 `grep` 会 0 命中）；syso 的重生成必须在 `--no-tags` 的 clone 里做。

**下一轮不要再重开的项**：§8.10 的 B（版本并入被签字节）与 §8.9 的 CV-02 收窄，均已定论。

---

*本报告只写这一份文件；主仓其余内容未改动。*
