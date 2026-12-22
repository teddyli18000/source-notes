#!/usr/bin/env python3
"""根据 AGP 的 output-metadata.json 生成 Release 说明（Markdown）。"""
import argparse
import json
import os

TEMPLATE = """## UU远程增强 {mod_name} ({mod_code})

目标应用：`com.netease.uuremote` {app_name}（versionCode {app_code}）；模块基于 libxposed **API 102**。

### 资产

- `io.github.miam1ku.uuunlocker-{mod_code}-{mod_name}.apk`
  LSPosed 模块本体。需要 LSPosed（或任何支持 libxposed API 102 的框架），作用域 `com.netease.uuremote`。
- `uuyc-{app_name}-enhanced-{mod_name}.apk`
  **独立运行版**：用 LSPatch 把模块直接嵌进 UU远程 官方 APK，安装即用，
  不需要 root / LSPosed / LSPatch 管理器。
  签名与官方版不同，可与官方版共存；后续覆盖升级本独立版需要签名一致（本仓库使用固定自签名 key）。

### 解锁内容

画质（general / hd / bluray）、帧率（30 / 60 / 90 / 144）、自定义码率 200 Mbps、超级画质、
键鼠与手柄、多通道、中转连接、文件传输、国际通道、隐私增强、观影模式；
「我的」页显示 SVIP + 2099-12-31，并屏蔽会员到期推送。

### 安装

```bash
# 独立版（推荐，无需框架）
adb install -r uuyc-{app_name}-enhanced-{mod_name}.apk

# 模块版（已装 LSPosed 时）
adb install -r io.github.miam1ku.uuunlocker-{mod_code}-{mod_name}.apk
```

> 独立版的签名与官方 UU远程 不同：如果手机里已经装了官方版，两者可以并存（包名相同，需先装其一再装另一个会冲突，
> 请先卸载其中一个，或直接用独立版替换官方版）。

> ⚠️ **仅供学习与研究用途**：仅用于 Android 逆向与 Xposed 框架技术的个人学习与测试，
> 不得商用，也不得用于违反服务条款的场景；请于下载后 24 小时内删除，后果自负。
"""


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--metadata", required=True, help="AGP output-metadata.json")
    ap.add_argument("--out", required=True, help="输出 Markdown 路径")
    args = ap.parse_args()

    element = json.load(open(args.metadata, encoding="utf-8"))["elements"][0]
    text = TEMPLATE.format(
        mod_name=element["versionName"],
        mod_code=element["versionCode"],
        app_name=os.environ.get("APP_NAME", "unknown"),
        app_code=os.environ.get("APP_CODE", "unknown"),
    )
    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        f.write(text)
    print(f"wrote {args.out}")


if __name__ == "__main__":
    main()
