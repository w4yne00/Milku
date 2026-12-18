#!/usr/bin/env bash

image_metadata() {
    local image=$1 data digest format
    shift
    # Image IDs vary by storage driver, and older Docker clients add default fields to Config.
    format='{{.Os}}/{{.Architecture}} {{json .RootFS.Layers}}'
    format+=' {{json .Config.User}} {{json .Config.Env}} {{json .Config.WorkingDir}}'
    format+=' {{json .Config.Entrypoint}} {{json .Config.Cmd}} {{json .Config.Shell}} {{json .Config.ArgsEscaped}}'
    format+=' {{json .Config.Volumes}} {{json .Config.ExposedPorts}} {{json .Config.Labels}}'
    format+=' {{json .Config.StopSignal}} {{json .Config.Healthcheck}} {{json .Config.OnBuild}}'
    data=$(docker image inspect "$@" --format "$format" "$image") ||
        return 1
    digest=$(printf '%s' "$data" | sha256sum)
    printf '%s sha256:%s\n' "${data%% *}" "${digest%% *}"
}
