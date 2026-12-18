# 麒麟 V10 ARM64 离线首装验证记录

关联工单 #8。复测步骤见[离线安装说明](README.md)。

## 验证包

| 项目 | 实测值 |
| --- | --- |
| 文件 | `milku-0.9.1-linux-arm64-validation.tar.gz`，2,532,180,396 字节 |
| SHA-256 | `14be6dbac75c4610f10a701f642f9c03c99b699bac3a71ead23edd16535a14b9` |
| 版本 | `0.9.1`，源码提交 `451650954a6e` |
| 镜像 | `milku/frontend`、`milku/app`、`milku/docreader` 均为 `0.9.1-451650954a6e`，另含 `paradedb/paradedb:v0.25.11-pg17` 与 `redis:7.0.15-alpine`。五个镜像均为 `linux/arm64`。 |

## 验证环境

2026 年 12 月 18 日在 UTM `KylinV10` 执行验收。

| 项目 | 实测值 |
| --- | --- |
| 操作系统 | 银河麒麟桌面操作系统 V10 SP1，发行编号 `2403` |
| 架构与内核 | `aarch64`，`5.4.18-110-generic` |
| 硬件环境 | Apple Silicon 上的 UTM 虚拟机，客体报告 `qemu` |
| Docker | 客户端和引擎均为麒麟软件源的 `26.1.3`，API `1.45`，`linux/arm64` |
| 容器运行时 | containerd `1.7.24`，runc `1.1.7-0kylin1~20.04.2` |
| Docker Compose | ARM64 插件 `v5.3.1` |

独立 Docker 引擎使用新数据目录，初始镜像、容器、数据卷均为零。验收在单独的网络命名空间运行，启用回环接口和容器网桥，无 IPv4 或 IPv6 默认路由。观察到本地镜像加载，镜像事件中无拉取记录。

## 麒麟 V10 实测结果

首轮验证包基于 `da369dab8408`。麒麟引擎成功导入五个镜像，安装器在文档解析镜像的指纹校验处退出。Docker 26 客户端会序列化 Docker 29 省略的默认配置字段。修复后对文件层和明确指定的运行配置字段计算指纹。用重新构建的 `451650954a6e` 验证包在空白引擎复测。

| 操作 | 结果 |
| --- | --- |
| 归档校验 | 构建机和麒麟虚拟机均通过 SHA-256 校验。 |
| 空引擎运行 `restart` | 退出并指出缺少 `milku/docreader:0.9.1-451650954a6e`，提示执行 `install`。 |
| `install` 与首次启动 | 从 `images.tar` 导入五个镜像，五个服务均为 `healthy`，首页返回 HTTP 200。 |
| 导入与问答 | 临时账号导入 `handover.txt`，解析状态为 `completed`。明确选中文档后，回答给出「松林楼 307 室」，返回引用并可下载核对原文件。 |
| `restart` 与复查 | 五个容器全部重建并恢复健康，`.env` 校验值保持一致，首页返回 HTTP 200。重新登录后原文下载与问答复测通过。 |
| 数据库 | 迁移版本 `137`，`dirty=false`。检索扩展为 `vector 0.8.4`、`pg_trgm 1.6`、`pg_search 0.25.11`。 |
| 模型不可达 | 对获准的模型主机使用未监听端口测试，应用返回 `available=false` 和 `connection refused`。 |

## 验证范围

麒麟测试覆盖 UTM 中的 `KylinV10` 虚拟机。问答使用同一隔离网桥中的本地测试模型 Qwen2.5-0.5B-Instruct 和 Nomic Embed Text v1.5，模型随独立测试制品预置。其他麒麟硬件及单位自有模型服务的兼容性属于现场验证范围。

14 项打包安装回归通过，含真实 Compose 配置解析和 Docker 26 默认字段兼容用例。ShellCheck 和容器入口脚本测试通过。此前 ARM64 Linux 的全量 Go 测试出现失败，其中 `TestPolicyAllowsPublicHostname` 在 `origin/main` 同样失败，测试环境将公网域名解析到 `198.18.0.250`，触发了地址策略。
