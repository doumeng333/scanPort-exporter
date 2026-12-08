# 架构设计

面向开发者的实现原理说明。阅读前建议先过一遍[配置参考](configuration.md)了解外部行为。

## 目录

- [总体架构](#总体架构)
- [代码结构](#代码结构)
- [核心设计一：后台扫描 + 缓存快照](#核心设计一后台扫描--缓存快照)
- [核心设计二：不可变配置 + 原子热加载](#核心设计二不可变配置--原子热加载)
- [核心设计三：并发扫描模型](#核心设计三并发扫描模型)
- [错误处理策略](#错误处理策略)
- [生命周期与优雅退出](#生命周期与优雅退出)
- [已知限制](#已知限制)

## 总体架构

```
                       ┌────────────────────────────────────────────┐
                       │                main.go                     │
                       │                                            │
  Prometheus ──GET /metrics──► promhttp ──► Exporter.Collect()       │
                       │                     │ RLock 读缓存快照      │
                       │                     ▼                      │
                       │              ┌─────────────┐               │
                       │              │ nodes 缓存   │               │
                       │              │ (逐节点增量) │               │
                       │              └─────▲───────┘               │
                       │                    │ Lock 写入              │
                       │   runScanLoop goroutine (每 scan_interval)  │
                       │        │ cfgPtr.Load() 读配置快照            │
                       │        ▼                                   │
                       │   scan.CreateScan(cfg, publish)            │
                       │        │ 每节点扫完回调 publish 增量发布     │
  运维 ──GET /reload──► reloadHandler ──► config.Load() 校验          │
                       │        │ 成功后 cfgPtr.Store() 原子替换      │
                       └────────┼───────────────────────────────────┘
                                ▼
                 ┌──────────────────────────────┐
                 │ pkg/scan                     │
                 │  configfile: 静态目标列表      │
                 │  prometheus: query API 发现   │
                 │        ▼                     │
                 │  GetAllIp → 节点任务池(node_process) │
                 │  → GetIpOpenPort(process 并发 dial) │
                 │  → 每节点完成回调 publish            │
                 └──────────────────────────────┘
```

关键原则：**抓取路径（/metrics）与扫描路径（runScanLoop）完全解耦**。
Prometheus 抓取只读内存快照，耗时与扫描规模无关，从根上消除 scrape 超时。

## 代码结构

```
.
├── main.go                  # 入口: flags、Exporter 缓存、HTTP server、扫描循环、优雅退出
├── pkg/
│   ├── config/
│   │   ├── config.go        # 配置加载与校验, 每次 Load 返回不可变快照
│   │   └── config_test.go
│   └── scan/
│       ├── scan.go          # TCP 扫描器: IP/端口展开、goroutine 并发 dial
│       ├── scan_result.go   # 扫描编排: configfile/prometheus 两种目标来源
│       └── scan_test.go
├── config/                  # 示例配置 + systemd unit
├── cmd/build.sh             # 打包脚本
├── docs/                    # 本文档目录
└── .github/workflows/       # ci / release / pages / dependency-upgrade
```

依赖方向：`main → pkg/scan → pkg/config`，无循环依赖。
module 名为短名 `scanPort-exporter`（与上游一致），项目内 import 形如
`scanPort-exporter/pkg/scan`——这是 Go module 的本地包解析，**不涉及远程下载**。

## 核心设计一：后台扫描 + 缓存快照

`main.go` 中的 `Exporter` 实现 `prometheus.Collector` 接口：

- `runScanLoop` goroutine：启动立即扫一轮，之后每 `scan_interval` 一轮，另监听 wake 通道；
  每轮 `beginRound()` 重置 seen 集合 → `CreateScan` 逐节点回调 `publishNode()` 增量写入 →
  `endRound()` 清理本轮未扫到的节点（配置移除/扫描失败）并更新 `duration / lastScan / up`
- **增量发布**：扫完一个节点立即更新该节点指标，慢节点不拖累快节点可见性；
  首轮扫描期间 `/metrics` 也能逐步看到已完成节点，而非整轮结束前一片空白
- 缓存为 `nodes map[key][]Result`，key = IP|hostname|端口串（同 IP 不同端口串视为不同任务）；
  旧节点数据保留到被本轮覆盖或轮末清理，扫描期间指标不闪断
- `Collect()`：持读锁遍历缓存，用 `MustNewConstMetric` 逐条输出，**不做任何网络 IO**
- 指标用 `Desc + ConstMetric` 而非 `GaugeVec`：每轮结果是全新集合，
  ConstMetric 天然避免 GaugeVec 残留已下线节点的旧序列（stale series）问题

锁的粒度：`sync.RWMutex` 只保护缓存读写，扫描全程不持锁，抓取不会被扫描阻塞。

## 核心设计二：不可变配置 + 原子热加载

数据竞争的历史教训：旧实现用全局 viper，`/reload` 写配置与扫描读配置并发进行，存在竞争。
现方案：

1. `config.Load()` 每次用**私有** `viper.New()` 实例解析，返回独立的 `*Config` 快照，
   加载后不再修改（immutable）
2. `main` 持有 `atomic.Pointer[config.Config]`；扫描循环每轮 `Load()` 读快照
3. `/reload`：重新 `config.Load()` → 校验通过才 `Store()` 原子替换；失败返回 500 保留旧快照；
   成功后向缓冲为 1 的 wake 通道非阻塞发送信号，扫描循环立即加扫一轮（不必睡完旧周期）
4. `reloadHandler` 内部用 `sync.Mutex` 串行化并发 reload 请求

效果：新配置立即生效；进行中的扫描继续用旧快照，无锁竞争窗口。
`Config.validate()` 同时承担"缺省回落"（数值 <=0 回默认）与"硬校验"（必填项为空报错）。

## 核心设计三：并发扫描模型

`pkg/scan` 分两层：

**编排层（scan_result.go）**：`CreateScan` 按 `ScanSource` 分派，先把目标展开为节点任务列表
（configfile 展开 IP 区间；prometheus 逐条 query 发现），再交给 `node_process` 个 worker
的任务池并发扫描，**每个节点扫完立即回调 `publish`** 增量发布指标。
单节点失败只记日志不中断整轮；prometheus 模式下每条 query 独立执行，
错误用 `errors.Join` 聚合返回（决定 `scanport_exporter_up`），已成功的结果照常保留。

**执行层（scan.go）**：`GetIpOpenPort` 对单个 IP 的端口集并发扫描：

1. `getAllPort` 解析端口串 → 去重（map，保留首现顺序）
2. 端口均匀分成 `process` 份，每份一个 goroutine 顺序 `net.DialTimeout`
3. 各 goroutine 本地收集开放端口，最后互斥锁合并——避免逐端口抢锁
4. `isOpen` 用 `net.JoinHostPort` 拼地址（兼容 IPv6 字面量）；
   遇到 `too many open files` **只记日志绝不退出进程**（历史 bug：旧版直接 os.Exit）

`GetAllIp` 支持单 IP / 域名解析 / IPv4 末位区间展开，区间上限封顶 255，
非 IPv4 走区间时显式报错（历史 bug：旧版对 IPv6 直接下标越界 panic）。

## 错误处理策略

| 场景 | 行为 |
|---|---|
| 启动时配置非法 | `log.Fatalf` 退出（fail fast，交给 systemd/docker 拉起重试） |
| 热加载配置非法 | HTTP 500，保留旧配置 |
| 单个目标解析/扫描失败 | 记日志，跳过该目标，继续其它目标 |
| Prometheus 某条 query 失败 | 记日志 + 聚合错误，其它 query 照常；`up=0` |
| 文件句柄耗尽 | 记日志，该端口记为关闭，进程存活 |
| 无有效端口 | 记日志跳过，不产生 NaN/除零（历史 bug） |

原则：**运行期任何单点失败都不允许杀死进程**；整体健康状态通过 `scanport_exporter_up` 暴露给监控。

## 生命周期与优雅退出

- `signal.NotifyContext(os.Interrupt, syscall.SIGTERM)` 创建根 context
- 收到信号 → context 取消 → 扫描循环退出 + `srv.Shutdown(5s)` 排空在途请求
- `ListenAndServe` 返回 `http.ErrServerClosed` 视为正常退出
- 版本号 `var version = "dev"` 由构建时 `-ldflags "-X main.version=vX.Y"` 注入

## 已知限制

以下是当前实现的边界，贡献代码时请注意（也欢迎改进）：

- 单节点全端口扫描耗时 ≈ 端口数 × timeout_ms ÷ process（防火墙丢包型目标每个关闭端口都等满超时）；
  整轮耗时 ≈ ⌈节点数 ÷ node_process⌉ × 单节点耗时，超大目标集需调参或拆实例（见[部署指南](deployment.md)）
- IP 区间仅支持 IPv4 末位；不支持 CIDR、IPv6 区间
- Prometheus query 的 HTTP 超时固定 10s，暂不可配置
- `/metrics`、`/reload` 无鉴权，依赖网络层隔离
- 扫描循环用 `time.After(interval)`，周期从上一轮**结束**起算（非固定 tick），
  实际间隔 = 扫描耗时 + scan_interval
- module 为短名，不支持 `go install` 远程安装，请源码构建