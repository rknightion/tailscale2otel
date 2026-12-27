# Drop-in OpenTelemetry Weaver recipes for Go repositories.
# Copy into the repository and add `import 'semconv.just'` to your root justfile,
# or paste these definitions directly into your justfile.

# renovate: datasource=docker depName=otel/weaver
weaver_version := "v0.30.0@sha256:1a9837faa7794f8a69f2bfe1f79be5cf5bd0055a07d4b38b8b4ec4cb961070e2"
weaver_image := "otel/weaver:" + weaver_version
weaver := 'docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -v "' + justfile_directory() + ':/src" -w /src/telemetry "' + weaver_image + '"'

# Weaver uses the same clone error heading for bad refs and transport failures,
# and can wrap the heading and cause onto different lines. Retry only the latter.
weaver_retry := '''
weaver_retry() (
    log=$(mktemp)
    trap 'rm -f "$log"' EXIT
    for attempt in 1 2 3; do
        if "$@" > "$log" 2>&1; then
            cat "$log"
            exit
        else
            status=$?
        fi
        cat "$log" >&2
        if [ "$attempt" -eq 3 ] ||
            ! grep -Fq 'Git error occurred while cloning' "$log" ||
            ! grep -Eq 'An I/?O error occurred when talking to the server' "$log"; then
            exit "$status"
        fi
        printf 'Weaver registry clone failed (attempt %s/3); retrying in %ss\n' "$attempt" "$attempt" >&2
        sleep "$attempt"
    done
)
'''

# Check the telemetry registry and regenerate internal/telemetry/semconv and docs/telemetry.md
[group('gen')]
semconv:
    #!/usr/bin/env bash
    set -euo pipefail
    {{ weaver_retry }}
    mkdir -p "{{ justfile_directory() }}/internal/telemetry/semconv" "{{ justfile_directory() }}/docs"
    weaver_retry {{ weaver }} registry check -r registry
    weaver_retry {{ weaver }} registry generate -r registry -t templates go /src/internal/telemetry/semconv
    weaver_retry {{ weaver }} registry generate -r registry -t templates markdown /src/docs
    gofmt -w "{{ justfile_directory() }}/internal/telemetry/semconv"

# Fail if the telemetry registry is invalid or the generated Go code or Markdown docs drifted
[group('check')]
semconv-check:
    #!/usr/bin/env bash
    set -euo pipefail
    {{ weaver_retry }}
    tools_dir="{{ justfile_directory() }}/.tools"
    mkdir -p "$tools_dir"
    out=$(mktemp -d "${tools_dir}/semconv-check.XXXXXX")
    trap 'rm -rf "$out"' EXIT
    rel="/src/.tools/$(basename "$out")"
    weaver_retry {{ weaver }} registry check -r registry
    weaver_retry {{ weaver }} registry generate -r registry -t templates go "${rel}/go"
    weaver_retry {{ weaver }} registry generate -r registry -t templates markdown "${rel}/markdown"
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
