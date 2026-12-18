# Milku 离线首装验证包

仅供首装验证，未正式发布。包内 `VERSION` 是沿用的上游版本号，`REVISION` 是 Milku 源码提交，`PLATFORM` 是目标 Docker 平台，`images.lock` 记录每个镜像的标签、平台及根据文件层和运行配置生成的摘要。本文以版本 `0.9.1` 为例。

## 在联网构建机上打包

使用可构建目标平台镜像的 Linux 环境，准备 Git、Bash 4.4 或更高版本、GNU tar、gzip、sed、GNU coreutils、Docker Buildx 和 Docker Compose 插件。Docker 客户端和引擎需支持 `docker image inspect --platform` 和 `docker image save --platform`。预留源码、构建缓存、镜像、未压缩归档和压缩包的空间。构建机需要访问镜像仓库和源码依赖站点。构建使用 Docker 默认网络，专用构建机可用 `MILKU_BUILD_NETWORK` 指定构建网络模式。

在 Milku 仓库根目录运行以下命令。脚本使用当前提交的干净快照，工作区未提交的修改不会进入安装包。

```bash
# Linux x86_64（默认）
bash scripts/package-offline.sh

# 麒麟 V10 ARM64
MILKU_OFFLINE_PLATFORM=linux/arm64 bash scripts/package-offline.sh
```

脚本从同一提交构建前端、应用和文档解析器，加入 ParadeDB 数据库和 Redis 队列。成功后把 `dist/` 中与目标机匹配的 `milku-0.9.1-linux-x86_64-validation.tar.gz` 或 `milku-0.9.1-linux-arm64-validation.tar.gz` 和同名 `.sha256` 文件一并转交。构建失败时检查首个报错的镜像或依赖，修复后重新执行。勿用仓库根目录的默认 Compose 配置制作交付物。

## 准备目标机

- 选择未部署 Milku 的目标机。ARM64 包使用麒麟 V10、`uname -m` 为 `aarch64`、Docker 服务端平台为 `linux/arm64`。x86_64 包使用 Linux x86_64，处理器支持 x86-64-v2。预装 Bash、GNU coreutils、grep、tar、gzip、Docker 引擎和带 `up --pull never --no-build --wait --wait-timeout` 的 Docker Compose 插件。验证用户须能访问本机 Docker。预留解压、导入镜像及资料卷的空间。
- 在网络边界禁止主机和容器访问公网，保留授权网内服务和内部域名解析。从安装开始记录出口连接和域名查询，核对有无公网请求。应用白名单仅约束受其管理的连接。
- 单位需提供已部署的对话模型、向量模型、服务地址、模型名和访问凭据。包中不含模型权重。确认容器能访问服务地址，容器内的 `127.0.0.1` 指向容器自身。

## 校验、导入和首次启动

在空目录中核对来自可信渠道的校验文件。下面以 ARM64 包为例。x86_64 安装时将包名中的 `arm64` 改为 `x86_64`。校验通过后再解压和执行脚本。

```bash
name=milku-0.9.1-linux-arm64-validation
sha256sum -c "$name.tar.gz.sha256" && tar -xzf "$name.tar.gz"
cd "$name"
bash install.sh init
```

编辑生成的 `.env`。例如，示例单位的部署人员使用 `admin@example.invalid` 注册，模型服务分别在 `chat.office.example` 和 `embed.office.example`，内网域名解析服务器为 `10.30.0.53`。把下面的示例替换为现场值。白名单只填主机名或地址，用英文逗号分隔，服务端口和路径在模型设置中填写。

```dotenv
WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=admin@example.invalid
SSRF_WHITELIST_EXTRA=chat.office.example,embed.office.example
MILKU_DNS_SERVER=10.30.0.53
FRONTEND_PORT=8080
```

模型使用数字地址时，`MILKU_DNS_SERVER` 可留空，容器默认只在本地解析名称。模型使用域名时，填写容器可达、不会向公网转发查询的内网域名解析服务器地址。已安装的环境更改此项后，运行 `bash install.sh restart` 使配置生效。

妥善备份 `.env` 和数据卷，保留自动生成的密钥。已有部署缺少 `.env` 时恢复原文件。不要将 `.env`、模型凭据或完整配置输出附在验收记录中。

```bash
bash install.sh install
docker compose -p milku-offline -f compose.yaml ps
```

安装命令校验包内文件，从 `images.tar` 导入镜像并逐项核对，再等待五个服务健康。确认命令成功且 `frontend`、`app`、`docreader`、`postgres`、`redis` 均为 `healthy`。默认仅监听主机回环地址，使用本机浏览器打开 `http://127.0.0.1:8080`，远程操作可使用已有的安全端口转发。部署负责人先注册所填管理员邮箱，再按单位要求限制注册。

## 验证导入、问答和重启

1. 在「设置 → 模型配置」添加获授权的对话模型和向量模型，分别测试连接并保存。在「知识库」新建文档库，选择这两个模型后保存。未获授权或连接测试失败时停止验收，核对主机白名单、服务地址、模型名和凭据。
2. 示例资料为纯文本文件 `值班安排.txt`，内容为「本周资料室值班交接地点是松林楼 307 室。」上传到刚创建的库，等待处理完成。
3. 在知识问答中只选该库，提问「本周资料室在哪里交接值班？」确认回答包含「松林楼 307 室」，引用能打开该文件中的对应文字。
4. 在安装目录运行 `bash install.sh restart`。命令使用本地镜像重建容器，复用原有数据卷和密钥。重新查看服务状态，登录后确认原文仍可打开，重复提问并核对引用。
5. 在独立测试副本中，把授权模型地址的端口改为已确认未监听的测试端口，连接测试应明确失败。不要修改已保存的有效配置。核对全过程的网络记录，若出现公网请求或尝试下载模型，则本次验收未通过。

| 遇到的问题 | 处理方法 |
| --- | --- |
| 架构不符或校验失败 | 核对平台和文件版本，重新传输并校验完整包。 |
| 镜像缺失或摘要不符 | 保留原 `.env`，运行 `bash install.sh install` 从包内重新导入。 |
| 服务未就绪 | 运行 `docker compose -p milku-offline -f compose.yaml logs --tail 100`，先检查失败服务和磁盘空间。 |
| 数据库校验失败 | 核对应用日志中的迁移版本与包内 `SCHEMA_VERSION`，检查数据库的 `vector`、`pg_trgm`、`pg_search` 扩展。 |

## 记录验收结果

在安装目录采集实际环境，另附脱敏的网络记录、模型测试结果、文档处理状态、回答与引用、重启后复测及异常提示。分别标记通过、失败或未执行。只通过配置检查或服务健康检查时，问答仍待验收。

```bash
date -Is
cat /etc/os-release
uname -rm
docker version
docker compose version
cat VERSION REVISION PLATFORM images.lock
docker compose -p milku-offline -f compose.yaml ps -a
```
