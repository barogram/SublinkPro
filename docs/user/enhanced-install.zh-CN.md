简体中文 | [English](enhanced-install.md)

[返回指南目录](README.md)

# 增强版安装与升级

本仓库是 SublinkPro 的增强版 Fork（`barogram/SublinkPro`），默认分支为 `enhanced`，并定期同步上游 [ZeroDeng01/sublinkPro](https://github.com/ZeroDeng01/sublinkPro)。本文说明如何只依赖 GitHub 与 Docker Compose（或 Linux 二进制脚本）独立部署增强版，以及升级、回退和从上游迁移时的注意事项。

> [!IMPORTANT]
> 增强版数据库与上游 `ZeroDeng01/sublinkPro` 不兼容，不能共用、混用或直接覆盖同一个数据库。升级或迁移前必须备份数据库和模板。上游原版安装说明仍见 [安装部署指南](installation.zh-CN.md)。

## 发行通道与版本约定

- 普通分支、Pull Request 和提交推送只运行验证，不创建 GitHub Release，也不推送容器镜像。
- 正式发布只由 `enhanced` 上不可移动的标签触发，格式为 `v1.3.3-enhanced.<N>`；已发布标签不要移动或强推。当前固定版本为 `v1.3.3-enhanced.4`。
- 每次标签发布会附带 `sublinkPro-linux-amd64`、`sublinkPro-linux-arm64`、`sublinkPro-darwin-arm64`、`slprobe-linux-amd64`、`slprobe-linux-arm64`、`slprobe-darwin-arm64`、`SHA256SUMS`、`VERSION` 和 `BUILD-INFO.txt`。
- 容器镜像发布在 GitHub Container Registry（GHCR）的 Fork 命名空间，支持 `linux/amd64` 与 `linux/arm64`：
  - 主控：`ghcr.io/barogram/sublinkpro:<tag>`
  - 可选检测端：`ghcr.io/barogram/slprobe:<tag>`
- `<tag>` 是固定版本；`latest` 只是最新版的便捷别名，不用于固定版本或回退。回退点请固定标签或发布说明中的 `@sha256:...` 摘要。
- GHCR 包在仓库中设为 Public 后可匿名 `docker pull`，无需登录 GitHub。候选构建（分支、PR、普通推送）只验证同一提交，不进入稳定发行通道。
- 当前固定版本 `v1.3.3-enhanced.4` 的镜像摘要（回退点）：主控 `ghcr.io/barogram/sublinkpro@sha256:8a7e1e4fecdd768cb0db17986551b890726a74889f86625fd452d3c73ef75c35`；可选检测端 `ghcr.io/barogram/slprobe@sha256:6c04302ba1fe8334a74c9396a462f85c686de4004da2a2a9044942bd8d60edfc`。
- 发布说明和摘要由 [Release enhanced 工作流](https://github.com/barogram/SublinkPro/blob/enhanced/.github/workflows/release-enhanced.yml) 生成，来源提交、镜像标签与 `@sha256` 摘要均记录在对应 GitHub Release 中。

## 首次安装：Docker Compose（推荐）

仓库根目录的 [docker-compose.example.yml](../../docker-compose.example.yml) 已按增强版固定版本配置。复制并按需修改：

```bash
mkdir -p sublinkpro && cd sublinkpro
cp /path/to/docker-compose.example.yml docker-compose.yml
docker compose pull
docker compose up -d
```

最小配置示例：

```yaml
services:
  sublinkpro:
    image: ghcr.io/barogram/sublinkpro:v1.3.3-enhanced.4@sha256:8a7e1e4fecdd768cb0db17986551b890726a74889f86625fd452d3c73ef75c35
    container_name: sublinkpro
    ports:
      - "127.0.0.1:8000:8000"
    volumes:
      - "./db:/app/db"
      - "./template:/app/template"
      - "./logs:/app/logs"
      - "./backups:/app/backups"
    environment:
      - SUBLINK_PORT=8000
      # - SUBLINK_ADMIN_PASSWORD=change-this-initial-password
      # - SUBLINK_RESTORE_MODE=1
    restart: unless-stopped
```

1. **固定摘要（推荐）**：打开 [Fork Releases](https://github.com/barogram/SublinkPro/releases) 中对应版本的发布说明，复制 `ghcr.io/barogram/sublinkpro@sha256:...` 替换 `image:`。摘要和不可移动标签都是可审计的回退点。
2. 启动后访问 `http://127.0.0.1:8000`，默认账号为 `admin` / `123456`。**首次登录后请立即修改密码**；`SUBLINK_ADMIN_PASSWORD` 仅首次启动生效。示例端口默认只绑定本机回环地址。
3. 通过反向代理或公网访问时，由 Nginx/Caddy 等代理到 `127.0.0.1:8000`，按实际代理网段设置 `SUBLINK_TRUSTED_PROXIES`，并保留 `Host` 与 `X-Forwarded-*` 请求头。Cloudflare Tunnel 用法见 [Cloudflare Tunnel 远程访问](features/cloudflare-tunnel.zh-CN.md)。
4. 默认使用 SQLite。切换 MySQL/PostgreSQL、验证码、Web 基础路径或密钥等配置项见 [实例配置](configuration.zh-CN.md)。

### 持久卷与备份

以下目录是运行时数据，升级和迁移时必须保留，不要删除或改挂到空目录：

- `./db` → `/app/db`：数据库、`config.yaml`、GeoIP 等本地数据
- `./template` → `/app/template`：模板文件
- `./logs` → `/app/logs`：运行日志
- `./backups` → `/app/backups`：本机系统备份 ZIP

升级前请停止写入并备份上述目录，或在后台生成并下载系统备份 ZIP。WebDAV、S3、本地备份保留策略与恢复流程见 [系统备份与恢复](features/backup.zh-CN.md)。

## 首次安装：Linux 二进制脚本

`install-enhanced.sh` 面向 Linux amd64/arm64 主控，默认固定安装 `v1.3.3-enhanced.4`，不跟随 `latest`。脚本从 Fork Releases 下载二进制与同标签 `SHA256SUMS`，校验通过后安装到 `/usr/local/bin/sublinkpro`，创建数据目录 `/var/lib/sublinkpro` 下的 `db`、`template`、`logs`、`backups`，并创建 systemd 服务 `sublinkpro.service`（不覆盖已有数据目录和已有服务文件）。

```bash
curl -fsSLO https://raw.githubusercontent.com/barogram/SublinkPro/enhanced/install-enhanced.sh
sudo sh install-enhanced.sh --version v1.3.3-enhanced.4
```

- 支持的架构：Linux `amd64`、`arm64`。
- 可用 `--version <tag>` 安装或升级到指定增强版标签，例如 `--version v1.3.3-enhanced.4`。
- 脚本只修改 `sublinkpro` 相关路径；如机器上仍有上游 `sublink.service` 或 `/usr/local/bin/sublink`，请先单独停止并禁用它，避免端口冲突。
- 服务文件以注释形式预留 `#Environment=SUBLINK_RESTORE_MODE=1`；需要离线恢复时再启用。
- 也可手动从 Releases 下载对应平台二进制，使用同目录 `SHA256SUMS` 校验（Linux：`sha256sum -c SHA256SUMS`；macOS：`shasum -a 256 -c SHA256SUMS`）。

## 升级

1. **先备份**：备份 `/app/db`、`/app/template`、`/app/backups`（Compose 对应 `./db`、`./template`、`./backups`）。升级可能执行数据库迁移，升级前的备份是回退依据。
2. **Docker Compose**：把 `image:` 改为新版本固定标签或发布说明中的 `@sha256` 摘要，执行：

   ```bash
   docker compose pull
   docker compose up -d
   ```

3. **二进制/脚本**：确认当前数据目录已备份后，重新运行 `install-enhanced.sh --version <新标签>`；已有数据和已有服务文件会保留。
4. 检查容器或服务状态、日志以及 `GET /api/v1/version`，重新登录核对模板、订阅和任务。

不要只记录 `latest`；请记录当前使用的版本标签或摘要，便于回退。

## 回退

1. 停止服务，避免新旧版本同时写入数据。
2. Docker Compose：把 `image:` 改回上一个固定版本标签或旧 `@sha256` 摘要，执行 `docker compose pull && docker compose up -d`。镜像标签保留在 Release 说明中。
3. 二进制：使用 `install-enhanced.sh --version <旧标签>` 安装旧版本，或恢复升级前备份的可执行文件后重启 `sublinkpro` 服务。
4. 如果升级已经迁移数据库且旧版本无法读取，先恢复升级前备份的 `db/` 与 `template/`（或系统备份 ZIP），再启动旧版本；数据库结构变更不会自动回退。
5. 核对 `/api/v1/version`、管理员登录、模板和定时任务。

## 卸载（保留数据）

- Docker Compose：在 Compose 目录执行 `docker compose down`。该命令删除容器和网络，不会删除宿主目录 `./db`、`./template`、`./logs`、`./backups`；确认不再需要数据后再手动删除这些目录。
- 二进制安装：停止并禁用 `sublinkpro` 服务，删除 `/usr/local/bin/sublinkpro` 和 `/etc/systemd/system/sublinkpro.service`，然后执行 `systemctl daemon-reload`。保留 `/var/lib/sublinkpro` 即可保留数据；确认不再需要后再手动删除。
- 卸载前建议先在后台下载系统备份 ZIP；保留数据目录时，重新安装相同或兼容版本后可继续使用原有数据。

## 恢复模式与离线恢复

`SUBLINK_RESTORE_MODE=1` 是仅通过环境变量启用的恢复模式，仅在无法正常启动或需要从备份恢复时临时使用。Compose 中取消注释对应环境变量，systemd 服务中取消注释 `#Environment=SUBLINK_RESTORE_MODE=1` 后重启。恢复完成后务必移除该变量并正常重启。具体恢复流程和限制见 [系统备份与恢复](features/backup.zh-CN.md)。

## 从上游迁移

增强版数据库与上游 `ZeroDeng01/sublinkPro` 不兼容，迁移前请限制旧实例写入并分别备份两边数据：

1. 在上游实例生成并下载系统备份 ZIP，保留原始备份文件；不要直接把上游的 `db/sublink.db` 复制到增强版数据目录。
2. 在增强版新实例中备份当前数据，再通过“系统备份/数据库迁移”导入上游导出的 ZIP；仅上传 `.db` 文件不会恢复模板目录。
3. 核对账号、节点、订阅、模板、任务和 `AccessKey`；如迁移了 `AccessKey`，确认新旧实例的 `SUBLINK_API_ENCRYPTION_KEY` 一致。
4. 若备份格式或数据库结构不兼容导致恢复失败或出现警告，查看任务中心记录，回滚到迁移前备份后重新处理；不要用旧数据库覆盖正在运行的增强版数据。
5. 原生安装时，上游 `sublink` 服务与增强版 `sublinkpro` 服务互不覆盖，但默认都会使用 8000 端口；切换前先停用旧服务。

配置项和验证方式见 [实例配置](configuration.zh-CN.md)，备份格式见 [系统备份与恢复](features/backup.zh-CN.md)。

## 默认分支、发行通道与上游同步

- Fork 的默认分支为 `enhanced`，`main` 用于同步上游 `main`。
- [同步上游工作流](https://github.com/barogram/SublinkPro/blob/enhanced/.github/workflows/sync-upstream.yml) 按计划或手动运行：先把上游 `main` 合并进 Fork `main`（保留 Fork 自己的提交，不覆盖修改），再创建候选分支 `upstream-sync/<shortsha>` 合并 Fork `main`。
- 候选分支必须通过 Go 构建/测试/lint、前端 lint/测试/构建和文档检查，且 `enhanced` 未被并发更新时，才 fast-forward 到 `enhanced`；冲突或检查失败只报告冲突文件/保留候选分支，不自动进入 `enhanced`，也不会触发生产部署。
- 若上游修改了 `.github/workflows`，默认 `github.token` 可能无法推送工作流文件；请配置具有 contents 与 workflow 写权限的 `secrets.UPSTREAM_SYNC_TOKEN`，失败时工作流停止并把原因写入运行摘要，不会强推。

## 相关文档

- [安装部署指南（上游原版）](installation.zh-CN.md)
- [实例配置](configuration.zh-CN.md)
- [系统备份与恢复](features/backup.zh-CN.md)
- [实例安全与应急恢复](security-guidelines.zh-CN.md)
- [Cloudflare Tunnel 远程访问](features/cloudflare-tunnel.zh-CN.md)
- [Fork Releases](https://github.com/barogram/SublinkPro/releases)
