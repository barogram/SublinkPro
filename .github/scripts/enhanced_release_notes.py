"""Generate release notes for immutable enhanced-fork release tags."""

import os
from pathlib import Path


def required(name):
    value = os.environ.get(name, "").strip()
    if not value:
        raise SystemExit(f"Missing required environment variable: {name}")
    return value


def main():
    tag = required("TAG")
    commit = required("COMMIT")
    repository = required("REPOSITORY")
    workflow_url = required("WORKFLOW_URL")
    controller_digest = required("CONTROLLER_DIGEST")
    probe_digest = required("PROBE_DIGEST")
    server = os.environ.get("SERVER_URL", "https://github.com").rstrip("/")
    previous = os.environ.get("PREVIOUS_TAG", "").strip()
    changes = os.environ.get("CHANGES", "").strip()

    repo_url = f"{server}/{repository}"
    controller = f"ghcr.io/barogram/sublinkpro:{tag}"
    probe = f"ghcr.io/barogram/slprobe:{tag}"

    lines = [
        f"# SublinkPro 增强版 {tag}",
        "",
        "SublinkPro enhanced fork release. 发布产物仅由不可移动标签触发，普通分支推送只做验证。",
        "",
        "## 版本与构建来源 / Release facts",
        "",
        f"- 版本（Version）：`{tag}`",
        f"- 源码提交（Commit）：[`{commit}`]({repo_url}/commit/{commit})",
        f"- 构建来源（Workflow run）：[GitHub Actions]({workflow_url})",
        f"- 分支（Branch）：`enhanced`（Fork of [ZeroDeng01/sublinkPro](https://github.com/ZeroDeng01/sublinkPro)）",
        "",
    ]

    if changes:
        lines.extend(
            [
                f"## 变更 / Changes since `{previous}`",
                "",
                changes,
                "",
            ]
        )

    lines.extend(
        [
            "## 容器镜像 / Container images",
            "",
            "多架构镜像支持 `linux/amd64`、`linux/arm64`，发布在 GHCR Fork 命名空间。",
            "",
            "主控 / Controller：",
            "",
            f"- `{controller}`",
            f"- 固定摘要（回退点） / Pinned digest: `ghcr.io/barogram/sublinkpro@{controller_digest}`",
            "- `ghcr.io/barogram/sublinkpro:latest` 仅为最新版便捷别名，不用于固定版本或回退。",
            "",
            "可选检测端 / Optional probe worker：",
            "",
            f"- `{probe}`",
            f"- 固定摘要（回退点） / Pinned digest: `ghcr.io/barogram/slprobe@{probe_digest}`",
            "- `ghcr.io/barogram/slprobe:latest` 仅为最新版便捷别名。",
            "",
            "GHCR 包设为 Public 后可匿名拉取；生产或回退请固定使用版本标签或 `@sha256` 摘要。",
            "",
            "## 发布文件 / Assets",
            "",
            "- `sublinkPro-linux-amd64`、`sublinkPro-linux-arm64`、`sublinkPro-darwin-arm64`",
            "- `slprobe-linux-amd64`、`slprobe-linux-arm64`、`slprobe-darwin-arm64`",
            "- `SHA256SUMS`（覆盖上述六个二进制、`VERSION` 与 `BUILD-INFO.txt`）",
            "- `VERSION`、`BUILD-INFO.txt`（版本、提交与镜像摘要来源）",
            "",
            "校验 / Verify：",
            "",
            "```bash",
            "sha256sum -c SHA256SUMS",
            "# macOS: shasum -a 256 -c SHA256SUMS",
            "```",
            "",
            "## 升级步骤 / Upgrade",
            "",
            "1. 先备份当前实例：`db/`、`template/`、`backups/`，或在后台生成系统备份 ZIP 并下载。",
            f"2. Docker Compose：把 `image:` 固定为 `{controller}`（或上方 `@sha256` 摘要），确认四个持久卷仍挂载到 `/app/db`、`/app/template`、`/app/logs`、`/app/backups`，执行 `docker compose pull && docker compose up -d`。",
            f"3. 二进制安装：使用 `install-enhanced.sh --version {tag}`，或下载对应平台二进制校验后替换 `/usr/local/bin/sublinkpro` 并重启 `sublinkpro` 服务。",
            "4. 升级后检查服务状态、`/api/v1/version` 与后台数据；默认账号 `admin` / `123456` 仅用于首次登录，请立即修改密码。",
            "",
            "## 回退方法 / Rollback",
            "",
            "- Docker 镜像：把 `image:` 改回上一个固定版本标签或 `@sha256` 摘要，执行 `docker compose pull && docker compose up -d`；`latest` 不是回退点。",
            "- 二进制：用相同方式安装上一个增强版标签，或恢复升级前的可执行文件后重启服务。",
            "- 数据库：升级可能执行数据库迁移。若需回退且旧版本无法读取新数据，停止服务，恢复升级前保存的 `db/`、`template/`（及 `backups/` 备份记录）或系统备份 ZIP，再启动旧版本。",
            "",
            "## 兼容提示 / Compatibility",
            "",
            "- 升级前必须备份数据库、模板与备份目录；持久卷不要删除或更换宿主路径。",
            "- 增强版数据库与上游 `ZeroDeng01/sublinkPro` 不兼容；不要直接共用、覆盖或混用同一数据库。从上游迁移前请分别备份，并按增强版安装文档的迁移说明核对备份导入结果。",
            "- 从上游迁移或升级后如无法正常启动，可临时设置 `SUBLINK_RESTORE_MODE=1` 进入离线恢复模式；恢复完成后移除该变量并正常重启。详见备份与恢复文档。",
            "- 本项目许可证为 MIT，基于 SublinkPro 及其上游项目修改；请保留原有署名与许可证声明。",
            "",
            "## 文档 / Documentation",
            "",
            f"- [增强版安装与升级（简体中文）]({repo_url}/blob/enhanced/docs/user/enhanced-install.zh-CN.md)",
            f"- [Enhanced fork installation and upgrades]({repo_url}/blob/enhanced/docs/user/enhanced-install.md)",
            f"- [系统备份与恢复]({repo_url}/blob/enhanced/docs/user/features/backup.zh-CN.md)",
            "",
        ]
    )
    Path("release-notes.md").write_text("\n".join(lines), encoding="utf-8")


if __name__ == "__main__":
    main()
