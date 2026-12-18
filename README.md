# source-notes

## 保存仓库

编辑 [Sources 正文](https://github.com/teddyli18000/source-notes/releases/edit/sources)，在提示行下面每行填一个公开 HTTPS 仓库地址，保存。只处理本次列出的仓库，删行不会删除历史快照。保留提示行可避免 GitHub 在正文从空值变为非空时漏掉变更字段。清单不变时可在 [Sources Actions](https://github.com/teddyli18000/source-notes/actions/workflows/sources.yml) 选择 main 手动运行，保持 verify 未勾选。勾选 verify 只在临时仓库测试。

每个项目一个文件夹。打开 [SDAutoLogin](git-mirror/SDAutoLogin/) 就能看到仓库描述、原版 README 和版本列表。不同来源重名时，后来的项目目录会加上来源短哈希。

- [source/](git-mirror/SDAutoLogin/source/) 保存默认分支的完整文件树，包括许可证。子模块保留提交引用，LFS 保留指针。
- [releases/](git-mirror/SDAutoLogin/releases/) 按版本保存发行说明和上传的附件，包含预发布版。自动生成的源码压缩包保留上游链接。
- [metadata/](git-mirror/SDAutoLogin/metadata/) 保存快照信息、仓库资料、发行记录和附件校验清单。超过 90 MiB 的附件按 assets.json 中的 files 顺序拼接，再校验 SHA-256。

GitHub、GitLab.com 和兼容 Gitea API 的站点分别读取平台资料。仅有 Git 协议的站点可以保存源码，元数据标记为 Git only。单个来源失败会在运行摘要列出，其余来源继续处理。

## AIHOT 日报

[按日期浏览](ai-daily/data) · [运行记录和手动补采](https://github.com/teddyli18000/source-notes/actions/workflows/daily.yml) · [官方日报](https://aihot.news/daily) · [官方 API](https://aihot.news/agent?tab=api)

北京时间 07:37、07:53 提前排队，早到等到 08:01。08:19、10:03、16:37 补采。GitHub [可能延迟或丢弃计划任务](https://docs.github.com/en/actions/how-tos/troubleshoot-workflows)。手动运行可填 `YYYY-MM-DD`，留空取北京时间当天。

同一期的 `ai-daily/data/YYYY/MM/DD/aihot-daily.html` 和 `aihot-daily.json` 经日期、官方链接、头条和条目校验后一起提交。已有有效文件对时直接跳过。读取两份文件时可用同一个提交 SHA 固定版本。
