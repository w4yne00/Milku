#!/bin/bash
# Build on Ubuntu 24.04 amd64. Docker is only a build tool.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
source /etc/os-release
[[ $ID == ubuntu && $VERSION_ID == 24.04 && $(dpkg --print-architecture) == amd64 ]] ||
    { echo 'Build on Ubuntu 24.04 amd64.' >&2; exit 1; }
work=$(mktemp -d /var/tmp/milku-native.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
version=$(tr -d '\r\n' < "$repo/VERSION")
if [[ $# == 1 ]]; then
    # Explicit, verified build cache from #7. Reject reuse after runtime changes.
    archive=$(realpath "$1")
    echo "475381352030c4b62df20df99f69742d1dbc5ac973c17d4886920edc6d0fca66  $archive" | sha256sum -c -
    revision=f28011414e73
    git -C "$repo" diff --exit-code "$revision" HEAD -- . ':!*.md' ':!deploy/' ':!.gitattributes' \
        ':!scripts/package-offline.sh' ':!scripts/test_offline.py'
    tar -xzf "$archive" -C "$work" --strip-components=1 'milku-0.9.1-linux-x86_64-validation/images.tar'
else
    revision=$(git -C "$repo" rev-parse --short=12 HEAD)
    mkdir "$work/source"
    git -C "$repo" archive "$revision" | tar -xf - -C "$work/source"
    cd "$work/source"
    tag=$version-$revision
    docker build --platform linux/amd64 --load -t "milku/frontend:$tag" \
        --build-arg VITE_FRONTEND_COMMIT="$revision" frontend
    for service in app docreader; do
        docker build --platform linux/amd64 --load -t "milku/$service:$tag" \
            --build-arg VERSION_ARG="$version" --build-arg COMMIT_ID_ARG="$revision" \
            -f "docker/Dockerfile.$service" .
    done
    docker image save -o "$work/images.tar" milku/{app,frontend,docreader}:"$tag"
fi
python3 "$here/extract.py" "$work/images.tar" "$work/assets" "$version-$revision"
bash "$here/prepare.sh" "$work"
bash "$here/package.sh" "$work" "$repo/dist"
