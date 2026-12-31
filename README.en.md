<p align="center"><a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a></p>
<!-- Top banner (1280×360, auto dark/light on GitHub) -->
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/png/readme-banner-dark-en.png">
    <source media="(prefers-color-scheme: light)" srcset="./assets/png/readme-banner-light-en.png">
    <img alt="Tbox Banner" src="./assets/png/readme-banner-dark-en.png" width="100%">
  </picture>
</p>
<p align="center">
  <a href="https://github.com/bailicode/tbox/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/bailicode/tbox?display_name=tag&sort=semver&label=release&logo=github"></a>&nbsp;
  <a href="https://github.com/bailicode/tbox/releases/latest"><img alt="Latest Release Date" src="https://img.shields.io/github/release-date/bailicode/tbox?label=updated&logo=github"></a>&nbsp;
  <img alt="Go Version" src="https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white">&nbsp;
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/bailicode/tbox?label=license"></a>&nbsp;
  <img alt="Platform" src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-F9D000?logo=apple&logoColor=black">&nbsp;
  <a href="https://github.com/bailicode/homebrew-tap"><img alt="Homebrew" src="https://img.shields.io/badge/homebrew-bailicode%2Ftap-EE4E26?logo=homebrew&logoColor=white"></a>&nbsp;
  <img alt="CGO" src="https://img.shields.io/badge/CGO-0%20(pure%20static)-30B980">
</p>
<p align="center">
  <a href="https://github.com/bailicode/tbox">Homepage / GitHub</a> · <a href="https://github.com/bailicode/tbox/releases">Releases</a> · <a href="https://github.com/bailicode/tbox/issues">Report an Issue</a> · <a href="https://github.com/bailicode/tbox/blob/main/LICENSE">MIT License</a>
</p>

## Installation

```bash
# macOS / Linux (Homebrew or one-line script)
brew install bailicode/tap/tbox
curl -fsSL https://raw.githubusercontent.com/bailicode/tbox/main/install.sh | sh

# Windows
winget install --id bailicode.tbox --exact

# Requires Go 1.25+
go install github.com/bailicode/tbox/cmd/tbox@latest
```

## Quick Start

```bash
tbox fs
tbox port 8080                    # what's on port 8080, with safe kill
tbox ip -s                        # print LAN IP only
tbox probe tcping 127.0.0.1:6379  # TCP connectivity & handshake latency
tbox hash -c SHA256SUMS           # verify file digests in batch
tbox ts -7d --sec                 # timestamp from 7 days ago
```

## 16 commands, 4 categories

| Category | Commands | What it does |
| :--- | :--- | :--- |
| Network & Services | `port` `ip` `probe` `proxy` `fs` | Port debugging, NICs & CIDR, TCP/HTTP/TLS/DNS diagnostics, port forwarding, local static server |
| System & Processes | `sys` `ps` `du` `tail` `watch` | Host snapshot, process search & kill, directory size ranking, log tailing, periodic runs |
| Files & Security | `cp` `hash` `pass` | Filtered copy, digest calculation & verification, password / token / UUID generation |
| Dev & Data | `ts` `codec` `json` | Timestamp & timezone conversion, Base64/URL/Hex/JWT, lossless JSON & YAML conversion |

Also included: `version` (alias `v`) and `completion` (bash / zsh / fish / powershell).

<details>
<summary>Command reference & examples</summary>

### Network & Services

#### `port` — port usage & safe kill

```bash
tbox port --tcp --filter nginx
tbox port kill 8080 -y -f
```

#### `ip` — NICs, public egress & CIDR

```bash
tbox ip -s
tbox ip pub -t 5s --json
tbox ip cidr 10.0.0.0/22
```

#### `probe` — TCP / HTTP / TLS / DNS diagnostics

```bash
tbox probe tcping 127.0.0.1:6379 -c 5 -i 300ms
tbox probe http https://api.github.com -X GET --expect-status 200
tbox probe tls github.com --warn-days 30
tbox probe dns github.com --type A,AAAA,MX,TXT
```

#### `proxy` — bidirectional TCP port forwarding

```bash
tbox proxy -l 5555 -r 5174
tbox proxy -l 127.0.0.1:13306 -r 10.0.0.20:3306 --idle-timeout 5m --max-conns 64
```

#### `fs` — local HTTP static server

```bash
tbox fs .
tbox fs ./dist --lan -p 8080 --auth admin:secret
tbox fs ./inbox --lan --upload       # curl -T ./report.tar.gz http://<LAN-IP>:7000/upload/report.tar.gz
```

### System & Processes

#### `sys` — host health snapshot

```bash
tbox sys --disk-warn 80 --json
```

#### `ps` — process search & safe kill

```bash
tbox ps node --sort mem -n 10
tbox ps "python|go" --regex --sort cpu
tbox ps kill node --all -y -f
```

#### `du` — directory size ranking & large-file scan

```bash
tbox du . -L 2 --top 15 --exclude node_modules,.git,dist
tbox du /var/log --min-size 10MB --ext .log,.gz
```

#### `tail` — log tailing & live follow

```bash
tbox tail app.log -n 50
tbox tail app.log -f --grep "ERROR|WARN" -i
tbox tail access.log -f -v "healthcheck" --max-time 30s
```

#### `watch` — periodic execution & state waiting

```bash
tbox watch --until-ok -n 500ms curl -fsS http://127.0.0.1:8080/health
tbox watch --on-change -n 2s git status -s
tbox watch -n 1s -c 5 -t 2s --shell "date && uptime"
```

### Files & Security

#### `cp` — filtered & safe bulk copy

```bash
tbox cp ./logs ./backup --ext .log --after 7d --min-size 1MB --dry-run
tbox cp ./assets ./flat-out --glob "**/*.png" --flat --on-conflict skip
```

#### `hash` — multi-algorithm digests & verification

```bash
tbox hash release.tar.gz -a sha256,md5
tbox hash -r ./dist > SHA256SUMS && tbox hash -c SHA256SUMS
```

#### `pass` — password, token & UUID generation

```bash
tbox pass -n 3 -l 24 --no-ambiguous
tbox pass -t base64url -l 32 --prefix sk_
tbox pass uuid -n 5 --v7
```

### Dev & Data

#### `ts` — timestamp, date & timezone conversion

```bash
tbox ts 1735264000 --tz Asia/Shanghai
tbox ts -7d --sec
echo 1735264000123 | tbox ts --iso
```

#### `codec` — Base64 / URL / Hex codecs & offline JWT parsing

```bash
tbox codec b64 "hello world"
echo "aGVsbG8gd29ybGQ=" | tbox codec b64 -d
tbox codec url -d --query "hello+world%26x%3D1"
tbox codec hex -d "68:65:6c:6c:6f"
echo "$TOKEN" | tbox codec jwt --payload | tbox json -g uid -r
```

#### `json` — lossless JSON processing & YAML conversion

```bash
echo '{"id":1872509384759283713,"b":1,"a":2}' | tbox json --sort-keys
tbox json -g "data.items[0].id" -r -f payload.json
tbox json -f app.json --to-yaml && tbox json -y -f config.yaml
```

</details>

[GitHub](https://github.com/bailicode/tbox) · [MIT License](LICENSE)
