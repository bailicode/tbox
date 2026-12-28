# Saber

面向开发者与运维工程师的纯命令行（Pure-CLI）、零 CGO、跨平台（Windows / Linux / macOS）日常研发与运维工具箱，单二进制集成 16 个高频子命令。

## 安装与构建

### 方式一：`go install`（需 Go 1.25+）

```bash
go install github.com/bailicode/saber/cmd/saber@latest
```

### 方式二：源码构建

```bash
# Windows (PowerShell / CMD)
.\build.bat build     # 编译本机可执行文件到 output\saber.exe
.\build.bat all       # 交叉编译全部 6 个目标平台到 output\

# Linux / macOS
./build.sh build      # 编译本机可执行文件到 output/saber
./build.sh all        # 交叉编译全部 6 个目标平台到 output/
```

全平台静态构建（`CGO_ENABLED=0`，无外部动态库依赖）覆盖 6 个目标：

| OS | Arch | 产物名称 |
| :--- | :--- | :--- |
| Windows | amd64 / arm64 | `saber-windows-amd64.exe` / `saber-windows-arm64.exe` |
| Linux | amd64 / arm64 | `saber-linux-amd64` / `saber-linux-arm64` |
| macOS | amd64 / arm64 | `saber-darwin-amd64` / `saber-darwin-arm64` |

## 全局参数与输出约定

所有子命令共享以下全局参数：

| 参数 | 短选项 | 说明 |
| :--- | :---: | :--- |
| `--json` | — | 以结构化 JSON 输出到 `stdout`，便于脚本与 `jq`/`saber json` 消费 |
| `--no-color` | — | 禁用 ANSI 颜色输出（也遵循 `NO_COLOR` 环境变量及非 TTY 自动降级） |
| `--quiet` | `-q` | 静默非必要提示信息 |
| `--debug` | `-d` | 向 `stderr` 输出调试日志 |

输出与标志约定：
- **管道友好**：业务结果写 `stdout`（无表格边框字符、支持 CJK 宽字符对齐）；错误、交互确认、警告与调试信息写 `stderr`。
- **破坏性操作防护**：`port kill`、`ps kill` 默认拒绝系统关键进程与自身进程；未传 `-y/--yes` 时在交互终端发起确认，非交互环境直接返回退出码 `4` 拒绝执行。
- **`-d` 短选项说明**：全局 `-d` 为 `--debug`，因此 `du` 的目录深度短选项使用 `-L`（`--depth`）；在 `codec b64` / `codec url` / `codec hex` 三个编解码子命令中，`-d` 专门表示 `--decode`（此时如需开启调试请使用长选项 `--debug`）。

## 退出码

| 退出码 | 常量 | 含义 | 典型场景 |
| :---: | :--- | :--- | :--- |
| `0` | `ExitOK` | 执行成功 | 正常完成、`hash --expect` / `--check` 校验通过、`watch --until-ok` 命中 |
| `1` | `ExitError` | 运行时错误或断言失败 | 网络超时、证书临期/过期、校验不匹配、`port --check` 未监听、`json --validate` 失败 |
| `2` | `ExitUsage` | 参数或用法错误 | 未知标志、缺少必填参数、非法 CIDR / 时区 / 正则表达式 |
| `3` | `ExitConflict` | 资源冲突或安全策略拒绝 | `fs --strict-port` 端口占用、`proxy` 自环、`cp` 源目标相同、尝试终止系统进程或自身 |
| `4` | `ExitCanceled` | 用户取消或非交互拒绝 | `port kill` / `ps kill` 确认输入 N，或管道/脚本中未显式传 `-y` |
| `124` | — | 单次执行超时 | `watch -t <duration>` 触发子命令超时 |

## 命令速查表

### 网络与服务（Network & Service）

