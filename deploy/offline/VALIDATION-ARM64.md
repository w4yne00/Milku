# 麒麟 V10 ARM64 离线首装验证记录

关联工单 #8。复测步骤见[离线安装说明](README.md)。

## 验证包

| 项目 | 实测值 |
| --- | --- |
| 文件 | `milku-0.9.1-linux-arm64-validation.tar.gz`，2,532,196,849 字节 |
| SHA-256 | `5958b6a7d100f5db303cee3f110b0d2f25ed3ae6901b5e0b0a17cad85ea86878` |
| 版本 | `0.9.1`，源码提交 `da369dab8408` |
| 镜像 | `milku/frontend`、`milku/app`、`milku/docreader` 均为 `0.9.1-da369dab8408`，另含 `paradedb/paradedb:v0.25.11-pg17` 与 `redis:7.0.15-alpine`。五个镜像均为 `linux/arm64`。 |

## 验证环境

2026 年 12 月 18 日通过 SSH 核对 UTM `KylinV10`：

| 项目 | 实测值 |
| --- | --- |
| 操作系统 | 银河麒麟桌面操作系统 V10 SP1，发行编号 `2403` |
| 架构与内核 | `aarch64`，`5.4.18-110-generic` |
| 硬件环境 | Apple Silicon 上的 UTM 虚拟机，客体报告 `qemu` |
| Docker Compose | ARM64 插件 `v5.3.1`，已在虚拟机执行版本检查 |
| Docker | 麒麟软件源安装的 Docker 26.1.3，守护进程已启动。SSH 用户无法访问引擎套接字，隔离测试终端等待管理员认证。 |

归档传入虚拟机后通过了外层 SHA-256 校验。

## ARM64 隔离验证

在 Docker Desktop 的 ARM64 Linux 环境使用 Docker 引擎 26.1.3 和 Compose v5.3.1。测试引擎从空数据目录启动，只有回环接口和 Docker 网桥，无 IPv4 或 IPv6 默认路由。

| 操作 | 结果 |
| --- | --- |
| 空引擎运行 `restart` | 退出并提示缺少 `milku/docreader:0.9.1-da369dab8408`，指向 `install`。 |
| `install` 后打开首页 | 从 `images.tar` 导入五个镜像，五个服务均健康，首页返回成功。 |
| `restart` | 五个服务重建并恢复健康。数据库迁移为 `137`，`dirty=false`，包含 `vector 0.8.4`、`pg_trgm 1.6`、`pg_search 0.25.11`。 |
| 导入与问答 | 临时账号导入 `handover.txt`，解析状态为 `completed`。明确选中文档后，回答给出「松林楼 307 室」，返回引用并可下载核对原文件。重建容器后重新登录，问答与原文下载复测通过。 |
| 打包和安装脚本回归 | 13 项测试通过，含真实 Compose 配置解析。ShellCheck 和容器入口脚本测试通过。 |

问答使用两个独立的本地测试模型服务，分别运行 Qwen2.5-0.5B-Instruct 与 Nomic Embed Text v1.5。测试模型没有打入 Milku 归档。首次未明确指向文档的问题被小型对话模型判为闲聊，未返回引用。

ARM64 Linux 的全量 Go 测试出现失败。其中 `TestPolicyAllowsPublicHostname` 在 `origin/main` 同样失败，测试环境将公网域名解析到 `198.18.0.250`，触发了地址策略。

## 麒麟 V10 待验收

在 KylinV10 的空白隔离引擎验证归档导入、启动和重启，记录网络出口。接入获授权的网内对话和向量模型，导入资料并核对回答和原文引用，重启后复查。补录依赖缺失及模型不可达的提示。
