# Milku 原生离线包验证记录

## 0.9.1-2 本地修复候选包

本轮验证对应 [PR #17](https://github.com/w4yne00/Milku/pull/17) 的原生离线部署修复，关联 #1 和 #9。候选包和来源材料仅保存在本地 `dist/`，未上传 GitHub Release。[v0.9.1-rc.1](https://github.com/w4yne00/Milku/releases/tag/v0.9.1-rc.1) 仍对应下方历史记录中的 `0.9.1-1`。

| 项目 | 结果 |
| --- | --- |
| 文件 | `milku_0.9.1-2_amd64.deb`，794,064,680 字节，757.28 MiB |
| SHA-256 | `fa060ffda4b0898397cdab7f734a03f7732af64176fc2f83f418e8f8b9ad5173` |
| Installed-Size | 2,752,080 KiB，约 2.62 GiB。暂存目录的私有 JRE 约 185 MiB |
| 大小变化 | 比旧 deb 增加 49.06 MiB（6.93%），比 #7 容器归档小 69.99%。新增 JRE、迁移程序、信任库和来源材料 |
| 本地来源材料 | `milku_0.9.1-2_source-notes.tar.gz`，SHA-256 为 `e5c6e8653c7c4c30e08e65217adc3827a311e6a8ab15667b340795957d04437a` |

### 构建与来源

在 Docker Desktop 的独立联网 Ubuntu 24.04 amd64 容器中，校验 #7 缓存后，分步运行 `extract.py`、`prepare.sh` 和 `package.sh`，后者在外层 `umask 077` 下组包。应用编译产物来自 `f28011414e73`。本地包在本轮修复提交前基于 `1f5c3aecfd0e` 加工作区修改生成，实际输入记录在包内 `images.txt` 和 `packaging.sha256`。

提交前按清单复核 26 个输入。统一换行符后，`deploy/deb/` 下的 `README.md`、`VALIDATION.md` 和 `test-failures.sh` 有后续补充，`copyright` 删去末尾一个空行。打包、安装和运行脚本均一致。表中摘要只标识这次实测文件。尚未从新提交无缓存构建全部镜像，也未验证字节级可复现。

Linux 中运行 `python3 -B -m unittest -v scripts.test_deb_stage scripts.test_deb_extract`，8 项通过。485 项原生输入与锁文件一致，旧 480 项哈希未变，增加 5 项。13 个兼容库文件对应 11 个 Debian 包。来源附件还包含按完整版本匹配的 337 个 APT 源包的文件索引与校验值、pg_search 对应上游提交归档，以及按 `go version -m` 模块摘要校验的 migrate 和 lib/pq 源码。附件不包含所有 APT 源文件，未归档全部 Rust 依赖、浏览器和 wheel 内嵌库的对应源码。公开再分发前仍需逐项核对和提供完整获取方式。

### 隔离验证

使用全新 Ubuntu 24.04.5 amd64 容器，`--pull never --init --network none --cpus 3 --memory 3500m`，无宿主端口或业务数据挂载。安装包和测试目录只读。复测命令见[安装说明](README.md)。对照旧包时，缺 gRPC 令牌 60 秒内未拒绝启动，启动窗口终止 DocReader 后主进程 35 秒内未返回失败。

以下结果来自最终 xz 包，Windows 与容器内校验值一致。

- `smoke.sh` 首装与重启通过。五个端口仅在回环监听，迁移版本 137 且 dirty 为 false。vector 0.8.7、pg_trgm 1.6 和 pg_search 0.25.11 均已安装。应用连接使用非超级用户 `milku_app`，两个业务序列同步成功。审查了直接子进程中敏感环境变量的名称。
- 注册返回 201，两次登录均返回 200，用户标识和密钥文件未变。经认证的 gRPC 接口返回正确的 DocReader 版本及构建标识。DOCX、显式指定 OpenDataLoader 的 PDF 都读回指定文字，WebKit 内存页面渲染通过。LibreOffice 仍提示无法启动可选的 javaldx，未验证依赖该桥接器的其他功能。
- 启动窗口结束 DocReader 后，监督进程非零退出。普通卸载保留密钥和数据库。该容器的 cgroup `memory.peak` 为 3,324,559,360 字节（约 3.10 GiB），包含安装及文件缓存，不代表常驻集或最低内存。
- `test-failures.sh` 另用空白容器通过。缺令牌、短 AES 密钥、OCR 缺件和损坏均返回 78。调用 RapidOCR 处理合成空白图片，分别覆盖模型完好、缺失、损坏，未观测到 Python 的 `socket.getaddrinfo` 或 `socket.connect` 调用。末条 SQL 注入除零错误后首次拒绝启动，复启明确报脏版本，未启动 Nginx。
- 在旧包独立测试库写入 SQL 行、Redis 键和文件标记，停机后覆盖安装新版。配置摘要未变，三项数据均可读，Unix 数据报接收器收到 `READY=1`，两次序列同步及正常关库均有日志。
- 对升级后的测试实例执行 `dpkg -P milku`，再安装同一包。缺原密钥时配置按预期失败，没有生成替代密钥。按安装手册恢复 `/var/lib/milku-recovery/milku.env` 并执行 `dpkg --configure milku` 后再次启动成功，配置摘要、SQL 行、Redis 键和文件标记均与升级前一致。
- 以 milku 账号扫描 1,042 个普通 ELF 文件。通用检查报告的 libjxl 和 GEOS 均能从各自组件的私有目录解析，另实测 WebKit 渲染和 Shapely Point 创建。未发现断链。此检查不覆盖每个按需加载的插件。

同一暂存目录另制快速试装包。用回环测试服务向两个 Nginx 配置传入相反的转发协议头，后端分别收到预期的 http 和 https。Python 可加载 112 个 CA。模拟 300 秒数据库迁移，期间停止服务，约 0.4 秒退出，数据库记录正常关机，五个端口均释放。执行 `dpkg -P` 后，数据仍在，恢复副本和原密钥文件一致，属主和权限为 `root:root 0600`。

### 仍需验证

- Ubuntu 24.04 的 `systemd-analyze verify` 在隔离根目录通过。生命周期测试使用模拟 systemctl，不能替代真实虚拟机上的自启、失败自动重启、升级和整机关机。
- 各服务共享 Linux 账号。环境变量已按进程缩减，文件系统权限仍由同一账号共享。生产前还需验证进程和租户隔离、内网 CA、外层 TLS 代理和 OIDC、备份恢复及负载。
- 尚未接入授权模型或资料源。文档入库、检索、RAG 引用、Agent 和多租户权限未做端到端验收。未对全部进程和客户端做全流量审计。此次不涉及 ARM64。

## 0.9.1-1 原生离线包历史记录

[工单 #9](https://github.com/w4yne00/Milku/issues/9) 的首个 amd64 验证包，安装方法和断网复测命令见[当时的安装说明](https://github.com/w4yne00/Milku/blob/1f5c3aecfd0e2e6eef9f74b4b8062be4a2cbd201/deploy/deb/README.md)。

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

### 空间构成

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

### 断网实测

Docker Desktop 引擎 29.6.2，使用 `--network none --pull never` 和只读挂载。每轮均新建容器。基础镜像没有 Python 3、PostgreSQL、Redis、Nginx 或 Docker 命令。下表中的镜像摘要取前 12 位。

| amd64 环境 | 镜像摘要 | 结果 |
| --- | --- | --- |
| Ubuntu 24.04.5 LTS | `b70dd3c4c010` | 执行 [旧版 smoke.sh](https://github.com/w4yne00/Milku/blob/1f5c3aecfd0e2e6eef9f74b4b8062be4a2cbd201/deploy/deb/smoke.sh) 全部通过 |
| Debian 13 trixie-slim | `353279db7fe2` | 同一包通过相同测试，仅作兼容性参考 |
| Debian 10 buster | `58ce6f1271ae` | `apt-get -s --no-download install` 预检拒绝安装。系统 libc6 为 2.28，低于要求的 2.39 |

两套通过的环境都完成了以下检查。

- SHA-256 验证、`dpkg -i` 首装、非特权用户启动。网页和健康接口均返回 200。五个监听端口只绑定回环地址。Redis 返回 PONG。
- 数据库迁移版本 137，dirty 为 false。已安装 vector 0.8.7、pg_trgm 1.6 和 pg_search 0.25.11。
- 注册返回 201，登录返回 200。停止并重新启动整个应用后，同一账号可登录，用户标识和密钥文件校验值保持不变。
- 使用 LibreOffice 把文本转成 DOCX，通过带认证的 gRPC 接口让 DocReader 读回指定正文。WebKit 在无网络、无桌面的容器内渲染了内存中的测试页面。qpdf 和 FFmpeg 启动成功。
- `dpkg -r milku` 移除程序和包生成的兼容链接，保留密钥配置及 PostgreSQL 数据目录。

### 验收边界

- 容器内通过 `/opt/milku/run` 启停，systemd 单元通过 `systemd-analyze verify` 静态检查。尚未在云主机验证 systemd 开机自启、整机重启、外部访问和负载。
- 包内无 Java 运行时。LibreOffice 会提示无法启动可选的 javaldx，DOCX 用例通过，依赖 Java 的转换场景未验证。Playwright 使用包内私有库并跳过系统库扫描，实际运行了无界面 WebKit。
- 本轮隔离了网络，没有记录每次出站尝试。未接入授权内网模型或资料源，知识库导入、向量检索、引用、Agent、同步及多账号权限仍需联调。未执行 ARM64 测试。
