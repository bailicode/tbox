# 决策、变更与护栏台账

> 记录“为什么这么选”、中途变更、过夜默认假设，以及修 Bug 沉淀的永久护栏。

## 记录列表

### [2026-12-27] 立项拍板：Saber v2 纯 CLI 架构与 Strict 护栏
- **护栏档位**：`strict`（原因：跨 6 个 OS/Arch 目标的多模块运维 CLI 工具，必须用自动化门禁锁死零 CGO、退出码语义与交叉编译兼容性）。
- **关键选型**：
  - 模块路径统一归属 `github.com/bailicode/saber`（`go 1.25.0`，满足 `golang.org/x/sys v0.46.0` 最低 Go 版本声明）。
  - 仅保留 3 个纯 Go 核心依赖：`github.com/spf13/cobra v1.10.2`、`gopkg.in/yaml.v3 v3.0.1`、`golang.org/x/sys v0.46.0`。
  - 采用线程安全 `cli.Register(groupID, Builder)` 插件注册机制，使 `net`/`sys`/`file`/`dev` 四大领域共 16 个子命令（`port`,`ip`,`probe`,`proxy`,`fs` / `sys`,`ps`,`du`,`tail`,`watch` / `cp`,`hash`,`pass` / `ts`,`codec`,`json`）可完全解耦并行开发，互不争抢 `root.go`。
  - 明确砍掉 Web UI 与 `share` 功能，专注纯终端与管道体验。
- **永久护栏**：
  - 退出码统一收敛为 `ExitOK(0)`、`ExitError(1)`、`ExitUsage(2)`、`ExitConflict(3)`、`ExitCanceled(4)`，`internal/` 内严禁出现进程强退或 `log.Fatal`。
  - `Table` 渲染不输出边框字符，内置东亚 CJK 宽字符对齐与双空格列间距，确保 `stdout` 可直接被 `awk`/`grep` 管道消费。
