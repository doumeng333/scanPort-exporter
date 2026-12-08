# 配置参考

配置文件为 YAML 格式，默认路径 `config/config.yaml`，可通过 `--config_file` 指定。
本文档覆盖全部配置项、默认值、校验规则与目标语法。

## 目录

- [命令行 Flags](#命令行-flags)
- [配置项总览](#配置项总览)
- [静态目标模式（configfile）](#静态目标模式configfile)
- [动态发现模式（prometheus）](#动态发现模式prometheus)
- [目标语法](#目标语法)
  - [node_ip 语法](#node_ip-语法)
  - [ports 语法](#ports-语法)
- [校验规则与错误行为](#校验规则与错误行为)
- [热加载](#热加载)
- [完整示例](#完整示例)

## 命令行 Flags

| Flag | 默认值 | 说明 |
|---|---|---|
| `--address` | `:9106` | HTTP 监听地址 |
| `--config_file` | `config/config.yaml` | 配置文件路径 |
| `--scan_source` | `configfile` | 目标来源：`configfile` 或 `prometheus` |
| `--version` | | 打印版本号后退出 |

注意：`--scan_source` 是命令行参数，**不在配置文件中**；热加载不会改变目标来源模式。

## 配置项总览

| 配置项 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `timeout_ms` | int | `200` | 每个端口 TCP 连接超时（毫秒）。`<=0` 时回落默认值 |
| `process` | int | `10` | 单个 IP 扫描时的并发 goroutine 数。`<=0` 时回落默认值 |
| `node_process` | int | `4` | 节点级并发：同时扫描的节点数。总并发连接数 ≈ `node_process × process`。`<=0` 时回落默认值 |
| `scan_interval` | int | `60` | 后台扫描周期（秒）。`<=0` 时回落默认值 |
| `debug` | bool | `false` | 输出逐端口扫描日志（排障用，生产建议关闭） |
| `scan_address_port` | list | 无 | 静态目标列表，`configfile` 模式必填 |
| `prometheus.query` | list | 无 | Prometheus 查询列表，`prometheus` 模式必填 |

两种模式的配置可以共存在同一个文件中，实际生效哪个由 `--scan_source` 决定。

## 静态目标模式（configfile）

```yaml
scan_address_port:
  - node_ip: 192.168.1.10        # 单个 IPv4
    ports: 80,443
    hostname: "manager"
  - node_ip: 192.168.1.20-30     # IPv4 末位区间, 展开为 11 个 IP
    ports: 50001-50010
    hostname: "worker"           # 区间内所有 IP 共用该 hostname
  - node_ip: example.com         # 域名, 扫描前解析为 IP
    ports: 443
    hostname: ""                 # 可为空
```

每个列表项是一组 *目标 × 端口*：`node_ip` 展开后的每个 IP 都会扫描 `ports` 展开后的全部端口。

## 动态发现模式（prometheus）

启动时指定 `--scan_source prometheus`。exporter 每轮扫描前调用 Prometheus
[instant query API](https://prometheus.io/docs/prometheus/latest/querying/api/#instant-queries)，
把查询结果中的每个时间序列当作一个扫描目标：

```yaml
prometheus:
  query:
    - api: http://your-prometheus:9090/api/v1/query?query=up==1
      labels:
        hostname: node_host      # 从结果的哪个标签取 hostname
        node_ip: node_ip         # 从结果的哪个标签取目标 IP（必填）
        ports: 80,50001-50010    # 注意: 这是字面端口串, 不是标签名!
    - api: http://your-prometheus:9090/api/v1/query?query=node_suspended==0
      labels:
        hostname: hostname
        node_ip: ip_address
        ports: 80,12345
```

字段语义（易混淆，务必注意）：

| 字段 | 语义 |
|---|---|
| `api` | 完整的 Prometheus query URL（含 `query=` PromQL），必填 |
| `labels.node_ip` | **标签名**：从查询结果 `metric` 中取该标签的值作为目标 IP，必填 |
| `labels.hostname` | **标签名**：取该标签的值作为 hostname；可留空 |
| `labels.ports` | **字面端口串**：对每个发现的节点扫描这些端口，必填。语法同 `ports` |

行为细节：

- 每条 query 独立执行，某条失败不影响其它 query（错误聚合后置 `scanport_exporter_up=0`）
- 结果中缺少 `labels.node_ip` 对应标签的序列会被跳过并记录日志
- 取出的 IP 同样支持域名与 IPv4 末位区间展开
- HTTP 客户端超时固定 10s；响应 `status != "success"` 视为该条 query 失败
- PromQL 建议使用 `last_over_time(...[30m])` 之类的窗口，容忍节点短暂失联

## 目标语法

### node_ip 语法

| 写法 | 示例 | 展开结果 |
|---|---|---|
| 单个 IPv4 | `192.168.1.10` | 1 个 IP |
| 域名 | `example.com` | 解析后的 IP（`net.ResolveIPAddr`） |
| IPv4 末位区间 | `192.168.1.10-20` | `.10` 到 `.20` 共 11 个 IP |

区间规则：

- 仅支持 **IPv4 最后一段**；域名会先解析成 IP 再展开
- 结束值小于起始值时按单个 IP 处理；结束值封顶 `255`
- 不支持 CIDR（如 `192.168.1.0/24`）、IPv6 区间、跨段区间

### ports 语法

| 写法 | 示例 | 说明 |
|---|---|---|
| 单个端口 | `80` | |
| 逗号列表 | `80,443,8080` | |
| 区间 | `50001-50010` | 含两端 |
| 混合 | `80,443,50001-50010` | |

规则：合法范围 `1-65535`；非法项（非数字、越界）被静默跳过；重复端口去重（保留首次出现顺序）；
区间结束值不大于起始值时只取起始端口；**没有任何有效端口时该目标跳过并记录日志**。

## 校验规则与错误行为

加载配置时（启动或 `/reload`）执行以下校验，任一失败则整体拒绝：

| 校验 | 失败信息示例 |
|---|---|
| `scan_source` 必须是 `configfile` / `prometheus` | `invalid scan_source "xxx"` |
| `configfile` 模式下 `scan_address_port` 非空 | `scan_source=configfile but scan_address_port is empty` |
| `prometheus` 模式下 `prometheus.query` 非空 | `scan_source=prometheus but prometheus.query is empty` |
| 每条 query 必须有 `api`、`labels.node_ip`、`labels.ports` | `prometheus.query[0] requires api, labels.node_ip and labels.ports` |

- **启动时**校验失败：进程退出并打印错误（`log.Fatalf`）
- **热加载时**校验失败：返回 HTTP 500，**继续使用旧配置**，服务不中断
- 配置文件缺项不会 panic：数值项回落默认值，缺失列表按空处理（再走上面的非空校验）

## 热加载

```shell
curl http://127.0.0.1:9106/reload
```

- 重新读取 `--config_file` 指定的文件，校验通过后原子替换配置快照
- 替换成功后**立即触发一轮扫描**使用新配置，不必等待 `scan_interval`；
  进行中的扫描不受影响，结束后按新周期调度
- 并发调用会被串行化处理；失败返回 500 并保留旧配置
- `--scan_source`、`--address` 属于命令行参数，热加载无法修改，需重启进程

## 完整示例

```yaml
# ===== 静态目标 (--scan_source configfile, 默认) =====
scan_address_port:
  - node_ip: 192.168.1.10
    ports: 80,443,50001-50010
    hostname: "manager"
  - node_ip: 192.168.1.20-30
    ports: 80,12345
    hostname: "worker"

# ===== 扫描参数 =====
timeout_ms: 200
process: 10
node_process: 5
scan_interval: 185
debug: false

# ===== 动态发现 (--scan_source prometheus) =====
prometheus:
  query:
    - api: http://your-prometheus:9090/api/v1/query?query=last_over_time(node_state[30m])==1
      labels:
        hostname: node_host
        node_ip: node_ip
        ports: 80,12345,50001-50010
```

仓库内的 [config/config.yaml](../config/config.yaml) 是一份可直接参考的真实示例。