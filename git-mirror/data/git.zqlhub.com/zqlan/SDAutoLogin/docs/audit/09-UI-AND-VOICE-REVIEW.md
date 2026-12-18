# 第三方视角审查：界面、文案与代码气质

> **时间点说明（事后补加）：** 本文所有数字都是 **2026-11-04 修复前**的快照，原样保留不改——它们记录的是
> 那时看到的东西，不是当前状态。其中两条已被本仓库随后的提交改掉：**A-1**（数值字段下面挂整段说明）
> 由 `57c64bf web: fold the long explanations behind a disclosure, and judge a field before saving` 改掉，
> 现在每字段一行提示 + 一个 `Why?` 折叠；**B-1**（注释密度与体例）由
> `e2d7e6d test: trim the comments that restate the code, and keep the constraints` 改掉
> （本文点名的那一处 `addressInCampusRanges` 从 45 行压到 **8 行**；同一文件现在的**最长**块是
> `campusGateOf` 的 21 行，属另一处、本轮没碰 —— 两个数字别混着读）。
> **B-3** 也已落地：`docs/audit/README.md` 就是它要的索引；下文「15 个文件 7589 行」同属当时的数。

审这份仓库的人不是我给自己打分：**先把程序跑起来当用户点**，再换开发者身份读代码与文档。
下面每条都带可复核的坐标（文件:行、日志行、或我实测的操作）。

## 我做了什么

- 用 `SDAutoLogin-linux-amd64-notray run --settings=127.0.0.1:8123 --home=/var/tmp/uidemo` 起了一个真实实例，
  用一次性 token 打开设置页，实际点了 General / Advanced、填过非法值、按过 Save。
- 量化了注释密度与最长连续注释块。
- 读了 `internal/i18n/i18n_web.go` 的双语表（页面文案的真源）。

## A. 界面（实测，非推断）

### A-1 数值字段下面挂着整段散文（中）
右侧 `Options` 栏宽约 370 px，而每个数值输入下面是一段 6–7 行的说明。实测「Check interval cap while judged off campus」
下面那段有 7 行，包含「一轮是一次对门户页面的廉价提问，不含登录、不读会话」这类解释性内容。

**这是界面里最强的「AI 味」**：该放「一句话提示 + 可展开的为什么」，却写成了正文。建议：每字段保留 ≤1 行提示，长解释折进
`Details` 或 tooltip；页面已经有一个 `Details (the program's own words)` 的折叠控件，样式可复用。

### A-2 首次没有账号时，连「界面语言」都改不了（高）
实测：在 Advanced 里把语言改掉再按 Save，服务端整份配置被拒，日志原文：

```
the settings page's configuration was refused: accounts=err.accountsRequired; checkIntervalSeconds=err.intervalTooLarge
```

也就是说**保存是全有或全无**。中文用户第一次打开时若点了首启弹窗的 `Not now`，他会停在一个英文页面上，
而唯一能改语言的开关跟着整份配置一起被拒。建议：把「界面语言」做成**立即生效且独立于整份配置**的字段
（它不影响运行行为），或在被拒时明确告诉他「语言已切换，其余字段待修正」。


> **补注（自查）：** 这一条我实测到的是「整份配置被拒」与「错误被逐项点名」，
> 没有单独做过「只改语言」的单变量保存。页面把整份配置一起提交，语言与检测间隔共用同一个 Save，
> 因此它走同一条校验路径；但把「不能改语言」当成实测结论会说过头，这里按实测边界记录。
### A-3 空状态盒子过大（低）
`No account yet, add one.` 一行字装在一个约 200 px 高的虚线框里，页面显得空。建议压缩到 64–80 px。

### A-4 首屏 7 个状态项里 6 个是破折号（低）
`Account in use –`、`Client IP –`、`Signed in as –`、`Session since –`、`Last auto login –`、`Internet –`。
建议：未知项先不渲染，或折叠成一行「尚无会话」，避免首屏全是「—」。

### A-5 非法输入只在 Save 之后才提示（低）
输入框没有长度限制，我塞进 14 位数字都收下了，错误在按 Save 后出现（红框 + 行内文字 + 服务端二次拒绝）。
行为是对的，但可以更早：失焦即校验，Save 前就把按钮置灰。

### A-6 版本串与「- Linux」（信息）
页头显示 `v1.3.0-rc.2+131da06 - Linux`。我这份是本地旧构建，不算缺陷；但 ` - Linux` 这种后缀
在中文语境里读起来像截断，建议写成 `Linux · v1.3.0-rc.2` 或加括号。

## B. 代码气质（量化）

### B-1 注释占比 24–29%，且是散文体（中）
```
internal/app       code=5327  comment=1589  ratio=0.30
internal/service   code=5338  comment=1781  ratio=0.33
internal/webui      code=444  comment= 180  ratio=0.41
internal/config    code=5407  comment=1631  ratio=0.30
```
Go 项目常见区间是 8–15%。更要紧的是**体例**：最长的一段是 `internal/service/campus.go:257` 起
**连续 45 行**注释，里面有三处写法：

- 把代码做过的事又讲一遍（"the answer is as narrow as the route when the route can be asked: the address it leaves from is inside a range - on the campus network"）；
- 自我评论（"That is a deliberate narrowing of what this half used to say, and it is the more precise sentence of the two"）；
- 同一个保证说三遍（路由问不到→枚举回退，在四段里各说一次）。

这类文字**读起来像设计讨论的记录，不像维护者写给下一个人看的约束**。建议：函数头压到 ≤8 行，
只留「为什么这么判、什么情况下退化」，把取舍过程搬到 `docs/`；代码里保留**可证伪的那一句**。

### B-2 同样的意思在多个文件里重复（中）
「文档写了但没人量过」这句话在 `docs/audit/07`、`08`、多个 commit message、以及若干代码注释里反复出现。
作为教训它值得写一次，写成口头禅就成了噪音。

### B-3 文档 15 个文件 7589 行，没有索引（中）
`docs/audit/` 下 00–08 加七份专题，**没有一个 README 告诉新来的人先读哪个、哪些还开着**。
建议加 `docs/audit/README.md`：每个文件一行，标「仍然有效 / 已被取代 / 仅历史」。

## C. 做得好的地方（不该在优化时被砍掉）

- **错误键与文案分离**：页面显示 `At least one account is required`，日志里是 `err.accountsRequired`，
  双语表在 `internal/i18n/i18n_web.go` 里成对排列，可审。
- **服务端二次校验**：页面拒了，服务端也拒（`config.json` 里的 `checkIntervalSeconds` 仍是 15）。
- **`Details (the program's own words)`**：把原始状态折叠起来，不用装饰性文案掩盖事实。
- **首启弹窗**先问「语言 / 账号 / 服务类型」，顺序是对的。

## 建议的处理顺序

1. **A-2**（语言改不了）—— 这是唯一一处会让中文用户在第一步就卡住的；
2. **B-3**（文档索引）—— 半小时的事，收益是下一个接手的人不用读 7589 行；
3. **A-1**（散文式提示）—— 界面里最强的 AI 味，改动集中在 `i18n_web.go` 与样式；
4. **B-1**（注释体例）—— 收益最大但最费工，建议**只改最长的 10 处**，不搞全仓重写；
5. **A-3/A-4/A-5** 属于打磨，可一起做。