| 命令 | 说明 |
| :--- | :--- |
| `port` | 查询监听/连接端口占用并安全终止对应进程（`port kill`） |
| `ip` | 查看本机物理/虚拟网卡 IP、查询公网出口 IP（`ip pub`）、计算 CIDR 子网（`ip cidr`） |
| `probe` | 连通性与诊断：`tcp`（别名 `tcping`）、`http`、`tls`、`dns` |
| `proxy` | 双向 TCP 端口转发，支持半关闭、空闲超时、最大连接数与优雅退出 |
| `fs` | 纯命令行本地 HTTP 静态文件服务，支持局域网地址提示、Basic Auth 与 CLI 上传 |

### 系统与进程（System & Process）

| 命令 | 说明 |
| :--- | :--- |
| `sys` | 跨平台宿主机健康快照（OS/内核、CPU、运行时长、内存/Swap、磁盘告警） |
| `ps` | 按内存/CPU/PID/名称检索和排序进程，并安全终止目标（`ps kill`） |
| `du` | 并发统计目录体积并列出 Top-N 大文件，自动跳过软链接与 NTFS Junction 环路 |
| `tail` | 从文件末尾分块倒读最后 N 行，支持 `-f` 实时追踪（兼容截断与日志轮转）及正则过滤 |
| `watch` | 按固定间隔重复执行命令，支持变化输出、超时控制及 `--until-ok` / `--until-fail` |

### 文件与安全（File & Security）

| 命令 | 说明 |
| :--- | :--- |
| `cp` | 按正则/Glob/扩展名/体积/修改时间筛选并安全复制，默认保留目录结构且冲突自动重命名 |
| `hash` | 计算与校验文件/目录/标准输入摘要（MD5/SHA1/SHA256/SHA512/CRC32），兼容 `sha256sum` |
| `pass` | 基于 `crypto/rand` 无模偏采样生成密码、API Token 及 UUIDv4/UUIDv7（`pass uuid`） |

### 研发编码与数据（Developer Encoding & Data）

| 命令 | 说明 |
| :--- | :--- |
| `ts` | Unix 时间戳（s/ms/us/ns）、日期字符串与相对偏移（如 `-7d`、`+2h30m`）跨时区互转 |
| `codec` | Base64（`b64`/`base64`）、URL（`url`）、Hex（`hex`）编解码与离线 JWT 解析（`jwt`） |
| `json` | 保留 64 位整精度的 JSON 格式化、压缩、路径取值、校验及 JSON/YAML 互转 |

### 内置命令

| 命令 | 说明 |
| :--- | :--- |
| `version`（别名 `v`） | 输出版本号、Git Commit、构建时间与运行平台（支持 `--json`） |
| `completion` | 生成 `bash` / `zsh` / `fish` / `powershell` 自动补全脚本 |

---

## 命令详解与常用示例

### 1. 网络与服务

#### `port` — 端口占用排查与安全终止

默认列出本机监听中的 TCP/UDP 端口；传 `--all` 可包含 `ESTABLISHED` 等连接态；`--check` 可在脚本中检测端口是否被占用（未占用时退出码 `1`）。

```bash
# 查看谁占用了 8080 端口（支持逗号查多个端口）
saber port 8080
saber port 8080,3306 --tcp

# 按进程名或地址过滤监听端口
saber port --filter nginx

# 交互确认后终止占用 8080 端口的进程；脚本中加 -y 跳过确认，-f 强制终止
saber port kill 8080
saber port kill 8080 -y -f
```

#### `ip` — 本机网卡、公网出口与 CIDR 子网

自动区分物理网卡、代理 TUN（Clash/Mihomo/Tailscale/WireGuard）与虚拟网卡（WSL/Docker/VMware/Hyper-V），即使开启全局代理也能优先给出真实局域网 IPv4。

```bash
# 查看本机网卡，或仅打印主局域网 IP 供脚本拼接
saber ip
saber ip -s

# 查询公网出口 IP（内置多端点回退，支持自定义超时或端点）
saber ip pub
saber ip pub -t 5s --json

# 计算 IPv4 / IPv6 子网掩码、广播地址与可用主机数
saber ip cidr 10.0.0.0/22
saber ip cidr 2001:db8::/64
```

#### `probe` — TCP / HTTP / TLS / DNS 诊断

