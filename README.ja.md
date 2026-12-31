<p align="center"><a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a></p>
<!-- トップバナー（1280×360、GitHub のダーク/ライトに自動追従） -->
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/png/readme-banner-dark-ja.png">
    <source media="(prefers-color-scheme: light)" srcset="./assets/png/readme-banner-light-ja.png">
    <img alt="Tbox Banner" src="./assets/png/readme-banner-dark-ja.png" width="100%">
  </picture>
</p>
<p align="center">
  <a href="https://github.com/bailicode/tbox/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/bailicode/tbox?display_name=tag&sort=semver&label=release&logo=github"></a>&nbsp;
  <a href="https://github.com/bailicode/tbox/releases/latest"><img alt="Latest Release Date" src="https://img.shields.io/github/release-date/bailicode/tbox?label=updated&logo=github"></a>&nbsp;
  <img alt="Go Version" src="https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white">&nbsp;
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/bailicode/tbox?label=license"></a>&nbsp;
  <img alt="Platform" src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-F9D000?logo=apple&logoColor=black">&nbsp;
  <a href="https://github.com/bailicode/homebrew-tap"><img alt="Homebrew" src="https://img.shields.io/badge/homebrew-bailicode%2Ftap-EE4E26?logo=homebrew&logoColor=white"></a>&nbsp;
  <img alt="CGO" src="https://img.shields.io/badge/CGO-0%20%28純静的%29-30B980">
</p>
<p align="center">
  <a href="https://github.com/bailicode/tbox">公式 / GitHub</a> · <a href="https://github.com/bailicode/tbox/releases">リリース</a> · <a href="https://github.com/bailicode/tbox/issues">フィードバック Issues</a> · <a href="https://github.com/bailicode/tbox/blob/main/LICENSE">MIT ライセンス</a>
</p>

## インストール

```bash
# macOS / Linux（Homebrew またはワンライン スクリプト）
brew install bailicode/tap/tbox
curl -fsSL https://raw.githubusercontent.com/bailicode/tbox/main/install.sh | sh

# Windows
winget install --id bailicode.tbox --exact

# Go 1.25+ が必要
go install github.com/bailicode/tbox/cmd/tbox@latest
```

## クイックスタート

```bash
tbox fs
tbox port 8080                    # 8080 を占有しているプロセス、安全な kill に対応
tbox ip -s                        # ローカル IP のみ出力
tbox probe tcping 127.0.0.1:6379  # TCP 接続性とハンドシェイク遅延
tbox hash -c SHA256SUMS           # ファイル ダイジェストの一括検証
tbox ts -7d --sec                 # 7 日前のタイムスタンプ
```

## 16 コマンド・4 つのカテゴリ

| カテゴリ | コマンド | 概要 |
| :--- | :--- | :--- |
| ネットワーク＆サービス | `port` `ip` `probe` `proxy` `fs` | ポート調査、NIC と CIDR、TCP/HTTP/TLS/DNS 診断、ポート転送、ローカル静的サーバー |
| システム＆プロセス | `sys` `ps` `du` `tail` `watch` | ホスト スナップショット、プロセス検索と終了、ディレクトリ容量ランキング、ログ追跡、周期実行 |
| ファイル＆セキュリティ | `cp` `hash` `pass` | 条件絞り込みコピー、ダイジェスト計算と検証、パスワード / トークン / UUID 生成 |
| 開発＆データ | `ts` `codec` `json` | タイムスタンプとタイムゾーン変換、Base64/URL/Hex/JWT、精度劣化なしの JSON と YAML 変換 |

このほか `version`（別名 `v`）と `completion`（bash / zsh / fish / powershell）を同梱。

<details>
<summary>コマンド詳細と使用例</summary>

### ネットワーク＆サービス

#### `port` — ポート使用状況と安全な終了

```bash
tbox port --tcp --filter nginx
tbox port kill 8080 -y -f
```

#### `ip` — NIC・グローバル出口と CIDR

