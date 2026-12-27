# 项目结构地图

> 本文件在 `init` 创建，在目录、入口、命令发生变化时同步刷新。

## 技术栈
- 运行环境 / 语言：Go 1.25+（`module github.com/bailicode/saber`，`CGO_ENABLED=0`）
- 核心依赖（严格收敛仅此三项）：
  - `github.com/spf13/cobra v1.10.2`（CLI 命令路由、分组与补全）
  - `gopkg.in/yaml.v3 v3.0.1`（YAML 序列化/转换支持）
  - `golang.org/x/sys v0.46.0`（跨平台终端 TTY 检测与底层系统调用）

## 目录职责表
| 路径 | 职责（人话） | 关键文件 |
| :--- | :--- | :--- |
| `cmd/saber/` | 唯一可执行入口与各领域插件注册装配 | `main.go`, `plugin_*.go` |
| `internal/cli/` | CLI 公共底座：根命令、插件注册表、退出码、全局选项、JSON/YAML/CJK 表格输出、大小解析、交互确认 | `root.go`, `registry.go`, `exitcode.go`, `options.go`, `output.go` |
| `internal/netops/` | `net` 组 5 个命令实现：`port`, `ip`, `probe`, `proxy`, `fs` | Stage 2 实现 |
| `internal/sysops/` | `sys` 组 5 个命令实现：`sys`, `ps`, `du`, `tail`, `watch` | Stage 2 实现 |
| `internal/fileops/` | `file` 组 3 个命令实现：`cp`, `hash`, `pass` | Stage 2 实现 |
| `internal/devops/` | `dev` 组 3 个命令实现：`ts`, `codec`, `json` | Stage 2 实现 |
| `scripts/` | `strict` 档位跨平台门禁脚本 | `check.ps1`, `check.sh` |

## 核心链路
1. `cmd/saber/main.go`（唯一 `os.Exit` 调用点）→ `cli.Execute()` → `cli.NewRootCmd()` 挂载 `cli.Register` 注册的 4 组 16 个子命令 + 内置 `version` / `completion` → 输出至 `stdout`（错误与调试日志走 `stderr`）→ `cli.ExitCode(err)` 返回标准退出码。

## 常用命令
- 本地构建：`.\build.bat build` 或 `./build.sh build`（产物位于 `output/`）
- 全平台交叉构建：`.\build.bat all` 或 `./build.sh all`
- 检查/测试门禁：`pwsh -NoProfile -File scripts/check.ps1` 或 `bash scripts/check.sh`

## 已知约束与雷区
- `internal/` 下所有非测试 `.go` 文件严禁出现 `os.Exit(` 或 `log.Fatal`（门禁脚本第一关直接拦截）。
- 严禁引入 CGO 或清单外重型第三方依赖，所有代码必须通过 `windows/linux/darwin × amd64/arm64` 共 6 个目标的 `CGO_ENABLED=0` 编译。
- `.sh` 脚本文件必须保持 LF 换行符，`build.bat` 必须为无 BOM 的 UTF-8 编码并启用 `chcp 65001 >nul`。
