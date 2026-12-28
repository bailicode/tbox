# 项目概览：Saber v2

## 一句话定位
面向开发者与运维工程师的纯命令行（Pure-CLI）、零 CGO、跨平台（Windows / Linux / macOS）日常研发与系统运维工具箱。

## 核心闭环（v2 已交付）
1. 统一 CLI 底座：单二进制 `saber` 提供四大分组 16 个核心子命令、全局 `--json` / `--no-color` / `-q,--quiet` / `-d,--debug` 标志、标准退出码（0/1/2/3/4；`watch -t` 超时返回 124）以及内置 `version`（别名 `v`）、`completion`（`bash`/`zsh`/`fish`/`powershell`）。
2. 四大领域 16 个核心子命令：
   - `net`（网络与服务）：`port`（含 `kill`）、`ip`（含 `pub`/`cidr`）、`probe`（含 `tcp`/`tcping`/`http`/`tls`/`dns`）、`proxy`、`fs`
   - `sys`（系统与进程）：`sys`、`ps`（含 `kill`）、`du`、`tail`、`watch`
   - `file`（文件与安全）：`cp`、`hash`、`pass`（含 `uuid`）
   - `dev`（研发编码与数据）：`ts`、`codec`（含 `b64`/`url`/`hex`/`jwt`）、`json`
3. 管道友好与机器可读：默认输出无边框噪点的对齐纯文本（支持 CJK 宽字符），`--json` 输出结构化 JSON，交互确认与诊断信息统一走 `stderr`，非交互环境无 `-y/--yes` 时以退出码 `4`（`ExitCanceled`）安全拒绝破坏性操作。

## 明确不做（Out of Scope）
- **不做任何 Web UI / 前端仪表盘**（纯 CLI 工具，零内嵌前端页面）。
- **不做 `share` 子命令**（不包含公网隧道、文件分享落地页或远程中继服务；局域网互传由 LanBeam 承担）。
- **不引入 CGO 依赖**（所有目标平台必须 `CGO_ENABLED=0` 静态交叉编译通过）。

## 护栏档位
- 当前档位：`strict`
- 核心门禁：`scripts/check.ps1` / `scripts/check.sh`（静态扫描 `internal/` 禁用 `os.Exit` 与 `log.Fatal`、`gofmt`、`go vet`、全量单测、6 平台 `CGO_ENABLED=0` 交叉编译校验）。

## 术语词典（统一叫法，防沟通跑偏）
| 术语 | 一句话定义 | 避免混用为 |
| :--- | :--- | :--- |
| 命令分组（Group） | Cobra 顶层四大分组 `net` / `sys` / `file` / `dev` | 嵌套子命令前缀（所有 16 个子命令均挂在根命令下按 Group 展示） |
| `CodedError` | 携带明确语义退出码（0~4，或子进程透传/124）的领域错误封装 | 直接在 `internal/` 调用进程退出函数 |
| 门禁脚本（Check Gate） | `scripts/check.ps1` 与 `scripts/check.sh` 自动化验收脚本 | 手工零散执行 `go build` |
