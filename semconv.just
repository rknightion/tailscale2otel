# Drop-in OpenTelemetry Weaver recipes for Go repositories.
# Copy into the repository and add `import 'semconv.just'` to your root justfile,
# or paste these definitions directly into your justfile.

# renovate: datasource=docker depName=otel/weaver
weaver_version := "v0.29.0@sha256:b54cbea7eab65797a68523244dfe91b075dcdca5da08138725c4380450b1f9ee"
weaver_image := "otel/weaver:" + weaver_version
weaver := 'docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -v "' + justfile_directory() + ':/src" -w /src/telemetry "' + weaver_image + '"'

# Check the telemetry registry and regenerate internal/telemetry/semconv and docs/telemetry.md
[group('gen')]
semconv:
    mkdir -p "{{ justfile_directory() }}/internal/telemetry/semconv" "{{ justfile_directory() }}/docs"
    {{ weaver }} registry check -r registry
    {{ weaver }} registry generate -r registry -t templates go /src/internal/telemetry/semconv
    {{ weaver }} registry generate -r registry -t templates markdown /src/docs
    gofmt -w "{{ justfile_directory() }}/internal/telemetry/semconv"

# Fail if the telemetry registry is invalid or the generated Go code or Markdown docs drifted
[group('check')]
semconv-check:
    #!/usr/bin/env bash
    set -euo pipefail
    tools_dir="{{ justfile_directory() }}/.tools"
    mkdir -p "$tools_dir"
    out=$(mktemp -d "${tools_dir}/semconv-check.XXXXXX")
    trap 'rm -rf "$out"' EXIT
    rel="/src/.tools/$(basename "$out")"
    {{ weaver }} registry check -r registry
    {{ weaver }} registry generate -r registry -t templates go "${rel}/go"
    {{ weaver }} registry generate -r registry -t templates markdown "${rel}/markdown"
    gofmt -w "$out/go"
    diff -ru "{{ justfile_directory() }}/internal/telemetry/semconv" "$out/go"
    diff -u "{{ justfile_directory() }}/docs/telemetry.md" "$out/markdown/telemetry.md"
    echo "semconv: generated files are current"

# Listen for local OTLP telemetry and check emitted signals against telemetry/registry
[group('check')]
semconv-live-check timeout="30":
    docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp \
        -p 127.0.0.1:4317:4317 \
        -p 127.0.0.1:4318:4318 \
        -p 127.0.0.1:4320:4320 \
        -v "{{ justfile_directory() }}:/src" \
        -w /src/telemetry \
        "{{ weaver_image }}" \
        registry live-check -r registry --input-source otlp --otlp-grpc-address 0.0.0.0 --inactivity-timeout "{{ timeout }}"