提供四类运维排查子命令，全部支持 `--json` 以便接入巡检脚本。

```bash
# TCP 端口连通性与握手延迟（tcping 为 tcp 别名）
saber probe tcping 127.0.0.1:6379 -c 5 -i 300ms

# HTTP 全链路耗时拆解（DNS / TCP / TLS / TTFB / Total）并断言状态码
saber probe http https://api.github.com -X GET -H "Accept: application/json" --expect-status 200

# 检查远端 TLS 证书 SANs、套件与过期天数（默认剩 <=30 天返回退出码 1）
saber probe tls github.com --warn-days 30
saber probe tls 10.0.0.5:8443 --servername internal.example.com -k

# 并发查询 DNS 记录，或指定上游 DNS 服务器直连查询
saber probe dns github.com --type A,AAAA,MX,TXT
saber probe dns example.com --server 1.1.1.1:53
```

#### `proxy` — 双向 TCP 端口转发

零依赖 TCP 转发，支持 `:port` / `port` 简写、TCP 半关闭（`CloseWrite`）、连接池复用与信号优雅退出，自动拦截本地自环（退出码 `3`）。

```bash
# 把本地 5555 转发到本机 5174（端口简写）
saber proxy -l 5555 -r 5174

# 转发到内网服务，限制最大并发与空闲断开时间
saber proxy -l 127.0.0.1:13306 -r 10.0.0.20:3306 --idle-timeout 5m --max-conns 64
```

#### `fs` — 本地 HTTP 静态文件服务

默认绑定 `127.0.0.1:7000`（端口占用时自动向后递增最多 100 个端口，加 `--strict-port` 则占用即报错退出码 `3`）。

```bash
# 仅本机预览当前目录
saber fs .

# 暴露给局域网并开启 Basic Auth，终端 stderr 会打印本机局域网访问 URL
saber fs ./dist --lan -p 8080 --auth admin:secret

# 开启纯 CLI 文件上传（支持 POST /upload 与 PUT /upload/<name>，防路径穿越与重名覆盖）
saber fs ./inbox --lan --upload
# 上传示例：curl -T ./report.tar.gz http://<LAN-IP>:7000/upload/report.tar.gz
```

---

### 2. 系统与进程

#### `sys` — 宿主机健康快照

纯 Go 采集主机名、OS/内核、CPU 使用率、运行时长、内存/Swap 以及各磁盘分区占用。

```bash
# 查看主机快照，默认磁盘超过 85% 标记告警
saber sys

# 自定义磁盘告警阈值并输出 JSON
saber sys --disk-warn 80 --json
```

#### `ps` — 进程检索、排行与安全终止

默认按内存降序展示前 25 个进程（`--sort mem|cpu|pid|name`，`-n 0` 输出全部）。

```bash
# 按内存查看前 10 个 node 进程，或按正则查多类进程并按 CPU 排序
saber ps node --sort mem -n 10
saber ps "python|go" --regex --sort cpu

# 按精确 PID 或进程名安全终止（同名多进程必须显式传 --all）
saber ps kill 12345
saber ps kill node --all -y -f
```

#### `du` — 并发目录体积排行与大文件扫描

自动跳过软链接与 Windows NTFS Junction/Reparse Point，避免死循环。注意深度短选项是 `-L`。

```bash
# 查看当前目录下 2 层深度占用与前 15 个大文件，排除常见构建目录
saber du . -L 2 --top 15 --exclude node_modules,.git,dist

# 排查日志目录中 >=10MB 的 .log / .gz 文件
saber du /var/log --min-size 10MB --ext .log,.gz
```

#### `tail` — 日志尾部读取与实时追踪

从 EOF 分块倒读，大文件启动快；`-f` 模式支持日志被清空（truncate）或轮转（rotate）后自动重开，Windows 下使用共享读模式不阻塞写入方。

```bash
# 读取最后 50 行
saber tail app.log -n 50

# 实时追踪日志，仅看 ERROR/WARN（忽略大小写）
saber tail app.log -f --grep "ERROR|WARN" -i

# 追踪 30 秒并排除健康检查噪音
saber tail access.log -f -v "healthcheck" --max-time 30s
```

