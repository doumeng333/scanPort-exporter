# scanPort-exporter 文档中心

面向使用者与开发者的完整文档。项目主页见 [README](../README.md) / [中文 README](../README-cn.md)。

## 目录

- [文档导航](#文档导航)
  - [使用者文档](#使用者文档)
  - [开发者文档](#开发者文档)
- [项目一句话介绍](#项目一句话介绍)
- [反馈与贡献](#反馈与贡献)

## 文档导航

### 使用者文档

| 文档 | 内容 | 适合谁 |
|---|---|---|
| [快速开始](getting-started.md) | 安装（Docker / 二进制 / 源码）、首次运行、验证指标 | 第一次接触本项目的人 |
| [配置参考](configuration.md) | 全部配置项、默认值、校验规则、目标语法、完整示例 | 需要定制扫描目标的人 |
| [指标与告警](metrics-and-alerting.md) | 指标详解、PromQL 示例、告警规则、Prometheus 抓取配置、Grafana 面板 | 接入监控体系的人 |
| [部署指南](deployment.md) | systemd、Docker、生产环境调优（ulimit / 并发 / 周期） | 运维 / SRE |
| [常见问题 FAQ](faq.md) | 超时、文件句柄、热加载失败、目标解析等排障 | 遇到问题的人 |

### 开发者文档

| 文档 | 内容 | 适合谁 |
|---|---|---|
| [架构设计](architecture.md) | 模块划分、后台扫描 + 缓存模型、并发与热加载设计 | 想理解实现原理的人 |
| [开发指南](development.md) | 本地构建、测试、代码结构、CI/CD、发布流程、PR 规范 | 想贡献代码的人 |

## 项目一句话介绍

**scanPort-exporter** 是一个用 Go 编写的高性能 TCP 端口连通性扫描器 + Prometheus exporter：
一个实例即可并发扫描 *多节点 × 多端口*，扫描目标支持静态配置或通过 PromQL 从 Prometheus 动态发现，
后台定时扫描 + 结果缓存保证 `/metrics` 毫秒级响应，并附带开箱即用的 Grafana 仪表板。

与 blackbox_exporter 的定位差异：scanPort-exporter 负责**广度**（全集群端口可达性面板），
blackbox_exporter 负责**深度**（单目标协议级探测），二者互补。

## 反馈与贡献

- Bug 反馈 / 功能建议：[GitHub Issues](https://github.com/weiqiang333/scanPort-exporter/issues)
- 贡献代码：请先阅读[开发指南](development.md)
- 许可证：[MIT](../LICENSE)