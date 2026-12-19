# Milku 0.9.1-2 原生离线安装验证版

本文适用于本分支构建的 `0.9.1-2`。[已发布的 v0.9.1-rc.1](https://github.com/w4yne00/Milku/releases/tag/v0.9.1-rc.1) 是旧包 `0.9.1-1`，不含本轮修复。各版本的实测范围见仓库中的[验证记录](VALIDATION.md)。目前仅供隔离环境使用合成资料验证。

目标机为 Ubuntu 24.04 LTS x86_64 标准服务器，使用系统自带的 dpkg、bash、passwd、util-linux、init-system-helpers 和 glibc 2.39。包内包含前后端、Nginx、Python、DocReader、Office 转换、无界面 WebKit 和 OpenJDK 17、PostgreSQL 17 及检索扩展、Redis。目标机无需 Docker 或外部软件源。安装和临时文件建议至少预留 6 GB，资料、索引和备份另计。CPU、内存和峰值空间需按实际解析工作量压测。此包不适用于 ARM64，也不会导入容器版数据。

## 离线安装

封闭服务器和测试客户端的公网出口，只放行已授权的内网服务及 DNS。确认本机回环端口 8080、18080、50051、15432、16379 空闲，依次用于网页、后端、文档解析、数据库和缓存。将同一构建的安装包、可信渠道取得的校验文件和本说明一起带入。校验通过后再安装。

```sh
sha256sum -c milku_0.9.1-2_amd64.deb.sha256 && sudo dpkg -i ./milku_0.9.1-2_amd64.deb
sudo systemctl is-enabled milku
sudo systemctl status milku
sudo journalctl -u milku -n 50
```

首次安装会创建禁止登录的专用账号和组 `milku`，生成随机密钥，并按主机策略启用、启动服务。systemd 等待初始化、迁移、各依赖及网页检查通过，启动超时为 10 分钟。极简系统缺少 UTC 和语言数据时会创建兼容链接。安装后可在 `/opt/milku/share/doc/README.md` 阅读本手册。没有 systemd 的一次性测试容器可执行 `runuser -u milku -- /opt/milku/run` 前台运行，操作包之前须先停机。

## 首次登录与内网配置

用 `sudoedit /etc/milku/milku.env` 编辑受信任的 shell 配置。首次注册前，填写负责人实际控制的 `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL`，执行 `sudo systemctl restart milku`，由负责人使用该邮箱注册。浏览器打开 http://127.0.0.1:8080/ ，远程测试可先执行 `ssh -L 8080:127.0.0.1:8080 用户名@服务器地址`。

- 配置文件必须是 `root:milku 0640` 普通文件。`SYSTEM_AES_KEY` 为 32 位十六进制字符串，`JWT_SECRET`、`SYSTEM_SIGNING_KEY`、`DB_PASSWORD`、`REDIS_PASSWORD`、`GRPC_AUTH_TOKEN` 各 64 位。保留原值，缺失或损坏时从同一份备份恢复。格式检查无法确认密钥与数据配对。
- 将授权服务的主机名用逗号分隔写入 `SSRF_WHITELIST_EXTRA`。重启后在界面配置对话和向量模型。包内不含模型权重，未接入模型时可测登录和独立解析，不能确认入库和问答。浏览器图片限定同源、`data:` 和 `blob:`，仍需在网络边界检查客户端和服务器的出站请求。
- 使用受控 HTTPS 反向代理时，将内网入口转发到本机 `127.0.0.1:8080`，外层强制 HTTPS，并设置 `FRONTEND_BASE_URL=https://milku.example.invalid` 为实际外部地址。重启后核对登录回调地址和 Cookie 的 Secure 属性。使用内部 CA 时，将所需公有根和内部根合并成 PEM 文件 `/etc/milku/ca-certificates.crt`，由 root 管理并允许 milku 读取。重启后逐项验证客户端证书链。Java 使用独立信任库，不能假设该 PEM 对所有客户端生效。
- 应用使用非超级用户数据库角色 `milku_app`，迁移独立执行。各服务仍共用同一个 Linux 账号，解析进程仍可能访问该账号的配置和数据。多用户真实资料的隔离与权限尚需单独验收。

## 备份、升级与恢复

1. 保留旧安装包和校验文件。执行 `sudo systemctl stop milku` 并确认进程全部退出。将 `/etc/milku` 和 `/var/lib/milku` 连同属主和权限一并备份到受保护的介质，包含[完整 PostgreSQL 集群](https://www.postgresql.org/docs/17/backup-file.html)、Redis 和原文。在隔离环境验证可恢复后再升级。
2. 按上方命令安装新版。升级保留管理员禁用或停机的决定。旧版 `0.9.1-1` 升级时不记录原运行状态，或按上一步主动停机后，需按计划执行 `sudo systemctl start milku`。核对日志、原账号登录、原文及检索结果。
3. 发现不完整集群、迁移失败或 dirty 标记时先保留日志和现场。启动脚本不会自动清脏。勿删库、覆盖残留或强制改版本。回滚时停机隔离当前目录，恢复匹配的旧包和整套冷备，核对 UID/GID 后再启动。跨 PostgreSQL 主版本须另行迁移，包内未提供 `pg_upgrade`。

`sudo dpkg -r milku` 移除程序，保留账号、配置和数据。`sudo dpkg -P milku` 还会移除在用的 `milku.env`。数据目录非空时，脚本先将配置存入仅 root 可读的恢复目录，保留账号和数据。若已有不同的恢复副本，先另行归档再重试清除。确认副本与数据配对后，在重装前执行以下命令。若已尝试重装，恢复后执行 `sudo dpkg --configure milku`。

```sh
sudo install -d -o root -g milku -m 750 /etc/milku
sudo install -o root -g milku -m 640 /var/lib/milku-recovery/milku.env /etc/milku/milku.env
```

彻底销毁须另行按单位留存政策处理数据、配置、恢复副本、备份和专用账号。确认不再需要恢复前，勿单独销毁密钥。

## 构建与复测

在联网 Ubuntu 24.04 amd64 构建机准备 Git、Docker、Python 3、curl、GnuPG、apt 和 dpkg-deb。从仓库根目录运行 `bash deploy/deb/build.sh`，用 Git HEAD 快照构建应用，在 `dist/` 生成原生包和校验文件。未提交的改动不进入快照。下载的原生依赖清单和摘要须与 `deploy/deb/native.sha256` 一致。若软件源更新导致差异，先复核版本、来源和许可再更新清单。长期复建需保留相应软件源快照。

可用 `bash deploy/deb/build.sh dist/milku-0.9.1-linux-x86_64-validation.tar.gz` 复用 #7 缓存。须具备原提交历史，归档摘要匹配且两个提交的差异限于脚本明确列出的文档、打包和测试路径。包内 `/opt/milku/share/doc/` 的 `images.txt`、`assets.sha256` 记录应用来源和提取时摘要，`packages.sha256`、`native.tsv`、`compat.tsv` 记录原生及兼容依赖，`copyright` 提供许可和源码索引。再分发前仍需核对对应源码交付。

只在预先下载好基础镜像的一次性容器里执行下面的测试。正常流程会创建账号、启动服务、重启、卸载并核对数据是否保留。故障测试会损坏容器内的模型副本和迁移文件，必须另用空白容器。

```sh
docker run --rm --network none --pull never \
  -v "$PWD/deploy/deb:/tests:ro" ubuntu:24.04 bash /tests/test-lifecycle.sh
docker run --rm --init --network none --pull never \
  -v "$PWD/dist:/packages:ro" -v "$PWD/deploy/deb:/tests:ro" \
  ubuntu:24.04 bash /tests/smoke.sh
docker run --rm --init --network none --pull never \
  -v "$PWD/dist:/packages:ro" -v "$PWD/deploy/deb:/tests:ro" \
  ubuntu:24.04 bash -ec 'cd /packages && sha256sum -c milku_0.9.1-2_amd64.deb.sha256 && dpkg -i ./milku_0.9.1-2_amd64.deb && bash /tests/test-failures.sh'
```

生命周期测试模拟 systemctl，实包测试前台启动。容器测试不涵盖真实 systemd 开机自启、云主机性能、授权模型、权限隔离或全流程业务验收。
