# HomeLab OS — Surge Mac Gateway Edition

基于 [imetn/homelab-os](https://github.com/imetn/homelab-os) 改造的 **macOS + Surge Mac 网关控制台**。保留原项目的界面风格，将底层由 OpenWrt / Mihomo 完整替换为 **Apple Silicon Mac + Surge HTTP API / `surge-cli` + AppleSMC + 可选华硕 Merlin AP**。

单个 Go 二进制文件内置前端静态资源，无需数据库，无需 `sudo`，常驻内存约 30 MB、空载 CPU < 0.2%。

## 功能概览

- **网络概览**：实时速率、24 小时流量与代理占比、多目标探针延迟、WAN IP 一键隐藏/显示、在线设备与拓扑总览
- **终端与时光机**：全网终端列表（含 Mac mini 本机）、实时上下行速率、按具体应用分类的 24H 流量统计（结合 Surge DNS 缓存 + TLS/QUIC SNI + 进程名识别）、基于 Wi-Fi 关联状态的精准上下线时光机与域名访问审计
- **Surge 分流与连接**：
  - 原生策略组视图（`select` / `smart` / `fallback` / `load-balance`），真实全节点并发测速（TCP + Available 延迟）、策略组切换、`避开/恢复`、`恢复自动`、规则匹配模拟器（`rule explain`）与规则命中排行
  - 实时活跃连接与最近请求流，支持 macOS 进程标签、完整策略链、上传/下载拆分速率、多维排序以及单条请求的耗时瀑布与 Surge 诊断日志
- **无线射频（可选）**：通过只读 SSH 采集华硕 Merlin 路由器（如 RT-AX86U）的 2.4G / 5G 信道、发射功率、底噪、邻区干扰、客户端 RSSI/SNR 与信号历史趋势
- **硬件监控（AppleSMC）**：原生 IOKit 读取 Apple Silicon 芯片温度、整机实时功耗（W）、风扇转速（RPM）、千兆网口状态与 Apple SSD 容量
- **Surge 控制台与安全访问**：支持在线切换 Surge 核心功能、重载配置、清理 DNS/连接状态；内置公网鉴权（局域网 & Tailscale 免密直连，公网来源强制密码登录）

## 架构与已验证环境

| 角色 | 已验证硬件 / 软件 | 负责内容 |
| --- | --- | --- |
| 网关主机 | Apple Mac mini (M4) · macOS · Surge Mac 6.x | 旁路/网关代理、DNS、流量审计、AppleSMC 硬件遥测、控制台托管 |
| 无线 AP（可选） | ASUS RT-AX86U（Merlin 固件，开启 SSH） | AP 模式提供 Wi-Fi，由网关通过 SSH 只读采集无线与关联设备 |
| 反向代理（可选） | Kubernetes Envoy Gateway / Nginx / Caddy | 提供内网/公网 HTTPS 入口 |

```text
光猫 / 主路由 ── Mac mini (Surge Mac 网关 + homelab-surge-agent) ── 局域网 / Tailscale
                     └── SSH 只读采集 (可选) ── ASUS Merlin AP ── 无线终端
```

> 说明：对 AP 的采集全程使用只读命令（`wl` / `nvram`），不会修改路由器配置；也不会主动修改 Surge 规则文件。

## 快速开始

### 1. 环境准备

- macOS（Apple Silicon 推荐，用于 AppleSMC 传感器读取；需 Xcode Command Line Tools 以启用 CGO）
- Go 1.22+、Node.js 20+、`pnpm`
- Surge Mac 已开启 `http-api`（并在 Surge 设置中允许本地访问），已安装 `/Applications/Surge.app/Contents/Applications/surge-cli`

### 2. 编译前端与后端

```bash
# 安装依赖并构建前端静态资源（输出至 dist/）
pnpm install
pnpm build

# 编译 Go Agent（务必开启 CGO_ENABLED=1 以启用 AppleSMC 温度/功耗/风扇读取）
cd surge-agent
CGO_ENABLED=1 go build -o ../deploy/bin/homelab-surge-agent .
```

### 3. 设置公网访问密码（可选但推荐）

若计划通过反向代理暴露到公网，先在本地交互式设置密码（哈希保存在 `~/.local/share/homelab-surge/auth.json`，默认对 `10/8`、`172.16/12`、`192.168/16`、`100.64/10` Tailscale 及回环地址免密，仅对公网或自定义公网端口鉴权）：

```bash
./deploy/bin/homelab-surge-agent -set-password
```

### 4. 启动运行

```bash
./deploy/bin/homelab-surge-agent \
  -addr 0.0.0.0:4180 \
  -dist ./dist
```

浏览器打开 `http://127.0.0.1:4180` 即可访问。

## 配置说明

### 启动参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:4181` | HTTP 监听地址，如 `0.0.0.0:4180` |
| `-dist` | 空 | 前端构建目录路径（如 `./dist`），为空时仅提供 `/api/v1/*` |
| `-data` | `~/.local/share/homelab-surge` | 持久化数据目录（时序指标、应用统计、认证信息） |
| `-public-auth` | `true` | 是否对公网请求强制密码认证（内网/Tailscale 免密） |
| `-set-password` | `false` | 交互式设置/修改公网访问密码并退出 |

### 环境变量

| 变量名 | 是否必填 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `SURGE_API_URL` | 可选 | 自动发现 | Surge HTTP API 地址（如 `http://127.0.0.1:6171`）；未设时自动扫描本机 Surge `.conf` 中的 `http-api` |
| `SURGE_API_KEY` | 可选 | 自动发现 | Surge HTTP API 密钥；未设时自动从本机 `.conf` 读取 |
| `SURGE_HTTP_PROXY` | 可选 | `http://127.0.0.1:6152` | Surge 本地 HTTP 代理地址，用于外网/代理测速与探针 |
| `WAN_GATEWAY_IP` | 可选 | 自动检测 | 主路由/上级网关 IP（用于测量到网关的内网跳延迟） |
| `HOMELAB_DOMAINS` | 可选 | 空 | 自建服务域名后缀，逗号分隔（如 `example.com,lan.local`），用于归类到「自建 / 内网」应用流量 |
| `AP_SSH_HOST` | 可选 | 空 | 华硕 Merlin AP 的 IP 地址；**未设置时自动禁用 AP 无线采集** |
| `AP_SSH_PORT` | 可选 | `22` | AP SSH 端口 |
| `AP_SSH_USER` | 可选 | `admin` | AP SSH 用户名（需提前配置好本机免密公钥登录） |
| `AP_NAME` | 可选 | `AP` | 页面显示的 AP 名称（如 `RT-AX86U`） |
| `AP_DISABLED` | 可选 | `false` | 设为 `1` 或 `true` 强制关闭 AP 采集 |
| `NAS_SSH_HOST` | 可选 | 空 | Linux / fnOS NAS 内网 IP；**未设置时自动禁用 NAS 监控** |
| `NAS_SSH_USER` | 可选 | `admin` | NAS SSH 用户名（免密公钥登录） |
| `NAS_SSH_PORT` | 可选 | `22` | NAS SSH 端口 |
| `NAS_NAME` | 可选 | `NAS` | 页面显示的 NAS 名称（如 `飞牛 fnOS`） |
| `PVE_SSH_HOST` | 可选 | 空 | Proxmox VE 宿主机内网 IP；**未设置时自动禁用 PVE 监控** |
| `PVE_SSH_USER` | 可选 | `root` | PVE SSH 用户名（免密公钥登录） |
| `PVE_SSH_PORT` | 可选 | `22` | PVE SSH 端口 |
| `PVE_NAME` | 可选 | `PVE` | 页面显示的 PVE 名称（如 `Proxmox VE`） |

## 后台常驻部署（macOS `launchd`）

创建 `~/Library/LaunchAgents/com.homelab.surge-agent.plist`（按实际路径与环境变量修改）：

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.homelab.surge-agent</string>
  <key>ProgramArguments</key>
  <array>
    <string>/path/to/homelab-os/deploy/bin/homelab-surge-agent</string>
    <string>-addr</string>
    <string>0.0.0.0:4180</string>
    <string>-dist</string>
    <string>/path/to/homelab-os/dist</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
    <key>WAN_GATEWAY_IP</key>
    <string>192.168.1.1</string>
    <key>HOMELAB_DOMAINS</key>
    <string>example.com</string>
    <key>AP_SSH_HOST</key>
    <string>192.168.1.3</string>
    <key>AP_SSH_PORT</key>
    <string>22</string>
    <key>AP_SSH_USER</key>
    <string>admin</string>
    <key>AP_NAME</key>
    <string>RT-AX86U</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>ExitTimeOut</key>
  <integer>15</integer>
  <key>StandardOutPath</key>
  <string>/tmp/homelab-surge.log</string>
  <key>StandardErrorPath</key>
  <string>/tmp/homelab-surge.log</string>
</dict>
</plist>
```

加载与重启服务：

```bash
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.homelab.surge-agent.plist
# 更新二进制后重启
launchctl kickstart -k gui/$(id -u)/com.homelab.surge-agent
```

### Kubernetes Envoy Gateway 反向代理（可选）

如果内网运行了 K8s Envoy Gateway，可复制 [deploy/k8s/homelab-envoy.example.yaml](deploy/k8s/homelab-envoy.example.yaml) 为 `*.local.yaml`（已被 `.gitignore` 忽略），填入 Mac mini 内网 IP 与域名后 `kubectl apply` 即可通过 HTTPS 访问。

## 数据持久化

所有运行时历史指标、应用流量统计与认证信息均保存在 `~/.local/share/homelab-surge/`（默认体积约数百 KB），每 30 分钟及进程收到 `SIGINT` / `SIGTERM` 优雅退出时自动原子落盘，重启不丢历史曲线；NAS 与 PVE 仅在打开控制台页面时按需轮询，无人查看时自动静默停采，对机械盘休眠零打扰。

## 开发调试

```bash
# 终端 1：启动后端（默认监听 127.0.0.1:4181）
cd surge-agent && CGO_ENABLED=1 go run .

# 终端 2：启动 Vite 开发服务器（自动代理 /api/v1 到后端）
pnpm dev
```

## 致谢与许可证

本项目衍生自 [imetn/homelab-os](https://github.com/imetn/homelab-os)，遵循上游相同的 [MITNC-1.0](LICENSE)（MIT + NO CLAUDE）许可证。

包含 [Liquid Glass UI](vendor/liquid-glass)（MIT）和 Natural Earth 地图数据（公有领域）。产品名称与标志归各自所有者，仅用于识别，本项目与它们没有关联。
