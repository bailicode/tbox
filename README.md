<p align="center">
  <img src="./assets/readme/hero.svg" width="100%" alt="Tbox（命令行程序 tbox）：16 个高频研发与运维命令，一个零 CGO 单二进制跨平台工具箱">
</p>

# Tbox

纯 Go、零 CGO 的跨平台命令行工具箱，命令行程序名为 `tbox`，仓库地址 [github.com/bailicode/tbox](https://github.com/bailicode/tbox)。

## 安装

### macOS / Linux

Homebrew（推荐，支持 `brew upgrade` 自动升级）：

```bash
brew install bailicode/tap/tbox
```

一键安装脚本（自动识别系统与架构并校验 SHA256，无需 Go 环境）：

```bash
curl -fsSL https://raw.githubusercontent.com/bailicode/tbox/main/install.sh | sh
```

可选环境变量：`TBOX_VERSION=2.0.0` 指定版本，`TBOX_INSTALL_DIR="$HOME/.local/bin"` 指定安装目录（默认 `/usr/local/bin`，不可写时自动回退到 `~/.local/bin`）。

### Windows

winget：

```powershell
winget install --id bailicode.tbox --exact
```

### 源码与本地构建

需要 Go 1.25+：

```bash
go install github.com/bailicode/tbox/cmd/tbox@latest
```

源码构建（Windows / Linux / macOS × amd64 / arm64，共 6 个静态产物）：

```bash
./scripts/build.sh build     # 或 .\scripts\build.bat build
./scripts/build.sh all       # 或 .\scripts\build.bat all（交叉编译 6 平台）
```

### 发布（维护者）

`git tag v2.0.0 && git push origin v2.0.0` 触发 `.github/workflows/release.yml`：构建 6 平台归档与 `checksums.txt`、创建 GitHub Release，并在配置密钥后自动更新 Homebrew tap 与提交 winget-pkgs PR。仓库 Actions Secrets 需配置 `HOMEBREW_TAP_TOKEN`（fine-grained PAT，仅授权 `bailicode/homebrew-tap` 的 `Contents: Read and write`）和 `WINGET_TOKEN`（classic PAT，勾 `public_repo`；winget-pkgs 首次提交需手动走一次 OAuth 审核）。

## 快速上手

```bash
tbox fs
tbox port 8080                    # 谁占用了 8080，支持 kill 安全终止
tbox ip -s                        # 只输出本机局域网 IP
tbox probe tcping 127.0.0.1:6379  # TCP 连通性与握手延迟
tbox hash -c SHA256SUMS           # 批量校验文件摘要
tbox ts -7d --sec                 # 7 天前的时间戳
```

## 16 个命令，四类场景

| 分类 | 命令 | 用途 |
| :--- | :--- | :--- |
| 网络与服务 | `port` `ip` `probe` `proxy` `fs` | 端口排查、网卡与 CIDR、TCP/HTTP/TLS/DNS 诊断、端口转发、本地静态服务 |
| 系统与进程 | `sys` `ps` `du` `tail` `watch` | 主机快照、进程检索与终止、目录体积排行、日志追踪、周期执行 |
| 文件与安全 | `cp` `hash` `pass` | 条件筛选复制、摘要计算与校验、密码 / Token / UUID 生成 |
| 研发与数据 | `ts` `codec` `json` | 时间戳与时区互转、Base64/URL/Hex/JWT、保精度 JSON 与 YAML 互转 |

另有 `version`（别名 `v`）与 `completion`（bash / zsh / fish / powershell）。

## 约定

- **管道友好**：业务结果写 `stdout`，错误、警告与调试信息写 `stderr`；所有命令支持 `--json` 输出结构化结果，另有 `-q/--quiet`、`--no-color`、`-d/--debug`。
- **安全默认**：`port kill`、`ps kill` 拒绝终止系统关键进程与自身；非交互环境必须显式传 `-y`，否则退出码 `4`。
- **退出码**：`0` 成功 · `1` 运行错误 · `2` 用法错误 · `3` 冲突或策略拒绝 · `4` 取消 · `124` 超时。

## License

MIT License，详见 [LICENSE](LICENSE)。
