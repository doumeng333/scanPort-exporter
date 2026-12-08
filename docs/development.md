# 开发指南

面向贡献者：本地开发、测试、CI/CD 与提交规范。实现原理见[架构设计](architecture.md)。

## 目录

- [环境要求](#环境要求)
- [本地构建与运行](#本地构建与运行)
- [测试](#测试)
- [代码规范](#代码规范)
- [CI/CD 流水线](#cicd-流水线)
  - [ci.yml](#ciyml)
  - [release.yml](#releaseyml)
  - [dependency-upgrade.yml](#dependency-upgradeyml)
  - [static.yml（GitHub Pages）](#staticymlgithub-pages)
- [发布流程](#发布流程)
- [提交 PR 的建议](#提交-pr-的建议)

## 环境要求

- Go **1.26.11+**（`go.mod` 声明 1.26.11；CI 固定 1.26.11，Docker 用 `golang:1.26-alpine` 追踪最新补丁版）
- 当前依赖树已在 Go 1.26.11 下实测构建/测试/交叉编译通过；
  若在旧依赖快照下遇到 `golang.org/x/sys` 的 linkname 报错，见 [FAQ](faq.md#构建报-linkname-相关错误)
- 无需 CGO（`CGO_ENABLED=0`），交叉编译零依赖
- 可选：Docker（本地验证镜像构建）

## 本地构建与运行

```shell
git clone https://github.com/weiqiang333/scanPort-exporter.git
cd scanPort-exporter

# 构建（注入版本号）
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=dev" -o scanPort-exporter .

# 运行
./scanPort-exporter --config_file config/config.yaml

# 交叉编译示例
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o scanPort-exporter-linux-arm64 .

# 打包脚本（linux/amd64, 可用 GOOS/GOARCH 环境变量覆盖）
bash cmd/build.sh v1.3
```

## 测试

```shell
go vet ./...
go test -race -cover ./...
```

测试组织：

| 文件 | 覆盖内容 |
|---|---|
| `pkg/scan/scan_test.go` | 端口解析（表驱动）、端口过滤、去重、IP 展开（区间/非法输入）、真实本地端口探测（`net.Listen`）、结果构建 |
| `pkg/config/config_test.go` | 默认值、覆盖值、缺项不 panic、prometheus query 校验、非法 scan_source、文件不存在 |

约定：

- 新增功能必须带测试；bug 修复先补一个能复现的失败用例再修
- 端口解析、IP 展开这类纯逻辑用表驱动测试
- 涉及网络的测试用本地 `net.Listen` 随机端口，不依赖外网
- 配置测试用 `t.TempDir()` 写临时 YAML，不污染仓库文件

## 代码规范

- 格式化：`gofmt`（CI 的 `go vet` 会拦截明显问题）
- 错误处理：返回 `error` 并向上传递，**禁止 `panic` / `os.Exit`**（`main` 启动期的 `log.Fatalf` 除外）
- 日志：标准库 `log`；逐端口/高频日志必须包在 `debug` 开关内
- 配置：一律走 `pkg/config` 的类型化快照，**禁止全局 viper / `viper.Get(...).(type)` 断言**
- 并发：共享状态用锁或 atomic 保护；`-race` 必须干净
- 注释：exported 符号写 doc comment；关键决策写"为什么"而不是"做什么"
- 文档：新增/修改文档时，**文档开头必须带目录（TOC）**
- module 短名约定：项目内 import 用 `scanPort-exporter/pkg/...`，不要改成域名路径

## CI/CD 流水线

### ci.yml

触发：push（master/main）与 Pull Request。
步骤：`go vet ./...` → `go build ./...` → `go test -race -cover ./...`（Go 1.26.11，模块缓存）。
**PR 必须 CI 全绿才可合并。**

### release.yml

触发：推送 `v*` 格式 tag（如 `v1.3`）。两个 job：

1. **binaries**：5 平台矩阵（linux/amd64、linux/arm64、darwin/amd64、darwin/arm64、windows/amd64）
   编译打包（含 README/LICENSE/config），windows 用 zip 其余 tar.gz，
   通过 `softprops/action-gh-release` 发布到 GitHub Release 并自动生成 release notes
2. **docker**：QEMU + buildx 构建 `linux/amd64,arm64` 多架构镜像推 `ghcr.io/<owner>/scanport-exporter`，
   tag 由 metadata-action 生成（版本号 + latest），`VERSION` build-arg 注入二进制版本号

### dependency-upgrade.yml

触发：手动（Actions 页面 workflow_dispatch）。
执行 `go get -u ./... && go mod tidy`，验证 build/test 通过后自动开一个
`chore/dependency-upgrade` 分支的 PR。**升级依赖请走这条流水线**，
不要手改 go.mod 版本（go.sum 需要工具链重算）。

### static.yml（GitHub Pages）

触发：push master。把仓库根目录（含 `index.html` 落地页）发布到 GitHub Pages。

## 发布流程

1. 确认 master CI 全绿，README/文档与代码行为一致
2. 更新版本号相关文档（如有）
3. 打 tag 并推送：`git tag v1.3 && git push origin v1.3`
4. release.yml 自动产出二进制 + GitHub Release + ghcr 镜像
5. 验证：下载二进制跑 `--version`；`docker pull ghcr.io/<owner>/scanport-exporter:v1.3`

版本号建议遵循语义化版本：破坏性配置/指标变更升 major，新功能升 minor，修复升 patch。

## 提交 PR 的建议

- 一个 PR 只做一类事：bug 修复、功能、重构、文档分开提，便于 review
- PR 描述写清：动机（解决什么问题）、方案（怎么改的）、验证（测试/CI 结果）、兼容性影响
- 行为变更必须同步更新 `docs/` 对应章节与 README
- 配置示例使用占位 IP（`192.168.1.x` / `example.com`），不要提交真实生产地址
- 从上游 fork 开发时，先同步上游最新分支再开 feature 分支，减少冲突