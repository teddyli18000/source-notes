# 部署指南

[English](DEPLOYMENT.md) | **简体中文**

部署用 `run` 模式：没有托盘也没有显示，一直检测，日志写到标准错误，收到 `SIGTERM`
就退出。没有账号时它拒绝启动，账号得提前写好：在命令行加 `--save`，或者让服务带
`--settings` 启动，再从设置页填。

一次发布包含的是同一个程序，只是不带托盘：每个发行版一个安装包、一个 Windows 压缩包、
包旁边的 `SHA256SUMS` 和 `SHA256SUMS.sig`、用
[Dockerfile](Dockerfile) 构建的容器镜像，以及在这几样旁边另放的两份自带窗口的构建：
`SDAutoLogin-app-linux-amd64` 与 `SDAutoLogin-app-windows-amd64.exe`，给一台没有浏览器
可以打开设置页的机器用（见[自带窗口的构建](#自带窗口的构建)）。

## 目录

- [自带窗口的构建](#自带窗口的构建)
- [命令行](#命令行)
- [校园网](#校园网)
- [日志](#日志)
- [交叉编译](#交叉编译)
- [安装包](#安装包)
- [Debian、Fedora、RHEL、openSUSE 与 Arch](#debianfedorarhelopensuse-与-arch)
- [Windows](#windows)
- [签名 Windows 二进制](#签名-windows-二进制)
- [systemd](#systemd)
- [容器](#容器)
- [OpenWrt](#openwrt)
- [`dist/` 里有什么，一次发布还需要什么](#dist-里有什么一次发布还需要什么)
- [已知限制：macOS 与 BSD 上的访问控制列表](#已知限制macos-与-bsd-上的访问控制列表)

## 自带窗口的构建

默认构建是纯 Go：没有 cgo，所以一台机器就能交叉编译本项目的每一个架构，包括三个
Windows 和给 OpenWrt 的 MIPS。这样的构建把设置页交给浏览器：装了 Chromium 系的浏览器
时开一个只有页面本身的窗口（`--app`），否则开一个标签页，并且会说明是哪一种。

用 `-tags webview` 构建的版本改用平台的 web view，于是根本不必装浏览器：Windows 上是
WebView2，macOS 上是 WKWebView，Linux 上是 WebKitGTK。代价是 cgo，也就是要为目标平台
准备一套 C 工具链；做出来的是两个构建任务，发布里放的就是它们的产物：

```sh
# Linux：本机平台的构建，写到 dist/SDAutoLogin-app-linux-amd64。模块通过
# vendor/PATCHES.md 那处本地补丁向 pkg-config 要 webkit2gtk-4.1，所以开发包是 4.1
# 的那几个；任务会先问一遍 pkg-config，缺哪个就点名这三个包。
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
go run ./tools/build app

# Windows，只有 amd64：cgo 需要 C++ 交叉编译器，而本项目没有 i686 与 arm64 的那两套，
# 所以这个 tag 做不出这两种构建。在 Linux 上交叉编译，写到
# dist/SDAutoLogin-app-windows-amd64.exe。
sudo apt install g++-mingw-w64-x86-64
go run ./tools/build app-windows
```

跑这两份产物的机器需要 web view 本身，而它不在文件里：

| | 运行时需要 | 没有时 |
|---|---|---|
| Linux | `libwebkit2gtk-4.1-0` 与 `libgtk-3-0`（Ubuntu 24.04 起叫 `libgtk-3-0t64`，提供同一个 `libgtk-3.so.0`），以及它们带进来的 `libjavascriptcoregtk-4.1-0`、`libsoup-3.0-0` | 起不来：动态链接器会说缺哪个库 |
| Windows | WebView2 运行时（Evergreen），Windows 11 与打过更新的 Windows 10 都自带 | 退回浏览器显示页面，日志里有那一行说明原因 |

这两个依赖没有任何包在声明，因为这两份文件都不是包：没有浏览器的那台机器，另外一半就是
上面那条 `sudo apt install`。[docs/APP-WINDOW.md](APP-WINDOW.md) 里是实测的体积、Linux 那份
的 `ldd`，以及这一轮为什么把它们作为裸文件发布而不是做成包。

`vendor/` 下有两处不是上游的文件——一行 pkg-config，和一行 mingw 头文件大小写不同的
`#include`——都写在 [vendor/PATCHES.md](../vendor/PATCHES.md)，连同 `go mod vendor` 会擦掉
什么。

窗口在自己的线程上绘制，因为 Windows 与 macOS 上主线程的消息循环已经被托盘占着。它加载
的是与浏览器那条路相同的回环地址，所以 token、cookie 与 `X-Auth-Token` 的规则一字不变：
换掉的是谁来绘制页面，不是谁可以读它。

## 命令行

控制台与设置页是同一份配置的两个入口：两者都写 `config.json`，也都能读回对方写的
值。设置页上的每一项都能在这里给出，所以没有浏览器、没有显示的机器不需要打开页面
就能配置完毕。唯一的例外是密码：它要用设置页或 `--set-password` 设置（另外两种形式
是 `--password` 与 `--password-file`，分别对应「这个密码属于哪一条」和「服务从一个
文件里读密码」）。

不加 `--save` 就什么都不落盘，所以同一条命令既能临时改一次，也能交给机器长期保存。
配置在读取时会把不能用的值换成默认值（不是只报一句），所以非法值在解析命令行时就被
拒绝，退出码为 2：否则脚本会以为自己写进去了，而下一次启动读到的是出厂默认值。

`--save` 只写文件：已经在跑的副本会一直用它启动时读到的那份配置，直到被重载
（`systemctl reload`，见[「改一台正在运行的服务的设置」](#改一台正在运行的服务的设置)）。

超范围数字两个入口都拒绝，而且都在写任何东西之前就拒绝。命令行在读取时直接拒绝：
`--interval=999999` 退出码 2，并说明区间——「`--interval` takes a number of seconds from 5
to 86400, and "999999" is not one」。设置页保存则按「这次保存没有发生」来回答：状态码 500，
消息键放在 `error`、字段路径放在 `errors`，后者正是把措辞显示在对应输入框旁的那一路。
两者剩下的差别只是拒绝的形状——一边是退出码，一边是状态码加字段——谁也不存下一个相近
的值。

仍会把数字放回区间的是读取这一步：手改进 `config.json` 的值在文件读进来时被替换，原值与
新值一起进日志，例如 `checkIntervalSeconds=999999 was replaced in memory with 86400`。那是对
已有文件的修复，不是某个入口在收下这个值；老文件里越界的数字走的也是同一条路。

下面是与 `SDAutoLogin help` 对应的完整选项清单，选项名保持英文：

**子命令**（不带子命令时启动托盘，并在回环地址上提供设置页）

| 子命令 | 作用 |
| --- | --- |
| `run` | 后台运行，不带托盘 |
| `status` | 检测一次会话状态并退出；退出码就是答案：`0` 在线，`1` 门户无法访问或没给出可用信息，`3` 门户说本机未登录，`7` 本机不在校园网（设计中的空闲状态，不是故障） |
| `status --json` | 同上，但打成一行 JSON，给监控脚本读；`campus` 字段取 `on`/`off`/`unknown`，脚本与容器健康检查靠它区分「离开校园网」与「门户故障」 |
| `update` | 检查有没有新版本并打印结果；这是手动检查，所以不管 `checkForUpdates` 是什么都会去问，`updateChannel` 仍决定允许升到哪个通道 |
| `update --install` | 把查到的版本装上（在这份程序能替换自己时） |
| `update --json` | 同上，但打成一行 JSON |
| `login` | 用配置好的账号提交一次登录并打印门户的应答；门户已经显示本机在线时不提交，因为门户每个地址只允许一个会话 |
| `config` | 交互式向导，写 `config.json` |
| `config --show` | 打印当前生效的配置（永不包含密码） |
| `version` | 打印版本 |
| `help` | 打印使用说明 |

**全局选项**

- `--home=DIR`：把 `config.json` 和 `logs/` 放进 DIR，而不是放在程序旁边；服务与容器
  用它指向一个可写目录。一个目录就是这个程序的一份：同一个目录只能跑一份，用另一个
  `--home` 起来的副本有自己的配置，不会被这一份拦住。
- `--no-log`：日志只留在控制台，不写 `logs/app.log`（闪存很小的机器需要这样）。
- `--quiet`：省掉每次检测的细节，只留状态变化的那几行（控制台进系统日志的服务需要）。

**读取账号的选项**

- `--account=USER:PASSWORD[@SERVICE[+SERVICE...]]`：登录列表里的一条；可以重复，顺序
  即尝试顺序，第一条登上去的就是会话保留的那条。`@` 后面的服务类型可以写 `zgyd` 也
  可以写门户自己的 `@zgyd`；省略这一段就是校园网本身。密码里带 `@` 的只能改用
  `--username` 和 `--password`。
- `--username=NAME`：用这个账号，作为列表里唯一的一条。
- `--password=SECRET`：用这个密码代替配置里的那个；不带 `--username` 时它是列表第一条
  的密码。
- `--password-file=PATH`：改从这个文件读密码，形态与 `passwordFile` 设置相同：每行都
  没有冒号时整份是一个密码，对应列表第一条；有冒号则是一行一条 `账号:密码`。命令行上
  的密码会出现在机器上每个用户的进程列表里，所以脚本、服务、容器该用这个形式。systemd
  单元用 `LoadCredential` 交过来的密码两边都不用：程序自己会读
  `$CREDENTIALS_DIRECTORY/password`。
- `--isp=SUFFIX`：服务类型后缀，例如 `@zgyd`；空值表示校园网本身。
- `--add-account=USER:PASSWORD[@SERVICE[+SERVICE...]]`：往列表末尾加一条，已有的保留；
  写法同 `--account`，可以重复。
- `--remove-account=USER`：把这条从列表里拿掉；可以重复。
- `--set-password=USER:SECRET`：只改这条的密码，其余字段不动。
- `--set-isp=USER:SERVICE[+SERVICE...]`：只改这条的服务类型，按给出的顺序尝试；空值
  表示校园网。
- `--disable-account=USER`：把这条停用，但不删它的密码。
- `--enable-account=USER`：把它重新放回登录列表。
- `--save`：把这里给出的值一并写进 `config.json`，而不是只对本次运行生效。

**设置项选项**（没有浏览器、没有显示的机器原本只能靠设置页改这些）

- `--interval=SECONDS`：两次检测之间的空档，即上一轮检测结束到下一轮检测开始，5 到
  86400。
- `--timeout=SECONDS`：一次请求最多等多久，2 到 900。
- `--auto-login=BOOL`：会话掉了是否重新登录。
- `--check-internet=BOOL`：会话已在线时是否顺便探测外网到底通不通；结果只进状态显示，
  不参与登录决定。
- `--verbose-log=BOOL`：写每次检测的细节，而不只是变化。
- `--log-to-file=BOOL`：除控制台外也写 `logs/app.log`。
- `--switch-to-preferred-service=BOOL`：会话在线但不在该条目的首选服务类型上时，重新
  登录成首选的那一个。
- `--check-for-updates=BOOL`：运行期间检查有没有新版本。
- `--update-channel=stable|prerelease`：允许升到哪个通道的版本。
- `--language=auto|zh|en`：设置页、日志与报告的语言。
- `--portal=URL`：门户首页地址，客户端 IP 从这里读，密码也是提交到这里。必须是绝对的
  http 或 https 地址，不能带 `#`，也不能有空格或控制字符。
- `--eportal=URL`：Dr.COM eportal 根地址，登录请求发给它，校验规则同上。
- `--account-prefix=TEXT`：提交时放在每个账号前面的那一段（默认 `,0,`）。不能为空、
  不能以空格开头或结尾，不能含控制字符或 ` #?&=/%` 中的任何一个。
- `--probe-url=URL`：外网探测用的一个地址。**可重复；只要给出就整表替换**（与
  `--account` 整表替换同一惯例），**空值表示清空列表**，即不探测。列表为空而
  `checkInternet` 为真时，程序直接把外网视为可用（不发任何探测请求），因为
  `portal.Client.ProbeInternet` 在列表为空时返回真。
- `--off-campus-interval=SECONDS`：预检判定这台机器不在校园网时，两轮检测之间的**最长**
  等待，5 到 86400。没配 `campusCIDRs` 时，这个判定就是门户首页不应答；配了网段时，是
  本机地址不在任何一个网段里。等待从 `--interval` 起步、逐轮翻倍，实际取值在上限的四分之三
  与上限之间随机；被它拦下的那一轮只查一次门户、不提交登录（到期时若打开了
  `checkForUpdates`，发布页检查照常）。超范围在解析命令行时就被拒绝，退出码 2。
- `--preferred-move-limit=N`：把已在线的会话回搬到条目首个服务类型，门户最多可以明确
  拒绝几次；`0` 表示不限制。**只有门户自己的拒绝算一次**，登录请求超时或发不出去都不算。
  被拒绝这么多次之后程序不再自动尝试并说明原因，回搬留给使用者自己做。负数在解析
  命令行时就被拒绝，退出码 2。
- `--campus-cidr=CIDR`：校园网的一个网段，例如 `10.9.0.0/16`。**可重复；只要给出就整表
  替换**；空值表示不用网段、只按门户判断。校园网 = 门户可达**且**本机地址落在其中一个
  网段里；不是 CIDR 的值在解析命令行时就被拒绝，退出码 2。会让判据看不见机器离开的网段
  （`0.0.0.0/0`、命中本机回环或链路本地地址等）会被接受，但会给出警告，详见「校园网」。

`BOOL` 写作 `true`/`false`，也可以写 `1`/`0`。

**托盘模式的选项**

- `--app[=ADDR]`：在一个只有页面本身的窗口里打开设置页（ADDR 是它提供服务的地
  址，省略则在回环地址上）。需要 Chromium 系的浏览器；找不到就退回默认浏览器。

**`run` 的选项**

- `--settings=ADDR`：同时把设置页开在 ADDR 上，例如 `127.0.0.1:8088` 或 `0.0.0.0:8088`。
  要打开的那个带一次性 token 的地址**打印在标准错误（终端）上，不写进 `logs/app.log`**——日志
  比 token 活得久、还会被到处复制；只写端口会被拒绝。**每打开一次页面，旧地址就作废**，
  所以关了标签页要回头找的是**最后那条**，不是最开始那条。

**`status` 的选项**

- `--json`：打成一行 JSON 而不是报告；退出码不变。

**`update` 的选项**

- `--install`：把查到的版本装上（在这份程序能校验下载内容、并且能替换自己时）；不给
  这个选项就什么都不下载。

选项也可以写成 `--name value`，但值里含有 shell 会当作语法的字符（比如服务类型前的
`@`）时，请用 `=` 的写法。

**退出码**

一个数字只表示一件事：`0`、`1` 是所有命令共用的（做到了 / 做不到），`2` 是命令还没
跑起来就被拒绝，其余每个数字只属于一个命令。

- `0`：命令做到了它该做的事——`status` 看到在线、`login` 登录成功或会话本来就在线、
  `update` 完成了检查、`config` 写好了设置、`version` 与 `help` 打印完毕。
- `1`：命令没能做到——`status` 无法问门户或门户没给出可用信息，`login` 没有可用的账号
  （或配置文件读不出来），`update` 无法访问发布页或做不到要求的事，`config` 读写失败，
  或 `run` 起不来。
- `2`：命令行被拒绝：未知选项、缺少值、属于另一个命令的选项、未知子命令；以及找不到
  存放 `config.json` 与 `logs/` 的那个目录的启动。
- `3`：`status` 时门户说本机未登录。
- `4`：`login` 时门户应答了并拒绝了这组凭据——**不要重试**，先核对账号与密码；把门户
  已经拒绝过的密码再提交一次，正是锁账号的原因。
- `5`：`login` 时门户问不到，或应答的不是登录应答——过一会儿再试是对的。
- `6`：`login` 时已有另一份程序在运行并占着登录——这一份什么都没提交。
- `7`：`status` 判定本机不在校园网——与检测循环同一套判据（配了 `campusCIDRs` 时看本机到
  门户的源地址是否落在网段内）。离开校园网是设计中的状态，不是故障，所以用独立退出码而不是 `1`
  或 `3`；预期长期离开的容器靠它保持健康。

## 校园网

一轮检测是否把本机当作在校园网里，由两件事决定，第一件在读取任何东西之前就问：

- 门户首页应答。这是一次发往 `portalBaseUrl` 的请求，超时是**它自己的两秒**，不是
  `httpTimeoutSeconds`：离开校园网时什么都不应答，按一次检测的超时去等，等于让每次
  唤醒都花这么久。重定向和 5xx 都算应答，超时不算。
- 当 `campusCIDRs` 写了网段时：本机到门户的那个源地址落在其中之一。这半个判据把
  「从任何地方都能访问的门户」（学校把门户发布在外面的情形）与校园网本身区分开。它问的
  是路由、不是本机：向内核问「去门户页的套接字会从哪个源地址出去」，这是个本地问题，
  不发任何包。只有问不到路由（或内核还没定下地址）时，才回退去枚举本机各接口的地址，
  也这正是问路由之前这半个判据的算法。

`campusCIDRs` 是一组 CIDR 写法：设置页上一行一个，`config.json` 里一个元素一个值，例如
`10.9.0.0/16` 与 `fd00::/8`。有线与无线的网段不同时两个都写；IPv6 网段写法相同。

IPv6 网段只回答判据的第二半。本项目对接的门户是 **IPv4 地址**——`portalBaseUrl` 出厂是
`http://10.9.1.3/`，一个 IPv4 字面量——而第一半是对它发一次请求。在没人能路由到那个地址
的网络里，不管列表里写了什么，每一轮都会被判成离开校园网；所以写 IPv6 网段的前提是门户
同时也走 IPv6 应答，它替代不了一个不应答的门户。

留空本身是一种判据——只看门户——也是出厂默认：有线无线同一个地址的校园网不需要写网段。
不是网段的值在写下的地方被拒绝：设置页存不下去，命令行退出码 2；手改的文件由读取时报
出来并点名第几行，值**按原样保留**——它不进「在用的网段」，而丢掉它等于一个悄悄不再
生效的网段。这一轮照常用读得懂的网段继续。

这个空列表只有一种写法 `[]`：新建的 `config.json` 里是它，设置页保存后写的也是它，
`config --show` 把它打印成空值；同一个值，含义就是没有网段。会让判据第二半变成常量的
网段——`0.0.0.0/0`、命中本机回环或链路本地地址的网段、命中了本机其它地址又比校园网
宽（IPv4 前缀 ≤ `/8`、IPv6 ≤ `/16`）的网段——不会被拒绝，但读盘与每次保存时各有一条
警告：这样的网段让每一轮都像在校园网里，长等待与 `offCampus` 状态永远不会发生，
每轮都会去问门户。正好覆盖本机地址的校园网段（例如 `10.9.0.0/16` 与 `10.9.1.23`）
正是配置该做的事，不会警告。

这一轮拿到答案之后做什么：

| 门户首页 | 到门户的源地址 | 这一轮 |
| --- | --- | --- |
| 应答 | 在某个网段里，或没写网段 | 照旧做完整检测 |
| 应答 | 不在任何网段里 | **离开**：不登录、不读在线列表，状态 `offCampus`，等待逐轮拉长 |
| 不应答 | 在某个网段里 | 门户自己的故障：状态 `error`，走失败退避；这一轮不再第二次问门户 |
| 不应答 | 不在任何网段，或没写网段 | **离开**，同上 |

第四种是机器被带出楼之后遇到的，第三种是机器还在校园网里、门户挂了：两者刻意分开，
因为一个没什么可修，另一个有门户要看。没写网段时只由前半判据决定，于是在校园网里碰上
门户故障，看起来和机器离开了校园网一样——写了 `campusCIDRs` 才分得开。枚举不到本机
地址时会写一条警告；这个故障不会
被当成「离开校园网」：门户应答时照常做完整检测，不应答时报门户不可达，而不是让环境的
故障把登录锁死。

**离开校园网时的等待**从 `checkIntervalSeconds` 起步，每多一轮连续发现离开就翻倍，
最长不超过 `offCampusCheckSeconds`，而且不会低于 `checkIntervalSeconds`——间隔更长时
不会被缩短。这个上限是**真正的上限**：每一轮的等待在「逐轮翻倍后的值」的四分之三与
该值之间随机取，所以封顶之后不会有哪一轮等得比配置的秒数更久，也免得阶梯教室里一堆
笔记本在同一刻发问。

机器网络变化、读者请求与停止这三件事都会当场结束等待。网络变化在 Linux、Windows 与
macOS 上是系统通知；没有通知可订阅的地方（BSD 族，或运行期订阅失败），周期源只发
「到点」信号，而它既不触发一轮、也不移动定时器：机器会在下一次定时检查时被看到，即在
`offCampusCheckSeconds` 之内。一轮刚跑过两秒内的连发变化算同一次；门户自己的故障退避
正在生效时，网络变化只做一次两秒的廉价预检，不提交登录。接口一直在变的机器（扩展坞、
VPN、容器）因此会比上限问得更勤：两秒窗口之外的每次变化各算一轮。

离开期间的每一轮只做一次廉价预检；到期时若打开了 `checkForUpdates`，发布页的检查照常
单独进行（它问的是发布页，不是门户），所以离开校园网也能发现新版本。

**`status` 能回答什么。** `status` 不等一轮检测：它问门户一次，然后用这次应答算同一套
校园网判据，全程不登录。`status --json` 多一个 `"campus": "on" | "off" | "unknown"`
字段，文本报告多一行 `campus`；`campus: off` 的退出码是 `7`，原有的 `0`/`1`/`3` 不变。
没配 `campusCIDRs` 而门户又不应答时，结论是 `unknown`、退出码 `1`，并在 stderr 写一句
「配置分不开这两种情况」；写了网段，`1` 与 `7` 才是两个不同的问题。

**日志里的几句。** 日志保持英文。下面是这个闸门与回搬路径会写的行；`%s`、`%d` 按句意
填入：

```text
this machine is not on the campus network: %s; the next cheap check is in %s
still away from the campus network after %d rounds: %s; the next cheap check is in %s
this machine is back on the campus network
could not read this machine's addresses (%v), so the campus network is judged on the portal alone: campusCIDRs are not applied this round
fell back to %s because %s was refused; the session is up, and moving it back is offered until the attempts are spent
give up moving onto %s after %d refusals: the session stays on %s, and moving it is left to the reader
```

第一句只在发现机器离开的那一轮写一次；它之后的轮次由第二句代替，而第二句是细节行，
`--quiet` 或 `verboseLog` 为假时不写。第三句写在发现机器回来那一轮。第四句是环境问题的
警告。第五句写在一次登录落在该条目首个服务类型之外时；第六句只在花掉最后一次尝试的那
次拒绝上写一次。

**回来的路。** 会话在线、但不在该条目首选服务类型上时会被标成已降级，设置页与托盘都会
写明当前在哪一个类型、从哪一个降级而来；设置页那一行还带一个再问一次门户的按钮。把
这个会话回搬过去，等于对着一个工作中的会话再提交一次登录，所以尝试次数由
`preferredMoveLimit` 限定（默认三次，`0` 表示不限制）：门户明说拒绝才算一次，不应答不
算；花掉最后一次的那次拒绝写出上面那句 `give up moving onto`。这个计数属于当前这个会话：
会话回到首选类型、换成新会话、或重启之后重新开始。之后按钮仍然保留——手动
重试不算在配置限定的次数里。

## 日志

托盘与 `run` 写的是同样的行：永远写一份到标准错误，另外还写 `logs/app.log`，除非
`--no-log` 说了不要。文件放在程序旁边，或者放在 `--home` 指定的目录里；它只留一代：
长过 4 MiB 就把当前文件改名成 `app.log.1`、盖掉上一代、重新开一个 `app.log`，所以日志
在磁盘上最多占 8 MiB。滚动失败时——Windows 上托盘的「打开日志」正开着这个文件就会——
文件继续变大、要到下次启动才再试，这时什么都不会被盖掉。

唯一不落进这个文件的是设置页那个带 token 的地址：它只往控制台（标准错误）写，因为日志比
token 活得久、还会被到处复制。

它往回能追多远，看的是 `verboseLog`，而这一项**默认开着**：每次检测写一行甚至更多，
在默认十五秒间隔的校园网上实测是**每小时 327 KiB**，一天约 7.7 MiB。对着只有一个备份的
4 MiB 文件，那就是**大约 25 小时**——最后一天的检测，再往前就没有了。关掉它
（`--verbose-log=false`、`--quiet`，或者把设置页上那一项取消）之后只写报告状态变化的
那几行，同一个文件就能往回追很久。

明细是排查一次登录失败的依据，也正是它让日志只装得下一天：排查登录失败时打开，排查完就关
回去。报告状态变化的那几行两种情况下都会写，所以关掉明细的日志仍然说明程序做了什么。不该在
控制台之外再存一份的机器——标准错误进了系统日志的服务，或者闪存很小的路由器——有 `--no-log`，
以及[下面](#openwrt) OpenWrt 那一节的设置。

## 交叉编译

交叉编译覆盖 Windows 和 Linux。Windows 构建 `amd64`、`arm64`、`386` 三个；Linux 构建
`amd64`、`arm64`、`386`、`armv7`、`mips` 与 `mipsle` 六个——`targets()` 里共九个目标，
加上下面那些 `-notray` 就是十五个文件。`armv7` 指 32 位 ARM 版用的指令集；
`mips-softfloat` 和 `mipsle-softfloat` 给没有浮点单元的路由器用。MIPS 两种字节序都
构建了：Atheros 系（ath79、ar71xx）是大端，MediaTek 系（ramips、mt76x8）是小端。

每个 Linux 目标都会编译两份。第二份的文件名里带 `-notray`：去掉托盘，也连带去掉
D-Bus 客户端和其余只有托盘才需要的东西，体积小约五分之一（`mipsle` 从 10.75 MiB
降到 8.50 MiB，按当前源码实测）。这份给路由器用，这种构建里 `--app` 会直接报错。
保留托盘的那份是默认版本，给有桌面的机器。

在路由器上，以及任何没有桌面的机器上，都用 `run`：托盘需要桌面会话，设置页要用
`--settings` 从网络上访问。

macOS 是例外：它的托盘依赖 cgo，必须在装了 Xcode 命令行工具的 macOS 上编译
（`xcode-select --install`）。它无法从 Linux 交叉编译，发布矩阵里也没有它——见
[已知限制](#已知限制macos-与-bsd-上的访问控制列表)。

Windows 可执行文件里带着图标、版本信息和 DPI 感知清单，它们由
`winres/rsrc_windows_<arch>.syso` 嵌入，一个架构一套（`amd64`、`arm64`、
`386`）。图标和这些资源文件都是生成的，来自源码里的绘图代码和
`winres/winres.json`；用 `icon`、`resources` 任务就能重新生成，文件都写在 `winres/` 里。

## 安装包

`go run ./tools/build packages` 会为程序支持的每个发行版打包。**同一个版本在每种格式里
的拼写不同**，因为各格式自己的规则如此，所以文件名要取你要打包的这棵树的输出，而不是
记忆里某个发布的写法：

```sh
$ go run ./tools/build version
tag=1.3.4
deb=1.3.4
pacman=1.3.4
rpm=1.3.4-1
```

按这四种拼写，文件名的样子如下。

| 发行版 | 安装包 | 安装方式 |
| --- | --- | --- |
| Debian、Ubuntu | `sdautologin_1.3.0-1_amd64.deb` | `apt install ./...` |
| Fedora、RHEL、openSUSE | `sdautologin-1.3.4-1.x86_64.rpm` | `dnf install` 或 `rpm -i` |
| Arch | `sdautologin-1.3.4-1-x86_64.pkg.tar.zst` | `pacman -U` |
| OpenWrt | `sdautologin_1.3.0-1_mips_24kc.ipk`、`..._mipsel_24kc.ipk` | `opkg install`，见 [OpenWrt](#openwrt) |
| Windows | `SDAutoLogin-1.3.4-windows-amd64.zip` | 解压即可 |

每个包装的东西一样，只是按各发行版的方式摆放：不带托盘的构建、运行它的 systemd
单元、声明 `sdautologin` 用户的文件、许可证和文档。设置与日志放在
`/var/lib/sdautologin`，安装包会启用服务，得先有账号它才能正常工作。
OpenWrt 不一样：没有 systemd，也没有 `/var/lib`，见它自己那一节。

另外三个包搬的是自己画页面的那个构建，桌面装的就是它们。它们是老包旁边的新名字——上面
那些一个字节都没变——而且各按自己格式的写法声明窗口构建的运行时依赖：

| 发行版 | 包 | 声明 |
| --- | --- | --- |
| Debian、Ubuntu | `sdautologin-app_1.3.4-1_amd64.deb` | `Depends: libwebkit2gtk-4.1-0, libgtk-3-0 \| libgtk-3-0t64` |
| Fedora、RHEL、openSUSE | `sdautologin-app-1.3.4-1.x86_64.rpm` | `Requires: libwebkit2gtk-4.1.so.0()(64bit), libgtk-3.so.0()(64bit)` |
| Arch | `sdautologin-app-1.3.4-1-x86_64.pkg.tar.zst` | `depend = webkit2gtk-4.1`、`depend = gtk3` |

rpm 那份按库名要、而不是按包名，因为它要伺候的两家名字不一样：Fedora 把它们装在
`webkit2gtk4.1` 与 `gtk3` 里，openSUSE 在 `libwebkit2gtk-4_1-0` 与 `libgtk-3-0` 里，而 rpm
为每个共享库生成的那个 capability 是两边都能解析的那一个字符串。不管哪种，包管理器都会替你
把库装上。

`-app` 包与普通包装的是同一个 `/usr/bin/SDAutoLogin`，所以 `-app` 声明与普通包冲突；deb 上
还多一条 `Replaces`（apt 有这个词），让它在装的时候直接接管那个文件：一台机器只有其中一份，
装哪一份是「谁来画设置页」的选择。这三个包只为构建它们的那个架构出，工作流上是 `amd64`：
窗口构建是 cgo，不在这里交叉编译。它们究竟是什么见 [APP-WINDOW.md](APP-WINDOW.md)。

`packages` 拒绝打包一个 `dist/` 里没有窗口构建的树：它点名缺的那个文件和写它的任务
（本机是 `app`，交叉编译的那份是 `app-windows`）。一次发布少了其中一份，就是那个平台上
下载下来没东西可用——而一份「有就写、没有就算了」的清单，比一个找不到的文件更难发现。

它们究竟是什么见 [APP-WINDOW.md](APP-WINDOW.md)。

这些都不需要装打包工具链。Arch 包是例外：有 `zstd` 就用它，没有就退到 `xz` 或
`gzip`，输出里会说明用了哪个——所以它的扩展名是 `.pkg.tar.zst`、`.pkg.tar.xz`
或 `.pkg.tar.gz`，取决于打包的那台机器。

包都没有签名。本地安装不受影响：`dpkg -i`、`rpm -i`、`pacman -U` 都接受，pacman
只在配置要求签名且 `LocalFileSigLevel` 不是 `Optional` 时才抱怨。要自建仓库，得
自己准备一把密钥，构建任务不管这件事。包旁边还会写一份 `SHA256SUMS`：按
`sha256sum` 的格式，一行一个文件，**只列这一次构建的文件**——上一次构建留在
`dist/packages` 里的包不会被写进清单，也不会跟着发布走。

这份清单会签名，签名验过，程序才装。发布时用 ed25519 私钥签 `SHA256SUMS`，把
`SHA256SUMS.sig` 挂在旁边；程序拿编译进去的公钥验签名，再从这份验过的清单里
读压缩包的摘要。构建里没有公钥时，程序只报出新版本，不装。

### 签名密钥

密钥只做一次，做在一台会长期保存它的机器上：

```sh
go run ./tools/build keygen
```

它把私钥写到用户配置目录下的 `signing.key`（`0600`，Linux 上是
`~/.config/sdautologin`，Windows 上是 `%AppData%\sdautologin`），或者写到
`SDAUTOLOGIN_SIGNING_KEY_FILE` 指定的文件；公钥写进
`internal/update/publickey.go`，后者随改动一起提交。私钥刻意放在仓库外面：挨着源码
的密钥等于树里每个副本、每份编辑器临时文件和每次备份里都有一份。私钥文件的内容填进
Gitea 仓库密钥 `SDAUTOLOGIN_SIGNING_KEY`，打标签时由发布任务读取。

签名只从 `SDAUTOLOGIN_SIGNING_KEY` 读私钥，别的都不读。工作区里没有任何文件会被读
取，所以能读到一份源码并不等于能签出一份所有已安装副本都认可的发布。

签名这一步每次打标签都会跑，读到的密钥和 `publickey.go` 里的公钥不是一对时就让整
个运行失败：密钥没配好的标签什么都不发。发出一个没人能校验的版本，比不发更糟。这
一步也可以从 Actions 页面手动跑一次，那次会打包、校验并签名，在发布之前停下。
编译时还没有密钥的构建报出新版本，什么都不装。

每一版 release 都用同一把密钥签名。密钥已经存在时 `keygen` 拒绝运行；待签的私钥和
`publickey.go` 里的公钥不是一对时，`sign` 也拒绝，所以不会发出一个没人能装的
release。

#### 谁可以创建 tag

工作流决定**哪些 ref** 会签，决定不了**谁**能创建它。任何对本仓库有推送权限的人推一个 `v*` tag，
都会用仓库密钥签出来，而每一份已装副本都接受签出来的东西。

工作流把范围收窄了一点：**只有指向「`main` 此刻所在的那个提交」的 tag 才会走到签名步**——不是
「`main` 包含的某个提交」。这个区别就是全部要点：历史里的每一个提交都「在 `main` 上」，打在旧提交
上的 tag 会重新构建修复之前的源码、用每一份已装副本都信任的密钥签出来，再给它一个该 tag 拼出来
的版本号，而那台机器上没有任何东西能分辨——它从没见过那个版本。

规则在 `tools/build/tagcheck.go`（`taggate` 任务），它按字面比较两个提交号；侧分支上的 tag、
以及 `main` 已经走过的提交上的 tag，都会在读到密钥之前就让这次运行停下。

但缺口没关上——能往 `main` 推的人，也就能在 `main` 的尖端打 tag。这一半是仓库设置，不是
这棵树里的文件。在 Gitea 的仓库设置里给 `v*` 加 tag 保护，只允许维护者创建（页面叫
Tags，有些版本叫 Protected tags）；`main` 本身也在 Branches 里加保护，这样「`main` 的
尖端」才有意义。这两条不加，密钥的安全程度就等于能推送的最弱那个账号。

已发布的版本**不会重新切一次**。发布步骤先用 `CHANGELOG.md` 写 release 正文，然后逐个走
被签清单点名的文件：名字已经在 release 上的，它把那个附件下载下来、与这次构建的摘要比对，
**不一致就终止这次运行**而不是替换；名字不在的才上传。所以在同一个提交上重推 tag，最后
落地的还是同样的字节，已经发出去的版本不会被同一个版本号下的另一棵旧树换掉。

签名是最后一个动 `dist/packages` 的步骤，`verify` 跑在它后面：`sign` 自己会把
`SHA256SUMS` 重写一遍，好让签名覆盖目录里真实的那些包，两步之间不能再打包。签完之
后又重写过的清单不会留着那份签名——它会被删掉，而不是跟一份自己对不上的文件一起发
出去——而 `verify` 碰到对不上的清单和签名就会失败。顺序就是关键：`verify` 拿磁盘上
紧挨着清单的那份签名去比对，所以只有签名在场时它才真的检查到了东西。跑在签名步之前
时它根本找不到签名，于是照样通过——这正是它现在排在签名之后的原因，也是「清单里没有
签名」现在算失败、而不是算一句提醒的原因。

轮换：把旧的 `signing.key` 移开，重新做一对，提交新的公钥，把新的私钥内容填进
仓库密钥。之后构建的程序会拒绝旧密钥签的 release，拒绝信息里两把密钥的编号都写
出来。反过来一样：还带着旧公钥的副本装不了新 release，这些机器要手工升一次。

`go run ./tools/build verify` 会用各个格式自己的工具把包读回来（deb 和 ipk 用
`dpkg-deb`，rpm 用 `rpm -K` 和 `rpm -qpl`，Arch 包用 `bsdtar` 和它自带的文件
清单），把 Windows 压缩包和生成它的构建结果比对，再确认 Scoop 与 winget 清单里的
摘要指向的是当前这个压缩包。最后把所有包再打一遍，只要有一个字节不同就报错。各格
式自己的工具得先装上，所以它只在 Linux 上跑：缺哪个会列出来，一个包都没检查成功
的运行会失败。

以上这些只在推送标签时由 [.gitea/workflows/ci.yml](.gitea/workflows/ci.yml) 跑一遍，而且**发布
要等测试**：打包 job（`needs: [test, test-windows-wine]`）要等这两个 job 通过之后才会被调度，
所以在一棵测试是红的树上打出来的 tag，不会被打包、签名、发布。

打包 job 每次都会装那两个窗口构建要用的构建依赖——一个 C++ 编译器、GTK 3 与 WebKitGTK 4.1 的
开发包、以及 mingw 交叉编译器——而且**不缓存**：actions 的缓存是一个 JavaScript action，而这个
job 跑的 golang 镜像里没有 node；runner 自己的缓存是它宿主机上的设置，不是这棵树里的东西。
查过什么、以及万一 runner 哪天有了缓存、键必须怎么写，都记在 workflow 里那一步的注释上——所以
这是一笔算过的成本，不是被忘掉的成本。

测试 job 就是 `go run ./tools/build test-long` 那道门禁——安静门禁 `go run ./tools/build test`
加上它跳过的那些测试，这样改检查循环的人不必先等 30 秒才被告知任何事：`gofmt`；本机与十五个
发布目标各自的 `go vet`（另一个架构的源码与测试文件——包括 Windows 那几份——正是这样被编译到的）；
每个目标各 build 一遍；为 `darwin/arm64` 与 `freebsd/amd64` 编译 `internal/config` 与
`internal/term`；**386 的测试真的被执行**（`./internal/platform`，跑成 32 位二进制——读对字段和
读错字段都能编译，所以这一步必须执行）；`go test -race`；最后**不带 `-short`、只跑一次的空闲订阅
测量**：netlink 订阅被观察两个十五秒的臂（一个订阅、一个不订阅），判据是两者处理器时间的差与
「醒来却没事可报」的次数。它就是那 30 秒，上面两次运行都用 `-short` 跳过它，跑它的是这道门禁——
输出里没有那句测量结果就判红，所以没法把它掏空而门禁照绿。

上面那条 `taggate` 在签名密钥进入任何环境变量之前就跑。除此之外没有别的触发方式：分支上的改动
在本地用同一批任务检查。

推标签就是发布 release：同一次运行会创建它，并把各个包连同 `SHA256SUMS`、`SHA256SUMS.sig`
挂上去，两个安装清单都指向那里。版本号从这条标签读出来，标签是 `v` 加上版本号，`1.3.4`
对应 `v1.3.0`。

两份自带窗口的构建——`SDAutoLogin-app-linux-amd64` 与 `SDAutoLogin-app-windows-amd64.exe`——
走的是同一条路、同一份清单：`packages` 在写清单之前把它们拷到包旁边
（`tools/build/windowbuilds.go`），于是 `SHA256SUMS` 列二十个文件——十五个包、三个
`-app` 包、以及这两份裸产物——在包旁边跑一条 `sha256sum -c` 会把它们全部验过。清单只有
一个、名字只有一个来源：清单不点名的文件不会被挂上去，因为没有东西描述的文件，谁也没法核。

同一个版本号还会写进程序本身（它连同构建所用的 commit 一起报告），以及 Windows 构建的版本资源
里；源码里也写着这个号，解压出来、没有检出元数据的源码树就用它，也有测试把它和标签对齐。

同一个名字挂了两次的运行自己判断不了，它会说明并点名
[.gitea/scripts/dedupe-release-assets.sh](.gitea/scripts/dedupe-release-assets.sh)，它清理此前
已经挂成两份的 release，每个名字保留最新的那份附件。

release 的正文就是 `CHANGELOG.md` 里对应标签的那一节，运行会从文件里读出来，找不到就拒绝发布。

那一节是给「要不要升级」的人看的：写对他们变了什么、他们需要做什么。这一版改了项目自己的
东西，比如测试有多少个、动了哪几份文档，写在提交记录里就够了，不必在这里单列。

wiki 也在同一次运行里从仓库重新生成：把使用手册、更新日志和这份部署指南复制进
去，`docs/wiki/` 放的是只有 wiki 才有的页面。

## Debian、Fedora、RHEL、openSUSE 与 Arch

```sh
# Debian 与 Ubuntu（文件名以 `go run ./tools/build version` 对这棵树给出的为准）
sudo apt install ./dist/packages/sdautologin_1.3.0-1_amd64.deb

# Fedora、RHEL、openSUSE
sudo rpm -i dist/packages/sdautologin-1.3.4-1.x86_64.rpm

# Arch
sudo pacman -U dist/packages/sdautologin-1.3.4-1-x86_64.pkg.tar.zst

# 下面几条在任何一种上都一样：账号用文件交接，不放命令行——命令行上的秘密在命令运行
# 期间会出现在本机每个用户的进程列表里，之后还留在 shell 历史里。下面这条命令自己会把
# 文件建成 0600、属主为 sdautologin；输入秘密后按 Ctrl-D。每行一条
# `账号:密码`，或者整份只写一个密码（对应列表第一条）。
sudo -u sdautologin sh -c 'umask 077; cat > /var/lib/sdautologin/password'
sudo -u sdautologin /usr/bin/SDAutoLogin --home=/var/lib/sdautologin \
     --username=s1234567 --password-file=/var/lib/sdautologin/password \
     --isp=@zgyd --save config --show
sudo systemctl restart sdautologin
```

安装包会创建 `sdautologin` 用户、启用并启动服务；没有账号时它重试几次就会停下，
postinst 在发现还没有 `config.json` 时也会这么说。机器上的
`/usr/share/doc/sdautologin/README.Debian` 写着同样的步骤。卸载会把设置和日志留下，
purge 也一样，账号就在设置里。

想看看装了什么：`rpm -K` 检查摘要，`rpm -qi` 看头信息，`rpm -e sdautologin` 卸载
并留下 `/var/lib/sdautologin`；`pacman -Qi` 和 `pacman -Qkk` 用在 Arch 包上，后者
会拿包里的文件清单逐个核对。

## Windows

压缩包里只有程序、README 和许可证，没有安装程序。解压到打算长期放置的目录，双击
运行即可；设置会写在程序旁边，这个目录得留着。

也只有这份压缩包里的副本能给自己装更新，前提是打开 `checkForUpdates`。装不装看文件归谁管，
不看平台：能写自己所在目录、又不是包管理器放进去的副本会替换自己。Scoop 和 winget 装的会被
认出来（程序旁边有 `install.json`，或路径在 `scoop/apps`、`windowsapps` 下），程序不碰它们。
其它平台上程序都装在包管理器管的包里，检测只报出新版本，并说明升级交给包管理器。Linux 服务在
`ProtectSystem=strict` 下运行，写不了自己启动时的那个文件。

`dist/packages/manifests/` 里放的是两个包管理器要用的清单，它们都能装这种压缩包：
`scoop/sdautologin.json` 与 winget 清单的三个文件。两者都把发布产物写成下载地址
`<项目地址>/releases/download/v<版本>/`，由本项目所在的 Gitea 提供发布附件；如果
发布挪到别处，改 `tools/build/pack_win.go` 里的 `releaseURL`，两个清单都会跟着变。
winget 命令行本身就能校验它们
（`winget validate --manifest dist/packages/manifests/winget`）；Scoop 清单
把设置和日志声明为持久化，升级不会丢账号。

## 签名 Windows 二进制

Windows 决定要不要启动一个程序，一部分看是谁签的：开着 Smart App Control 的
Windows 11 会拒绝它没见过的可执行文件，而签过名的发布物正是它接受的那种。配了证书时
`tools/build` 会签 Windows 的构建，没配就什么都不做。

```sh
# 在有证书的那台机器上发版
go run ./tools/build packages
go run ./tools/build verify
go run ./tools/build codesign    # 没证书时只打印一行，并成功退出
go run ./tools/build sign
```

`codesign` 会签 `dist/*.exe` 里的每一个，以及 `dist/packages/*windows-*.zip` 那三个
压缩包：每个压缩包都用签好的程序重新打一遍，Scoop 与 winget 清单和 `SHA256SUMS` 也按它
现在装着的压缩包重写——用签名之前的构建算出来的摘要，说的是一个没人会下载的文件。

这个顺序不是偏好。`codesign` 必须在 `verify` **之后**：`verify` 会把所有包再打一遍，
看同样的树是不是打出同样的东西，而再打一遍出来的正是签名之前那份构建。它必须在 `sign`
**之前**：`sign` 把本项目自己的签名盖在清单上，之后任何重新打包都会让那个签名作废。
签过名的发布物也不可能逐字节可复现：Authenticode 签名里带一个时间服务器给的
时间戳，每签一次的副署都不一样。两个签名回答的是不同的问题——`SHA256SUMS.sig` 说明
发布物出自本项目，Authenticode 说明这个可执行文件是谁做的——而 Windows 只认后者。

三项设置，都在环境变量里，都不进仓库：

| 变量 | 是什么 |
| --- | --- |
| `SDAUTOLOGIN_SIGNING_CERT` | 用来签名的 `.pfx`。不设就不签，构建也不失败 |
| `SDAUTOLOGIN_SIGNING_CERT_PASSWORD` | 它的口令。会传给 signtool，日志里只写成 `***` |
| `SDAUTOLOGIN_SIGNING_TIMESTAMP` | RFC 3161 时间服务器，默认 `http://timestamp.digicert.com` |

证书路径指不到文件、或者配了证书却找不到 `signtool`，两种都直接失败并点名缺的东西：
配了证书却什么都没签，是唯一一种看起来成功、实际没成的情况。

### 证书从哪来

本仓库不生成证书。代码签名证书由证书颁发机构签发，按年卖，分两种：

- **OV（组织验证）**便宜一些。机构核对买家身份，交给你一个带口令的 `.pfx`——这正是本
  任务读的形状。SmartScreen 按文件哈希在下载中积累信誉，所以最早的几版仍可能被提示。
- **EV（扩展验证）**更贵也更慢：机构核实法人实体，私钥在硬件 token 或云端 HSM 里生成，
  导不出来。SmartScreen 立刻信任它。它没有 `.pfx`，所以本任务签不了：这种证书按指纹
  从证书库里挑，也就是下面第三条命令的写法。

两种都会过期。时间戳是让签好的构建在证书过期之后依然有效的东西：不带时间戳的签名，
证书到期那天就不再被接受。

### `signtool` 从哪来

`signtool.exe` 属于 Windows SDK——"Signing Tools for Desktop Apps" 这个组件，或者
SDK build tools。它装在一个带 SDK 版本号的目录下，所以任务是去 `PATH` 里找它，而不是
写死路径：

```
C:\Program Files (x86)\Windows Kits\10\bin\<sdk 版本>\x64\signtool.exe
```

### 手工的三条命令

```sh
# 签一个可执行文件：/fd 是文件的摘要算法，/td 是时间戳的
signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 \
    /f release.pfx /p <口令> SDAutoLogin-windows-amd64.exe

# 把签名读回来核对；/pa 是 Windows 自己核对时用的那条策略
signtool verify /pa /v SDAutoLogin-windows-amd64.exe

# 导不出来的证书，按指纹从证书库里挑
signtool sign /sha1 <证书指纹> /fd sha256 \
    /tr http://timestamp.digicert.com /td sha256 SDAutoLogin-windows-amd64.exe
```

Sectigo、GlobalSign 也各跑一个 RFC 3161 时间服务器，用哪个都行，由
`SDAUTOLOGIN_SIGNING_TIMESTAMP` 指定。

### Smart App Control 与 Authenticode 是两件事

本项目对 `SHA256SUMS` 做的那个签名是 ed25519，只有程序自己读它：它让更新检查拒绝别人
发来的发布物。Windows 对它一无所知。Authenticode 是另一个签名，写在可执行文件自己的
文件头里，用的是能链到公共机构的证书——Windows 启动文件之前读的是它。

Smart App Control 是机器上的一条策略，是第三件事。它按签名**和**信誉判断一个文件，所以：

- 没签名的构建可能被拒绝，哪怕 `SHA256SUMS.sig` 完全对得上；
- 签过名的构建也可能被拒绝，如果那台机器上的策略设成了拦；
- 关掉 Smart App Control 是使用者对某一台机器的选择，不是给发布物签名的替代品。

## systemd

[packaging/systemd](packaging/systemd) 里有两份现成的 unit，一份是系统服务，一份
给 `systemctl --user` 用；用户级那份开头写着自己的安装步骤。系统级那份和安装包里
的文件相同，下面的步骤就是它做的事：

```sh
# 先用这份检出构建。dist/ 是产物目录，不是下载目录：里面已经躺着的文件来自上一
# 次构建的那个提交，装它就等于装了那个提交的行为，而不是这一份。
go run ./tools/build build
install -m 0755 dist/SDAutoLogin-linux-amd64 /usr/bin/SDAutoLogin
useradd --system --create-home --home-dir /var/lib/sdautologin \
        --shell /usr/sbin/nologin sdautologin
install -D -m 0644 packaging/systemd/system/sdautologin.service \
        /usr/lib/systemd/system/sdautologin.service
# 第一个账号用文件交接，不放命令行：命令行上的秘密在命令运行期间会出现在本机每个
# 用户的进程列表里，之后还留在 shell 历史里——packaging/systemd 的用户级单元也是
# 这么写的。用 --password-file 时秘密留在该文件里，不会进 config.json。
install -m 0600 -o sdautologin -g sdautologin /dev/null /var/lib/sdautologin/password
printf '%s\n' 'SECRET' > /var/lib/sdautologin/password
sudo -u sdautologin /usr/bin/SDAutoLogin --home=/var/lib/sdautologin \
     --username=s1234567 --password-file=/var/lib/sdautologin/password \
     --isp=@zgyd --save config --show
systemctl daemon-reload
systemctl enable --now sdautologin
systemctl reload sdautologin
journalctl -u sdautologin -f
```

单元里写着 `ExecReload=/bin/kill -HUP $MAINPID`。`run` 收到 `SIGHUP` 就重读
`config.json`、重启检测循环，程序不退出，`systemctl reload sdautologin`
就能让手改过的配置生效。`SIGINT` 和 `SIGTERM` 仍然退出程序。

### 改一台正在运行的服务的设置

`--save` 只写文件：运行中的副本会一直用它启动时读到的那份配置。没有托盘、也没有设置页
的机器（服务部署的常态）改设置是三步：

1. 改。可以直接编辑 `config.json`，也可以让程序写，`--home` 要与 unit 用的一致：

   ```sh
   sudo -u sdautologin /usr/bin/SDAutoLogin --home=/var/lib/sdautologin \
        --set-isp=s1234567:@zgyd --save
   ```

2. 重载：`systemctl reload sdautologin`（unit 的 `ExecReload` 发 `SIGHUP`；`kill -HUP <pid>`
   等价）。`run` 会重读 `config.json`、重启检测循环，并立刻跑一轮。

3. 确认：`journalctl -u sdautologin | tail` 里出现带新值的 `config reloaded: ...`，
   再看 `status` 报的状态。

把会话从别的服务类型挪回首选类型也走这三步：把该条目的首选类型排到前面（`--set-isp`，
或直接改该条目的 `isps`），重载，下一轮就会重新登录成它——尝试次数由 `preferredMoveLimit`
限定，程序不会先把会话注销。带设置页的机器（`--settings`）保存即生效，不必重载。

这份 unit 把设置和日志放在 `/var/lib/sdautologin`，并把进程限制在它需要的网络上。要用浏览器
配置那台机器，就在 `ExecStart` 里加上 `--settings=127.0.0.1:8088`，再用 SSH 转发端口：
`ssh -L 8088:127.0.0.1:8088 the-server`。

然后打开设置页启动时打印到控制台的那个地址（`journalctl -u sdautologin` 能看到，服务的控制台
输出就落在这里）。只写端口不行：地址里带着一个一次性 token，页面就靠它打开，请求不带它进不去；
地址用过一次就作废，挑最新的那条用。这个地址的落点见[「日志」](#日志)。

单元也可以把密码交过来，让它不进 `config.json`：

```ini
LoadCredential=password:/etc/sdautologin/password
```

它指向的文件里，登录列表不止一条时每行写一个 `account:password`；只有一条时，
整份文件就是那一条的密码。服务把密码放在 `/etc/sdautologin/password`：
只有这一处存着服务的密码，这个文件也不会被人拷来拷去。配成 systemd 凭据后，密码
不会落进程序读取的持久文件：源文件留着，每次启动服务时由 systemd 复制进
私有的 tmpfs。

## 容器

[Dockerfile](Dockerfile) 编译同一个静态二进制，放进一个小镜像里以非特权用户
运行，`/data` 放设置和日志：

```sh
docker build -t sdautologin .
docker run -d --name sdautologin --restart unless-stopped \
    -e TZ=Asia/Shanghai -v sdautologin:/data sdautologin
docker exec sdautologin SDAutoLogin --home=/data status --json
```

账号也用同样的方式写下来，跑一次性命令——用文件，不放命令行，理由与
`packaging/systemd` 里写的一样：命令行上的秘密在命令运行期间在进程列表里，之后还在
shell 历史里：

```sh
# 输入秘密后按 Ctrl-D；它一个字都不会进 shell 历史
docker run --rm -i -v sdautologin:/data sdautologin sh -c 'umask 077; cat > /data/password'
docker run --rm -v sdautologin:/data sdautologin \
    --username=s1234567 --password-file=/data/password --isp=@zgyd \
    --save config --show
```

`--password-file` 只是把路径写进 `config.json`，秘密本身不会进去；文件在同一个卷里，
所以服务每次启动都读得到。`--home=/data` 是入口点的一部分：`status` 之类的一次性命令
和服务读的是同一份设置。

**健康检查判的是什么。** 镜像里的 `HEALTHCHECK` 跑的是 `status`，把退出码 `7`（本机
不在校园网）当作健康；`1`（门户问不到，或没给出可用信息）与 `3`（门户说本机未登录）
是不健康。所以这个镜像适合**常驻校园网**的机器：在那里会话在线时 `status` 是 `0`，
出现 `3` 或 `1` 才说明有问题。离开校园网时容器本来就该空闲；如果机器会带着走，请在
`campusCIDRs` 里写上校园网段——没写时门户不应答是 `unknown`（退出码 `1`），容器在
离开期间会一直不健康。健康检查为 `status` 最多等 `httpTimeoutSeconds`，所以把这个
设置留在检查自己的 15 秒超时以内。

## OpenWrt

两个 MIPS 构建都会打包，一个字节序一个：

| 安装包 | 适用 |
| --- | --- |
| `sdautologin_<版本>-1_mips_24kc.ipk` | 大端板子，例如 Atheros 系（ath79） |
| `sdautologin_<版本>-1_mipsel_24kc.ipk` | 小端板子，例如 MediaTek 系（ramips、mt76x8） |

路由器没有 systemd，这个包把一份 procd 启动脚本装到 `/etc/init.d/sdautologin`，
以及一份 UCI 配置到 `/etc/config/sdautologin`。程序压缩后装成
`/usr/lib/sdautologin/SDAutoLogin.gz`，`/usr/bin/SDAutoLogin` 是一个短脚本，第一次
启动时把它解到 `/tmp` 再从那里运行：闪存只占约 2.9 MiB（直接存原文件是 8.50 MiB），
代价是运行时占用同样多的内存。`/tmp` 里的副本每次开机、每次升级都会重新解一次，
解出来的文件名里带版本号。

```sh
go run ./tools/build openwrt
scp dist/packages/sdautologin_*_mipsel_24kc.ipk root@router:/tmp/
ssh root@router opkg install /tmp/sdautologin_*_mipsel_24kc.ipk
```

安装会启用服务，此后它随路由器一起启动。给它账号：

```sh
uci set sdautologin.main.username=s1234567
uci set sdautologin.main.password=SECRET
uci set sdautologin.main.isp=@zgyd
uci commit sdautologin
/etc/init.d/sdautologin restart
```

`password` 会把密码写进进程列表，路由器上每个用户都看得到。`password_file`
让程序改从这个文件里读：

```sh
printf '%s\n' SECRET > /etc/sdautologin/password
chmod 600 /etc/sdautologin/password
uci set sdautologin.main.password_file=/etc/sdautologin/password
uci commit sdautologin
/etc/init.d/sdautologin restart
```

包不会创建这个文件。文件里每行一个 `account:password`，只有一条时整份文件就是
那一条的密码，权限设成 `0600`。启动脚本把它传成 `--password-file`，没有配文件
时才传 `--password`，只配了后者的机器照旧能用。`/etc/config/sdautologin` 也按
`0600` 安装。

留空的选项不会往下传，这时由 `config.json` 决定，那份文件是设置页写的。路由器没有
显示器，可以在它服务的网络里打开设置页：

```sh
uci set sdautologin.main.settings=0.0.0.0:8088
uci commit sdautologin
/etc/init.d/sdautologin restart
```

然后打开 `logread -e SDAutoLogin` 打印的地址，把里面的 `127.0.0.1` 换成路由器应答的地址：
页面在所有接口上都提供服务，但那条控制台输出里写的是回环那个（地址走标准错误，由 procd 交给
`logd`）。只给端口不行，可用的地址是日志里最新出现的那条。地址不是回环时，token 就是唯一的
保护，请让它留在可信网络里，或者用隧道访问。

`/etc/config/sdautologin` 是声明过的配置文件，升级时里面的账号会保留；`config.json`
放在 `/etc/sdautologin`，它位于 overlay 上，重启和升级都留得住。

日志文件在这里默认关闭：程序把同样的行写进控制台，procd 把它们交给 `logd`，
`logread -e SDAutoLogin` 再从内存里读出来。想让日志落到文件里就打开它，代价是日志
长到上限后最多占八兆闪存：

```sh
uci set sdautologin.main.log_file=1
uci commit sdautologin
/etc/init.d/sdautologin restart
```

每次检测的明细在这里默认是**关**的，路由器要的正是这样：`quiet` 在 UCI 文件里出厂为
`1`，init 脚本只要这个选项不是 `0` 就传 `--quiet`，于是一次检测只写报告状态变化的
那一行。（程序自己的默认正相反——`verboseLog` 是开着的——把它关掉的正是这个 init
脚本。）明细打开后默认每 15 秒一行，一小时内就会填满 logd 的环形缓冲，把其它服务的
日志挤出去。排查登录失败时要看它：把 `quiet` 设成 `0`，脚本就不再传 `--quiet`——
`quiet` 就是程序 `--quiet` 的 UCI 名字，它把 `verboseLog` 置为假。

```sh
uci set sdautologin.main.quiet=0
uci commit sdautologin
/etc/init.d/sdautologin restart
```

### 编进固件镜像

路由器也可以出厂就带着它，不必事后安装。`packaging/openwrt/Makefile` 就是为此
准备的 OpenWrt 包，它需要的 Go 构建系统来自 packages 源：

```sh
cd $OPENWRT
./scripts/feeds update packages
./scripts/feeds install golang
mkdir -p package/sdautologin
cp -r /path/to/SDAutoLogin/packaging/openwrt/. package/sdautologin/
make menuconfig          # Network -> sdautologin
```

它把程序**不压缩**装进去：squashfs 会把里面的东西压一遍，而且压得比 gzip 好
（这个程序约 2.1 MiB 对 2.9 MiB）。启动脚本和 UCI 配置，跟上面那个包安装的是同样
两个文件。

## `dist/` 里有什么，一次发布还需要什么

`dist/` 是构建产物的目录，不是一次发布。本分支切出来时的那棵树里，它装着**两份不同的
构建**，外加两个不属于任何发布物的文件——上传之前值得先知道：

- 十五个可执行文件是从本分支自己的提交构建的，自己也会这么说（`1.3.4-alpha.2+23fb901`）；
- `dist/packages/` 里是六种格式用 `v1.3.0-alpha.2` 那个 tag 的提交（`4148562`，10 月 14 日）
  打出来的——可执行文件重建时这些包没有跟着重建，所以目录里混着两棵树；
- **没有** `dist/packages/SHA256SUMS.sig`。`verify` 会拒绝这样的目录：*"… is not there:
  the packages are not signed, and nothing unsigned is published (run sign)"*。
  `SHA256SUMS` 本身与旁边的包是自洽的，所以问题在「缺签名 + 混着两次构建」，不在摘要；
- `dist/config.json` 与 `dist/logs/` 是从那个目录启动程序留下的设置与日志，不属于任何
  发布物。那里的日志里还有两个设置页 token，是 `1.3.4-alpha.2+4148562` 那个构建打印的
  ——与那些包来自同一次构建，也在**把 token 挡在日志之外**之前。那些运行早已结束：
  token 已失效，那份 `config.json` 的账号列表也是空的。但整个目录被原样复制时，它们
  仍然会跟着走。

所以：不要照现状上传 `dist/`，也不要从它里面装程序——躺在那儿的文件来自最后一次构建的那个提交。

一次发布是七步，按这个顺序：

1. **把这一版的节写进 `CHANGELOG.md`**，标题形如 `## v<版本> - <日期>`，也就是文件里
   今天那条 `## v1.3.0 - 2026-11-02` 的写法：`v` 加上版本号，再接日期。只有
   `## Unreleased` 不够——release 正文从那个文件里读，找不到这一版的节，运行会拒绝发布。
2. **先做两份窗口构建，再重建全部安装包。** 先做是因为 `packages` 会把它们拷到包旁边、
   没有它们就拒绝打包：`go run ./tools/build app` 与 `go run ./tools/build app-windows`。
   然后 `go run ./tools/build packages`。先清空 `dist/packages/`：上一版的产物留在那里会让
   `verify` 拒绝整个目录 —— 一次发布里，同一种格式与架构只允许一个包。
3. **回读整个目录**：`go run ./tools/build verify`。它需要 `dpkg-deb`、`rpm`、`bsdtar`；
   缺哪个会点名，而一个包都没核成的运行算失败。这一步在两次签名之前、而不是之后：
   `verify` 会把所有包再打一遍，也就是把程序重新构建一次，签在它之前的东西会被它打掉。
4. **签 Windows 二进制**：配了证书就跑 `go run ./tools/build codesign`。没配时它打印
   `codesign skipped: no certificate configured` 并成功退出，tag 上的工作流就是这样。
   配了时它还会把清单和 `SHA256SUMS` 重写一遍，因为它重打的压缩包已经不是那些摘要说的
   文件了；见[签名 Windows 二进制](#签名-windows-二进制)。
5. **签清单**，用这个构建所携带的那把密钥：
   `SDAUTOLOGIN_SIGNING_KEY=$(cat ~/.config/sdautologin/signing.key) go run ./tools/build sign`。
   它签名之前会把 `SHA256SUMS` 重写一遍，并在旁边写出 `SHA256SUMS.sig`；密钥与
   `internal/update/publickey.go` 里那把不一致时它拒绝。它是这几步里最靠后的一步：
   之后再重写清单，签名就没了，而发布物要么两个都有、要么两个都没有。
6. **把运行期文件拿走**：`dist/config.json` 与 `dist/logs/` 不是发布材料。
7. **在 `main` 的尖端那个提交上打 tag**（`taggate` 的规则），并把上面那两条仓库规则配好。
   然后推 tag，工作流自己会打包、签名、核对、发布。那次运行手里没有证书，也不签
   Windows 构建：它保持「打包、签清单、核对」的顺序，用不到 `codesign`。
   **从打完 tag 到发布完成之间，不要再往 `main` 推任何东西。** tag 之后落地的提交会把尖端
   挪走，`taggate` 随即拒绝那次运行 —— 有一个候选版就是这么白跑一轮、在第一步失败的。

## 已知限制：macOS 与 BSD 上的访问控制列表

`internal/config` 与 `internal/term` 现在都能在 macOS 与 BSD 上编译，构建门禁也会证明
这件事（每次 `go run ./tools/build test` 都会为 `darwin/arm64` 与 `freebsd/amd64`
各编译一遍这两包）。`internal/config` 在那些系统上做不到的是**读访问控制列表**：vendored 的 `golang.org/x/sys` 只带了 `windows`
子包，而 Linux 构建用的那条 ACL 查询（读 `system.posix_acl_access` 扩展属性）在这些系统
的标准库里没有等价物。于是那些构建走保守分支，把访问控制列表的状态报成**未知**。

在这三种系统上，这意味着：

- 文件写成 `0600`，被看到时若他人可读会被收紧；属主不是本人的文件仍然拒绝，别人可写的
  目录仍然会报出来——这部分没变，也在检查之列；
- **但叠在这些模式位之上、额外给了别人权限的访问控制列表读不出来**，所以程序不会声称
  这个目录是私有的。它写的那行原话是：*"… could not be asked whether it carries an
  access list of its own, so who can read it cannot be confirmed from here"*。它是日志里的
  一条警告；命令行加 `--save` 的那一次也会打到终端上。它不在设置页上。
- 「模式位是 `0700`」与「目录是私有的」不是同一句话：在这些系统上，访问控制列表可以超出
  模式位所表示的范围，而这个构建看不见它。另外要说清：目录的模式位是**创建目录时**设的，
  不是每次启动都重设；文件则是每次启动都收紧。

**这在 macOS 与 BSD 上是预期行为，不是故障报告。** 这个程序的任何构建都读不了那些列表，
所以在这些系统上每次启动都会写那一行：它是检查在说明自己没能确认什么，不是发现了问题。
只有本人在用的机器什么都不必做。

要看的是那行里点名的文件，命令每个家族各一条：macOS 上用 `ls -le`，它把访问控制列表的条目
印在模式位旁边（只用 `ls -l` 时，带列表的文件在这几位后面多一个 `+`）；BSD 族用 `getfacl`，
印的是同一份列表。

列表里真有让别的账号读这个文件的条目，就把它去掉：macOS 上 `chmod -N` 清掉整份列表，BSD 族
上是 `setfacl -b`。要紧的是 `config.json`，它的口令是明文存的。模式位该检查、该收紧的每次
启动照做，所以那行留下的唯一问题，正好是模式位回答不了的那个。

要彻底解决，只能是下面两种改动之一，都需要一个依赖或新代码，而不是改文档：把
`golang.org/x/sys/unix` vendor 进来（它在 darwin 与 BSD 族上提供 `Getxattr`），用它做
ACL 查询；或者按家族直接写 `syscall`（darwin 上是 `getxattr`，BSD 族上是
`extattr_get_link` 或 `acl` 系列）。在其中一个落地之前，这些系统上的副本请按
「权限已收紧、额外 ACL 未核实」对待。
