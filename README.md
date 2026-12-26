# MaaEnd Failure Reporter v0.6.0

在 MaaEnd 列表中运行两个「自定义程序」任务，即可在本机保存失败任务的截图、日志和 GitHub Issue 草稿。仍可单独输出桌面 TXT。程序不会自动上传材料。

## 基质刷取核对

首项启用 `--watch` 后，监控进程在收尾时按本轮任务 ID 核对成功和失败的基质刷取任务。分别统计进入战斗（`AutoEssenceChallengeEnter`）、战斗结束（`AutoEssenceChallengeFinished`）和框架报成功（`AutoEssenceOnSuccess`）的已完成节点，同一任务内按节点 ID 去重。点击开启挑战不算进入战斗。

- 三项次数不一致时标记「计数异常」。例如进入 3 次、结束 3 次、框架报成功 5 次，会提示可能重复计数。战斗中断、结算中断也可能造成差异。
- 有失败任务时，Issue 目录中的 `基质刷取核对.txt` 汇总本轮已观测到的基质结果。失败项的计数也会写入 Issue.md 和失败日志包的 README.txt。成功项日志不加入失败包。
- 没有失败任务但计数不一致时，仅在材料根目录生成 `MaaEnd_基质计数异常_*.txt`。不创建 Issue 目录，不触发原生日志导出。没有异常时不额外写报告。
- 计数反映框架日志中的进度，无法验证实际掉落。找不到同轮起止记录时标注待核对，日志缺行或节点名称变更可能影响结果。桌面失败清单仍采用 MXU 状态。中途强制关机可能无法完成核对。

## 安装与升级

1. 从 [GitHub Releases](https://github.com/Donowark/maaend-failure-reporter/releases/latest) 下载 Windows x64 发行包，完整解压到新目录，保留同目录的 `MaaEndFailureReporter.exe` 和 `ReporterCore.exe`。使用 Windows 11 x64、.NET Framework 4.8 和简体中文 MXU。
2. 开启 MaaEnd 本地 Web 服务，保持主窗口已还原。游戏可以遮挡 MaaEnd。请勿将 MaaEnd 最小化或收到托盘。使用游戏前台控制模式时，请关闭可能遮挡游戏的桌面通知。
3. 首尾两个自定义程序都选择新目录的 `MaaEndFailureReporter.exe`。两项均开启「等待退出」，关闭「通过 cmd 启动」和「已运行时跳过」。首项只等待监控就绪和调试准备完成，监控进程独立运行。若从 v0.5.0 升级并已使用下方参数，只要更新两个路径即可。

| 位置 | 附加参数 |
| --- | --- |
| 所有需要监控的任务之前 | `--prepare-debug --watch --instance "日常"` |
| 游戏任务之后、关机或退出之前 | `--instance "日常" --export-logs` |

两项必须使用相同的列表名或 ID，建议固定使用同一个选择器。多个 MXU 同开时两项均加上已核实的 `--port 12701` 等端口。若需指定存放根目录，首项可加 `--issue-root "D:\Reports"`。不要指定 MaaEnd 安装目录或其子目录。原参数 `--output-dir` 只影响 TXT。

## 输出

默认使用 MaaEnd.exe 所在安装目录的上一级。文件夹名格式为 `Issue-yyyyMMdd-HHmmss-xxxxxx`。使用监控开始的本地时刻，跨午夜仍属同一轮，最后六位用于区分同秒启动的列表。监控未观察到失败时不创建 Issue 文件夹。原有 TXT 模式和单独的 --prepare-debug 仍可使用。

- Issue.md 按反馈模板提供客户端、复现信息、日志、软件截图、游戏截图。附件路径是本机相对链接。在 GitHub 发帖前核对信息、上传选定附件并替换链接。
- 名称含 MXU 的 PNG 为软件窗口捕获，文件名包含列表位置、框架任务 ID、采集时间。默认每约 0.85 秒取一帧，内存保留最近三帧，发现失败后继续保留约两秒。优先在草稿中引用检测后的第一帧。相邻任务很快启动时，请检查其余帧。
- MaaEnd-debug.png 仅在首项打开调试页并识别到「保存调试图像」时留存。未捕获时请补拍版本信息。窗口截图不会自动清除软件界面上的账号或昵称。
- 名称含 Game 的 PNG 对应框架在该任务中记录的最后一张 on_error 截图，遮盖常见 UID 区域。没有对应记录时不会用其他任务的图片替代。仅在收尾时从本机原始文件匹配，若程序提前清理图片可能缺失。
- MaaEnd-logs-…-failed.zip 只包含能按本轮任务 ID 定位的连续框架日志摘录和索引，采用有限的敏感字段过滤。完整 MXU 原生分卷仍由旧核心按原先方式请求一次，单独保存在 MaaEnd 自己的 debug_exports。若调试开关未开启，窗口监控仍可工作。
- context 是检测到失败前约六秒内的调试图像候选，每项最多 12 张、12 MiB，可能涉及相邻操作，未自动打码。仅供本机复核。提交前检查.txt 记录缺失材料与诊断。不要直接上传整个目录。

## 范围及限制

本版采用 C# 窗口监控与启动器，配套 Go 核心 v0.4.0 正式版，核心诊断报告显示 v0.4.0。Watch.log 位于程序目录。首项独立启动一个不继承管道的工作进程并返回。窗口捕获优先使用 Windows Graphics Capture，失败时尝试 PrintWindow，绝不截取整块桌面作为回退。系统可能显示捕获边框。隐藏窗口、锁屏、受保护画面和部分 WebView2 渲染模式可能无法取得有效画面。

监控只向本机所属进程的接口读取状态，每约 0.9 秒轮询。状态读取失败不计为任务失败。失败依据所选列表的 failed 状态按列表项 ID 去重。接口阻塞过久可能错过失败瞬间，截图时间表示观察时间。队列重置、停止、进程退出、连续 150 次读取失败或运行超过 24 小时，将尝试收尾退出。末项通知监控结束并等待最多 10 分钟，之后交给原有导出核心。若监控被强制结束，可能只保留已有截图及初步草稿。

## 核心与构建

[核心参数和故障排查](docs/core.md) 记录了原有 TXT、调试准备和原生导出行为。`Check.cmd` 可用于检查本机接口和列表 ID。取消首项的 `--watch` 和 `--instance` 后可沿用原有首尾导出流程。

源码包不含 EXE。在 Windows 11 x64 上安装 Go 1.22 或更高版本后，使用 Windows PowerShell 在项目根目录运行以下命令。

```powershell
Set-Location src
go test ./...
go build -buildvcs=false -trimpath -ldflags="-s -w" -o ../ReporterCore.exe .
Set-Location ..
.\monitor\Build.ps1
```

`monitor\Build.ps1 -Test` 仅供开发回归使用，构建后可运行 `.\SelfTest.exe counts` 验证计数与异常输出。生成的 SelfTest.exe 不随发行包提供。发布包的 ReporterCore.exe 取自 v0.4.0 官方发行包，文件名已调整。启动器、监控与材料整理代码位于 monitor 目录。