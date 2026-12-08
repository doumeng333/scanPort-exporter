# 快速开始

5 分钟跑起 scanPort-exporter，并在 Prometheus 中看到端口连通性指标。

## 目录

- [前置条件](#前置条件)
- [安装方式](#安装方式)
  - [方式一：Docker（推荐）](#方式一docker推荐)
  - [方式二：二进制发布包](#方式二二进制发布包)
  - [方式三：源码构建](#方式三源码构建)
- [最小配置](#最小配置)
- [启动与验证](#启动与验证)
- [接入 Prometheus](#接入-prometheus)
- [导入 Grafana 面板](#导入-grafana-面板)
- [下一步](#下一步)

## 前置条件

- 一个可运行的环境：Linux / macOS / Windows，或 Docker
- 源码构建需要 Go 1.26.11+（CI 与 Docker 均已对齐 1.26）
- 可选：一套 Prometheus + Grafana 用于展示

## 安装方式

### 方式一：Docker（推荐）

```shell
# 准备一份配置文件（见下文"最小配置"）
docker run -d --name scanport-exporter -p 9106:9106 \
  -v $(pwd)/config.yaml:/etc/scanport/config.yaml:ro \
  ghcr.io/weiqiang333/scanport-exporter:latest
```

镜像为多架构（`linux/amd64`、`linux/arm64`），以非 root 用户运行。
镜像内自带默认配置 `/etc/scanport/config.yaml`，建议始终挂载自己的配置覆盖它。

### 方式二：二进制发布包

从 [Releases](https://github.com/weiqiang333/scanPort-exporter/releases) 页面选择版本，
提供 `linux/amd64`、`linux/arm64`、`darwin/amd64`、`darwin/arm64`、`windows/amd64`：

```shell
version=v1.2   # 替换为最新版本号
mkdir -p /usr/local/scanPort-exporter
wget https://github.com/weiqiang333/scanPort-exporter/releases/download/${version}/scanPort-exporter-linux-amd64-${version}.tar.gz
tar -zxf scanPort-exporter-linux-amd64-${version}.tar.gz -C /usr/local/scanPort-exporter
cd /usr/local/scanPort-exporter
# 先编辑 config/config.yaml, 再启动:
./scanPort-exporter --config_file config/config.yaml
```

systemd 常驻部署见[部署指南](deployment.md)。

### 方式三：源码构建

```shell
git clone https://github.com/weiqiang333/scanPort-exporter.git
cd scanPort-exporter
CGO_ENABLED=0 go build -o scanPort-exporter .
./scanPort-exporter --config_file config/config.yaml
```

## 最小配置

新建 `config.yaml`，静态目标模式（`--scan_source configfile`，默认）只需要这一段：

```yaml
scan_address_port:
  - node_ip: 192.168.1.10        # 单个 IP / 域名 / IPv4 末位区间(如 192.168.1.10-20)
    ports: 80,443,50001-50010    # 端口列表与区间
    hostname: "manager"          # 展示用主机名, 可为空

timeout_ms: 200      # 每端口 TCP 连接超时(毫秒)
process: 10          # 扫描并发 goroutine 数
scan_interval: 185    # 后台扫描周期(秒)
debug: false         # 逐端口调试日志
```

完整配置项与 Prometheus 动态发现模式见[配置参考](configuration.md)。

## 启动与验证

```shell
# 启动（默认监听 :9106）
./scanPort-exporter --config_file config.yaml

# 验证版本
./scanPort-exporter --version

# 验证指标（启动后会立即执行第一轮扫描）
curl -s http://127.0.0.1:9106/metrics | grep scanport_exporter
```

预期输出类似：

```
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="80"} 1
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="443"} 0
scanport_exporter_scan_duration_seconds 0.412
scanport_exporter_scan_timestamp_seconds 1.7651e+09
scanport_exporter_up 1
```

`1` 表示端口开放，`0` 表示关闭。浏览器访问 `http://127.0.0.1:9106/` 可看到首页导航。

## 接入 Prometheus

在 `prometheus.yml` 中追加：

```yaml
scrape_configs:
  - job_name: node_scan
    scrape_interval: 2m
    scrape_timeout: 20s
    static_configs:
      - targets: ['127.0.0.1:9106']   # 替换为 exporter 实际地址
```

由于扫描在后台完成、`/metrics` 只读缓存，抓取耗时与扫描规模无关，不会触发 scrape 超时。

## 导入 Grafana 面板

1. Grafana → Dashboards → Import
2. 上传 [docs/grafana.json](grafana.json)
3. 选择你的 Prometheus 数据源

效果预览：

![grafana dashboard](img/grafana-scanPort.png)

## 下一步

- [配置参考](configuration.md)：IP 区间、端口区间、Prometheus 动态发现
- [指标与告警](metrics-and-alerting.md)：端口关闭告警规则
- [部署指南](deployment.md)：systemd / 生产调优
- [常见问题 FAQ](faq.md)：排障