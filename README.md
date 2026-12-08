# scanPort-exporter

**High-performance TCP port connectivity scanner & Prometheus exporter, written in Go.**

Monitor whether ports are reachable across your whole fleet — scan targets can be defined statically or **discovered dynamically from Prometheus queries**, with a ready-to-use Grafana dashboard.

[![CI](https://github.com/weiqiang333/scanPort-exporter/actions/workflows/ci.yml/badge.svg)](https://github.com/weiqiang333/scanPort-exporter/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/weiqiang333/scanPort-exporter)](https://github.com/weiqiang333/scanPort-exporter/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/weiqiang333/scanPort-exporter)](https://goreportcard.com/report/github.com/weiqiang333/scanPort-exporter)
[![License: MIT](https://img.shields.io/github/license/weiqiang333/scanPort-exporter)](LICENSE)

[中文文档](README-cn.md)

## Table of Contents

- [Features](#features)
- [scanPort-exporter vs blackbox_exporter](#scanport-exporter-vs-blackbox_exporter)
- [Quick Start](#quick-start)
- [Documentation](#documentation)
- [Configuration](#configuration)
- [Metrics](#metrics)
- [Prometheus scrape config](#prometheus-scrape-config)
- [Grafana](#grafana)
- [License](#license)

## Features

- 🚀 **High concurrency** — goroutine-based TCP scanning with two-level concurrency (`node_process` nodes × `process` ports) and per-port timeout (`timeout_ms`)
- 🔎 **Prometheus-driven target discovery** — scan targets come from any PromQL query (e.g. `up == 1`), no need to maintain node lists by hand
- 📦 **Flexible target syntax** — IP ranges (`192.168.1.10-20`), port lists and ranges (`80,443,50001-50010`), domain names
- ⏱️ **Background scanning + cached results** — `/metrics` responds instantly regardless of fleet size, never hits Prometheus scrape timeouts; results are published per node as soon as each node finishes
- 🔥 **Hot reload** — `GET /reload` re-reads the config without restart; invalid configs are rejected and the old one kept
- 📊 **Grafana dashboard included** — import [docs/grafana.json](docs/grafana.json) and get a fleet-wide port status board
- 🐳 **Docker & multi-arch binaries** — `linux/amd64`, `linux/arm64`, `darwin`, `windows` releases and `ghcr.io` images

## scanPort-exporter vs blackbox_exporter

| | scanPort-exporter | blackbox_exporter |
|---|---|---|
| Goal | Fleet-wide **port reachability monitoring** | Per-target protocol probing (HTTP/DNS/ICMP/TCP...) |
| Target discovery | **PromQL query against your Prometheus** or static config | Prometheus relabeling, one probe per target |
| Scan model | One exporter scans **many nodes × many ports** concurrently | One probe request per target |
| Metrics | `scan_port{hostname,node_ip,node_port}` gauge per port | `probe_success` per probe |
| Best for | "Are ports 50001-50010 open on all my nodes?" dashboards & alerts | Deep protocol checks (TLS, HTTP status, DNS...) |

They complement each other: use scanPort-exporter for breadth, blackbox_exporter for depth.

## Quick Start

### Docker

```shell
docker run -d --name scanport-exporter -p 9106:9106 \
  -v $(pwd)/config.yaml:/etc/scanport/config.yaml:ro \
  ghcr.io/weiqiang333/scanport-exporter:latest
```

### Binary release

```shell
version=v1.2   # pick the latest from the Releases page
mkdir -p /usr/local/scanPort-exporter
wget https://github.com/weiqiang333/scanPort-exporter/releases/download/${version}/scanPort-exporter-linux-amd64-${version}.tar.gz
tar -zxf scanPort-exporter-linux-amd64-${version}.tar.gz -C /usr/local/scanPort-exporter
cd /usr/local/scanPort-exporter
# edit config/config.yaml first, then:
cp config/scanPort-exporter.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now scanPort-exporter
```

### Build from source

```shell
git clone https://github.com/weiqiang333/scanPort-exporter.git
cd scanPort-exporter
CGO_ENABLED=0 go build -o scanPort-exporter .
```

## Documentation

Full documentation lives in **[docs/](docs/README.md)** (Chinese):

| For users | For developers |
|---|---|
| [Getting Started](docs/getting-started.md) · [Configuration](docs/configuration.md) · [Metrics & Alerting](docs/metrics-and-alerting.md) | [Architecture](docs/architecture.md) |
| [Deployment](docs/deployment.md) · [FAQ](docs/faq.md) | [Development Guide](docs/development.md) |

## Configuration

`config/config.yaml`:

```yaml
# static targets (scan_source=configfile)
scan_address_port:
  - node_ip: 192.168.1.10-12     # single IP, domain, or IPv4 last-octet range
    ports: 80,443,50001-50010    # port lists and ranges
    hostname: "manager"

timeout_ms: 200      # per-port dial timeout in ms
process: 58          # per-node port concurrency (goroutines)
node_process: 5      # concurrent nodes being scanned
scan_interval: 185    # background scan period in seconds
debug: false         # verbose per-port logs

# dynamic targets (scan_source=prometheus)
prometheus:
  query:
    - api: http://your-prometheus:9090/api/v1/query?query=up==1
      labels:
        hostname: node_host      # label used as hostname
        node_ip: node_ip         # label used as target IP
        ports: 80,50001-50010    # ports to scan on every discovered node
```

### Flags

| Flag | Default | Description |
|---|---|---|
| `--address` | `:9106` | Listen address |
| `--config_file` | `config/config.yaml` | Config file path |
| `--scan_source` | `configfile` | `configfile` or `prometheus` |
| `--version` | | Print version |

### HTTP API

| Endpoint | Description |
|---|---|
| `GET /metrics` | Prometheus metrics (cached scan results) |
| `GET /reload` | Hot-reload the config file |
| `GET /` | Landing page |

## Metrics

```
# HELP scanport_exporter_scan_port Port connectivity scan result, 0 closed, 1 open
# TYPE scanport_exporter_scan_port gauge
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="80"} 1
scanport_exporter_scan_port{hostname="manager",node_ip="192.168.1.10",node_port="443"} 0
```

| Metric | Meaning |
|---|---|
| `scanport_exporter_scan_port` | Port status: `1` open, `0` closed |
| `scanport_exporter_scan_duration_seconds` | Duration of the last background scan |
| `scanport_exporter_scan_timestamp_seconds` | Unix time of the last completed scan |
| `scanport_exporter_up` | `1` if the last scan finished without errors |

Example alert — a port has been closed for 5 minutes:

```yaml
- alert: PortClosed
  expr: scanport_exporter_scan_port == 0
  for: 5m
  labels: {severity: warning}
  annotations:
    summary: "Port {{ $labels.node_port }} closed on {{ $labels.node_ip }}"
```

## Prometheus scrape config

```yaml
- job_name: node_scan
  scrape_interval: 2m
  scrape_timeout: 20s
  static_configs:
  - targets: ['127.0.0.1:9106']
```

## Grafana

Import the [dashboard template](docs/grafana.json) into Grafana:

![scan grafana](docs/img/grafana-scanPort.png)

## License

[MIT](LICENSE)