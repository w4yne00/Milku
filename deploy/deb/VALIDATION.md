# Milku 0.9.1-1 原生离线包验证记录

[工单 #9](https://github.com/w4yne00/Milku/issues/9) 的 amd64 验证包，安装方法和断网复测命令见[安装说明](README.md)。

构建产物保存在本地 `dist/`，Git 只跟踪打包脚本、说明和验证记录。内测时可将 `.deb` 和配套的 `.sha256` 文件一起放入受控的制品库。公开发布时，建议将两份文件作为同一版本的 [GitHub Release](https://github.com/w4yne00/Milku/releases) 附件，注明对应提交和适用系统。

| 项目 | 实测结果 |
| --- | --- |
| 交付文件 | `milku_0.9.1-1_amd64.deb`，742,620,728 字节，708.22 MiB |
| SHA-256 | `ddc08cb3d1ce8b2cd7a5c8a777ec8662ca17d1cb244be225797201a949976a1b` |
| 包控制信息 | amd64，Installed-Size 为 2,551,460 KiB，约 2.43 GiB |
| 基础系统依赖 | libc6 ≥ 2.39、bash、passwd、util-linux |
| 构建环境 | WSL 2 Ubuntu 24.04.5 LTS x86_64，dpkg-deb 1.22.6，xz 级别 4 |
| 应用来源 | 主线 `4c6c509dc470`，复用 #7 的 `f28011414e73` 编译产物。两版间只有说明和原容器打包、测试文件变化 |
| 构建输入 | #7 归档的 SHA-256 与[原记录](../offline/VALIDATION.md)一致。原生依赖取自 Ubuntu Noble、PGDG 和 ParadeDB。pg_search 0.25.11 的 Noble amd64 发行包已核对摘要 |

在独立目录分步执行 `extract.py`、`prepare.sh` 和 `package.sh`。构建机可以联网。Windows 工作区与 Linux 构建目录中的成品校验值一致。实际解读成品的文件清单后，确认程序位于 `/opt/milku`，另有系统服务文件和说明。没有 Docker 镜像归档、容器引擎、嵌套的 deb 或预置的服务密钥。打包时将副本中的 DocReader 监听地址改为本机回环，并使 WebKit 启动器能找到私有运行库。仓库原有的应用源码保持不变。

初测时修复了极简系统的 UTC 文件、Office 语言数据及渲染库路径问题。最后一次调整仅重新生成 deb 控制归档，安装及卸载脚本会处理缺失的语言数据链接。通过逐字节比对确认程序归档不变。

## 空间构成

按包内常规文件的未压缩长度统计，分别归类，不含目录、文件系统分配开销和安装后生成的数据。压缩包比 #7 的 2,645,620,292 字节小约 71.93%。

| 内容 | MiB |
| --- | ---: |
| Python 3.10 标准库和第三方模块 | 735.04 |
| 其他共享库和驱动 | 557.07 |
| LibreOffice 程序 | 291.73 |
| Milku 后端、配置和迁移 | 277.22 |
| PostgreSQL 和检索扩展程序 | 169.75 |
| 无界面 WebKit | 141.40 |
| DuckDB 扩展 | 87.28 |
| 字体、数据库资源、授权声明等共享数据 | 48.75 |
| 前端静态文件 | 27.62 |
| 其他程序、兼容库、分词词典等 | 108.89 |

## 断网实测

Docker Desktop 引擎 29.6.2，使用 `--network none --pull never` 和只读挂载。每轮均新建容器。基础镜像没有 Python 3、PostgreSQL、Redis、Nginx 或 Docker 命令。下表中的镜像摘要取前 12 位。

| amd64 环境 | 镜像摘要 | 结果 |
| --- | --- | --- |
| Ubuntu 24.04.5 LTS | `b70dd3c4c010` | 执行 [smoke.sh](smoke.sh) 全部通过 |
| Debian 13 trixie-slim | `353279db7fe2` | 同一包通过相同测试，仅作兼容性参考 |
| Debian 10 buster | `58ce6f1271ae` | `apt-get -s --no-download install` 预检拒绝安装。系统 libc6 为 2.28，低于要求的 2.39 |

两套通过的环境都完成了以下检查。

- SHA-256 验证、`dpkg -i` 首装、非特权用户启动。网页和健康接口均返回 200。五个监听端口只绑定回环地址。Redis 返回 PONG。
- 数据库迁移版本 137，dirty 为 false。已安装 vector 0.8.7、pg_trgm 1.6 和 pg_search 0.25.11。
- 注册返回 201，登录返回 200。停止并重新启动整个应用后，同一账号可登录，用户标识和密钥文件校验值保持不变。
- 使用 LibreOffice 把文本转成 DOCX，通过带认证的 gRPC 接口让 DocReader 读回指定正文。WebKit 在无网络、无桌面的容器内渲染了内存中的测试页面。qpdf 和 FFmpeg 启动成功。
- `dpkg -r milku` 移除程序和包生成的兼容链接，保留密钥配置及 PostgreSQL 数据目录。

## 验收边界

- 容器内通过 `/opt/milku/run` 启停，systemd 单元通过 `systemd-analyze verify` 静态检查。尚未在云主机验证 systemd 开机自启、整机重启、外部访问和负载。
- 包内无 Java 运行时。LibreOffice 会提示无法启动可选的 javaldx，DOCX 用例通过，依赖 Java 的转换场景未验证。Playwright 使用包内私有库并跳过系统库扫描，实际运行了无界面 WebKit。
- 本轮隔离了网络，没有记录每次出站尝试。未接入授权内网模型或资料源，知识库导入、向量检索、引用、Agent、同步及多账号权限仍需联调。未执行 ARM64 测试。
