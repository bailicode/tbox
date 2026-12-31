# 项目结构地图

> 本文件反映 Tbox v2 实际代码结构与各包文件职责，随目录、入口或命令变化同步更新。

## 技术栈
- 运行环境 / 语言：Go 1.25+（`module github.com/bailicode/tbox`，`CGO_ENABLED=0`）
- 核心依赖（严格收敛仅此三项）：
  - `github.com/spf13/cobra v1.10.2`（CLI 命令路由、分组与自动补全）
  - `gopkg.in/yaml.v3 v3.0.1`（YAML 序列化与 JSON/YAML 互转）
  - `golang.org/x/sys v0.46.0`（跨平台终端 TTY 检测与底层系统调用）

## 目录与文件职责表

### 入口与装配（`cmd/tbox/`）
| 文件 | 职责 |
| :--- | :--- |
| `main.go` | 唯一可执行入口与唯一 `os.Exit(cli.Execute())` 调用点 |
| `plugin_netops.go` | 空白导入 `internal/netops`，触发 `net` 组命令注册 |
| `plugin_sysops.go` | 空白导入 `internal/sysops`，触发 `sys` 组命令注册 |
| `plugin_fileops.go` | 空白导入 `internal/fileops`，触发 `file` 组命令注册 |
| `plugin_devops.go` | 空白导入 `internal/devops`，触发 `dev` 组命令注册 |

### CLI 公共底座（`internal/cli/`）
| 文件 | 职责 |
| :--- | :--- |
| `root.go` | 根命令构建（`NewRootCmd`）、四大命令分组、全局标志、`version` 子命令及统一执行入口（`Execute`） |
| `registry.go` | 线程安全插件注册表（`Register`、`GroupNet`/`GroupSys`/`GroupFile`/`GroupDev`） |
| `exitcode.go` | 语义退出码常量（0/1/2/3/4）、`CodedError` 与 Cobra 用法错误映射 |
| `options.go` | 全局共享选项（`GlobalOptions`）、`Debugf`、TTY 检测与安全交互确认（`Confirm`） |
| `output.go` | JSON/YAML 输出、无边框 CJK 宽字符对齐表格、字节大小格式化与解析 |
| `term_unix.go` / `term_windows.go` | Unix（`ioctl`）与 Windows（`GetConsoleMode`）终端检测实现 |
| `cli_test.go` | 底座单元测试（注册、退出码、表格对齐、确认与选项行为） |

### 网络与服务领域（`internal/netops/`）
| 文件 | 职责 |
| :--- | :--- |
| `register.go` | 向 `cli.GroupNet` 注册 `port`、`ip`、`probe`、`proxy`、`fs` |
| `port.go` | `tbox port` 与 `tbox port kill` 命令、过滤、`--check`、安全防护与输出 |
| `port_parsers.go` | 跨平台端口解析器（`parseLsof`、`parseProcNet`、`parseNetstatWindows`、`parseSS`） |
| `port_windows.go` / `port_linux.go` / `port_darwin.go` / `port_unix.go` | 各平台监听表采集（Win32 `iphlpapi.dll`、Linux `/proc/net`、macOS `lsof`）与进程终止实现 |
| `ip.go` | `tbox ip`（物理/代理 TUN/虚拟网卡识别）、`ip pub`（多端点回退）、`ip cidr`（IPv4/IPv6 大整数子网计算） |
| `probe.go` | `tbox probe`：`tcp`（别名 `tcping`）、`http`（`httptrace` 耗时拆解）、`tls`（证书与过期告警）、`dns`（含纯 Go RFC 1035 解析客户端） |
| `proxy.go` | `tbox proxy` 双向 TCP 转发（自环防护、半关闭、32KB 缓冲池、优雅退出） |
| `fs.go` | `tbox fs` 本地静态 HTTP 服务（端口自动递增、`--lan`、Basic Auth、防穿越/防重名上传） |
| `*_test.go` | 对应 5 个子命令的单元测试与集成回环测试 |

