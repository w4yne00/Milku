# Milku 0.9.1 原生离线安装验证版

目标为 Ubuntu 24.04 LTS x86_64 标准服务器。使用系统自带的 dpkg、bash、passwd、util-linux 和 glibc 2.39。包内包含标准版前后端、Nginx、Python、DocReader、Office 转换、无界面 WebKit、PostgreSQL 17 及检索扩展和 Redis。服务器无需 Docker、外部软件源或另装这些服务。建议至少预留 6 GB 磁盘供安装和临时文件使用，知识库数据另计。未在 ARM64 上验证。

## 离线安装

将 `.deb` 和 `.sha256` 一起复制到目标主机，在所在目录执行

```sh
sha256sum -c milku_0.9.1-1_amd64.deb.sha256
sudo dpkg -i ./milku_0.9.1-1_amd64.deb
sudo systemctl status milku
sudo journalctl -u milku -n 50
```

安装会创建非特权账号 `milku`，在 `/etc/milku/milku.env` 生成独立随机密钥并启用 systemd 服务。首次启动需等待数据库初始化和迁移。所有服务仅监听本机，网页端口为 8080，应用、文档解析、数据库和缓存分别占用 18080、50051、15432 和 16379。请事先确认端口可用。极简系统缺少 UTC 和语言注册表时，安装脚本会创建指向包内数据的兼容链接。

在服务器浏览器打开 http://127.0.0.1:8080/ ，或从工作站执行 `ssh -L 8080:127.0.0.1:8080 用户名@服务器地址` 后访问相同地址。多人访问前应配置受控的内网 HTTPS 反向代理。先在配置文件写入 `WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL`，重新启动后再使用该邮箱注册。接入授权服务时按需设置 `SSRF_WHITELIST_EXTRA`，并在界面配置网内对话和向量模型。包内不含这两类模型的权重。没有模型时可验收启动、登录和文档解析，不能据此确认知识库问答可用。

## 运维

- 执行 `sudo systemctl restart milku` 重启。检查日志、网页和原账号。配置文件按 shell 语法读取，保留原有密钥。
- 一并备份 `/etc/milku` 和 `/var/lib/milku`。做文件级备份前先停止服务。执行 `sudo dpkg -r milku` 卸载程序，保留账号、配置和数据。此包用于新装，不自动导入旧容器的数据。
- 没有 systemd 的一次性验证容器可用 `runuser -u milku -- /opt/milku/run` 前台运行，退出前先停止服务。

## 构建与复测

在 Ubuntu 24.04 amd64 构建机准备 Git、Docker、Python 3、curl、GnuPG、apt 和 dpkg-deb。从仓库根目录运行 `bash deploy/deb/build.sh`。它使用已有 Dockerfile 构建应用，通过临时 apt 索引下载 Ubuntu 和 PostgreSQL 软件包，并校验 pg_search。仅提取应用文件和运行依赖，在 `dist/` 生成原生包和校验文件。构建机需要联网，目标机可断网安装。

本次验证可用 `bash deploy/deb/build.sh dist/milku-0.9.1-linux-x86_64-validation.tar.gz` 复用 #7 的编译结果。脚本核对旧包 SHA-256 及业务源码差异。原始验证包只用于加速构建。包内 `/opt/milku/share/doc/packages.sha256` 记录原生依赖输入，仓库更新后可用版本及构建结果可能变化。

只在预先下载好基础镜像的一次性容器里执行下面的测试。测试会在容器内创建账号、启动服务、重启、卸载并核对数据是否保留。

```sh
docker run --rm --network none --pull never \
  -v "$PWD/dist:/packages:ro" -v "$PWD/deploy/deb:/tests:ro" \
  ubuntu:24.04 bash /tests/smoke.sh
```

容器内使用与 systemd 相同的启动脚本。容器测试不涵盖宿主机开机自启、云主机性能、授权模型、权限隔离或全流程业务验收。
