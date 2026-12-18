# 一个不依赖浏览器的窗口：现在的样子

**结论**：这样的两份产物已经在发布链里了 —— `SDAutoLogin-app-linux-amd64` 与
`SDAutoLogin-app-windows-amd64.exe`。它们把设置页画在自己的窗口里（Linux 上是 WebKitGTK，
Windows 上是 WebView2），机器上不必装任何浏览器。**现有的十五个包一个都没变**，它们仍走浏览器。

这份文件早先是一份方案：那时窗口的代码在 `-tags webview` 后面，发布链从来没用过它，而
Linux 上它还根本构建不出来。下面写的是落地之后的样子；末尾两节是当初待定的事现在的答案，
以及这一轮明确没做的事。

## 两份产物

| | Linux | Windows |
|---|---|---|
| 文件名 | `SDAutoLogin-app-linux-amd64` | `SDAutoLogin-app-windows-amd64.exe` |
| 大小（实测，`-s -w`） | 10,732,480 B（10.2 MiB） | 9,098,752 B（8.7 MiB） |
| 同一份源码的浏览器版 | 10,612,898 B | 8,804,864 B |
| 与浏览器版之差 | +119,582 B（+117 KiB，+1.1%） | +293,888 B（+287 KiB，+3.3%） |
| 谁画页面 | WebKitGTK 4.1 | WebView2（Evergreen） |
| 要装的运行时 | `libwebkit2gtk-4.1-0`、`libgtk-3-0`（24.04 起叫 `libgtk-3-0t64`），以及它们自己依赖的 `libjavascriptcoregtk-4.1-0`、`libsoup-3.0-0` | 系统上的 WebView2 运行时；exe 旁边不带任何 DLL |
| 没有那个运行时时 | 起不来：动态链接器报缺库 | 退回浏览器，并在日志与 stderr 写一行（i18n 的 `window.noWebView2`） |

`file` 的答案：Linux 那份是 `ELF 64-bit LSB executable, x86-64 ... dynamically linked`，Windows
那份是 `PE32+ executable for MS Windows 6.01 (GUI), x86-64`。Linux 上的 `ldd` 有四行是新增的：

```text
	libwebkit2gtk-4.1.so.0 => /usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0
	libgtk-3.so.0 => /usr/lib/x86_64-linux-gnu/libgtk-3.so.0
	libjavascriptcoregtk-4.1.so.0 => /usr/lib/x86_64-linux-gnu/libjavascriptcoregtk-4.1.so.0
	libsoup-3.0.so.0 => /usr/lib/x86_64-linux-gnu/libsoup-3.0.so.0
```

两份文件都放在发布目录里、与十五个包并列，并且**在同一份 `SHA256SUMS` 里、与它一起被
`SHA256SUMS.sig` 签名**：`packages` 在写清单之前先把它们拷进 `dist/packages`
（`tools/build/windowbuilds.go`），所以清单、签名、`verify` 与 `sha256sum -c` 面对的是同一个目录里的
同一批文件。下载之后在包旁边跑一条 `sha256sum -c SHA256SUMS`：十七行全 OK，就说明两个窗口产物
也验过了。清单里少了其中一份时 `packages` 会直接失败并点名缺哪个、该跑哪条命令。

`dpkg -S` 问出来的提供者是 `libwebkit2gtk-4.1-0` 与 `libgtk-3-0t64`（同一个 `libgtk-3.so.0`；
Debian 13 上仍叫 `libgtk-3-0`，所以一份包要写 `libgtk-3-0 | libgtk-3-0t64`）。Windows 那份的导入表
只有 ADVAPI32、KERNEL32、msvcrt、ole32、SHELL32、SHLWAPI、USER32、VERSION：C/C++ 运行库是静态链
进去的，也没有 `WebView2Loader.dll` 要跟着走 —— 内置的 loader 在运行时从注册表找到系统已装的
`EmbeddedBrowserWebView.dll`。

## 怎么构建

两条命令，都是 `tools/build` 里的任务：

```sh
# Linux：本机平台，产物 dist/SDAutoLogin-app-linux-amd64
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
go run ./tools/build app

# Windows amd64，在 Linux 上交叉编译，产物 dist/SDAutoLogin-app-windows-amd64.exe
sudo apt install g++-mingw-w64-x86-64
go run ./tools/build app-windows
```

