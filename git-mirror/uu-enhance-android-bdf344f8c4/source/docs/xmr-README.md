<div align="center">

# UU远程增强

**UU远程（`com.netease.uuremote`）本地会员能力解锁 · 基于 libxposed API 102**

[![Release](https://img.shields.io/github/v/release/MiaM1ku/uu-enhance-android?style=flat-square&logo=github&logoColor=FFFFFF&label=%E7%89%88%E6%9C%AC&labelColor=24292F&color=3B434E)](https://github.com/MiaM1ku/uu-enhance-android/releases/latest)
[![下载量](https://img.shields.io/github/downloads/MiaM1ku/uu-enhance-android/total?style=flat-square&logo=github&logoColor=FFFFFF&label=%E4%B8%8B%E8%BD%BD%E9%87%8F&labelColor=24292F&color=3B434E)](https://github.com/MiaM1ku/uu-enhance-android/releases)
[![构建状态](https://img.shields.io/github/actions/workflow/status/MiaM1ku/uu-enhance-android/build.yml?style=flat-square&logo=githubactions&logoColor=58A6FF&label=%E6%9E%84%E5%BB%BA&labelColor=24292F)](https://github.com/MiaM1ku/uu-enhance-android/actions/workflows/build.yml)
[![LINUX DO](https://img.shields.io/badge/LINUX%20DO-%E7%A4%BE%E5%8C%BA-3B434E?style=flat-square&labelColor=24292F)](https://linux.do)

[![libxposed](https://img.shields.io/badge/libxposed-API%20102-3B434E?style=flat-square&logo=android&logoColor=3DDC84&labelColor=24292F)](https://github.com/libxposed/api)
[![LSPatch](https://img.shields.io/badge/LSPatch-v1.2-3B434E?style=flat-square&logo=android&logoColor=3DDC84&labelColor=24292F)](https://github.com/JingMatrix/LSPatch)
[![Android](https://img.shields.io/badge/Android-9%2B-3B434E?style=flat-square&logo=android&logoColor=3DDC84&labelColor=24292F)](https://developer.android.com)

</div>

> 源码 / Issues / 完整说明：<https://github.com/MiaM1ku/uu-enhance-android>

> ⚠️ **仅供学习与研究用途**
>
> 本项目仅用于 Android 逆向、Xposed / libxposed 框架相关技术的学习、研究与本地测试，
> 不得用于商业用途，也不得用于任何违反软件许可或服务条款的场景。
> 请在下载后 24 小时内删除，使用产生的一切后果由使用者自行承担。

## 这是什么

重写自一份 BeanShell 脚本的 LSPosed 原生模块。所有判定都走**结构特征识别**（枚举常量名、方法参数类型、
构造器形状），不写死任何混淆类名，所以 UU远程 版本更新后模块能自己重新解析结构，不用等适配。

## 下载哪个

| 文件 | 适合谁 |
|---|---|
| `io.github.miam1ku.uuunlocker-<VersionCode>-<VersionName>.apk`（本仓库 release） | 已装 **LSPosed**（或 Vector 等支持 libxposed API 102 的框架） |
| `uuyc-<官方版本>-enhanced-<模块版本>.apk`（[源码仓库 release](https://github.com/MiaM1ku/uu-enhance-android/releases)） | 不想折腾框架：LSPatch 集成模式把模块嵌进官方 APK，装完即用，不需要 root / LSPosed / LSPatch 管理器 |

## 安装（模块版）

1. 安装 APK；
2. LSPosed 里启用「UU远程增强」，作用域勾选 **UU远程**（`com.netease.uuremote`，已在模块 `scope.list` 里固定）；
3. 强制停止 UU远程，再打开。

日志过滤关键字 `UUUnlock` 可以看到角色解析、hook 数量与自检结果：

```
UUUnlock 枚举命中 grant=vb.s key=vb.F level=y8.h state=y8.g
UUUnlock 角色解析 {grant=vb.s, key=vb.F, base=vb.v, ..., agg=Zf.a, check=Z4.a, ui=s9.E0}
UUUnlock 会员权益实例构建 15/15
UUUnlock 自检: screen_quality{end=4102444799,valid=true} ...
```

## 解锁的内容

- 画质：general / hd / bluray
- 帧率：30 / 60 / 90 / 144
- 自定义码率：200 Mbps、超级画质
- 输入与控制：键鼠映射、手柄、多通道
- 连接：中转连接、国际通道、文件传输（200 Mbps）
- 其他：隐私增强、观影模式、屏保自定义
- 「我的」页显示 **SVIP + 有效期至 2099-12-31**，并屏蔽会员到期推送

## 兼容性

- 模块：libxposed **API 102**（`minApiVersion=101`），LSPosed 1.10+ / Vector / LSPatch v1.2+
- 独立版：Android 9+（LSPatch 会把 minSdk 抬到 28）
- 目前针对 UU远程 4.50.0（versionCode 450000）验证；结构特征识别对后续版本有一定容错，但大改版可能需要更新

## 说明

- 模块只改客户端的展示与判定层，服务端权益与连接链路仍有服务端校验。
- 本仓库（`Xposed-Modules-Repo/io.github.miam1ku.uuunlocker`）的 release 由源码仓库的 GitHub Actions
  自动同步（tag 规则 `VersionCode-VersionName`），请不要手动改 release 资产。
- 独立版与官方版包名相同、签名不同，两者不能同时安装。

## 参与贡献

欢迎到源码仓库提交 Issue 和 Pull Request：<https://github.com/MiaM1ku/uu-enhance-android/issues>

反馈时请附上：

- LSPosed / LSPatch 日志里过滤 `UUUnlock` 的部分（能看到角色解析与 hook 数量）
- 如果弹「当前客户端非官方版本」，附 `adb logcat | grep -i -E "unofficial|Signature|UUUnlock"` 的输出

也欢迎在 [LINUX DO](https://linux.do) 社区交流使用心得、反馈问题。

## 友情链接

- [libxposed/api](https://github.com/libxposed/api) —— 现代 Xposed 模块 API
- [JingMatrix/LSPatch](https://github.com/JingMatrix/LSPatch) —— 免 root 的 Xposed 运行方案，独立版由它打包
- [Xposed-Modules-Repo](https://github.com/Xposed-Modules-Repo) —— Xposed 模块仓库
- [LINUX DO](https://linux.do) —— 技术交流社区
