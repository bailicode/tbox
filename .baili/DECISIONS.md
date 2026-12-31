# 决策、变更与护栏台账

> 记录“为什么这么选”、中途变更、关键实现取舍，以及验证阶段沉淀的永久护栏。

## 记录列表

### [2026-12-27] 立项拍板：Tbox v2 纯 CLI 架构与 Strict 护栏
- **护栏档位**：`strict`（原因：跨 6 个 OS/Arch 目标的多模块运维 CLI 工具，必须用自动化门禁锁死零 CGO、退出码语义与交叉编译兼容性）。
- **关键选型**：
  - 模块路径统一归属 `github.com/bailicode/tbox`（`go 1.25.0`，满足 `golang.org/x/sys v0.46.0` 最低 Go 版本声明）。
  - 仅保留 3 个纯 Go 核心依赖：`github.com/spf13/cobra v1.10.2`、`gopkg.in/yaml.v3 v3.0.1`、`golang.org/x/sys v0.46.0`。
  - 采用线程安全 `cli.Register(groupID, Builder)` 插件注册机制，使 `net`/`sys`/`file`/`dev` 四大领域共 16 个子命令（`port`,`ip`,`probe`,`proxy`,`fs` / `sys`,`ps`,`du`,`tail`,`watch` / `cp`,`hash`,`pass` / `ts`,`codec`,`json`）可完全解耦并行开发，互不争抢 `root.go`。
  - 明确砍掉 Web UI 与 `share` 功能（局域网互传改由 LanBeam 承担），专注纯终端与管道体验。
- **永久护栏**：
  - 退出码统一收敛为 `ExitOK(0)`、`ExitError(1)`、`ExitUsage(2)`、`ExitConflict(3)`、`ExitCanceled(4)`（`watch -t` 单次超时沿用 Unix 惯例返回 `124`），`internal/` 内严禁出现 `os.Exit` 或 `log.Fatal`。
  - `Table` 渲染不输出边框字符，内置东亚 CJK 宽字符对齐与双空格列间距，确保 `stdout` 可直接被 `awk`/`grep` 管道消费。

### [2026-12-28] 标志冲突消解：`-d` / `-L` 约定
- **背景**：根命令持久化全局标志 `-d, --debug` 会与部分子命令的直觉短选项冲突。
- **决策**：
  - `tbox du` 的目录遍历深度短选项定为 `-L, --depth`（仿 `tree -L`），避免与全局 `-d, --debug` 冲突。
  - `tbox codec b64` / `codec url` / `codec hex` 三个编解码叶子命令将 `-d` 局部覆写为 `--decode`（契合 `base64 -d` 肌肉记忆），同时显式保留长选项 `--debug` 用于调试输出。
  - `tbox cp` 将旧版 v1 的 `--desc` 保留为隐藏别名（`MarkHidden`），向后兼容旧脚本而不污染新版 `--help`；同时将冲突策略默认改为 `rename`、默认保留相对目录结构，`pass` 默认不落盘 `password.txt`（需显式 `-o`/`-f`，权限 `0600`）。

### [2026-12-28] 数据精度与离线能力护栏
- **决策**：
  - `tbox json` 与 `tbox codec jwt` 全程使用 `json.Number` 保持 64 位整数（如雪花 ID、uint64 边界值）在格式化、排序、路径取值与 JSON/YAML 互转中的完全无损；`tbox ip cidr` 使用 `math/big` + `json.Number` 精确表示 IPv6 `/64` 主机数。
  - `tbox ts` 嵌入标准库 `time/tzdata`，确保在精简容器或无系统 tzdata 的 Windows 环境下仍可离线解析全部 IANA 时区。
  - `tbox pass` 严格使用 `crypto/rand` + 拒绝采样（零模偏差），禁止使用 `math/rand`。
- **永久护栏（验收补强）**：
  - `tbox watch` 启用 `SetInterspersed(false)`，确保 `<cmd>` 之后的子命令标志（如 `git status -s`）原样透传不被 Cobra 吞掉；超时强制清理整个子进程树（Windows Job Object / Unix 进程组），避免 shell 模式遗留孤儿进程。
  - `tbox du` 在 Windows 上识别 NTFS Reparse Point / Junction，避免目录循环导致无限递归。

### [2026-12-28] 多模型并行 Swarm 协作与独立验证分工
- **决策**：
  - 四个领域包（`netops`、`sysops`、`fileops`、`devops`）依托 `cli.Register` 插件契约由独立作者并行实现，互不修改 `internal/cli/` 与其他领域目录。
  - 验收采用独立验证者（`verifier-app` 负责 `fileops`+`devops`，`verifier-ops` 负责 `netops`+`sysops`）执行静态护栏检查、单测、真实子进程/管道/网络端到端冒烟与 6 平台编译验证；发现问题回流原作者修复并补回归测试，由 `integrator` 汇总文档、运行最终门禁并提交。

### [2026-12-31] Landing 命令总览与命令手册融合
- **根因**：`features`（「16 个命令，四类场景」分类概览卡）与 `commands`（全部 16 个命令详解折叠模块）内容重复却被拆成两个独立章节，中间还隔着 `examples`，造成视觉割裂。
- **决策**：合并为单个 `kind: "commands"` 的「核心能力」章节——分类概览（分类名、数量 badge、命令清单、用途摘要）内嵌为 4 个折叠分组头，组内保留每命令介绍/参数/可复制示例，原「约定」两张卡收进章节底部「通用约定」双栏提示条；导航只保留一个「核心能力」入口，默认折叠不变。
- **永久护栏**：
  - `scripts/verify-landing.mjs` 新增静态检查：`kind="commands"` 章节唯一、分组必须带 `summary` 且命令必须有 `examples`；若同时存在标题含「命令/command」的 `kind="cards"` 概览章节直接报 ERROR，防止再次拆成两段。
  - 同脚本新增 CSS 护栏：启用 `renderCommands` 时 `.cmd-groups` 必须声明 `grid-template-columns: minmax(0, 1fr)`，防止移动端长参数/代码串撑破网格造成横向溢出。
