# 常见问题 FAQ

按现象索引的排障手册。原理性解释见[架构设计](architecture.md)，参数说明见[配置参考](configuration.md)。

## 目录

- [启动类问题](#启动类问题)
  - [启动即退出：Fatal error config file](#启动即退出fatal-error-config-file)
  - [端口被占用：http server error](#端口被占用http-server-error)
- [扫描结果类问题](#扫描结果类问题)
  - [端口明明是开的，指标却是 0](#端口明明是开的指标却是-0)
  - [日志出现 too many open files](#日志出现-too-many-open-files)
  - [某些节点没有出现在指标里](#某些节点没有出现在指标里)
  - [单节点扫描耗时几百秒 / 部分节点指标出现得慢](#单节点扫描耗时几百秒--部分节点指标出现得慢)
  - [prometheus 模式查不到目标 / up 指标为 0](#prometheus-模式查不到目标--up-指标为-0)
- [指标与抓取类问题](#指标与抓取类问题)
  - [/metrics 响应慢或 Prometheus 抓取超时](#metrics-响应慢或-prometheus-抓取超时)
  - [指标数据"不新鲜"，改了配置半天不生效](#指标数据不新鲜改了配置半天不生效)
- [热加载类问题](#热加载类问题)
  - [/reload 返回 500](#reload-返回-500)
  - [reload 成功但扫描行为没变](#reload-成功但扫描行为没变)
- [日志类问题](#日志类问题)
  - [日志在哪里？容器化部署怎么看日志？](#日志在哪里容器化部署怎么看日志)
- [构建类问题](#构建类问题)
  - [构建报 linkname 相关错误](#构建报-linkname-相关错误)
- [还是没解决？](#还是没解决)

## 启动类问题

### 启动即退出：Fatal error config file

启动期配置校验失败会 fail fast，看错误信息定位：

| 错误信息 | 原因与解决 |
|---|---|
| `read config file: ...` | 路径不对。确认 `--config_file` 指向存在的 YAML 文件 |
| `invalid scan_source "xxx"` | `--scan_source` 只能是 `configfile` 或 `prometheus` |
| `scan_source=configfile but scan_address_port is empty` | 配置里缺 `scan_address_port` 列表，或想用动态发现却没加 `--scan_source prometheus` |
| `scan_source=prometheus but prometheus.query is empty` | 配置里缺 `prometheus.query` 列表 |
| `prometheus.query[N] requires api, labels.node_ip and labels.ports` | 第 N 条 query 缺必填字段 |

### 端口被占用：http server error

`listen tcp :9106: bind: ...` 说明监听地址冲突。换端口启动：`--address :9107`，
或用 `ss -lntp | grep 9106`（Windows：`netstat -ano | findstr 9106`）找到占用进程。

## 扫描结果类问题

### 端口明明是开的，指标却是 0

`0` 的真实含义是"TCP 连接在 `timeout_ms`（默认 200ms）内未建立"。逐项排查：

1. **超时太短**：跨公网/高延迟链路 200ms 可能不够，调大 `timeout_ms`（如 500-1000）
2. **防火墙/安全组**：exporter 所在主机到目标的链路被拦截；在 exporter 主机上
   `nc -zv <ip> <port>` 验证连通性（要以 exporter 的视角测，不是你自己的电脑）
3. **目标限流**：连接频率过高被目标防火墙拉黑，调低 `process`
4. **句柄耗尽**：见下一节
5. 打开 `debug: true` + `/reload`，观察逐端口日志定位

### 日志出现 too many open files

并发连接数超过系统文件句柄限制。进程不会退出，但超限端口会被误判为关闭。
解决：systemd 配 `LimitNOFILE=65536`；docker 加 `--ulimit nofile=65536:65536`；
裸进程先 `ulimit -n 65536`。或调低 `process`。详见[部署指南](deployment.md#文件句柄限制-ulimit)。

### 某些节点没有出现在指标里

按日志关键字定位：

| 日志 | 含义 |
|---|---|
| `域名解析失败` | `node_ip` 的域名在 exporter 主机上解析不了（DNS 配置/内网域名） |
| `区间扫描仅支持 IPv4 地址` | 域名解析成了 IPv6，或写了 IPv6 区间 |
| `没有可扫描的有效端口` | `ports` 串全部非法（非数字/越界/空），检查语法 |
| `结果缺少 xxx 标签, 跳过` | prometheus 模式下该序列没有 `labels.node_ip` 指定的标签 |

另注意：目标写错（如区间 `30-20` 结束小于起始）会按单个 IP 处理，不报错。

### 单节点扫描耗时几百秒 / 部分节点指标出现得慢

单节点耗时 ≈ 端口数 × `timeout_ms` ÷ `process`。全端口（65535）扫**防火墙丢包型**主机
（不回 RST，每个关闭端口等满超时）时，30 并发 × 200ms 就是 ≈437s，属参数决定的正常现象。
提速：提高 `process`、缩小端口范围、内网降低 `timeout_ms`。

指标是**逐节点增量发布**的：慢节点只拖累它自己，其它节点扫完立即可见；
多节点整体慢则提高 `node_process`。估算公式与调优顺序见
[部署指南 · 扫描参数估算](deployment.md#扫描参数估算)。

### prometheus 模式查不到目标 / up 指标为 0

1. 浏览器/curl 直接访问配置里的 `api` URL，确认返回 `"status":"success"` 且 `data.result` 非空
2. PromQL 瞬时查询无数据：节点上报有间隔时用 `last_over_time(metric[30m])` 加窗口
3. HTTPS 私有证书：容器内已带 ca-certificates，但自签证书需要把 CA 挂进容器信任目录
4. 某条 query 失败只影响该条（`scanport_exporter_up=0`），其余 query 的目标照常扫描；
   看日志中 `prometheus.query[N]` 前缀定位是哪条

## 指标与抓取类问题

### /metrics 响应慢或 Prometheus 抓取超时

当前架构下 `/metrics` 只读内存缓存，正常应为毫秒级。若仍慢：

- 确认跑的是新版本（`--version`）；旧版（v1.2 及以前）是抓取时同步扫描，必然超时，请升级
- 序列数极大（数十万端口）时导出序列化本身有开销，考虑拆实例
- 排查主机负载/网络，而非扫描参数

### 指标数据"不新鲜"，改了配置半天不生效

数据链路延迟 = 扫描周期 + 抓取周期。默认 `scan_interval=60s`、`scrape_interval=2m`，
最坏 3 分钟才能在 Prometheus 里看到变化，属正常。想更快：调小两个周期；
改完配置 `curl /reload` 会立即重扫（看 `scan_timestamp_seconds` 确认），剩下的延迟只来自抓取周期。

## 热加载类问题

### /reload 返回 500

响应体里就是校验失败原因，对照[启动类问题](#启动即退出fatal-error-config-file)的表格修复配置后重试。
**旧配置仍在生效**，服务不受影响。

### reload 成功但扫描行为没变

- reload 成功会**立即触发一轮扫描**；若指标仍无变化，先确认改的是配置文件而非命令行参数，
  再看 `scan_timestamp_seconds` 是否已更新（未更新说明 reload 实际失败了，看响应码）
- `--scan_source`、`--address` 是命令行参数，reload 改不了，需要重启进程
- Docker 挂载的是文件而非目录时，某些编辑器"原子保存"（写新文件替换旧文件）会导致容器内
  仍看到旧 inode——用 `docker restart` 或挂载目录解决

## 日志类问题

### 日志在哪里？容器化部署怎么看日志？

exporter 只向 stderr 输出日志，**不写日志文件**。按部署方式查：

- Docker：`docker logs -f --tail 100 scanport-exporter`（compose 用 `docker compose logs -f`）
- systemd：`journalctl -u scanPort-exporter -f`
- 裸进程：看启动终端，落盘需自行重定向

逐端口详细日志需开 `debug: true` 并 `/reload`。完整说明（含容器日志轮转配置）见
[部署指南 · 日志查看](deployment.md#日志查看)。

## 构建类问题

### 构建报 linkname 相关错误

旧版 `golang.org/x/sys`（2022 年快照）在 Go 1.23+ linker 下可能报 `//go:linkname` 错误。
本项目已升级到新版 `x/sys` 并统一使用 Go 1.26.11，此问题已不存在。
若你在旧分支/旧依赖快照下遇到此问题，合并最新依赖或跑 dependency-upgrade 流水线即可。
详见[开发指南](development.md#环境要求)。

## 还是没解决？

提 [Issue](https://github.com/weiqiang333/scanPort-exporter/issues) 时请附带：

1. `--version` 输出与部署方式（二进制/Docker/systemd）
2. 脱敏后的配置文件（真实公网 IP 请打码）
3. 相关日志片段（可开 `debug: true` 复现）
4. `curl -s http://127.0.0.1:9106/metrics | grep scanport_exporter_ | head` 的输出