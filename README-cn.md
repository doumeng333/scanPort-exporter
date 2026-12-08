# scanPort-exporter

**基于 Go 的高性能 TCP 端口连通性扫描器 & Prometheus Exporter。**

批量监控整个集群的端口可达性 —— 扫描目标支持静态配置，也支持**通过 PromQL 查询从 Prometheus 动态发现**，并附带开箱即用的 Grafana 仪表板。

[![CI](https://github.com/weiqiang333/scanPort-exporter/actions/workflows/ci.yml/badge.svg)](https://github.com/weiqiang333/scanPort-exporter/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/weiqiang333/scanPort-exporter)](https://github.com/weiqiang333/scanPort-exporter/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/weiqiang333/scanPort-exporter)](https://goreportcard.com/report/github.com/weiqiang333/scanPort-exporter)
[![License: MIT](https://img.shields.io/github/license/weiqiang333/scanPort-exporter)](LICENSE)

[English](README.md)

## 目录

- [功能亮点](#功能亮点)
- [与 blackbox_exporter 的区别](#与-blackbox_exporter-的区别)
- [快速开始](#快速开始)
- [文档](#文档)
- [配置说明](#配置说明)
- [指标](#指标)
- [Prometheus 抓取配置](#prometheus-抓取配置)
- [Grafana](#grafana)
- [许可证](#许可证)

## 功能亮点

- 🚀 **高并发扫描** —— 基于 goroutine 的 TCP 扫描，两级并发（`node_process` 节点 × `process` 端口）与单端口超时（`timeout_ms`）可调
- 🔎 **Prometheus 动态发现目标** —— 扫描目标来自任意 PromQL 查询（如 `up == 1`），无需手工维护节点清单
- 📦 **灵活的目标语法** —— IP 区间（`192.168.1.10-20`）、端口列表与区间（`80,443,50001-50010`）、域名
- ⏱️ **后台定时扫描 + 结果缓存** —— `/metrics` 秒回，与集群规模无关，不会触发 Prometheus 抓取超时；逐节点增量发布，扫完一个节点立即可见
- 🔥 **配置热加载** —— `GET /reload` 免重启重载配置；非法配置会被拒绝并保留旧配置
- 📊 **内置 Grafana 仪表板** —— 导入 [docs/grafana.json](docs/grafana.json) 即得全集群端口状态大盘
- 🐳 **Docker 与多架构二进制** —— 提供 `linux/amd64`、`linux/arm64`、`darwin`、`windows` 发布包及 `ghcr.io` 镜像

## 与 blackbox_exporter 的区别

| | scanPort-exporter | blackbox_exporter |
|---|---|---|
| 定位 | 全集群**端口可达性监控** | 单目标协议探测（HTTP/DNS/ICMP/TCP...） |
| 目标发现 | **对你的 Prometheus 执行 PromQL 查询**或静态配置 | Prometheus relabeling，一次探测一个目标 |
| 扫描模型 | 一个 exporter 并发扫描**多节点 × 多端口** | 每个目标一次探测请求 |
| 指标 | 每端口一个 `scan_port{hostname,node_ip,node_port}` gauge | 每次探测一个 `probe_success` |
| 适用场景 | "所有节点的 50001-50010 端口都开着吗？"大盘与告警 | 深度协议检查（TLS、HTTP 状态码、DNS...） |

两者互补：scanPort-exporter 管广度，blackbox_exporter 管深度。

## 快速开始

### Docker

```shell
docker run -d --name scanport-exporter -p 9106:9106 \
  -v $(pwd)/config.yaml:/etc/scanport/config.yaml:ro \
  ghcr.io/weiqiang333/scanport-exporter:latest
```

### 二进制发布包

```shell
version=v1.2   # 请从 Releases 页面选择最新版本
mkdir -p /usr/local/scanPort-exporter
wget https://github.com/weiqiang333/scanPort-exporter/releases/download/${version}/scanPort-exporter-linux-amd64-${version}.tar.gz
tar -zxf scanPort-exporter-linux-amd64-${version}.tar.gz -C /usr/local/scanPort-exporter
cd /usr/local/scanPort-exporter
# 先修改 config/config.yaml, 然后:
cp config/scanPort-exporter.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now scanPort-exporter
```

### 源码构建

```shell
git clone https://github.com/weiqiang333/scanPort-exporter.git
cd scanPort-exporter
CGO_ENABLED=0 go build -o scanPort-exporter .
```

## 文档

完整文档见 **[docs/ 文档中心](docs/README.md)**：

| 使用者 | 开发者 |
|---|---|
| [快速开始](docs/getting-started.md) · [配置参考](docs/configuration.md) · [指标与告警](docs/metrics-and-alerting.md) | [架构设计](docs/architecture.md) |
| [部署指南](docs/deployment.md) · [常见问题 FAQ](docs/faq.md) | [开发指南](docs/development.md) |

## 配置说明

`config/config.yaml`：

```yaml
# 静态目标 (scan_source=configfile)
scan_address_port:
  - node_ip: 192.168.1.10-12     # 单 IP、域名或 IPv4 末位区间
    ports: 80,443,50001-50010    # 端口列表与区间
    hostname: "manager"

timeout_ms: 200      # 单端口拨号超时毫秒
process: 58          # 单节点内端口并发数 (goroutine)
node_process: 5      # 同时扫描的节点数
scan_interval: 185    # 后台扫描周期秒数
debug: false         # 逐端口详细日志

# 动态目标 (scan_source=prometheus)
prometheus:
  query:
    - api: http://your-prometheus:9090/api/v1/query?query=up==1
      labels:
        hostname: node_host      # 作为 hostname 的标签名
        node_ip: node_ip         # 作为目标 IP 的标签名
        ports: 80,50001-50010    # 对每个发现的节点扫描的端口
```

### 启动参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--address` | `:9106` | 监听地址 |
| `--config_file` | `config/config.yaml` | 配置文件路径 |
| `--scan_source` | `configfile` | `configfile` 或 `prometheus` |
| `--version` | | 打印版本 |

### HTTP API

| 端点 | 说明 |
|---|---|
| `GET /metrics` | Prometheus 指标（缓存的扫描结果） |
| `GET /reload` | 热加载配置文件 |
| `GET /` | 首页 |

## 指标

```
# HELP scanport_exporter_scan_port Port connectivity scan result, 0 closed, 1 open
# TYPE scanport_exporter_scan_port gauge
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="80"} 1
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="443"} 0
```

| 指标 | 含义 |
|---|---|
| `scanport_exporter_scan_port` | 端口状态：`1` 开放，`0` 关闭 |
| `scanport_exporter_scan_duration_seconds` | 最近一次后台扫描耗时 |
| `scanport_exporter_scan_timestamp_seconds` | 最近一次扫描完成的 Unix 时间戳 |
| `scanport_exporter_up` | 最近一次扫描无错误为 `1`，否则 `0` |

告警示例 —— 端口持续关闭 5 分钟：

```yaml
- alert: PortClosed
  expr: scanport_exporter_scan_port == 0
  for: 5m
  labels: {severity: warning}
  annotations:
    summary: "节点 {{ $labels.node_ip }} 的端口 {{ $labels.node_port }} 已关闭"
```

## Prometheus 抓取配置

```yaml
- job_name: node_scan
  scrape_interval: 2m
  scrape_timeout: 20s
  static_configs:
  - targets: ['127.0.0.1:9106']
```

## Grafana

将[仪表板模板](docs/grafana.json)导入 Grafana：

![scan grafana](docs/img/grafana-scanPort.png)

## 许可证

[MIT](LICENSE)