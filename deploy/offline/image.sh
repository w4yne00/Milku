#!/usr/bin/env bash

# Docker's image ID can change between storage drivers for the same archive.
image_metadata() {
    local data digest
    data=$(docker image inspect --format '{{.Os}}/{{.Architecture}} {{json .RootFS.Layers}} {{json .Config}}' "$1") ||
        return 1
    digest=$(printf '%s' "$data" | sha256sum)
    printf '%s sha256:%s\n' "${data%% *}" "${digest%% *}"
}