#### `watch` — 周期执行与状态等待

元信息写 `stderr`，子命令输出原样走 `stdout`；注意 `watch` 自身参数需放在 `<cmd>` 之前。

```bash
# 每 500ms 探测一次健康检查，直到返回 0 即刻退出（发布脚本等待服务就绪）
saber watch --until-ok -n 500ms curl -fsS http://127.0.0.1:8080/health

# 仅在输出发生变化时打印（适合盯构建或 git 状态）
saber watch --on-change -n 2s git status -s

# 通过系统 shell 执行复合命令，限制次数与单次超时（超时返回退出码 124）
saber watch -n 1s -c 5 -t 2s --shell "date && uptime"
```

---

### 3. 文件与安全

#### `cp` — 条件筛选与安全批量复制

默认保留相对目录结构、遇到重名自动编号重命名（`--on-conflict rename|skip|overwrite`），且自动排除嵌套在源目录内的目标目录，杜绝无限递归。

```bash
# 先用 --dry-run 预览最近 7 天修改、大于 1MB 的 .log 文件会复制到哪里
saber cp ./logs ./backup --ext .log --after 7d --min-size 1MB --dry-run

# 按 Glob 模式扁平复制到目标目录，遇到重名跳过
saber cp ./assets ./flat-out --glob "**/*.png" --flat --on-conflict skip

# 按正则筛选并允许覆盖
saber cp --src ./src --dst ./out --reg "^cmd/.*\.go$" --on-conflict overwrite
```

#### `hash` — 多算法摘要计算与校验

默认使用 `sha256`，输出格式与 GNU `sha256sum` 兼容；`-c/--check` 兼容标准格式、二进制 `*` 前缀、`--tag` 格式及 UTF-16 校验清单。

```bash
# 计算单个或多个文件的 SHA256，或同时计算多种算法
saber hash release.tar.gz
saber hash release.tar.gz -a sha256,md5

# 验证下载文件是否与官网给出的期望摘要一致（不匹配返回退出码 1）
saber hash release.tar.gz --expect e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855

# 递归生成校验清单，并执行批量校验
saber hash -r ./dist > SHA256SUMS
saber hash -c SHA256SUMS
```

#### `pass` — 安全密码、Token 与 UUID 生成

纯 `crypto/rand` + 拒绝采样（零模偏差），默认仅输出到 `stdout`，仅在显式指定 `-o`/`-f` 时以 `0600` 权限落盘。

```bash
# 生成 3 个 24 位无易混淆字符的密码
saber pass -n 3 -l 24 --no-ambiguous

# 生成带前缀的 API Token（支持 mix / num-char / char / num / hex / base64url）
saber pass -t base64url -l 32 --prefix sk_

# 生成 5 个时间有序的 RFC 9562 UUIDv7（默认 UUIDv4）
saber pass uuid -n 5 --v7
```

---

### 4. 研发编码与数据

#### `ts` — 时间戳、日期与时区互转

内嵌 `time/tzdata`，在无系统时区库的精简容器或 Windows 上也能离线解析 IANA 时区。支持自动识别秒/毫秒/微秒/纳秒及相对时间偏移。

```bash
# 查看当前时间各精度时间戳，或转换指定 Unix 时间戳到指定时区
saber ts
saber ts 1735264000 --tz Asia/Shanghai

# 相对偏移计算（常用于查 7 天前时间戳或 2.5 小时后过期时间）
saber ts -7d --sec
saber ts +2h30m --tz America/New_York --iso

# 管道转换日期字符串或毫秒时间戳
saber ts "2026-12-27 10:00:00" --tz UTC+8 --ms
echo 1735264000123 | saber ts --iso
```

#### `codec` — Base64 / URL / Hex 编解码与离线 JWT 解析

所有子命令支持位置参数或 `stdin` 管道输入；`codec jwt` 完全离线解析，不上传任何凭据，并保留 64 位大整数声明精度、计算过期状态、对 `alg=none` 向 `stderr` 告警。

