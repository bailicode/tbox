<p align="center">
  <img src="./assets/readme/hero.svg" width="100%" alt="Tbox（命令行程序 tbox）：16 个高频研发与运维命令，一个零 CGO 单二进制跨平台工具箱">
</p>

## 安装

```bash
# macOS / Linux（Homebrew 或一键脚本）
brew install bailicode/tap/tbox
curl -fsSL https://raw.githubusercontent.com/bailicode/tbox/main/install.sh | sh

# Windows
winget install --id bailicode.tbox --exact

# 需 Go 1.25+
go install github.com/bailicode/tbox/cmd/tbox@latest
```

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

<details>
<summary>命令详解与常用示例</summary>

### 网络与服务

#### `port` — 端口占用与安全终止

```bash
tbox port --tcp --filter nginx
tbox port kill 8080 -y -f
```

#### `ip` — 网卡、公网出口与 CIDR

```bash
tbox ip -s
tbox ip pub -t 5s --json
tbox ip cidr 10.0.0.0/22
```

#### `probe` — TCP / HTTP / TLS / DNS 诊断

```bash
tbox probe tcping 127.0.0.1:6379 -c 5 -i 300ms
tbox probe http https://api.github.com -X GET --expect-status 200
tbox probe tls github.com --warn-days 30
tbox probe dns github.com --type A,AAAA,MX,TXT
```

#### `proxy` — 双向 TCP 端口转发

```bash
tbox proxy -l 5555 -r 5174
tbox proxy -l 127.0.0.1:13306 -r 10.0.0.20:3306 --idle-timeout 5m --max-conns 64
```

#### `fs` — 本地 HTTP 静态服务

```bash
tbox fs .
tbox fs ./dist --lan -p 8080 --auth admin:secret
tbox fs ./inbox --lan --upload       # curl -T ./report.tar.gz http://<LAN-IP>:7000/upload/report.tar.gz
```

### 系统与进程

#### `sys` — 宿主机健康快照

```bash
tbox sys --disk-warn 80 --json
```

#### `ps` — 进程检索与安全终止

```bash
tbox ps node --sort mem -n 10
tbox ps "python|go" --regex --sort cpu
tbox ps kill node --all -y -f
```

#### `du` — 目录体积排行与大文件扫描

```bash
tbox du . -L 2 --top 15 --exclude node_modules,.git,dist
tbox du /var/log --min-size 10MB --ext .log,.gz
```

#### `tail` — 日志尾部读取与实时追踪

```bash
tbox tail app.log -n 50
tbox tail app.log -f --grep "ERROR|WARN" -i
tbox tail access.log -f -v "healthcheck" --max-time 30s
```

#### `watch` — 周期执行与状态等待

```bash
tbox watch --until-ok -n 500ms curl -fsS http://127.0.0.1:8080/health
tbox watch --on-change -n 2s git status -s
tbox watch -n 1s -c 5 -t 2s --shell "date && uptime"
```

### 文件与安全

#### `cp` — 条件筛选与安全批量复制

```bash
tbox cp ./logs ./backup --ext .log --after 7d --min-size 1MB --dry-run
tbox cp ./assets ./flat-out --glob "**/*.png" --flat --on-conflict skip
```

#### `hash` — 多算法摘要计算与校验

```bash
tbox hash release.tar.gz -a sha256,md5
tbox hash -r ./dist > SHA256SUMS && tbox hash -c SHA256SUMS
```

#### `pass` — 密码、Token 与 UUID 生成

```bash
tbox pass -n 3 -l 24 --no-ambiguous
tbox pass -t base64url -l 32 --prefix sk_
tbox pass uuid -n 5 --v7
```

### 研发与数据

#### `ts` — 时间戳、日期与时区互转

```bash
tbox ts 1735264000 --tz Asia/Shanghai
tbox ts -7d --sec
echo 1735264000123 | tbox ts --iso
```

#### `codec` — Base64 / URL / Hex 编解码与离线 JWT 解析

```bash
tbox codec b64 "hello world"
echo "aGVsbG8gd29ybGQ=" | tbox codec b64 -d
tbox codec url -d --query "hello+world%26x%3D1"
tbox codec hex -d "68:65:6c:6c:6f"
echo "$TOKEN" | tbox codec jwt --payload | tbox json -g uid -r
```

#### `json` — 精度无损 JSON 处理与 YAML 互转

```bash
echo '{"id":1872509384759283713,"b":1,"a":2}' | tbox json --sort-keys
tbox json -g "data.items[0].id" -r -f payload.json
tbox json -f app.json --to-yaml && tbox json -y -f config.yaml
```

</details>

[GitHub](https://github.com/bailicode/tbox) · [MIT License](LICENSE)