```bash
tbox ip -s
tbox ip pub -t 5s --json
tbox ip cidr 10.0.0.0/22
```

#### `probe` — TCP / HTTP / TLS / DNS 診断

```bash
tbox probe tcping 127.0.0.1:6379 -c 5 -i 300ms
tbox probe http https://api.github.com -X GET --expect-status 200
tbox probe tls github.com --warn-days 30
tbox probe dns github.com --type A,AAAA,MX,TXT
```

#### `proxy` — 双方向 TCP ポート転送

```bash
tbox proxy -l 5555 -r 5174
tbox proxy -l 127.0.0.1:13306 -r 10.0.0.20:3306 --idle-timeout 5m --max-conns 64
```

#### `fs` — ローカル HTTP 静的サーバー

```bash
tbox fs .
tbox fs ./dist --lan -p 8080 --auth admin:secret
tbox fs ./inbox --lan --upload       # curl -T ./report.tar.gz http://<LAN-IP>:7000/upload/report.tar.gz
```

### システム＆プロセス

#### `sys` — ホスト健全性スナップショット

```bash
tbox sys --disk-warn 80 --json
```

#### `ps` — プロセス検索と安全な終了

```bash
tbox ps node --sort mem -n 10
tbox ps "python|go" --regex --sort cpu
tbox ps kill node --all -y -f
```

#### `du` — ディレクトリ容量ランキングと大容量ファイル検索

```bash
tbox du . -L 2 --top 15 --exclude node_modules,.git,dist
tbox du /var/log --min-size 10MB --ext .log,.gz
```

#### `tail` — ログ末尾の読み取りとリアルタイム追跡

```bash
tbox tail app.log -n 50
tbox tail app.log -f --grep "ERROR|WARN" -i
tbox tail access.log -f -v "healthcheck" --max-time 30s
```

#### `watch` — 周期実行と状態待機

```bash
tbox watch --until-ok -n 500ms curl -fsS http://127.0.0.1:8080/health
tbox watch --on-change -n 2s git status -s
tbox watch -n 1s -c 5 -t 2s --shell "date && uptime"
```

### ファイル＆セキュリティ

#### `cp` — 条件絞り込みと安全な一括コピー

```bash
tbox cp ./logs ./backup --ext .log --after 7d --min-size 1MB --dry-run
tbox cp ./assets ./flat-out --glob "**/*.png" --flat --on-conflict skip
```

#### `hash` — マルチアルゴリズム ダイジェストと検証

```bash
tbox hash release.tar.gz -a sha256,md5
tbox hash -r ./dist > SHA256SUMS && tbox hash -c SHA256SUMS
```

#### `pass` — パスワード・トークン・UUID 生成

```bash
tbox pass -n 3 -l 24 --no-ambiguous
tbox pass -t base64url -l 32 --prefix sk_
tbox pass uuid -n 5 --v7
```

### 開発＆データ

#### `ts` — タイムスタンプ・日付・タイムゾーン変換

```bash
tbox ts 1735264000 --tz Asia/Shanghai
tbox ts -7d --sec
echo 1735264000123 | tbox ts --iso
```

#### `codec` — Base64 / URL / Hex エンコード・デコードとオフライン JWT 解析

```bash
tbox codec b64 "hello world"
echo "aGVsbG8gd29ybGQ=" | tbox codec b64 -d
tbox codec url -d --query "hello+world%26x%3D1"
tbox codec hex -d "68:65:6c:6c:6f"
echo "$TOKEN" | tbox codec jwt --payload | tbox json -g uid -r
```

#### `json` — 精度劣化なしの JSON 処理と YAML 変換

```bash
echo '{"id":1872509384759283713,"b":1,"a":2}' | tbox json --sort-keys
tbox json -g "data.items[0].id" -r -f payload.json
tbox json -f app.json --to-yaml && tbox json -y -f config.yaml
```

</details>

[GitHub](https://github.com/bailicode/tbox) · [MIT ライセンス](LICENSE)