```bash
# Base64 编解码（-d 为 --decode；支持 --url 与 --raw）
saber codec b64 "hello world"
echo "aGVsbG8gd29ybGQ=" | saber codec b64 -d

# URL 编码（默认按路径 RFC 3986 转 %20；加 --query 按表单空格转 +）
saber codec url "hello world/a+b"
saber codec url -d --query "hello+world%26x%3D1"

# Hex 编解码（解码自动容忍 0x 前缀、空格和冒号）
saber codec hex --upper "hello"
saber codec hex -d "68:65:6c:6c:6f"

# 离线检查 JWT 过期时间，或配合 saber json 提取载荷中的大整数用户 ID
saber codec jwt "Bearer eyJhbGciOi..."
echo "$TOKEN" | saber codec jwt --payload | saber json -g uid -r
```

#### `json` — 精度无损 JSON 处理与 YAML 互转

全程通过 `json.Number` 保留 64 位雪花 ID 等大整数精度（不会因浮点转换丢失末尾数字）。

```bash
# 从管道 JSON 中按路径提取标量字段（-r 去除字符串引号，items.# 取数组长度）
curl -s https://api.example.com/v1/orders | saber json -g "data.items[0].id" -r
saber json '{"items":["a","b","c"]}' -g "items.#" -r

# 格式化并按 Key 排序，或单行压缩
echo '{"id":1872509384759283713,"b":1,"a":2}' | saber json --sort-keys
saber json -f config.json -c

# 仅校验语法（非法时输出行列号并返回退出码 1）
saber json --validate -f payload.json

# JSON 与 YAML 双向转换
saber json -f app.json --to-yaml
saber json -y -f config.yaml
```

---

## 从 Saber v1 迁移

- **`share` 子命令已移除**：Saber v2 专注纯 CLI 研发与运维场景，不再内置公网/局域网分享落地页；局域网文件互传请直接使用 [LanBeam](https://github.com/bailicode/LanBeam)（本机临时静态分发可用 `saber fs --lan`）。
- **`cp` 更安全且保留目录结构**：旧版 `--desc` 仍作为隐藏别名兼容，但新脚本建议使用位置参数 `saber cp <src> <dst>` 或 `--dst`；v2 默认保留相对目录层级（需要旧版扁平复制请加 `--flat`），且遇到重名默认自动重命名（`--on-conflict rename`）而非静默覆盖。
- **`pass` 默认不再写 `password.txt`**：v2 默认仅打印到 `stdout`，防止敏感凭据遗留在当前工作目录；需要写入文件请显式传 `-o <file>`（或 `-f <file>`），文件权限固定为 `0600`。

## Shell 自动补全

```bash
# Bash（当前会话生效；持久化可写入 ~/.bashrc）
source <(saber completion bash)

# Zsh（确保启用 compinit，写入 fpath 目录下的 _saber）
saber completion zsh > "${fpath[1]}/_saber"

# Fish
saber completion fish | source

# PowerShell（当前会话生效；持久化可追加到 $PROFILE）
saber completion powershell | Out-String | Invoke-Expression
```

## 开发、检查与构建

本项目启用 `strict` 质量门禁，提交或发布前请运行一键检查脚本（依次执行 `internal/` 禁用 `os.Exit`/`log.Fatal` 护栏扫描、`gofmt`、`go vet`、全量单元测试、6 平台 `CGO_ENABLED=0` 交叉编译）：

```bash
# Windows (PowerShell 7+)
pwsh -NoProfile -File scripts/check.ps1

# Linux / macOS
bash scripts/check.sh
```

常用开发脚本：

```bash
# 运行全部测试
go test -count=1 ./...

# 本机 / 全平台构建与清理
.\build.bat build    # 或 ./build.sh build
.\build.bat all      # 或 ./build.sh all
.\build.bat test     # 或 ./build.sh test
.\build.bat fmt      # 或 ./build.sh fmt
.\build.bat clean    # 或 ./build.sh clean
```

## License

MIT License，详见 [LICENSE](LICENSE)。
