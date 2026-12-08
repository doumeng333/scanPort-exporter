# 部署指南

生产环境部署方式与调优建议。安装步骤见[快速开始](getting-started.md)。

## 目录

- [systemd 部署](#systemd-部署)
- [Docker 部署](#docker-部署)
  - [docker run](#docker-run)
  - [docker compose](#docker-compose)
- [日志查看](#日志查看)
  - [日志去向](#日志去向)
  - [systemd / journald](#systemd--journald)
  - [Docker / 容器日志](#docker--容器日志)
  - [调试日志](#调试日志)
- [生产调优](#生产调优)
  - [文件句柄限制 ulimit](#文件句柄限制-ulimit)
  - [扫描参数估算](#扫描参数估算)
  - [多实例拆分](#多实例拆分)
- [安全建议](#安全建议)
- [升级与回滚](#升级与回滚)

## systemd 部署

发布包内附带 [config/scanPort-exporter.service](../config/scanPort-exporter.service)：

```shell
cd /usr/local/scanPort-exporter
cp config/scanPort-exporter.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now scanPort-exporter
systemctl status scanPort-exporter
journalctl -u scanPort-exporter -f    # 查看日志
```

unit 文件要点（可按需修改）：

| 配置 | 值 | 说明 |
|---|---|---|
| `WorkingDirectory` | `/usr/local/scanPort-exporter/` | 与二进制部署路径一致 |
| `ExecStart --scan_source` | `prometheus` | 模板默认动态发现模式；静态目标改为 `configfile` |
| `Restart` | `on-failure` + `RestartSec=5` | 异常退出自动拉起 |
| `LimitNOFILE` | `65536` | 高并发扫描需要足够文件句柄 |

修改配置后热加载即可，无需重启：`curl http://127.0.0.1:9106/reload`。

## Docker 部署

### docker run

```shell
docker run -d --name scanport-exporter \
  -p 9106:9106 \
  -v $(pwd)/config.yaml:/etc/scanport/config.yaml:ro \
  --restart unless-stopped \
  --ulimit nofile=65536:65536 \
  ghcr.io/weiqiang333/scanport-exporter:latest
```

- 镜像基于 alpine，多架构 `linux/amd64` / `linux/arm64`，非 root（uid 10001）运行
- 已包含 `ca-certificates`，`prometheus.query.api` 可以是 HTTPS
- 配置以只读挂载覆盖镜像内的 `/etc/scanport/config.yaml`
- 修改挂载的配置后热加载：`curl http://127.0.0.1:9106/reload`
- 需要 `--scan_source prometheus` 时追加在镜像名之后：

```shell
docker run -d ... ghcr.io/weiqiang333/scanport-exporter:latest \
  --config_file /etc/scanport/config.yaml --scan_source prometheus
```

### docker compose

```yaml
services:
  scanport-exporter:
    image: ghcr.io/weiqiang333/scanport-exporter:latest
    container_name: scanport-exporter
    ports:
      - "9106:9106"
    volumes:
      - ./config.yaml:/etc/scanport/config.yaml:ro
    restart: unless-stopped
    ulimits:
      nofile:
        soft: 65536
        hard: 65536
```

## 日志查看

### 日志去向

exporter 使用标准库 `log`，全部日志输出到 **stderr**，**不写日志文件、不做轮转**（云原生惯例：
进程只负责输出，收集与轮转交给运行环境）。因此"日志在哪"取决于部署方式：

| 部署方式 | 日志去向 | 查看命令 |
|---|---|---|
| 裸进程 | 启动它的终端 | 直接看终端；落盘需自行重定向 |
| systemd | journald | `journalctl -u scanPort-exporter` |
| Docker | 容器日志驱动（默认 json-file） | `docker logs scanport-exporter` |
| Kubernetes | 容器运行时日志 | `kubectl logs <pod>` |

裸进程想落盘：`./scanPort-exporter ... >> /var/log/scanport-exporter.log 2>&1`，
轮转自行配 logrotate（注意用 `copytruncate` 或配合重启，进程不会重新打开文件）。

### systemd / journald

```shell
journalctl -u scanPort-exporter -f                 # 实时跟踪
journalctl -u scanPort-exporter --since "1 hour ago"   # 最近一小时
journalctl -u scanPort-exporter -p err             # 只看错误级别以上
journalctl -u scanPort-exporter --no-pager | grep "scan completed"   # 每轮扫描摘要
```

journald 自带持久化与轮转，无需额外配置。

### Docker / 容器日志

```shell
docker logs -f --tail 100 scanport-exporter        # 实时跟踪最后 100 行
docker logs --since 30m scanport-exporter          # 最近 30 分钟
docker compose logs -f scanport-exporter           # compose 部署
```

说明：

- 容器内**没有日志文件**，日志由 Docker daemon 收集，宿主机实际存于
  `/var/lib/docker/containers/<容器ID>/<容器ID>-json.log`（不建议直接读，用 `docker logs`）
- 默认 json-file 驱动**不轮转**，长期运行建议限制大小，在 `/etc/docker/daemon.json` 配：

```json
{
  "log-driver": "json-file",
  "log-opts": { "max-size": "10m", "max-file": "3" }
}
```

或单容器启动时加 `--log-opt max-size=10m --log-opt max-file=3`。

- 容器以非 root（uid 10001）运行，但日志收集由 daemon 完成，不受影响

### 调试日志

默认每轮扫描只输出一行摘要（`scan completed: N results in X.XXXs`）。
排障时打开逐端口日志：配置 `debug: true` 后 `curl http://127.0.0.1:9106/reload`（免重启），
会额外输出每个端口的探测结果、每 IP 的并发/耗时统计。问题定位后建议改回 `false`，
大规模目标下 debug 日志量很大。

## 生产调优

### 文件句柄限制 ulimit

每个并发 TCP 连接占用一个文件句柄，峰值并发连接数 ≈ `node_process × process`。出现日志
`连接数超出系统限制, 请调低 process 或提高 ulimit -n` 时：

- systemd：`LimitNOFILE=65536`（模板已带）
- Docker：`--ulimit nofile=65536:65536`
- 裸进程：`ulimit -n 65536` 后再启动

进程**不会**因此退出（只记日志），但超限期间的连接会失败，导致结果误报为端口关闭，应尽快处理。

### 扫描参数估算

两级并发，分开估算：

```
单节点耗时 ≈ 端口数 × 平均连接耗时 / process
整轮耗时   ≈ ⌈节点数 / node_process⌉ × 单节点耗时
```

注意：目标若是**防火墙丢包型**（云安全组典型行为，不回 RST），每个关闭端口都等满
`timeout_ms`；若目标正常回 RST，关闭端口毫秒级返回，实际耗时远小于估算。
典型例子：65535 端口 × 200ms ÷ 30 并发 ≈ 437s——全端口扫丢包型主机就是这么慢，
要么提高 `process`（300 → ≈44s），要么只扫需要的端口。

保守按全部超时估算：

| 规模 | 参数 | 估算整轮耗时 |
|---|---|---|
| 10 节点 × 20 端口 | `process=10, node_process=4, timeout_ms=200` | ≈ 1.2s |
| 100 节点 × 50 端口 | `process=10, node_process=4, timeout_ms=200` | ≈ 25s |
| 100 节点 × 50 端口 | `process=10, node_process=1, timeout_ms=200` | ≈ 100s ⚠️ 超过默认周期 60s |
| 1 节点 × 65535 端口 | `process=30, timeout_ms=200` | ≈ 437s ⚠️ 提高 process 或缩小端口范围 |

调优顺序建议：

1. 观察 `scanport_exporter_scan_duration_seconds`，确保 **耗时 < scan_interval 的一半**
2. 内网目标 `timeout_ms` 可降到 100 以下；跨公网建议 500-1000 以减少误报
3. 提高 `process`（单节点提速）与 `node_process`（多节点提速），
   注意 ulimit 与目标侧防火墙的连接频率限制
4. 仍不够则调大 `scan_interval`，或拆分多实例

### 多实例拆分

单个 exporter 以 `node_process` 并发扫描节点（节点内端口再并发）。规模很大时按机房/网段拆多个实例，
各自监听不同端口或部署在不同主机，Prometheus 配多个 target 即可，指标天然按 `node_ip` 区分。

## 安全建议

- `/metrics` 与 `/reload` 均无鉴权，**不要直接暴露公网**；用防火墙/安全组限制来源，
  或绑定内网地址启动：`--address 127.0.0.1:9106`
- `/reload` 只重读既有配置文件，不接受请求体，风险面小，但仍建议仅监控网段可访问
- 扫描他人网络可能触发对方 IDS/防火墙告警，只扫描自己拥有或已授权的目标

## 升级与回滚

- 二进制：下载新版发布包解压到新目录，切换 systemd 的 `WorkingDirectory`/`ExecStart` 后
  `systemctl daemon-reload && systemctl restart scanPort-exporter`；回滚即切回旧目录
- Docker：`docker pull` 新 tag 后重建容器；建议固定版本号 tag（如 `:v1.3`）而非 `:latest`，回滚时改回旧 tag
- 配置文件向后兼容：新增项均有默认值，旧配置可直接用于新版本