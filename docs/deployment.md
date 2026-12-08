# 部署指南

生产环境部署方式与调优建议。安装步骤见[快速开始](getting-started.md)。

## 目录

- [systemd 部署](#systemd-部署)
- [Docker 部署](#docker-部署)
  - [docker run](#docker-run)
  - [docker compose](#docker-compose)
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

## 生产调优

### 文件句柄限制 ulimit

每个并发 TCP 连接占用一个文件句柄。出现日志
`连接数超出系统限制, 请调低 process 或提高 ulimit -n` 时：

- systemd：`LimitNOFILE=65536`（模板已带）
- Docker：`--ulimit nofile=65536:65536`
- 裸进程：`ulimit -n 65536` 后再启动

进程**不会**因此退出（只记日志），但超限期间的连接会失败，导致结果误报为端口关闭，应尽快处理。

### 扫描参数估算

单轮扫描耗时粗估：

```
耗时 ≈ 节点数 × 端口数 × 平均连接耗时 / process
```

其中关闭的端口通常等满 `timeout_ms`，开放的端口耗时约为 RTT。保守按全部超时估算：

| 规模 | 参数 | 估算耗时 |
|---|---|---|
| 10 节点 × 20 端口 | `process=10, timeout_ms=200` | ≈ 4s |
| 100 节点 × 50 端口 | `process=10, timeout_ms=200` | ≈ 100s ⚠️ 超过默认周期 60s |
| 100 节点 × 50 端口 | `process=100, timeout_ms=200` | ≈ 10s |

调优顺序建议：

1. 观察 `scanport_exporter_scan_duration_seconds`，确保 **耗时 < scan_interval 的一半**
2. 内网目标 `timeout_ms` 可降到 100 以下；跨公网建议 500-1000 以减少误报
3. 提高 `process`（注意 ulimit 与目标侧防火墙的连接频率限制）
4. 仍不够则调大 `scan_interval`，或拆分多实例

### 多实例拆分

单个 exporter 串行遍历节点（节点内端口并发）。规模很大时按机房/网段拆多个实例，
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