### 系统与进程领域（`internal/sysops/`）
| 文件 | 职责 |
| :--- | :--- |
| `register.go` | 向 `cli.GroupSys` 注册 `sys`、`ps`、`du`、`tail`、`watch` |
| `sys.go` / `sys_parse.go` / `pagefile_parse.go` | `tbox sys` 主机快照命令、`/proc/meminfo` 与 Windows 页面文件纯 Go 解析 |
| `sys_windows.go` / `sys_linux.go` / `sys_darwin.go` | 各平台主机/CPU/内存/Swap/磁盘统计采集 |
| `ps.go` / `ps_parse.go` | `tbox ps` 与 `tbox ps kill`（搜索、排序、安全护栏）及 `/proc/<pid>/stat` 解析 |
| `ps_windows.go` / `ps_linux.go` / `ps_darwin.go` | 各平台进程枚举与信号/进程终止 |
| `du.go` / `reparse_windows.go` / `reparse_other.go` | `tbox du` 并发目录统计、Top-N 大文件与 NTFS Reparse Point/Junction 防环路检测 |
| `tail.go` / `tail_open_windows.go` / `tail_open_other.go` | `tbox tail` 尾部倒读、实时追踪（截断/轮转重开）、正则过滤及 Windows 共享读打开 |
| `watch.go` / `watch_windows.go` / `watch_other.go` / `watch_proc_windows.go` / `watch_proc_other.go` | `tbox watch` 周期调度、`--until-ok`/`--until-fail`/`--on-change`/超时 124、跨平台 shell 构造与超时子进程树回收（Win32 Job Object / Unix 进程组） |
| `*_test.go` | 对应 5 个子命令的单元测试与跨平台解析测试 |

### 文件与安全领域（`internal/fileops/`）
| 文件 | 职责 |
| :--- | :--- |
| `register.go` | 向 `cli.GroupFile` 注册 `cp`、`hash`、`pass` |
| `cp.go` | `tbox cp` 多维筛选复制、保留层级/扁平模式、冲突重命名、防嵌套自递归及兼容隐藏别名 `--desc` |
| `hash.go` | `tbox hash` 多算法摘要（MD5/SHA1/SHA256/SHA512/CRC32）、`sha256sum` 兼容输出、`--check`（含 UTF-16/`--tag`）与 `--expect` |
| `pass.go` | `tbox pass` 与 `pass uuid`（纯 `crypto/rand` 拒绝采样、可选 `0600` 文件落盘、UUIDv4/UUIDv7） |
| `*_test.go` | 对应 3 个子命令的单元测试与边界用例 |

### 研发编码与数据领域（`internal/devops/`）
| 文件 | 职责 |
| :--- | :--- |
| `register.go` | 向 `cli.GroupDev` 注册 `ts`、`codec`、`json` |
| `ts.go` | `tbox ts` 多精度时间戳/日期/相对偏移解析与内嵌 `time/tzdata` 跨时区输出 |
| `codec.go` | `tbox codec`：`b64`/`base64`、`url`、`hex` 编解码与离线 `jwt` 检查器 |
| `json.go` | `tbox json` 基于 `json.Number` 的保精度格式化、压缩、路径查询、校验与 JSON/YAML 互转 |
| `*_test.go` | 对应 3 个子命令的单元测试与大整数保精度测试 |

### 构建、门禁与文档
| 路径 | 职责 |
| :--- | :--- |
| `README.md` | 中文使用手册、参数说明、场景示例与 v1 迁移指南 |
| `AGENTS.md` | Agent 协作与 strict 护栏指引 |
| `scripts/build.bat` / `scripts/build.sh` | Windows（无 BOM UTF-8）与 Unix（LF）本机/6 平台交叉构建脚本 |
| `scripts/check.ps1` / `scripts/check.sh` | `strict` 档位五步一键门禁（护栏扫描、`gofmt`、`go vet`、`go test`、6 平台 `CGO_ENABLED=0` 交叉编译） |

## 核心链路
1. `cmd/tbox/main.go`（唯一 `os.Exit`）→ `cli.Execute()` → `cli.NewRootCmd()` 挂载 `cli.Register` 注册的 4 组 16 个子命令 + 内置 `version` / `completion` → 业务输出写 `stdout`，错误/确认/警告/调试日志写 `stderr` → `cli.ExitCode(err)` 返回标准退出码。

## 常用命令
- 本地构建：`.\scripts\build.bat build` 或 `./scripts/build.sh build`（产物位于 `output/`）
- 全平台交叉构建：`.\scripts\build.bat all` 或 `./scripts/build.sh all`
- 一键门禁验收：`pwsh -NoProfile -File scripts/check.ps1` 或 `bash scripts/check.sh`
- 全量单元测试：`go test -count=1 ./...`

## 已知约束与雷区
- `internal/` 下所有非测试 `.go` 文件严禁出现 `os.Exit(` 或 `log.Fatal`（门禁第一关直接拦截）。
- 严禁引入 CGO 或清单外重型第三方依赖，所有代码必须通过 `windows/linux/darwin × amd64/arm64` 共 6 目标的 `CGO_ENABLED=0` 交叉编译。
- `.sh` 脚本文件必须保持 LF 换行符，`scripts/build.bat` 必须为无 BOM 的 UTF-8 编码并启用 `chcp 65001 >nul`。
- 全局 `-d` 已分配给 `--debug`：`du` 深度短选项使用 `-L`；`codec b64/url/hex` 叶子命令将 `-d` 覆写为 `--decode`（如需调试使用长选项 `--debug`）。
