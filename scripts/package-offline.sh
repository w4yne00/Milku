#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
platform=${MILKU_OFFLINE_PLATFORM:-linux/amd64}
case "$platform" in
    linux/amd64) arch=x86_64 ;;
    linux/arm64) arch=arm64 ;;
    *) echo "不支持的平台 ${platform}，请使用 linux/amd64 或 linux/arm64。" >&2; exit 1 ;;
esac
out=${1:-dist}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d "$out/.milku.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT

# Only committed files may enter a build context, including config/ and frontend/.
revision=$(git rev-parse --short=12 HEAD)
mkdir "$work/source"
git archive "$revision" | tar -xf - -C "$work/source"
cd "$work/source"
version=$(tr -d '\r\n' < VERSION)
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo '请检查 VERSION 中的发布版本号。' >&2
    exit 1
fi
name=milku-$version-linux-$arch-validation
bundle=$work/$name
mkdir "$bundle"
cp VERSION LICENSE THIRD_PARTY_NOTICES.md deploy/offline/{README.md,install.sh,image.sh} "$bundle/"
source deploy/offline/image.sh
printf '%s\n' "$revision" > "$bundle/REVISION"
printf '%s\n' "$platform" > "$bundle/PLATFORM"
migrations=(migrations/versioned/*.up.sql)
last=${migrations[-1]##*/}
printf '%d\n' "$((10#${last%%_*}))" > "$bundle/SCHEMA_VERSION"
tag=$version-$revision
sed -e "s/@TAG@/$tag/g" -e "s|@PLATFORM@|$platform|g" deploy/offline/compose.yaml > "$bundle/compose.yaml"

# Resolve the same Compose model used at install time, without reading a developer's .env.
resolved=$(
    cd "$bundle"
    DB_PASSWORD=x REDIS_PASSWORD=x SYSTEM_AES_KEY=x SYSTEM_SIGNING_KEY=x JWT_SECRET=x \
        docker compose -p milku-offline --env-file /dev/null -f compose.yaml config --images
)
mapfile -t images <<< "$resolved"
for image in "${images[@]}"; do
    if [[ ! $image =~ :v?[0-9]+\.[0-9]+\.[0-9]+(-[[:alnum:]._-]+)?$ ]]; then
        echo "请为 $image 指定固定版本。" >&2
        exit 1
    fi
done

build=(docker build --platform "$platform" --load --network "${MILKU_BUILD_NETWORK:-default}")
for service in frontend app docreader; do
    image=milku/$service:$tag
    if [[ $service == frontend ]]; then
        "${build[@]}" -t "$image" --build-arg VITE_FRONTEND_COMMIT="$revision" frontend
    else
        "${build[@]}" -t "$image" --build-arg VERSION_ARG="$version" \
            --build-arg COMMIT_ID_ARG="$revision" -f "docker/Dockerfile.$service" .
    fi
done

for image in "${images[@]}"; do
    case "$image" in
        milku/*) ;;
        *) docker pull --platform "$platform" "$image" ;;
    esac
    metadata=$(image_metadata "$image" --platform "$platform") ||
        { echo "无法检查 $platform 镜像 $image，请确认 Docker 支持 image inspect --platform。" >&2; exit 1; }
    if [[ ${metadata%% *} != "$platform" ]]; then
        echo "$image 的平台为 ${metadata%% *}，请使用 $platform 镜像。" >&2
        exit 1
    fi
    printf '%s %s\n' "$image" "$metadata" >> "$bundle/images.lock"
done

cd "$bundle"
docker image save --platform "$platform" -o images.tar "${images[@]}"
sha256sum VERSION REVISION PLATFORM SCHEMA_VERSION README.md LICENSE THIRD_PARTY_NOTICES.md \
    install.sh image.sh compose.yaml images.lock images.tar > SHA256SUMS
cd "$work"
tar -czf "$name.tar.gz" "$name"
mv "$name.tar.gz" "$out/"
cd "$out"
sha256sum "$name.tar.gz" > "$name.tar.gz.sha256"
printf '%s/%s.tar.gz\n' "$out" "$name"
