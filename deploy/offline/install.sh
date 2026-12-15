#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

fail() {
    echo "$*" >&2
    exit 1
}

secret() {
    od -An -N "$1" -tx1 /dev/urandom | tr -d ' \n'
}

if [[ ${1:-} == init ]]; then
    [[ ! -e .env ]] || fail '已有 .env，请直接编辑该文件。'
    umask 077
    set -C
    {
        printf 'FRONTEND_PORT=8080\nWEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL=\nSSRF_WHITELIST_EXTRA=\n'
        printf 'SYSTEM_AES_KEY=%s\n' "$(secret 16)"
        for key in SYSTEM_SIGNING_KEY JWT_SECRET DB_PASSWORD REDIS_PASSWORD; do
            printf '%s=%s\n' "$key" "$(secret 32)"
        done
    } > .env
    echo '请在 .env 中填写管理员邮箱和获授权的模型主机，再运行 bash install.sh install。'
    exit 0
fi

action=${1:-}
case "$action" in
    install|restart) ;;
    *) fail '用法：bash install.sh init|install|restart' ;;
esac

[[ -f .env ]] || fail '缺少 .env。首次安装请运行 bash install.sh init，已有部署请恢复备份。'
grep -Eq '^SYSTEM_AES_KEY=[0-9a-f]{32}$' .env || fail '请从备份恢复 .env 中的 32 位 SYSTEM_AES_KEY。'
command -v docker >/dev/null || fail '请先安装 Docker 和 Docker Compose 插件。'
platform=$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}') ||
    fail '请启动 Docker 并确认当前用户能连接引擎。'
[[ $platform == linux/amd64 ]] || fail "Docker 引擎平台为 $platform，请使用 Linux x86_64 主机。"
docker compose version || fail '请安装 Docker Compose 插件。'
sha256sum --check --quiet SHA256SUMS || fail '安装包校验失败，请重新传输并解压。'
# Compose gives the invoking shell precedence over the deployment's secrets.
unset DB_PASSWORD REDIS_PASSWORD SYSTEM_AES_KEY SYSTEM_SIGNING_KEY JWT_SECRET \
    FRONTEND_PORT WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL SSRF_WHITELIST_EXTRA
compose=(docker compose -p milku-offline --env-file .env -f compose.yaml)
images=$("${compose[@]}" config --images | sort) || fail '请检查 .env 和 compose.yaml。'
[[ $images == "$(cut -d ' ' -f1 images.lock | sort)" ]] || fail '镜像清单不匹配，请重新解压安装包。'
if [[ $action == install ]]; then
    docker image load -i images.tar || fail '镜像导入失败，请检查 Docker 磁盘空间和 images.tar。'
    options=()
else
    options=(--force-recreate)
fi
while read -r image platform layers; do
    actual=$(docker image inspect --format '{{.Os}}/{{.Architecture}} {{join .RootFS.Layers ","}}' "$image") ||
        fail "缺少镜像 $image，请运行 bash install.sh install 重新导入。"
    [[ ${actual%% *} == "$platform" ]] ||
        fail "$image 的平台为 ${actual%% *}，请导入 $platform 镜像。"
    [[ ${actual#* } == "$layers" ]] ||
        fail "$image 与安装包不匹配，请运行 bash install.sh install 重新导入。"
done < images.lock
"${compose[@]}" up -d --pull never --no-build --wait --wait-timeout 300 "${options[@]}" ||
    fail '启动失败，请运行 docker compose -p milku-offline -f compose.yaml logs --tail 100 查看日志。'
