// Generated from landing.config.json — edit config and re-run init-landing.mjs.
export const SITE = {
  "name": "Tbox",
  "slug": "bailicode/tbox",
  "tagline": "Tbox — 16 个高频研发与运维命令，一个零 CGO 静态二进制",
  "description": "纯 Go、零 CGO 的跨平台命令行工具箱，程序名 tbox：16 个网络、系统、文件与研发命令，支持 6 个平台，MIT 许可。",
  "repoUrl": "https://github.com/bailicode/tbox",
  "siteUrl": "https://bailicode.github.io/tbox/",
  "socials": {
    "github": "https://github.com/bailicode/tbox",
    "x": "https://x.com/bailicode"
  },
  "branch": "main",
  "outDir": "landing",
  "languages": [
    "zh-CN",
    "en",
    "ja"
  ],
  "defaultLanguage": "zh-CN",
  "theme": {
    "default": "light",
    "accent": ""
  },
  "features": {
    "nav": true,
    "progress": true,
    "backToTop": true,
    "themeToggle": true,
    "palette": true,
    "sectionRail": true,
    "langSwitch": true
  },
  "assets": {
    "logo": "./assets/logo-logo-app-icon.svg",
    "hero": "./assets/hero-hero.svg",
    "favicon": "./assets/favicon-logo-app-icon.svg"
  },
  "hero": {
    "promise": "16 个研发与运维命令，收进一个零 CGO 二进制",
    "lead": "Tbox 是纯 Go 跨平台命令行工具箱，程序名 tbox；覆盖网络排查、系统进程、文件安全与研发数据四类场景，管道友好、默认安全。",
    "highlights": [
      {
        "key": "16",
        "label": "个命令，四类场景"
      },
      {
        "key": "6",
        "label": "个平台静态产物（Windows / Linux / macOS × amd64 / arm64）"
      },
      {
        "key": "MIT",
        "label": "许可证，Go 1.25+ 即可安装"
      }
    ],
    "primaryCta": "复制安装命令",
    "primaryCommand": "go install github.com/bailicode/tbox/cmd/tbox@latest",
    "secondaryCta": "两步上手 ↓",
    "secondaryHref": "#quickstart"
  },
  "sections": [
    {
      "id": "quickstart",
      "navLabel": "两步上手",
      "kind": "quickstart",
      "title": "两步开始，不用读长文档",
      "lead": "复制下面两条命令，先把 tbox 装好，再跑一次端口排查。",
      "items": [
        {
          "label": "安装 tbox",
          "note": "需要 Go 1.25+",
          "command": "go install github.com/bailicode/tbox/cmd/tbox@latest"
        },
        {
          "label": "试一条命令",
          "note": "查看谁占用了 8080 端口，支持 kill 安全终止",
          "command": "tbox port 8080"
        }
      ]
    },
    {
      "id": "commands",
      "navLabel": "核心能力",
      "kind": "commands",
      "title": "16 个命令，四类场景",
      "lead": "命令分组与用途直接来自仓库 README，外加统一的管道与安全约定。",
      "notesLabel": "通用约定",
      "groups": [
        {
          "name": "网络与服务",
          "commands": [
            {
              "name": "port",
              "title": "端口排查与安全终止",
              "summary": "列出监听端口与占用进程，支持按端口、TCP/UDP 与关键字筛选；port kill 拒绝终止系统关键进程与自身，非交互环境必须显式传 -y。",
              "flags": "-a/--all · --check · --filter · --tcp/--udp · kill: -f/--force, -y/--yes",
              "examples": [
                {
                  "label": "查看 8080 端口",
                  "command": "tbox port 8080"
                },
                {
                  "label": "安全终止占用进程",
                  "command": "tbox port kill 8080 -y"
                }
              ]
            },
            {
              "name": "ip",
              "title": "网卡、公网出口与 CIDR",
              "summary": "查看本地网卡与局域网 IP；ip pub 通过多端点回退查询公网出口 IP；ip cidr 计算 IPv4/IPv6 子网范围、掩码与可用主机数。",
              "flags": "-s/--short · -4/--v4 · -6/--v6 · -a/--all · pub: --endpoint · cidr <ip/prefix>",
              "examples": [
                {
                  "label": "只输出本机局域网 IP",
                  "command": "tbox ip -s"
                },
                {
                  "label": "计算 CIDR 网段",
                  "command": "tbox ip cidr 192.168.1.10/24"
                },
                {
                  "label": "查询公网出口 IP",
                  "command": "tbox ip pub"
                }
              ]
            },
            {
              "name": "probe",
              "title": "TCP / HTTP / TLS / DNS 诊断",
              "summary": "四个子命令分别测量 TCP 握手延迟与丢包、HTTP 各阶段耗时、TLS 证书链与到期窗口、DNS 各类记录与查询耗时。",
              "flags": "tcp: -c -i -t · http: -X -H --expect-status -k · tls: --warn-days --servername · dns: --type --server",
              "examples": [
                {
                  "label": "TCP 连通性与握手延迟",
                  "command": "tbox probe tcp 127.0.0.1:6379 -c 4"
                },
                {
                  "label": "HTTP 延迟分解",
                  "command": "tbox probe http https://example.com"
                },
                {
                  "label": "TLS 证书 14 天内到期告警",
                  "command": "tbox probe tls example.com --warn-days 14"
                },
                {
                  "label": "查询 A / AAAA / MX 记录",
                  "command": "tbox probe dns example.com --type A,AAAA,MX"
                }
              ]
            },
            {
              "name": "proxy",
              "title": "双向 TCP 端口转发",
              "summary": "在本地监听地址与上游目标之间转发双向 TCP 流量，支持半关闭、拨号超时、空闲超时、最大连接数与优雅退出。",
              "flags": "-l/--listen · -r/--remote · -t/--timeout · --idle-timeout · --max-conns",
              "examples": [
                {
                  "label": "转发本地 5555 到远端 8080",
                  "command": "tbox proxy -l :5555 -r 10.0.0.2:8080"
                }
              ]
            },
            {
              "name": "fs",
              "title": "本地目录 HTTP 服务",
              "summary": "用纯 Go 共享本地目录，支持 Basic Auth、局域网绑定与命令行上传；首选端口被占用时自动顺延最多 100 个端口，--strict-port 可关闭该行为。",
              "flags": "-p/--port · --host · --lan · --auth user:pass · --upload · --strict-port",
              "examples": [
                {
                  "label": "在 7000 端口共享当前目录",
                  "command": "tbox fs . -p 7000"
                },
                {
                  "label": "开启局域网访问与上传",
                  "command": "tbox fs ./dist --lan --upload"
                }
              ]
            }
          ],
          "summary": "端口排查、网卡与 CIDR、TCP/HTTP/TLS/DNS 诊断、端口转发、本地静态服务。"
        },
        {
          "name": "系统与进程",
          "commands": [
            {
              "name": "sys",
              "title": "主机健康快照",
              "summary": "纯 Go 采集主机名、系统与内核版本、CPU 使用率、运行时长、内存与交换分区、磁盘分区，可设置磁盘告警阈值。",
              "flags": "--disk-warn 80 · --json",
              "examples": [
                {
                  "label": "查看主机快照",
                  "command": "tbox sys"
                },
                {
                  "label": "磁盘超过 80% 时告警",
                  "command": "tbox sys --disk-warn 80"
                }
              ]
            },
            {
              "name": "ps",
              "title": "进程检索、排序与安全终止",
              "summary": "按名称或正则筛选进程并按内存、CPU、PID 或名称排序；ps kill 按精确 PID 或进程名安全终止，--all 可匹配全部同名进程。",
              "flags": "--sort mem|cpu|pid|name · -n 10 · --regex · kill: -y/--yes, --all",
              "examples": [
                {
                  "label": "内存占用前 10 的 node 进程",
                  "command": "tbox ps node --sort mem -n 10"
                },
                {
                  "label": "正则筛选并按 CPU 排序",
                  "command": "tbox ps \"python|go\" --regex --sort cpu"
                },
                {
                  "label": "安全终止指定 PID",
                  "command": "tbox ps kill 1234"
                }
              ]
            },
            {
              "name": "du",
              "title": "并发目录体积排行",
              "summary": "并发扫描目录体积并列出 Top-N 大文件，安全跳过符号链接、NTFS 联结点与无权路径，支持大小、扩展名与排除规则筛选。",
              "flags": "--depth · --top · --min-size · --ext · --exclude · --json",
              "examples": [
                {
                  "label": "扫描当前目录前 15 大文件",
                  "command": "tbox du . --depth 2 --top 15"
                },
                {
                  "label": "筛选大日志并排除构建目录",
                  "command": "tbox du /var/log --min-size 10MB --ext .log,.gz --exclude node_modules,.git,dist"
                }
              ]
            },
            {
              "name": "tail",
              "title": "读取末尾与实时追踪日志",
              "summary": "从 EOF 反向按块读取最后 N 行，支持持续跟随、日志截断与轮转检测、正则包含/排除过滤及最长运行时长。",
              "flags": "-n 50 · -f/--follow · --grep · -v/--invert · -i · --max-time 30s",
              "examples": [
                {
                  "label": "查看最后 50 行",
                  "command": "tbox tail app.log -n 50"
                },
                {
                  "label": "持续跟随并过滤 ERROR / WARN",
                  "command": "tbox tail app.log -f --grep \"ERROR|WARN\" -i"
                },
                {
                  "label": "排除健康检查并最多跟随 30 秒",
                  "command": "tbox tail access.log -f -v \"healthcheck\" --max-time 30s"
                }
              ]
            },
            {
              "name": "watch",
              "title": "周期执行与变化检测",
              "summary": "按固定间隔执行命令，运行元数据写 stderr、命令输出写 stdout；支持次数/超时、成功或失败即停与输出变化时才打印，超时或中断会终止整个子进程树。",
              "flags": "-n 1s · -c 5 · -t 10s · --until-ok · --until-fail · --on-change · --shell",
              "examples": [
                {
                  "label": "每秒执行 1 次，共 5 次",
                  "command": "tbox watch -n 1s -c 5 \"echo hello\""
                },
                {
                  "label": "每 500ms 探测直到健康",
                  "command": "tbox watch --until-ok -n 500ms curl -fsS http://127.0.0.1:8080/health"
                },
                {
                  "label": "仅在输出变化时打印",
                  "command": "tbox watch --on-change -n 2s git status -s"
                }
              ]
            }
          ],
          "summary": "主机快照、进程检索与终止、目录体积排行、日志追踪、周期执行。"
        },
        {
          "name": "文件与安全",
          "commands": [
            {
              "name": "cp",
              "title": "条件筛选与安全批量复制",
              "summary": "按正则、glob、扩展名、大小与修改时间筛选文件并批量复制，默认保留相对目录结构，防止静默覆盖与嵌套自递归；--dry-run 可先预览。",
              "flags": "--src · --dst · --reg · --glob · --ext · --min-size · --max-size · --after · --before · --flat · --on-conflict · --dry-run",
              "examples": [
                {
                  "label": "预览 .go 文件筛选结果",
                  "command": "tbox cp ./src ./backup --ext .go --dry-run"
                },
                {
                  "label": "复制近 7 天的大文件并扁平存放",
                  "command": "tbox cp ./src ./out --after 7d --min-size 1MB --flat"
                },
                {
                  "label": "冲突时跳过而非覆盖",
                  "command": "tbox cp ./src ./backup --on-conflict skip"
                }
              ]
            },
            {
              "name": "hash",
              "title": "多算法摘要与校验",
              "summary": "对文件、目录或标准输入计算 MD5 / SHA1 / SHA256 / SHA512 / CRC32，输出兼容 sha256sum 的清单，支持 -c 批量校验与 --expect 单文件比对。",
              "flags": "-a md5,sha1,sha256,sha512,crc32 · -c SHA256SUMS · --expect <hex> · -r · --short · --upper",
              "examples": [
                {
                  "label": "生成 SHA256 校验清单",
                  "command": "tbox hash -r ./dist > SHA256SUMS"
                },
                {
                  "label": "批量校验文件摘要",
                  "command": "tbox hash -c SHA256SUMS"
                },
                {
                  "label": "比对单个文件摘要",
                  "command": "tbox hash app.zip --expect 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
                }
              ]
            },
            {
              "name": "pass",
              "title": "密码、Token 与 UUID 生成",
              "summary": "仅使用 crypto/rand 与无偏拒绝采样生成密码或令牌；pass uuid 生成 RFC 4122 v4 或 RFC 9562 时间有序 v7 UUID，可用 -o 以 0600 权限写入文件。",
              "flags": "-n · -l 16 · -t mix|num-char|char|num|hex|base64url · --prefix sk_ · --no-ambiguous · -o · uuid: --v7 --no-hyphen",
              "examples": [
                {
                  "label": "生成 3 个 24 位易读令牌",
                  "command": "tbox pass 3 -l 24 --no-ambiguous"
                },
                {
                  "label": "生成带前缀的 API Key",
                  "command": "tbox pass -t base64url --prefix sk_ -n 2"
                },
                {
                  "label": "生成 1 个 UUIDv7",
                  "command": "tbox pass uuid --v7 -n 1"
                }
              ]
            }
          ],
          "summary": "条件筛选复制、摘要计算与校验、密码 / Token / UUID 生成。"
        },
        {
          "name": "研发与数据",
          "commands": [
            {
              "name": "ts",
              "title": "时间戳与时区转换",
              "summary": "在秒/毫秒/微秒/纳秒 Unix 时间戳、RFC3339 日期字符串与相对表达式（now、+2h30m、-7d、+1w）之间互转，内置 IANA 时区库。",
              "flags": "--tz Asia/Shanghai · --sec · --ms · --ns · --iso · --format · --unit s|ms|us|ns",
              "examples": [
                {
                  "label": "7 天前的时间戳（秒）",
                  "command": "tbox ts -7d --sec"
                },
                {
                  "label": "指定时区查看时间戳",
                  "command": "tbox ts 1735264000 --tz Asia/Shanghai"
                },
                {
                  "label": "管道输入毫秒时间戳转 ISO",
                  "command": "echo 1735264000123 | tbox ts --iso"
                },
                {
                  "label": "相对时间转纽约时区",
                  "command": "tbox ts +2h30m --tz America/New_York"
                }
              ]
            },
            {
              "name": "codec",
              "title": "Base64 / URL / Hex / JWT 编解码",
              "summary": "可管道组合的离线编解码工具：标准或 URL-safe Base64、路径或查询串 URL 编码、Hex 编解码，以及离线解析 JWT 头/载荷与过期状态（保留 64 位整数精度）。",
              "flags": "b64: -d --url --raw · url: -d --query/--plus · hex: -d -u/--upper · jwt: --header --payload",
              "examples": [
                {
                  "label": "Base64 编码",
                  "command": "tbox codec b64 \"hello world\""
                },
                {
                  "label": "Base64 解码",
                  "command": "echo aGVsbG8gd29ybGQ= | tbox codec b64 -d"
                },
                {
                  "label": "URL 查询串编码",
                  "command": "tbox codec url --query \"hello world&x=1\""
                },
                {
                  "label": "离线查看 JWT 过期状态",
                  "command": "tbox codec jwt \"$TOKEN\""
                }
              ]
            },
            {
              "name": "json",
              "title": "JSON 格式化、查询与 YAML 互转",
              "summary": "基于 json.Number 保留 64 位雪花整数精度，支持格式化、单行压缩、点/括号路径查询、原始标量提取、语法校验与无损 JSON ↔ YAML 互转。",
              "flags": "-c/--compact · --indent · --sort-keys · -f/--file · -g/--get · -r/--raw · --validate · --to-yaml · -y/--from-yaml",
              "examples": [
                {
                  "label": "按 key 排序并格式化管道 JSON",
                  "command": "echo '{\"id\":1872509384759283713,\"b\":1,\"a\":2}' | tbox json --sort-keys"
                },
                {
                  "label": "提取路径上的原始标量",
                  "command": "tbox json -f config.json -g data.items[0].id -r"
                },
                {
                  "label": "统计数组长度",
                  "command": "tbox json '{\"items\":[\"x\",\"y\"]}' -g 'items.#' -r"
                },
                {
                  "label": "JSON 转 YAML",
                  "command": "tbox json -f app.json --to-yaml"
                },
                {
                  "label": "YAML 转 JSON 并校验",
                  "command": "tbox json --from-yaml -f config.yaml --validate"
                }
              ]
            }
          ],
          "summary": "时间戳与时区互转、Base64/URL/Hex/JWT、保精度 JSON 与 YAML 互转。"
        }
      ],
      "notes": [
        {
          "icon": "terminal",
          "title": "管道友好",
          "summary": "业务结果写 stdout，错误、警告与调试信息写 stderr。",
          "detail": "所有命令支持 --json 输出结构化结果，另有 -q/--quiet、--no-color、-d/--debug。"
        },
        {
          "icon": "shield-check",
          "title": "安全默认与退出码",
          "summary": "port kill、ps kill 拒绝终止系统关键进程与自身；非交互环境必须显式传 -y，否则退出码 4。",
          "detail": "退出码：0 成功 · 1 运行错误 · 2 用法错误 · 3 冲突或策略拒绝 · 4 取消 · 124 超时。另有 version（别名 v）与 completion（bash / zsh / fish / powershell）。"
        }
      ]
    },
    {
      "id": "examples",
      "navLabel": "命令速查",
      "kind": "quickstart",
      "title": "五条常用命令，直接复制",
      "lead": "取自 README「快速上手」，每条都可单独复制运行。",
      "items": [
        {
          "label": "端口占用",
          "note": "谁占用了 8080，支持 kill 安全终止",
          "command": "tbox port 8080"
        },
        {
          "label": "局域网 IP",
          "note": "只输出本机局域网 IP",
          "command": "tbox ip -s"
        },
        {
          "label": "TCP 探测",
          "note": "TCP 连通性与握手延迟",
          "command": "tbox probe tcping 127.0.0.1:6379"
        },
        {
          "label": "摘要校验",
          "note": "批量校验文件摘要",
          "command": "tbox hash -c SHA256SUMS"
        },
        {
          "label": "时间戳",
          "note": "7 天前的时间戳（秒）",
          "command": "tbox ts -7d --sec"
        }
      ]
    },
    {
      "id": "specs",
      "navLabel": "规格与自检",
      "kind": "specs",
      "title": "纯 Go 静态构建，本地一键自检",
      "lead": "Go 1.25+；依赖 cobra、x/sys、yaml.v3；CGO_ENABLED=0；MIT License。",
      "items": [
        {
          "command": "./scripts/build.sh test",
          "description": "运行 go vet 与全部单元测试"
        },
        {
          "command": "./scripts/build.sh all",
          "description": "交叉编译 Windows / Linux / macOS × amd64 / arm64 共 6 个静态产物"
        },
        {
          "command": "./scripts/check.sh",
          "description": "护栏扫描（禁止 internal/ 内 os.Exit / log.Fatal）、gofmt、vet、测试与 6 平台构建验收"
        },
        {
          "command": ".\\scripts\\build.bat build",
          "description": "Windows 下构建当前平台二进制到 output/"
        }
      ]
    }
  ],
  "i18n": {
    "en": {
      "网络与服务": "Network & Services",
      "端口排查与安全终止": "Inspect ports & safe kill",
      "列出监听端口与占用进程，支持按端口、TCP/UDP 与关键字筛选；port kill 拒绝终止系统关键进程与自身，非交互环境必须显式传 -y。": "List listening ports and owning processes with TCP/UDP and substring filters; port kill refuses to terminate critical system processes or itself and requires -y in non-interactive runs.",
      "查看 8080 端口": "Inspect port 8080",
      "安全终止占用进程": "Safely kill the owner",
      "网卡、公网出口与 CIDR": "Interfaces, public IP & CIDR",
      "查看本地网卡与局域网 IP；ip pub 通过多端点回退查询公网出口 IP；ip cidr 计算 IPv4/IPv6 子网范围、掩码与可用主机数。": "Inspect local interfaces and LAN IPs; ip pub queries the public egress IP with multi-endpoint fallback; ip cidr computes IPv4/IPv6 ranges, masks and usable host counts.",
      "只输出本机局域网 IP": "Print only the local LAN IP",
      "计算 CIDR 网段": "Calculate a CIDR subnet",
      "查询公网出口 IP": "Query public egress IP",
      "TCP / HTTP / TLS / DNS 诊断": "TCP / HTTP / TLS / DNS diagnostics",
      "四个子命令分别测量 TCP 握手延迟与丢包、HTTP 各阶段耗时、TLS 证书链与到期窗口、DNS 各类记录与查询耗时。": "Four subcommands measure TCP handshake latency and loss, HTTP phase timings, TLS certificate chains and expiry windows, and DNS records with lookup timing.",
      "TCP 连通性与握手延迟": "TCP reachability and handshake latency",
      "HTTP 延迟分解": "HTTP phase latency breakdown",
      "TLS 证书 14 天内到期告警": "Warn if TLS cert expires in 14 days",
      "查询 A / AAAA / MX 记录": "Query A / AAAA / MX records",
      "双向 TCP 端口转发": "Bidirectional TCP forwarding",
      "在本地监听地址与上游目标之间转发双向 TCP 流量，支持半关闭、拨号超时、空闲超时、最大连接数与优雅退出。": "Forward bidirectional TCP traffic between a local listener and an upstream target, with half-close, dial/idle timeouts, connection limits and graceful shutdown.",
      "转发本地 5555 到远端 8080": "Forward local :5555 to 10.0.0.2:8080",
      "本地目录 HTTP 服务": "Local directory HTTP server",
      "用纯 Go 共享本地目录，支持 Basic Auth、局域网绑定与命令行上传；首选端口被占用时自动顺延最多 100 个端口，--strict-port 可关闭该行为。": "Serve a local directory with pure Go, optional Basic Auth, LAN binding and CLI uploads; auto-increments up to 100 ports when busy unless --strict-port is set.",
      "在 7000 端口共享当前目录": "Serve the current directory on :7000",
      "开启局域网访问与上传": "Enable LAN access and uploads",
      "系统与进程": "System & Processes",
      "主机健康快照": "Host health snapshot",
      "纯 Go 采集主机名、系统与内核版本、CPU 使用率、运行时长、内存与交换分区、磁盘分区，可设置磁盘告警阈值。": "Collect a pure-Go snapshot of host identity, OS/kernel version, CPU usage, uptime, memory, swap and disk partitions, with a configurable disk warning threshold.",
      "查看主机快照": "Show host snapshot",
      "磁盘超过 80% 时告警": "Warn when disk usage exceeds 80%",
      "进程检索、排序与安全终止": "Process search, ranking & safe kill",
      "按名称或正则筛选进程并按内存、CPU、PID 或名称排序；ps kill 按精确 PID 或进程名安全终止，--all 可匹配全部同名进程。": "Filter processes by name or regex and rank by memory, CPU, PID or name; ps kill safely terminates by exact PID or process name, with --all for every matching name.",
      "内存占用前 10 的 node 进程": "Top 10 node processes by memory",
      "正则筛选并按 CPU 排序": "Regex filter ranked by CPU",
      "安全终止指定 PID": "Safely terminate PID 1234",
      "并发目录体积排行": "Concurrent disk usage ranking",
      "并发扫描目录体积并列出 Top-N 大文件，安全跳过符号链接、NTFS 联结点与无权路径，支持大小、扩展名与排除规则筛选。": "Scan directory usage concurrently and rank the Top-N largest files, safely skipping symlinks, NTFS junctions and inaccessible paths, with size/extension/exclude filters.",
      "扫描当前目录前 15 大文件": "Top 15 files within depth 2",
      "筛选大日志并排除构建目录": "Filter large logs, skip build dirs",
      "读取末尾与实时追踪日志": "Tail & follow logs",
      "从 EOF 反向按块读取最后 N 行，支持持续跟随、日志截断与轮转检测、正则包含/排除过滤及最长运行时长。": "Seek backwards from EOF in O(chunk) time to print the last N lines, with live following, truncation/rotation handling, regex include/exclude filters and a max duration.",
      "查看最后 50 行": "Print the last 50 lines",
      "持续跟随并过滤 ERROR / WARN": "Follow and filter ERROR / WARN",
      "排除健康检查并最多跟随 30 秒": "Exclude healthchecks, follow 30s",
      "周期执行与变化检测": "Periodic execution & change detection",
      "按固定间隔执行命令，运行元数据写 stderr、命令输出写 stdout；支持次数/超时、成功或失败即停与输出变化时才打印，超时或中断会终止整个子进程树。": "Run a command on a fixed interval, printing run metadata to stderr and output to stdout; supports count/timeout, stop-on-ok/fail and on-change printing, terminating the whole child tree on interrupt.",
      "每秒执行 1 次，共 5 次": "Run 5 times every second",
      "每 500ms 探测直到健康": "Poll every 500ms until healthy",
      "仅在输出变化时打印": "Emit output only when it changes",
      "文件与安全": "Files & Security",
      "条件筛选与安全批量复制": "Filtered safe batch copy",
      "按正则、glob、扩展名、大小与修改时间筛选文件并批量复制，默认保留相对目录结构，防止静默覆盖与嵌套自递归；--dry-run 可先预览。": "Search and copy files using regex/glob/extension/size/time filters, preserving relative paths by default while guarding against silent overwrites and self-recursion; preview with --dry-run.",
      "预览 .go 文件筛选结果": "Preview .go matches without writing",
      "复制近 7 天的大文件并扁平存放": "Copy recent large files flat",
      "冲突时跳过而非覆盖": "Skip conflicts instead of renaming",
      "多算法摘要与校验": "Multi-algorithm checksums",
      "对文件、目录或标准输入计算 MD5 / SHA1 / SHA256 / SHA512 / CRC32，输出兼容 sha256sum 的清单，支持 -c 批量校验与 --expect 单文件比对。": "Compute MD5, SHA1, SHA256, SHA512 or CRC32 for files, directories or stdin, with sha256sum-compatible manifests, -c batch verification and --expect single-target matching.",
      "生成 SHA256 校验清单": "Generate a SHA256 manifest",
      "批量校验文件摘要": "Verify file checksums in batch",
      "比对单个文件摘要": "Verify one file against a digest",
      "密码、Token 与 UUID 生成": "Passwords, tokens & UUIDs",
      "仅使用 crypto/rand 与无偏拒绝采样生成密码或令牌；pass uuid 生成 RFC 4122 v4 或 RFC 9562 时间有序 v7 UUID，可用 -o 以 0600 权限写入文件。": "Generate passwords and tokens using only crypto/rand with zero-modulo-bias rejection sampling; pass uuid emits RFC 4122 v4 or RFC 9562 time-ordered v7 UUIDs, with optional 0600 file output.",
      "生成 3 个 24 位易读令牌": "Generate 3 readable 24-char tokens",
      "生成带前缀的 API Key": "Generate prefixed API keys",
      "生成 1 个 UUIDv7": "Generate one RFC 9562 UUIDv7",
      "研发与数据": "Dev & Data",
      "时间戳与时区转换": "Timestamps & timezones",
      "在秒/毫秒/微秒/纳秒 Unix 时间戳、RFC3339 日期字符串与相对表达式（now、+2h30m、-7d、+1w）之间互转，内置 IANA 时区库。": "Convert between Unix epoch timestamps (s/ms/us/ns), RFC3339/date-time strings and relative expressions (now, +2h30m, -7d, +1w) across embedded IANA timezones and UTC offsets.",
      "7 天前的时间戳（秒）": "Timestamp from 7 days ago (seconds)",
      "指定时区查看时间戳": "Convert epoch in Asia/Shanghai",
      "管道输入毫秒时间戳转 ISO": "Pipe millisecond epoch to ISO-8601",
      "相对时间转纽约时区": "Relative offset in New York time",
      "Base64 / URL / Hex / JWT 编解码": "Base64 / URL / Hex / JWT",
      "可管道组合的离线编解码工具：标准或 URL-safe Base64、路径或查询串 URL 编码、Hex 编解码，以及离线解析 JWT 头/载荷与过期状态（保留 64 位整数精度）。": "Stdin-composable offline encoders/decoders for standard or URL-safe Base64, path or query URL escaping, Hex, and offline JWT header/payload/expiry inspection preserving 64-bit integer precision.",
      "Base64 编码": "Base64 encode",
      "Base64 解码": "Base64 decode",
      "URL 查询串编码": "Query-string URL encode",
      "离线查看 JWT 过期状态": "Inspect JWT expiry offline",
      "JSON 格式化、查询与 YAML 互转": "JSON format, query & YAML conversion",
      "基于 json.Number 保留 64 位雪花整数精度，支持格式化、单行压缩、点/括号路径查询、原始标量提取、语法校验与无损 JSON ↔ YAML 互转。": "A pipe-friendly JSON toolkit preserving 64-bit snowflake integer precision via json.Number, with pretty-printing, minification, dot/bracket path queries, raw scalar extraction, validation and lossless JSON ↔ YAML conversion.",
      "按 key 排序并格式化管道 JSON": "Pretty-print stdin JSON with sorted keys",
      "提取路径上的原始标量": "Extract a raw scalar by path",
      "统计数组长度": "Count array elements",
      "JSON 转 YAML": "Convert JSON to YAML",
      "YAML 转 JSON 并校验": "Convert YAML to JSON and validate",
      "Tbox — 16 个高频研发与运维命令，一个零 CGO 静态二进制": "Tbox — 16 everyday dev & ops commands in one zero-CGO static binary",
      "纯 Go、零 CGO 的跨平台命令行工具箱，程序名 tbox：16 个网络、系统、文件与研发命令，支持 6 个平台，MIT 许可。": "Pure-Go, zero-CGO cross-platform CLI toolkit named tbox: 16 network, system, file and dev commands across 6 platforms, MIT licensed.",
      "16 个研发与运维命令，收进一个零 CGO 二进制": "16 dev & ops commands in one zero-CGO binary",
      "Tbox 是纯 Go 跨平台命令行工具箱，程序名 tbox；覆盖网络排查、系统进程、文件安全与研发数据四类场景，管道友好、默认安全。": "Tbox is a pure-Go cross-platform CLI toolkit called tbox. It covers networking, processes, files and developer data, with pipe-friendly output and safe defaults.",
      "个命令，四类场景": "commands in 4 categories",
      "个平台静态产物（Windows / Linux / macOS × amd64 / arm64）": "static platform builds (Windows / Linux / macOS × amd64 / arm64)",
      "许可证，Go 1.25+ 即可安装": "license; install with Go 1.25+",
      "复制安装命令": "Copy install command",
      "两步上手 ↓": "Quickstart ↓",
      "两步上手": "Quickstart",
      "两步开始，不用读长文档": "Two commands to get started",
      "复制下面两条命令，先把 tbox 装好，再跑一次端口排查。": "Copy the two commands below to install tbox and run a port check.",
      "安装 tbox": "Install tbox",
      "需要 Go 1.25+": "Requires Go 1.25+",
      "试一条命令": "Try one command",
      "查看谁占用了 8080 端口，支持 kill 安全终止": "Find what holds port 8080, with safe kill support",
      "核心能力": "Capabilities",
      "16 个命令，四类场景": "16 commands, 4 categories",
      "命令分组与用途直接来自仓库 README，外加统一的管道与安全约定。": "Command groups and purposes come straight from the repository README, plus shared piping and safety conventions.",
      "全部": "All",
      "约定": "Conventions",
      "5 命令": "5 commands",
      "3 命令": "3 commands",
      "端口排查、网卡与 CIDR、TCP/HTTP/TLS/DNS 诊断、端口转发、本地静态服务。": "Port inspection, interfaces & CIDR, TCP/HTTP/TLS/DNS diagnostics, port forwarding, local static server.",
      "主机快照、进程检索与终止、目录体积排行、日志追踪、周期执行。": "Host snapshot, process search & kill, directory size ranking, log tailing, periodic execution.",
      "条件筛选复制、摘要计算与校验、密码 / Token / UUID 生成。": "Filtered copy, checksum compute & verify, password / token / UUID generation.",
      "时间戳与时区互转、Base64/URL/Hex/JWT、保精度 JSON 与 YAML 互转。": "Timestamp & timezone conversion, Base64/URL/Hex/JWT, precision-preserving JSON ↔ YAML.",
      "管道友好": "Pipe-friendly",
      "业务结果写 stdout，错误、警告与调试信息写 stderr。": "Results go to stdout; errors, warnings and debug output go to stderr.",
      "所有命令支持 --json 输出结构化结果，另有 -q/--quiet、--no-color、-d/--debug。": "Every command supports --json structured output, plus -q/--quiet, --no-color and -d/--debug.",
      "安全默认与退出码": "Safe defaults & exit codes",
      "port kill、ps kill 拒绝终止系统关键进程与自身；非交互环境必须显式传 -y，否则退出码 4。": "port kill and ps kill refuse to terminate critical system processes or themselves; non-interactive runs require -y or exit with code 4.",
      "退出码：0 成功 · 1 运行错误 · 2 用法错误 · 3 冲突或策略拒绝 · 4 取消 · 124 超时。另有 version（别名 v）与 completion（bash / zsh / fish / powershell）。": "Exit codes: 0 success · 1 runtime error · 2 usage error · 3 conflict or policy denial · 4 cancelled · 124 timeout. Also includes version (alias v) and completion (bash / zsh / fish / powershell).",
      "命令速查": "Command cheat sheet",
      "五条常用命令，直接复制": "Five common commands, ready to copy",
      "取自 README「快速上手」，每条都可单独复制运行。": "Taken from the README Quickstart; copy and run any one of them.",
      "端口占用": "Port in use",
      "谁占用了 8080，支持 kill 安全终止": "Find what holds port 8080, with safe kill support",
      "局域网 IP": "LAN IP",
      "TCP 探测": "TCP probe",
      "摘要校验": "Checksum verify",
      "时间戳": "Timestamp",
      "规格与自检": "Specs & checks",
      "纯 Go 静态构建，本地一键自检": "Pure-Go static builds, one-command local checks",
      "Go 1.25+；依赖 cobra、x/sys、yaml.v3；CGO_ENABLED=0；MIT License。": "Go 1.25+; depends on cobra, x/sys, yaml.v3; CGO_ENABLED=0; MIT License.",
      "运行 go vet 与全部单元测试": "Run go vet and all unit tests",
      "交叉编译 Windows / Linux / macOS × amd64 / arm64 共 6 个静态产物": "Cross-compile 6 static binaries for Windows / Linux / macOS × amd64 / arm64",
      "护栏扫描（禁止 internal/ 内 os.Exit / log.Fatal）、gofmt、vet、测试与 6 平台构建验收": "Guardrail scan (no os.Exit / log.Fatal in internal/), gofmt, vet, tests and 6-platform builds",
      "Windows 下构建当前平台二进制到 output/": "Build the native Windows binary into output/",
      "命令手册": "CLI",
      "全部 16 个命令详解": "All 16 commands in detail",
      "按四类展开查看每个命令的用途、常用参数与可复制示例；全部依据仓库真实 CLI 定义。": "Expand each category for purpose, key flags and copy-ready examples, straight from the real CLI definitions.",
      "通用约定": "Shared conventions"
    },
    "ja": {
      "网络与服务": "ネットワークとサービス",
      "端口排查与安全终止": "ポート調査と安全な終了",
      "列出监听端口与占用进程，支持按端口、TCP/UDP 与关键字筛选；port kill 拒绝终止系统关键进程与自身，非交互环境必须显式传 -y。": "リスニングポートと占有プロセスを一覧表示し、TCP/UDP やキーワードで絞り込みます。port kill は重要なシステムプロセスと自身の終了を拒否し、非対話実行では -y が必須です。",
      "查看 8080 端口": "8080 番ポートを確認",
      "安全终止占用进程": "占有プロセスを安全に終了",
      "网卡、公网出口与 CIDR": "NIC・グローバル IP・CIDR",
      "查看本地网卡与局域网 IP；ip pub 通过多端点回退查询公网出口 IP；ip cidr 计算 IPv4/IPv6 子网范围、掩码与可用主机数。": "ローカル NIC と LAN IP を確認します。ip pub は複数エンドポイントで外部 IP を取得し、ip cidr は IPv4/IPv6 の範囲・マスク・利用可能ホスト数を計算します。",
      "只输出本机局域网 IP": "ローカル LAN IP のみ出力",
      "计算 CIDR 网段": "CIDR サブネットを計算",
      "查询公网出口 IP": "グローバル IP を照会",
      "TCP / HTTP / TLS / DNS 诊断": "TCP / HTTP / TLS / DNS 診断",
      "四个子命令分别测量 TCP 握手延迟与丢包、HTTP 各阶段耗时、TLS 证书链与到期窗口、DNS 各类记录与查询耗时。": "4 つのサブコマンドで TCP ハンドシェイク遅延、HTTP 各段階の所要時間、TLS 証明書チェーンと有効期限、DNS レコードと応答時間を診断します。",
      "TCP 连通性与握手延迟": "TCP 接続性とハンドシェイク遅延",
      "HTTP 延迟分解": "HTTP 遅延の内訳",
      "TLS 证书 14 天内到期告警": "14 日以内の証明書失効を警告",
      "查询 A / AAAA / MX 记录": "A / AAAA / MX レコードを照会",
      "双向 TCP 端口转发": "双方向 TCP ポート転送",
      "在本地监听地址与上游目标之间转发双向 TCP 流量，支持半关闭、拨号超时、空闲超时、最大连接数与优雅退出。": "ローカル待受とアップストリーム間で双方向 TCP を転送します。ハーフクローズ、接続／アイドルタイムアウト、最大接続数、グレースフル終了に対応。",
      "转发本地 5555 到远端 8080": "ローカル 5555 を 10.0.0.2:8080 へ転送",
      "本地目录 HTTP 服务": "ローカルディレクトリ HTTP サーバー",
      "用纯 Go 共享本地目录，支持 Basic Auth、局域网绑定与命令行上传；首选端口被占用时自动顺延最多 100 个端口，--strict-port 可关闭该行为。": "Pure Go でディレクトリを公開します。Basic Auth、LAN バインド、アップロードに対応し、ポート競合時は最大 100 ポート自動繰り上げます（--strict-port で無効化）。",
      "在 7000 端口共享当前目录": "カレントディレクトリを 7000 で公開",
      "开启局域网访问与上传": "LAN 公開とアップロードを有効化",
      "系统与进程": "システムとプロセス",
      "主机健康快照": "ホスト状態スナップショット",
      "纯 Go 采集主机名、系统与内核版本、CPU 使用率、运行时长、内存与交换分区、磁盘分区，可设置磁盘告警阈值。": "ホスト名、OS／カーネル、CPU 使用率、稼働時間、メモリ・スワップ、ディスクパーティションを Pure Go で収集します。ディスク警告しきい値も設定可能。",
      "查看主机快照": "ホスト情報を表示",
      "磁盘超过 80% 时告警": "ディスク使用率 80% 超で警告",
      "进程检索、排序与安全终止": "プロセス検索・順位付け・安全終了",
      "按名称或正则筛选进程并按内存、CPU、PID 或名称排序；ps kill 按精确 PID 或进程名安全终止，--all 可匹配全部同名进程。": "名前／正規表現でプロセスを絞り、メモリ・CPU・PID・名前で並べ替えます。ps kill は PID または名前で安全に終了し、--all で同名すべてを対象にします。",
      "内存占用前 10 的 node 进程": "メモリ上位 10 件の node プロセス",
      "正则筛选并按 CPU 排序": "正規表現で絞り CPU 順に表示",
      "安全终止指定 PID": "指定 PID を安全に終了",
      "并发目录体积排行": "並列ディスク使用量ランキング",
      "并发扫描目录体积并列出 Top-N 大文件，安全跳过符号链接、NTFS 联结点与无权路径，支持大小、扩展名与排除规则筛选。": "ディスク使用量を並列スキャンし、上位 N 件の巨大ファイルを表示します。シンボリックリンク・NTFS ジャンクション・権限不足パスを安全にスキップします。",
      "扫描当前目录前 15 大文件": "深さ 2 までの上位 15 ファイル",
      "筛选大日志并排除构建目录": "大きなログを抽出しビルド-dir を除外",
      "读取末尾与实时追踪日志": "末尾読み取りとログ追跡",
      "从 EOF 反向按块读取最后 N 行，支持持续跟随、日志截断与轮转检测、正则包含/排除过滤及最长运行时长。": "EOF からチャンク単位で逆方向に読み出し、末尾 N 行を表示します。ライブ追跡、ローテーション／切り詰め検出、正規表現フィルタ、最大実行時間に対応。",
      "查看最后 50 行": "最後の 50 行を表示",
      "持续跟随并过滤 ERROR / WARN": "追跡しながら ERROR / WARN を抽出",
      "排除健康检查并最多跟随 30 秒": "ヘルスチェックを除外し 30 秒追跡",
      "周期执行与变化检测": "定期実行と変化検出",
      "按固定间隔执行命令，运行元数据写 stderr、命令输出写 stdout；支持次数/超时、成功或失败即停与输出变化时才打印，超时或中断会终止整个子进程树。": "一定間隔でコマンドを実行し、実行メタデータを stderr、出力を stdout へ出します。回数・タイムアウト・成功/失敗時停止・変化時のみ出力に対応し、中断時は子プロセスツリーごと終了します。",
      "每秒执行 1 次，共 5 次": "1 秒ごとに 5 回実行",
      "每 500ms 探测直到健康": "500ms ごとにヘルス確認",
      "仅在输出变化时打印": "出力が変わったときだけ表示",
      "文件与安全": "ファイルとセキュリティ",
      "条件筛选与安全批量复制": "条件付き安全一括コピー",
      "按正则、glob、扩展名、大小与修改时间筛选文件并批量复制，默认保留相对目录结构，防止静默覆盖与嵌套自递归；--dry-run 可先预览。": "正規表現・glob・拡張子・サイズ・更新日時でファイルを絞り一括コピーします。相対パス構造を保持し、上書き・再帰を防止。--dry-run で事前確認できます。",
      "预览 .go 文件筛选结果": ".go の一致結果を書き込まず確認",
      "复制近 7 天的大文件并扁平存放": "直近 7 日間の大きなファイルを平坦にコピー",
      "冲突时跳过而非覆盖": "競合時は上書きせずスキップ",
      "多算法摘要与校验": "複数アルゴリズムのハッシュ検証",
      "对文件、目录或标准输入计算 MD5 / SHA1 / SHA256 / SHA512 / CRC32，输出兼容 sha256sum 的清单，支持 -c 批量校验与 --expect 单文件比对。": "ファイル・ディレクトリ・標準入力から MD5 / SHA1 / SHA256 / SHA512 / CRC32 を計算します。sha256sum 互換出力、-c 一括検証、--expect 単一照会に対応。",
      "生成 SHA256 校验清单": "SHA256 チェックサム一覧を生成",
      "批量校验文件摘要": "ファイルのハッシュを一括検証",
      "比对单个文件摘要": "単一ファイルをダイジェストと照合",
      "密码、Token 与 UUID 生成": "パスワード・トークン・UUID 生成",
      "仅使用 crypto/rand 与无偏拒绝采样生成密码或令牌；pass uuid 生成 RFC 4122 v4 或 RFC 9562 时间有序 v7 UUID，可用 -o 以 0600 权限写入文件。": "crypto/rand と偏りのないリジェクションサンプリングのみでパスワード／トークンを生成します。pass uuid は RFC 4122 v4 または RFC 9562 v7 を出力し、-o で権限 0600 のファイルへ保存できます。",
      "生成 3 个 24 位易读令牌": "判別しやすい 24 文字トークンを 3 件生成",
      "生成带前缀的 API Key": "プレフィックス付き API Key を生成",
      "生成 1 个 UUIDv7": "UUIDv7 を 1 件生成",
      "研发与数据": "開発とデータ",
      "时间戳与时区转换": "タイムスタンプとタイムゾーン変換",
      "在秒/毫秒/微秒/纳秒 Unix 时间戳、RFC3339 日期字符串与相对表达式（now、+2h30m、-7d、+1w）之间互转，内置 IANA 时区库。": "Unix タイムスタンプ（秒／ミリ秒／マイクロ秒／ナノ秒）、RFC3339 日時文字列、相対表現（now、+2h30m、-7d、+1w）を内蔵 IANA タイムゾーンで相互変換します。",
      "7 天前的时间戳（秒）": "7 日前のタイムスタンプ（秒）",
      "指定时区查看时间戳": "指定タイムゾーンで時刻変換",
      "管道输入毫秒时间戳转 ISO": "パイプのミリ秒を ISO-8601 へ",
      "相对时间转纽约时区": "相対時刻をニューヨーク時間で取得",
      "Base64 / URL / Hex / JWT 编解码": "Base64 / URL / Hex / JWT",
      "可管道组合的离线编解码工具：标准或 URL-safe Base64、路径或查询串 URL 编码、Hex 编解码，以及离线解析 JWT 头/载荷与过期状态（保留 64 位整数精度）。": "パイプ组合可能なオフライン変換ツール：Base64（標準／URL-safe）、URL（パス／クエリ）、Hex、そして 64 ビット整数精度を保つ JWT ヘッダ／ペイロード／有効期限のオフライン検査。",
      "Base64 编码": "Base64 エンコード",
      "Base64 解码": "Base64 デコード",
      "URL 查询串编码": "クエリ文字列として URL エンコード",
      "离线查看 JWT 过期状态": "JWT の有効期限をオフライン確認",
      "JSON 格式化、查询与 YAML 互转": "JSON 整形・クエリ・YAML 変換",
      "基于 json.Number 保留 64 位雪花整数精度，支持格式化、单行压缩、点/括号路径查询、原始标量提取、语法校验与无损 JSON ↔ YAML 互转。": "json.Number で 64 ビットの整数精度を保つ JSON ツールキット。整形・圧縮・ドット／ブラケットパス照会・生スカラー抽出・構文検証・無損失の JSON ↔ YAML 変換に対応。",
      "按 key 排序并格式化管道 JSON": "パイプ入力をキー順に整形",
      "提取路径上的原始标量": "パス指定で生スカラーを抽出",
      "统计数组长度": "配列要素数を取得",
      "JSON 转 YAML": "JSON を YAML へ変換",
      "YAML 转 JSON 并校验": "YAML を JSON へ変換して検証",
      "Tbox — 16 个高频研发与运维命令，一个零 CGO 静态二进制": "Tbox — 16 の開発・運用コマンドを 1 つの CGO 無し静的バイナリに",
      "纯 Go、零 CGO 的跨平台命令行工具箱，程序名 tbox：16 个网络、系统、文件与研发命令，支持 6 个平台，MIT 许可。": "Pure Go・CGO 無しのクロスプラットフォーム CLI ツールキット tbox。ネットワーク／システム／ファイル／開発向け 16 コマンド、6 プラットフォーム対応、MIT ライセンス。",
      "16 个研发与运维命令，收进一个零 CGO 二进制": "16 の開発・運用コマンドを CGO 無しバイナリ 1 つに",
      "Tbox 是纯 Go 跨平台命令行工具箱，程序名 tbox；覆盖网络排查、系统进程、文件安全与研发数据四类场景，管道友好、默认安全。": "Tbox は Pure Go のクロスプラットフォーム CLI ツールキットで、命令名は tbox。ネットワーク調査、システム・プロセス、ファイルとセキュリティ、開発データをカバーし、パイプ対応・安全な既定動作です。",
      "个命令，四类场景": "コマンド・4 つのカテゴリ",
      "个平台静态产物（Windows / Linux / macOS × amd64 / arm64）": "プラットフォーム向け静的バイナリ（Windows / Linux / macOS × amd64 / arm64）",
      "许可证，Go 1.25+ 即可安装": "ライセンス・Go 1.25+ でインストール可能",
      "复制安装命令": "インストールコマンドをコピー",
      "两步上手 ↓": "クイックスタート ↓",
      "两步上手": "クイックスタート",
      "两步开始，不用读长文档": "2 ステップで始められます",
      "复制下面两条命令，先把 tbox 装好，再跑一次端口排查。": "以下の 2 つのコマンドをコピーして、tbox を導入しポート確認を試してください。",
      "安装 tbox": "tbox をインストール",
      "需要 Go 1.25+": "Go 1.25+ が必要",
      "试一条命令": "コマンドを 1 つ試す",
      "查看谁占用了 8080 端口，支持 kill 安全终止": "8080 番ポートの使用状況を確認、安全な kill にも対応",
      "核心能力": "主な機能",
      "16 个命令，四类场景": "16 コマンド・4 つのカテゴリ",
      "命令分组与用途直接来自仓库 README，外加统一的管道与安全约定。": "コマンドの分類と用途はリポジトリの README に基づき、パイプ・安全面の共通規約を補足しています。",
      "全部": "すべて",
      "约定": "規約",
      "5 命令": "5 コマンド",
      "3 命令": "3 コマンド",
      "端口排查、网卡与 CIDR、TCP/HTTP/TLS/DNS 诊断、端口转发、本地静态服务。": "ポート調査、NIC と CIDR、TCP/HTTP/TLS/DNS 診断、ポート転送、ローカル静的サーバー。",
      "主机快照、进程检索与终止、目录体积排行、日志追踪、周期执行。": "ホスト情報、プロセス検索と終了、ディレクトリ容量ランキング、ログ追跡、定期実行。",
      "条件筛选复制、摘要计算与校验、密码 / Token / UUID 生成。": "条件付きコピー、ハッシュ計算と検証、パスワード／トークン／UUID 生成。",
      "时间戳与时区互转、Base64/URL/Hex/JWT、保精度 JSON 与 YAML 互转。": "タイムスタンプとタイムゾーン変換、Base64/URL/Hex/JWT、精度を保つ JSON ↔ YAML 変換。",
      "管道友好": "パイプフレンドリ",
      "业务结果写 stdout，错误、警告与调试信息写 stderr。": "処理結果は stdout、エラー・警告・デバッグ情報は stderr に出力します。",
      "所有命令支持 --json 输出结构化结果，另有 -q/--quiet、--no-color、-d/--debug。": "全コマンドが --json 構造化出力に対応し、-q/--quiet、--no-color、-d/--debug も備えます。",
      "安全默认与退出码": "安全な既定動作と終了コード",
      "port kill、ps kill 拒绝终止系统关键进程与自身；非交互环境必须显式传 -y，否则退出码 4。": "port kill と ps kill は重要なシステムプロセスと自身の終了を拒否します。非対話環境では -y が必須で、無い場合は終了コード 4 となります。",
      "退出码：0 成功 · 1 运行错误 · 2 用法错误 · 3 冲突或策略拒绝 · 4 取消 · 124 超时。另有 version（别名 v）与 completion（bash / zsh / fish / powershell）。": "終了コード：0 成功 · 1 実行エラー · 2 使用方法エラー · 3 競合またはポリシー拒否 · 4 キャンセル · 124 タイムアウト。version（別名 v）と completion（bash / zsh / fish / powershell）も同梱。",
      "命令速查": "コマンド早見表",
      "五条常用命令，直接复制": "よく使う 5 コマンドをそのままコピー",
      "取自 README「快速上手」，每条都可单独复制运行。": "README の「クイックスタート」より。各コマンドを個別にコピーして実行できます。",
      "端口占用": "ポート使用状況",
      "谁占用了 8080，支持 kill 安全终止": "8080 番ポートの使用状況を確認、安全な kill にも対応",
      "局域网 IP": "LAN IP",
      "TCP 探测": "TCP プローブ",
      "摘要校验": "ハッシュ検証",
      "时间戳": "タイムスタンプ",
      "规格与自检": "仕様とセルフチェック",
      "纯 Go 静态构建，本地一键自检": "Pure Go 静的ビルド・ローカル一括検証",
      "Go 1.25+；依赖 cobra、x/sys、yaml.v3；CGO_ENABLED=0；MIT License。": "Go 1.25+・依存：cobra、x/sys、yaml.v3・CGO_ENABLED=0・MIT License。",
      "运行 go vet 与全部单元测试": "go vet と全ユニットテストを実行",
      "交叉编译 Windows / Linux / macOS × amd64 / arm64 共 6 个静态产物": "Windows / Linux / macOS × amd64 / arm64 の 6 個の静的バイナリをクロスコンパイル",
      "护栏扫描（禁止 internal/ 内 os.Exit / log.Fatal）、gofmt、vet、测试与 6 平台构建验收": "ガードレール検査（internal/ 内で os.Exit / log.Fatal を禁止）、gofmt、vet、テスト、6 プラットフォームビルド検証",
      "Windows 下构建当前平台二进制到 output/": "Windows で現在のプラットフォーム用バイナリを output/ に生成",
      "命令手册": "CLI",
      "全部 16 个命令详解": "全 16 コマンド詳細",
      "按四类展开查看每个命令的用途、常用参数与可复制示例；全部依据仓库真实 CLI 定义。": "カテゴリを展開して用途・主なオプション・コピー可能な例を確認できます。実際の CLI 定義に基づきます。",
      "通用约定": "共通規約"
    }
  },
  "deploy": {
    "enablePages": true,
    "enablement": true,
    "customDomain": "",
    "workflowName": "pages.yml",
    "buildCommand": ""
  }
};
