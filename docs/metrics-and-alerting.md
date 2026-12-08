# 指标与告警

本文档说明 exporter 暴露的全部指标、常用 PromQL、告警规则示例与 Grafana 面板。

## 目录

- [HTTP API](#http-api)
- [指标详解](#指标详解)
  - [scanport_exporter_scan_port](#scanport_exporter_scan_port)
  - [scanport_exporter_scan_duration_seconds](#scanport_exporter_scan_duration_seconds)
  - [scanport_exporter_scan_timestamp_seconds](#scanport_exporter_scan_timestamp_seconds)
  - [scanport_exporter_up](#scanport_exporter_up)
- [常用 PromQL](#常用-promql)
- [告警规则示例](#告警规则示例)
- [Prometheus 抓取配置](#prometheus-抓取配置)
- [Grafana 面板](#grafana-面板)

## HTTP API

| 端点 | 说明 |
|---|---|
| `GET /metrics` | Prometheus 指标（后台扫描结果的缓存快照，毫秒级响应） |
| `GET /reload` | 热加载配置文件；校验失败返回 500 并保留旧配置 |
| `GET /` | 首页导航（版本号 + 端点链接） |

## 指标详解

所有指标均为 Gauge，命名空间 `scanport_exporter`。

### scanport_exporter_scan_port

端口连通性结果，`1` 开放，`0` 关闭。**每个 (节点, 端口) 组合一条时间序列**。

| 标签 | 来源 |
|---|---|
| `hostname` | 静态配置的 `hostname` 字段，或 Prometheus 结果中 `labels.hostname` 指定标签的值 |
| `node_ip` | 展开后的目标 IP（域名已解析） |
| `node_port` | 端口号 |

```
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="80"} 1
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="443"} 0
```

注意：`0` 是"TCP 连接在 `timeout_ms` 内未建立"，可能是端口关闭、防火墙丢包或网络抖动，
并不严格等价于"服务进程未监听"。对跨公网目标建议适当调大 `timeout_ms` 并结合 `for` 持续时间告警。

发布时机：**逐节点增量发布**——一个节点扫完其指标立即更新，不等整轮结束；
本轮尚未扫到的节点保留上一轮的值，首轮扫描期间已完成节点也会逐步出现。

### scanport_exporter_scan_duration_seconds

最近一轮后台扫描的总耗时（秒）。用于容量规划：若接近 `scan_interval`，
说明扫描规模已达上限，应调大周期、提高 `process` / `node_process` 或拆分实例。

### scanport_exporter_scan_timestamp_seconds

最近一轮扫描完成的 Unix 时间戳。用于检测数据新鲜度：
`time() - scanport_exporter_scan_timestamp_seconds` 明显大于 `scan_interval` 时说明扫描卡住或进程异常。
首轮扫描完成前该指标不输出。

### scanport_exporter_up

exporter 自监控：最近一轮扫描完全成功为 `1`，出现任何错误（如某条 Prometheus query 失败）为 `0`。
注意与 Prometheus 自动生成的 `up`（抓取是否成功）区分——两者含义不同：

| 指标 | 含义 |
|---|---|
| `up{job="node_scan"}` | Prometheus 能否抓取到 exporter |
| `scanport_exporter_up` | exporter 最近一轮扫描自身是否出错 |

## 常用 PromQL

```promql
# 当前关闭的端口
scanport_exporter_scan_port == 0

# 每个节点的端口开放率
avg by (node_ip) (scanport_exporter_scan_port)

# 全网开放端口总数
sum(scanport_exporter_scan_port)

# 扫描数据年龄（秒），应约等于 scan_interval + scrape_interval 之内
time() - scanport_exporter_scan_timestamp_seconds

# 最近 10 分钟内状态发生过变化的端口（抖动检测）
changes(scanport_exporter_scan_port[10m]) > 0
```

## 告警规则示例

```yaml
groups:
  - name: scanport-exporter
    rules:
      # 端口持续关闭 5 分钟
      - alert: PortClosed
        expr: scanport_exporter_scan_port == 0
        for: 5m
        labels:
          severity: warning
        annotations:
          summary: "Port {{ $labels.node_port }} closed on {{ $labels.node_ip }}"
          description: "{{ $labels.hostname }} ({{ $labels.node_ip }}) 端口 {{ $labels.node_port }} 已持续关闭 5 分钟"

      # exporter 扫描自身出错（如 Prometheus query 失败）
      - alert: ScanPortExporterScanError
        expr: scanport_exporter_up == 0
        for: 10m
        labels:
          severity: warning
        annotations:
          summary: "scanPort-exporter 最近一轮扫描出错 ({{ $labels.instance }})"

      # 扫描结果过期: 超过 5 分钟没有完成新一轮扫描
      - alert: ScanPortExporterStale
        expr: time() - scanport_exporter_scan_timestamp_seconds > 300
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: "scanPort-exporter 扫描结果已过期 ({{ $labels.instance }})"

      # 单轮扫描耗时逼近扫描周期, 需要扩容或调参
      - alert: ScanPortExporterSlowScan
        expr: scanport_exporter_scan_duration_seconds > 50
        for: 30m
        labels:
          severity: info
        annotations:
          summary: "scanPort-exporter 单轮扫描耗时 {{ $value }}s, 接近默认周期 60s"
```

`for` 时长建议 ≥ 2 个扫描周期，避免单次网络抖动误报。

## Prometheus 抓取配置

```yaml
scrape_configs:
  - job_name: node_scan
    scrape_interval: 2m      # 建议 >= scan_interval, 避免重复抓取同一份缓存
    scrape_timeout: 20s
    static_configs:
      - targets: ['127.0.0.1:9106']
```

`/metrics` 只读缓存快照，响应耗时与扫描规模无关；`scrape_timeout` 保留默认量级即可。

## Grafana 面板

导入 [grafana.json](grafana.json)（Grafana → Dashboards → Import），选择 Prometheus 数据源即可：

![grafana dashboard](img/grafana-scanPort.png)

面板按节点 × 端口展示连通性状态矩阵，适合做全集群端口健康大屏。