Linux 上缺开发包时 `app` 先问 `pkg-config --exists gtk+-3.0 webkit2gtk-4.1`，报的是
"install libwebkit2gtk-4.1-dev, libgtk-3-dev and pkg-config"，而不是让 cgo 去讲 pkg-config 的
搜索路径；成功时打印 `runtime: libwebkit2gtk-4.1-0, libgtk-3-0`。没有 mingw 时 `app-windows` 同
理，报的是 `g++-mingw-w64-x86-64` / `mingw-w64-gcc` 与它找过的前缀（`MINGW_PREFIX` 可以改）。
两者都是 `CGO_ENABLED=1` 加 `-tags webview`：这个 tag 选中 `internal/platform/window_webview.go`，
cgo 是 vendored 的 web view 在每个平台上都需要的。

`app` 只构建本机平台（`runtime.GOOS/GOARCH`）；在 Mac 上它构建出的是裸二进制，把二进制打成
`.app` 的是另一条命令 `app-darwin`，见下面的 [macOS](#macos代码就绪产物还没有) 一节 —— 打包
与布局已经在了，产物还没有，因为签名与公证要一个 Apple 开发者账号。

## macOS：代码就绪，产物还没有

macOS 的窗口是 WKWebView，它不是一个可以链接的库，而是一个系统 framework，所以这个构建只能在
Mac 上进行：cgo 要 macOS SDK 与一个以 darwin 为目标的编译器，而 Linux 发行版两样都不提供。做发布
机的这台 Linux 上没有 osxcross、没有 macOS runner、也没有 Apple 开发者账号，**所以这一轮没有
macOS 产物**。换来的是：一条在 Mac 上跑一次就出成品的命令，以及不需要 Mac 就能验的那一半 ——
bundle 布局、Info.plist、图标集 —— 后者已经在本机门禁里被钉住。

```sh
# 在 Mac 上，装好命令行工具（xcode-select --install）与 Go 之后：
go run ./tools/build app-darwin
```

它按顺序做三件事：

1. `CGO_ENABLED=1 GOOS=darwin GOARCH=<本机架构> go build -tags webview` →
   `dist/SDAutoLogin-darwin-<arch>`。链接的是 `-framework WebKit`，运行时不用装任何东西；
2. 打包 `dist/SDAutoLogin.app`：

   ```text
   SDAutoLogin.app/Contents/MacOS/SDAutoLogin
   SDAutoLogin.app/Contents/Info.plist
   SDAutoLogin.app/Contents/Resources/icon.iconset/icon_{16x16,16x16@2x,...,512x512@2x}.png
   ```

3. 机器上有 `iconutil`（Mac 自带）就把图标集变成 `.icns`；没有就把最后一步的命令打出来：

   ```sh
   iconutil -c icns dist/SDAutoLogin.app/Contents/Resources/icon.iconset \
       -o dist/SDAutoLogin.app/Contents/Resources/icon.icns
   ```

图标集是 10 个 PNG（16、32、32、64、128、256、256、512、512、1024 px，含 @2x 那五个），由
`internal/brand` 同一份绘制代码按尺寸现画 —— 与 Windows 的 `winres/icon.ico` 同源，所以菜单栏、
Finder 与任务栏上是同一个标。没有 `.icns` 的 `.app` 照样能启动，只是 Finder 会画一个通用图标。

Info.plist 的键，以及为什么是这一个：

| 键 | 值 | 为什么 |
|---|---|---|
| `CFBundleIdentifier` | `com.zqlhub.sdautologin` | Gatekeeper、公证票据与签名证书的 team 都按它认人；换它等于换一个应用 |
| `CFBundleExecutable` | `SDAutoLogin` | macOS 启动的就是 `Contents/MacOS` 下这个名字的文件，两个字符串必须一致 |
| `CFBundleName` | `SDAutoLogin` | Finder 与「关于本机」里显示的名字 |
| `CFBundlePackageType` | `APPL` | 没有它，这个目录就只是个目录 |
| `CFBundleIconFile` | `icon` | 指向 `Resources/icon.icns` |
| `CFBundleShortVersionString` / `CFBundleVersion` | 发布版本 | 版本号来自现有的读 tag 的机制（`tools/build` 的 `appVersion`），与其它格式同一个数 |
| `LSMinimumSystemVersion` | `12.0` | 这是 Go 工具链自己的下限，不是猜的：这个工具链产出的 darwin 二进制在 Mach-O 头里写 `LC_BUILD_VERSION minos 12.0.0` |
| `NSHighResolutionCapable` | `true` | 没有它，Retina 上按 1x 绘制 |
| `LSUIElement` | `true` | 它是托盘程序，不该在 Dock 里再占一个没有窗口的图标 |

在没有 Mac 的机器上跑同一条命令，拿到的是一段说明，而不是一屏 cgo 链接错误：

```text
$ go run ./tools/build app-darwin
== app-darwin failed: the macOS build needs a Mac or an osxcross toolchain, and this is linux/amd64 with neither: the window is cgo, and cgo for darwin needs the macOS SDK (WKWebView is a framework of the system) plus a compiler that targets it, and no Linux distribution ships those

  on a Mac:         install the Xcode command line tools (xcode-select --install), then   go run ./tools/build app-darwin
  with osxcross:    put oa64-clang/oa64-clang++ (arm64) or o64-clang/o64-clang++ (amd64) on PATH, together with the macOS SDK they were built against, then run the same command
  on this machine:  DARWIN_BINARY=<path to a binary built elsewhere> go run ./tools/build app-darwin - packs the .app bundle around that binary, which is how this bundle's layout is checked where the window cannot be compiled
exit status 1
```

想在没有 Mac 的机器上验 bundle 的样子（布局、plist、图标集），用：

```sh
DARWIN_BINARY=dist/SDAutoLogin-app-linux-amd64 go run ./tools/build app-darwin
```

它跳过编译、只把给的二进制包进 bundle。本机测试做的也是这件事（`tools/build/appdarwin_test.go`）。

### 签名与公证：要的是账号，不是代码

- **不签名的 `.app`**：从网上下载（带 quarantine 位）时，第一次打开会被 Gatekeeper 拒绝，用户得
  右键「打开」，或者 `xattr -d com.apple.quarantine SDAutoLogin.app`。自己在本机构建的不受影响。
- **签给别人用**：要**付费的 Apple Developer Program 账号**（个人 99 USD/年）与一张 Developer ID
  Application 证书：

  ```sh
  codesign --deep --options runtime --sign "Developer ID Application: <名字> (TEAMID)" SDAutoLogin.app
  ```

  `--options runtime`（hardened runtime）是下一步的前提。
- **公证**：`xcrun notarytool submit ... --wait` 通过之后 `xcrun stapler staple SDAutoLogin.app`，
  把票据钉进 bundle。这一步要账号、证书与网络。
- 这三步这台机器一样都没有，所以 macOS 产物**没有**进 `SHA256SUMS`，也没有进发布链。

### 现在的状态

**代码就绪、未产出产物。** macOS 用户今天拿到的是一条命令和它需要的全部代码（build target、bundle
布局、Info.plist、图标集），以及「要一台 Mac 自己构建」的说明。要变成「支持 macOS」，还差三件事，
都在人不在这台机器上：一台 Mac（或 osxcross + Apple SDK）、一个 Apple Developer Program 账号、
以及把签名 + 公证之后的 `.app` 接进发布流程的那次改动。
## vendor 里两处本地补丁

`vendor/` 里有两行不是上游的，都写在 [vendor/PATCHES.md](../vendor/PATCHES.md)：

1. `github.com/webview/webview_go/webview.go` 的 cgo 指令：`webkit2gtk-4.0` → `webkit2gtk-4.1`。
   这个 pin（`v0.0.0-20240831120633`）只认 4.0，而从 Ubuntu 24.04 / Debian 13 起发行版只提供
   4.1（同一套 API 的 libsoup3 后继）；vendored 的 `webview.h` 本来也是先找 4.1。
2. 同一个模块的 `libs/mswebview2/include/WebView2.h`：`#include "EventToken.h"` →
   `#include "eventtoken.h"`（保留引号，只把大小写改小）。mingw-w64 只提供小写名，而 Linux 的文件系统区分大小写，交叉编译
   第一次就死在这一行。

`go mod vendor` 会把两处都改回上游、并删掉那份说明。所以每一次门禁都读它们：
`tools/build/webview_test.go` 与 `appwindows_test.go` 在 4.0 回来、说明文件不见、或者那行 include
被改回去时变红。上游支持之后，把补丁与那几条守卫一起删掉 —— 怎么删写在 PATCHES.md 末尾。

## 托盘点击与 `--app`

- 点托盘图标打开设置页时，**优先用自己画的窗口**（`internal/tray/openpage.go`）。判据只有两条，都是构建
  与机器的事实，不是运行时的试探：这个构建带了 `webview` 标签（`embeddedAvailable()`，标签决定），
  以及这台机器画得出来（`platform.OwnWindowPreferred()`）。后者在各平台上的意思是：
  - **Linux**：`DISPLAY` 与 `WAYLAND_DISPLAY` 至少有一个非空。两个都空——ssh 会话、systemd 单元、
    没有转发显示的容器——就没有地方可画，于是**退回浏览器**，而不去开一个永远不会出现的窗口。
  - **Windows**：注册表说装了 WebView2，且它指向的 `EmbeddedBrowserWebView.dll` 真在磁盘上。WebView2
    卸载后注册表还残留的机器也走这一条（否则库会停在一个不结束的消息循环里，窗口不可见、程序不返回）。
  - **macOS**：恒可。
  退回时写一行日志（Windows 上是 `window.noWebView2` 那一句，Linux 上点名是哪两个变量都为空），然后走下面
  的浏览器路径。
- `--app` 这条路本身没改：它仍然先试自己画的窗口（这个构建里有的话），再 Chromium `--app`，最后默认
  浏览器。无显示环境的机器上它同样不会硬开一个永远不出现的窗口：内嵌窗口那道在
  `openEmbeddedWindow` 开头就返回 `errNoDisplay`，于是落到既有的回退，并且一如既往会说明是哪一种。
- 窗口在自己的线程上绘制，因为 Windows 与 macOS 上主线程的消息循环已经被托盘占着。它加载的是与
  浏览器那条路相同的回环地址，所以 token、cookie 与 `X-Auth-Token` 的规则一字不变：换掉的是谁来
  绘制页面，不是谁可以读它。

## 包：三个新的，十五个一个字节没动

一次发布里现在有十八个包。十五个是原来的服务构建（静态链接、不要任何运行时依赖、仍走浏览器），
**一个字节都没变** —— 不想要窗口的人什么都不用动。另外三个搬的是窗口构建，各按自己格式的写法声明
运行时依赖，装的时候包管理器会把 web view 一起装上：

| 格式 | 文件 | 声明 |
|---|---|---|
| deb | `sdautologin-app_<版本>-1_amd64.deb` | `Depends: libwebkit2gtk-4.1-0, libgtk-3-0 \| libgtk-3-0t64` |
| rpm | `sdautologin-app-<版本>-1.x86_64.rpm` | `Requires: libwebkit2gtk-4.1.so.0()(64bit), libgtk-3.so.0()(64bit)` |
| pacman | `sdautologin-app-<版本>-1-x86_64.pkg.tar.xz` | `depend = webkit2gtk-4.1`、`depend = gtk3` |

rpm 那份按库要、不按包名：Fedora 叫 `webkit2gtk4.1` / `gtk3`，openSUSE 叫 `libwebkit2gtk-4_1-0` /
`libgtk-3-0`，而 rpm 为每个共享库生成的 capability 两边都解析得到。

`-app` 包与普通包装的是同一个 `/usr/bin/SDAutoLogin`，所以它声明与普通包冲突（deb 上还有
`Replaces`，apt 据此接管那个文件）：一台机器只有其中一份。三个包只为构建它们的架构出（`amd64`
上），因为窗口构建是 cgo、不交叉编译。

`tools/build/windowbuilds.go` 仍然负责把裸产物拷进 `dist/packages`：清单只有一个、签名只有一份，
二十个文件（十五个包 + 三个 -app 包 + 两份裸产物）全部被 `SHA256SUMS` 与 `SHA256SUMS.sig` 覆盖。

## 这一轮没做的

1. **macOS 不在发布链上**，如上。

## 当初三件待定的事，现在的答案

| 当初的问题 | 现在 |
|---|---|
| 先做 Windows，还是两个平台一起上？ | 两个一起做了，各一个产物 |
| 允许改 vendor 里那行 pkg-config 吗？ | 允许；改法和理由写在 `vendor/PATCHES.md` |
| 内嵌窗口起来之后，托盘默认怎么走？ | 优先自己画的窗口，画不出来才退回浏览器 |
