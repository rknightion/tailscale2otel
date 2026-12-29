set shell := ["bash", "-euo", "pipefail", "-c"]

import 'semconv.just'

# Every Go module in the repository. There is no go.work ON PURPOSE — each tool
# module is a separate go.mod so it never affects the root module's `go build
# ./...` — so nothing run from the root reaches them and every leg has to be
# applied per module. internal/ci/TestEveryGoModuleIsCoveredByCIVerification (and
# its new justfile sibling, see the task) enforces that this list is complete.
modules := ". tools/apidrift tools/configcheck tools/metricscatalog tools/promqlcheck"

# The CI-only tool modules. The root module is deliberately excluded: it has
# dedicated legs and duplicating it here would double the slowest work.
tool_modules := "tools/apidrift tools/configcheck tools/metricscatalog tools/promqlcheck"

chart_dir := "deploy/helm/tailscale2otel"

# These are the only pins for lint and vulnerability tools; CI reads them here.
# A local tool of another version reports different findings than the gate.
# renovate: datasource=github-releases depName=golangci/golangci-lint
golangci_version := "v2.16.0"
# renovate: datasource=go depName=golang.org/x/vuln
govulncheck_version := "v1.11.0"

# promtool cannot be `go install`ed (the prometheus module carries replace
# directives), so install-promtool fetches this release tarball. CI runs the same
# recipe, so this is the only place the version is written down.
# renovate: datasource=github-releases depName=prometheus/prometheus extractVersion=^v(?<version>.*)$
promtool_version := "3.7.3"

# show the task surface
default:
    @just --list

# install the pinned toolchain, the git hooks and every module's deps (idempotent)
[script('bash')]
setup:
    set -euo pipefail
    # Kept as a script: cmd/tailscale2otel/generate.go's //go:generate directive
    # invokes it directly, so it must keep working with no `just` on PATH.
    scripts/setup.sh
    go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@{{ golangci_version }}
    go install golang.org/x/vuln/cmd/govulncheck@{{ govulncheck_version }}
    # Installs helm-docs v1.16.1 (with the version ldflag) and
    # helm-values-schema-json v3.0.1 — the exact versions the helm.yml actions use.
    just gen-tools
    just install-promtool
    for m in {{ modules }}; do
      echo "== go mod download ($m)"
      (cd "$m" && go mod download)
    done

# Install the source-gate tools and warm all five Go modules for Cursor Cloud.
[script('bash')]
cloud-bootstrap:
    set -euo pipefail
    export GOBIN="$(go env GOPATH)/bin"
    export PATH="$GOBIN:$PATH"
    mkdir -p "$GOBIN"
    just setup </dev/null
    go install github.com/mikefarah/yq/v4@v4.54.1

    scratch="$(mktemp -d)"
    trap 'rm -rf "$scratch"' EXIT
    helm_version=v4.2.2
    if [[ ! -x "$GOBIN/helm" ]] || [[ "$("$GOBIN/helm" version --short)" != "${helm_version}"+* ]]; then
      case "$(go env GOARCH)" in
        amd64) checksum=9adafecab4d406853bba163a70e9f104f47dbbf65ce24b7653bae7e36150bcb6 ;;
        arm64) checksum=78803142087a0069fa4b50d3f32a84d3ef25c14d1ee8a40fbccf86a6216d2f36 ;;
        *) printf '%s\n' 'Cursor Cloud Helm binaries require amd64 or arm64' >&2; exit 1 ;;
      esac
      platform="linux-$(go env GOARCH)"
      archive="helm-${helm_version}-$platform.tar.gz"
      curl -qfsSL --retry 2 --max-time 120 -o "$scratch/$archive" "https://get.helm.sh/$archive"
      (cd "$scratch" && printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check)
      tar -xzf "$scratch/$archive" -C "$scratch" "$platform/helm"
      install -m 0755 "$scratch/$platform/helm" "$GOBIN/helm"
    fi

    for module in {{ modules }}; do
      output="$scratch/build/$module"
      mkdir -p "$output"
      go build -C "$module" -mod=readonly -o "$output/" ./...
      # Discard the binaries to allow packages with the same test binary name.
      CGO_ENABLED=1 go test -C "$module" -mod=readonly -race -c -o /dev/null ./...
    done

# install the pinned promtool into GOPATH/bin, verified against the release's own sha256sums.txt (idempotent)
[script('bash')]
install-promtool:
    set -euo pipefail
    want='{{ promtool_version }}'
    dest="$(go env GOPATH)/bin"
    if [ -x "$dest/promtool" ] && [ "$("$dest/promtool" --version 2>&1 | sed -nE 's/^promtool, version v?([^[:space:]]+).*/\1/p' | head -n 1)" = "$want" ]; then
      echo "promtool $want already installed in $dest"
      exit 0
    fi
    case "$(uname -s)" in
      Linux) os=linux ;;
      Darwin) os=darwin ;;
      *) echo "unsupported OS for promtool: $(uname -s)" >&2; exit 1 ;;
    esac
    case "$(uname -m)" in
      x86_64 | amd64) arch=amd64 ;;
      arm64 | aarch64) arch=arm64 ;;
      *) echo "unsupported architecture for promtool: $(uname -m)" >&2; exit 1 ;;
    esac
    if command -v sha256sum >/dev/null 2>&1; then
      sums=(sha256sum --check --ignore-missing)
    elif command -v shasum >/dev/null 2>&1; then
      sums=(shasum -a 256 --check --ignore-missing)
    else
      echo "neither sha256sum nor shasum is available to verify the promtool download" >&2
      exit 1
    fi
    base="https://github.com/prometheus/prometheus/releases/download/v${want}"
    archive="prometheus-${want}.${os}-${arch}.tar.gz"
    tmp="$(mktemp -d)"
    trap 'rm -rf "$tmp"' EXIT
    scripts/ci-retry.sh curl -fsSL --max-time 120 -o "$tmp/$archive" "$base/$archive"
    scripts/ci-retry.sh curl -fsSL --max-time 60 -o "$tmp/sha256sums.txt" "$base/sha256sums.txt"
    (cd "$tmp" && "${sums[@]}" sha256sums.txt)
    tar -xzf "$tmp/$archive" -C "$tmp" "prometheus-${want}.${os}-${arch}/promtool"
    mkdir -p "$dest"
    install -m 0755 "$tmp/prometheus-${want}.${os}-${arch}/promtool" "$dest/promtool"
    "$dest/promtool" --version | head -n 1

# format Python helpers, the justfile and every Go module in place
[group('dev')]
[script('bash')]
fmt: fmt-python
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    just --fmt
    for m in {{ modules }}; do
      echo "== golangci-lint fmt ($m)"
      (cd "$m" && golangci-lint fmt)
    done

# verify formatting without editing source
[group('check')]
[no-exit-message]
[script('bash')]
fmt-check: fmt-check-python
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    just --fmt --check
    for m in {{ modules }}; do
      echo "== golangci-lint fmt --diff ($m)"
      (cd "$m" && golangci-lint fmt --diff)
    done

# Assert the installed golangci-lint reports the justfile pin before lint runs.
# Missing or unparseable tools always fail. A version mismatch hard-errors in CI
# (CI=true) and warns locally so Homebrew patch upgrades do not block local
# checks. Run `just setup` to install the pinned tool.
[private]
[script('bash')]
assert-golangci-version:
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    if ! command -v golangci-lint >/dev/null 2>&1; then
      echo "::error::golangci-lint is missing; run 'just setup' to install the pinned tool" >&2
      exit 1
    fi
    if ! output="$(golangci-lint version 2>&1)"; then
      echo "::error::golangci-lint version check failed; run 'just setup'" >&2
      exit 1
    fi
    got="$(printf '%s\n' "$output" | sed -nE 's/^golangci-lint has version v?([^[:space:]]+).*/\1/p' | head -n 1)"
    want='{{ golangci_version }}'
    normalized_want="${want#v}"
    if [ -z "$got" ]; then
      echo "::error::golangci-lint version output could not be parsed (justfile pin: $want); run 'just setup'" >&2
      exit 1
    fi
    if [ "$got" != "$normalized_want" ]; then
      if [ "${CI:-}" = "true" ]; then
        echo "::error::golangci-lint reports $got, but the justfile pins $want; run 'just setup'" >&2
        exit 1
      fi
      echo "warning: golangci-lint reports $got, but the justfile pins $want; findings may differ from CI; run 'just setup' to match" >&2
    fi

# lint Python helpers, then run golangci-lint over one module or all modules
[group('check')]
[no-exit-message]
[script('bash')]
lint module="": assert-golangci-version lint-python
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    targets='{{ module }}'
    [ -n "$targets" ] || targets='{{ modules }}'
    for m in $targets; do
      echo "== golangci-lint run ($m)"
      (cd "$m" && golangci-lint run)
    done

# go vet one module, or every module when module is empty
[group('check')]
[no-exit-message]
[script('bash')]
vet module="":
    set -euo pipefail
    targets='{{ module }}'
    [ -n "$targets" ] || targets='{{ modules }}'
    for m in $targets; do
      echo "== go vet ($m)"
      go vet -C "$m" ./...
    done

# the tests a fast-path pull request (hub pins, release, vend-sync) still runs: CI policy and release pins
[group('check')]
fast-path-guards:
    go test ./internal/ci/...
    go test ./internal/config -run '^(TestModulePathMatchesReleaseVersion|TestComposeImageTagMatchesRelease|TestChartAppVersionMatchesRelease)$'

# run the root module test suite with the race detector; filter narrows by -run
[group('check')]
[no-exit-message]
test filter="":
    CGO_ENABLED=1 go test -race -run '{{ filter }}' ./...

# compare local synthetic WAL drain (finite) and sustained-arrival workloads; never contacts a real backend
[group('dev')]
load-wal entries="16" flows="256" delay_ms="2" count="1" sustained_entries="60" arrival_ms="250" slow_ms="1500" outage_ms="2000":
    WAL_LOAD_ENTRIES='{{ entries }}' WAL_LOAD_FLOWS='{{ flows }}' WAL_LOAD_DELAY_MS='{{ delay_ms }}' WAL_LOAD_SUSTAINED_ENTRIES='{{ sustained_entries }}' WAL_LOAD_ARRIVAL_MS='{{ arrival_ms }}' WAL_LOAD_SLOW_MS='{{ slow_ms }}' WAL_LOAD_OUTAGE_MS='{{ outage_ms }}' go test ./internal/app -run '^$' -bench '^BenchmarkIngressWAL(Drain|Sustained)$' -benchtime=1x -count='{{ count }}' -timeout=30m

# probe OTLP/HTTP ACK shapes using only OTLP_ACK_PROBE_ENDPOINT, OTLP_ACK_PROBE_USER and OTLP_ACK_PROBE_TOKEN_FILE
[group('dev')]
probe-otlp-ack:
    go run ./scripts/otlpackprobe

# build and race-test one tool module, or all four when module is empty
[group('check')]
[no-exit-message]
[script('bash')]
test-modules module="":
    set -euo pipefail
    targets='{{ module }}'
    [ -n "$targets" ] || targets='{{ tool_modules }}'
    for m in $targets; do
      echo "== go build + go test -race ($m)"
      go build -C "$m" ./...
      CGO_ENABLED=1 go test -C "$m" -race ./...
    done

# format the Python helpers in place
[group('dev')]
fmt-python:
    uv run --locked ruff format

# check Python formatting without editing source
[group('check')]
fmt-check-python:
    uv run --locked ruff format --check

# lint the Python helpers without editing source
[group('check')]
lint-python:
    uv run --locked ruff check

# type-check the Python helpers
[group('check')]
typecheck:
    uv run --locked ty check

# run the Python generator and release-gate unit tests
[group('check')]
[no-exit-message]
[script('bash')]
test-python:
    set -euo pipefail
    for d in deploy/grafana/gen deploy/alerts/gen scripts; do
      echo "== uv run --locked python -m unittest discover ($d)"
      uv run --locked python -m unittest discover -s "$d" -t "$d" -v
    done

# fail when `go mod tidy` moves go.mod/go.sum; tidies in place when it does
[group('check')]
[script('bash')]
tidy-check module="":
    set -euo pipefail
    targets='{{ module }}'
    [ -n "$targets" ] || targets='{{ modules }}'
    for m in $targets; do
      echo "== go mod tidy ($m)"
      before="$(mktemp -d)"
      cp "$m/go.mod" "$before/go.mod"
      cp "$m/go.sum" "$before/go.sum"
      go mod tidy -C "$m"
      if ! diff -u "$before/go.mod" "$m/go.mod" || ! diff -u "$before/go.sum" "$m/go.sum"; then
        rm -rf "$before"
        echo "::error::$m is not tidy — run 'just tidy-check $m' and commit the result" >&2
        exit 1
      fi
      rm -rf "$before"
    done

# Assert the installed govulncheck reports the justfile pin before vuln runs.
# Missing or unparseable tools always fail. A version mismatch hard-errors in CI
# (CI=true) and warns locally so Homebrew patch upgrades do not block local
# checks. Run `just setup` to install the pinned tool.
[private]
[script('bash')]
assert-govulncheck-version:
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    if ! command -v govulncheck >/dev/null 2>&1; then
      echo "::error::govulncheck is missing; run 'just setup' to install the pinned tool" >&2
      exit 1
    fi
    if ! output="$(govulncheck -version 2>&1)"; then
      echo "::error::govulncheck version check failed; run 'just setup'" >&2
      exit 1
    fi
    got="$(printf '%s\n' "$output" | sed -nE 's/^Scanner:[[:space:]]+govulncheck@v?([^[:space:]]+).*/\1/p' | head -n 1)"
    want='{{ govulncheck_version }}'
    normalized_want="${want#v}"
    if [ -z "$got" ]; then
      echo "::error::govulncheck version output could not be parsed (justfile pin: $want); run 'just setup'" >&2
      exit 1
    fi
    if [ "$got" != "$normalized_want" ]; then
      if [ "${CI:-}" = "true" ]; then
        echo "::error::govulncheck reports $got, but the justfile pins $want; run 'just setup'" >&2
        exit 1
      fi
      echo "warning: govulncheck reports $got, but the justfile pins $want; findings may differ from CI; run 'just setup' to match" >&2
    fi

# scan one module for known vulnerabilities, or every module when module is empty
[group('check')]
[no-exit-message]
[script('bash')]
vuln module="": assert-govulncheck-version
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    targets='{{ module }}'
    [ -n "$targets" ] || targets='{{ modules }}'
    for m in $targets; do
      echo "== govulncheck ($m)"
      (cd "$m" && govulncheck ./...)
    done

# regenerate every committed generated artifact, or only the named families
[group('gen')]
[script('bash')]
gen *targets:
    set -euo pipefail
    # Every family is a `gen-<target>` recipe, so `just --list` is the target list
    # and an unknown target fails as a just error. This spelling is kept because
    # the docs, the CI job names and a dozen test failure messages say
    # `just gen helm` / `just gen counts`; `just gen-helm` is the same thing.
    targets='{{ targets }}'
    for t in ${targets:-all}; do
      just "gen-$t"
    done

# Private: `just gen` is the advertised entry point, and this exists so `just gen`
# and `just gen all` are one definition rather than two lists.
#
# Deliberately does NOT depend on gen-tools — regenerating must stay
# side-effect-free for the pre-commit hook; installing is a once-per-machine act.
# gen-coverage runs LAST: the coverage page reports on what the dashboards
# reference, so it has to see the freshly generated ones.
#
# regenerate every generated artifact, in dependency order
[private]
gen-all: gen-helm gen-metrics gen-envref gen-config-schema gen-api-schemas gen-dashboards gen-promrules gen-counts gen-coverage

# install the pinned helm-docs + helm-values-schema-json (once per machine)
[group('gen')]
gen-tools:
    scripts/regen-generated.sh tools

# regenerate the chart's README.md and values.schema.json
[group('gen')]
gen-helm: gen-helm-docs gen-helm-schema

# regenerate deploy/helm/tailscale2otel/README.md from Chart.yaml + values.yaml + the template
[group('gen')]
gen-helm-docs:
    scripts/regen-generated.sh helm-docs

# regenerate the CHART's values.schema.json from values.yaml (draft 7)
[group('gen')]
gen-helm-schema:
    scripts/regen-generated.sh helm-schema

# regenerate the ROOT config.schema.json from the Config struct + config.example.yaml
[group('gen')]
gen-config-schema:
    scripts/regen-generated.sh config-schema

# regenerate docs/api/schemas from the published admin API response types
[group('gen')]
gen-api-schemas:
    go test ./internal/app/apicontract -run TestSchemasInSync -update

# regenerate docs/metrics.md from the in-code telemetry catalog
[group('gen')]
gen-metrics:
    scripts/regen-generated.sh metrics

# regenerate docs/env-vars.md from config.example.yaml
[group('gen')]
gen-envref:
    scripts/regen-generated.sh envref

# regenerate docs/signal-coverage.md from internal/catalog/signal_dispositions.json
[group('gen')]
gen-coverage:
    scripts/regen-generated.sh coverage

# regenerate the Grafana dashboards, the Grafana-managed rules and docs/alert-profiles.md
[group('gen')]
gen-dashboards:
    scripts/regen-generated.sh dashboards

# regenerate deploy/alerts/prometheus/tailscale2otel.rules.yaml
[group('gen')]
gen-promrules:
    scripts/regen-generated.sh promrules

# regenerate internal/catalog/capability_counts.json from the catalog + shipped artifacts
[group('gen')]
gen-counts:
    scripts/regen-generated.sh counts

# regenerate the Grafana, alert-rule and capability-count artifacts and fail on drift
[group('check')]
[script('bash')]
gen-check: gen-dashboards gen-promrules gen-counts
    set -euo pipefail
    if ! git diff --exit-code -- deploy/grafana deploy/alerts docs/alert-profiles.md internal/catalog/capability_counts.json; then
      echo "::error::generated dashboards, rules, or capability counts are out of date — run 'just gen dashboards promrules counts' and commit the result" >&2
      exit 1
    fi
    uv run --locked python scripts/check-capability-counts.py

# assert docs/metrics.md matches the in-code catalog and documented commands resolve
[group('check')]
[script('bash')]
docs-check:
    set -euo pipefail
    mkdir -p bin
    go build -C tools/metricscatalog -o "$PWD/bin/metricscatalog" .
    ./bin/metricscatalog -check
    uv run --locked python scripts/check_doc_commands.py

# helm lint + template the chart and run its render-level security contracts
[group('check')]
[script('bash')]
helm-lint:
    set -euo pipefail
    helm lint {{ chart_dir }}
    helm template t {{ chart_dir }} > /dev/null
    deploy/helm/tests/render-tests.sh

# regenerate chart artifacts; fail on drift or a missing or off-pin generator
[group('check')]
[script('bash')]
helm-gen-check:
    set -euo pipefail
    REGEN_REQUIRE_TOOLS=1 just gen-helm
    if ! git diff --exit-code -- {{ chart_dir }}/README.md {{ chart_dir }}/values.schema.json; then
      echo "::error::chart README.md or values.schema.json is out of date — run 'just gen helm' and commit the result" >&2
      exit 1
    fi

# validate config.example.yaml and the chart-rendered config through config.Load
[group('check')]
[script('bash')]
config-check:
    set -euo pipefail
    mkdir -p bin
    go build -C tools/configcheck -o "$PWD/bin/configcheck" .
    helm template t {{ chart_dir }} --show-only templates/configmap.yaml \
      | yq '.data."config.yaml"' > /tmp/rendered-config.yaml
    echo "--- rendered config (head) ---"
    head -20 /tmp/rendered-config.yaml
    # The starters are part of the supported onboarding surface. Their real
    # credentials stay empty in git; placeholders make configcheck exercise the
    # provider/list validation without contacting either control plane.
    TS2OTEL_HEADSCALE__API_KEY=placeholder-headscale-api-key \
      ./bin/configcheck config.example.yaml /tmp/rendered-config.yaml \
      examples/config/grafana-cloud-otlp.yaml \
      examples/config/prometheus-only.yaml \
      examples/config/stdout.yaml \
      examples/config/headscale.yaml \
      examples/config/multi-tailnet.yaml

# parse every dashboard panel and provisioned rule expression with the Prometheus parser
[group('check')]
[no-exit-message]
promql:
    go run -C tools/promqlcheck . -root "$PWD"

# Assert the installed promtool reports the justfile pin before rules-check runs.
# Missing or unparseable tools always fail. A version mismatch hard-errors in CI
# (CI=true) and warns locally so Homebrew patch upgrades do not block local
# checks. Run `just setup` to install the pinned tool.
[private]
[script('bash')]
assert-promtool-version:
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    if ! command -v promtool >/dev/null 2>&1; then
      echo "::error::promtool is not on PATH; run 'just setup' (it installs into $(go env GOPATH)/bin)" >&2
      exit 1
    fi
    if ! output="$(promtool --version 2>&1)"; then
      echo "::error::promtool version check failed; run 'just setup'" >&2
      exit 1
    fi
    got="$(printf '%s\n' "$output" | sed -nE 's/^promtool, version v?([^[:space:]]+).*/\1/p' | head -n 1)"
    want='{{ promtool_version }}'
    if [ -z "$got" ]; then
      echo "::error::promtool version output could not be parsed (justfile pin: $want); run 'just setup'" >&2
      exit 1
    fi
    if [ "$got" != "$want" ]; then
      if [ "${CI:-}" = "true" ]; then
        echo "::error::promtool reports $got, but the justfile pins $want; run 'just setup'" >&2
        exit 1
      fi
      echo "warning: promtool reports $got, but the justfile pins $want; findings may differ from CI; run 'just setup' to match" >&2
    fi

# promtool-validate and unit-test the shipped Prometheus rules
[group('check')]
[no-exit-message]
[script('bash')]
rules-check: assert-promtool-version
    set -euo pipefail
    export PATH="$(go env GOPATH)/bin:$PATH"
    promtool check rules deploy/alerts/prometheus/tailscale2otel.rules.yaml
    promtool test rules deploy/alerts/tests/*.yaml

# assert the .gitignore and Docker build-context secret boundaries both hold
[group('check')]
hygiene:
    scripts/check-secret-hygiene.sh

# resolve the Compose assets in default and file-backed modes, self-test included
[group('check')]
compose-check:
    deploy/tests/compose-tests.sh --self-test

# start the supported Compose stack with file-backed secrets and prove it becomes healthy
[group('check')]
[script('bash')]
smoke tag="tailscale2otel:dev":
    set -euo pipefail
    d="$(mktemp -d)"
    project="tailscale2otel-smoke-$$"
    cleanup() {
      SECRETS_DIR="$d" TS2OTEL_SMOKE_IMAGE='{{ tag }}' docker compose -p "$project" -f deploy/docker-compose.yaml -f deploy/docker-compose.secrets.yaml -f deploy/docker-compose.ci.yaml down --volumes --remove-orphans >/dev/null 2>&1 || true
      rm -rf "$d"
    }
    trap cleanup EXIT
    for name in oauth_client_secret grafana_cloud_token admin_token streaming_token webhook_secret pyroscope_password headscale_api_key objectstore_access_key_id objectstore_secret_access_key objectstore_session_token; do
      printf '%s' 'tskey-smoke-not-a-real-secret' > "$d/$name"
    done
    chmod 644 "$d"/*
    if ! SECRETS_DIR="$d" TS2OTEL_SMOKE_IMAGE='{{ tag }}' docker compose -p "$project" -f deploy/docker-compose.yaml -f deploy/docker-compose.secrets.yaml -f deploy/docker-compose.ci.yaml up -d; then
      echo "::error::Compose stack failed to start"
      exit 1
    fi
    for _ in $(seq 1 20); do
      health="$(docker inspect "$(docker compose -p "$project" -f deploy/docker-compose.yaml -f deploy/docker-compose.secrets.yaml -f deploy/docker-compose.ci.yaml ps -q tailscale2otel)" | jq -r '.[0].State.Health.Status')"
      if [ "$health" = healthy ]; then
        break
      fi
      sleep 1
    done
    if [ "$health" != healthy ]; then
      docker compose -p "$project" -f deploy/docker-compose.yaml -f deploy/docker-compose.secrets.yaml -f deploy/docker-compose.ci.yaml logs
      echo "::error::Compose stack did not become healthy (status: $health)"
      exit 1
    fi
    if docker compose -p "$project" -f deploy/docker-compose.yaml -f deploy/docker-compose.secrets.yaml -f deploy/docker-compose.ci.yaml logs | grep -q 'tskey-smoke-not-a-real-secret'; then
      echo "::error::the credential value appeared in Compose logs"
      exit 1
    fi
    echo "Compose stack healthy with file-backed secrets; value not echoed"

# write a root-module coverage profile to coverage.out (informational, not gating)
[group('check')]
coverage:
    go test -covermode=atomic -coverprofile=coverage.out ./...

# validate GitHub Actions syntax and embedded shell with the installed arbitre
[group('check')]
lint-workflows:
    arbitre --profile correctness

# Verify configuration keys against the rendered reference, including negative controls.
[group('check')]
config-reference-render:
    uv run --locked python scripts/check_config_reference.py

# typecheck, simulate invariants, and run scenario tests for the ingresswal Quint model
[group('check')]
[no-exit-message]
[script('bash')]
spec-check:
    set -euo pipefail
    command -v node >/dev/null 2>&1 || { echo "node is required for spec-check" >&2; exit 1; }
    expected_version="$(node -e 'console.log(require("./tools/quint/package.json").devDependencies["@informalsystems/quint"])')"
    quint_bin="tools/quint/node_modules/.bin/quint"
    if [[ ! -x "$quint_bin" ]] || [[ "$("$quint_bin" --version)" != "$expected_version" ]]; then
      command -v npm >/dev/null 2>&1 || { echo "npm is required to install pinned quint ${expected_version} from tools/quint/package-lock.json" >&2; exit 1; }
      npm ci --prefix tools/quint --ignore-scripts --no-audit --no-fund
    fi
    spec="internal/ingresswal/wal.qnt"
    "$quint_bin" typecheck "$spec"
    "$quint_bin" run "$spec" --backend=typescript --main=ingresswal --invariant=safetyInvariants --max-samples=250 --max-steps=25 --seed=0x20261371 --verbosity=1
    "$quint_bin" test "$spec" --backend=typescript --main=ingresswal --seed=0x20261371 --verbosity=1

# THE GATE — everything a pull request must pass, minus the container/goreleaser legs (see `ci`)
[group('check')]
check: fmt-check lint typecheck vet test test-modules test-python tidy-check vuln gen-check docs-check config-reference-render helm-lint helm-gen-check config-check promql rules-check hygiene compose-check build

# `check` plus the two heavy legs CI also gates: the goreleaser matrix and the image build + smoke
[group('check')]
ci: check snapshot image smoke

# build the binary into bin/, or `go build ./...` for a named module
[group('build')]
[script('bash')]
build module="":
    set -euo pipefail
    if [ -z '{{ module }}' ] || [ '{{ module }}' = "." ]; then
      mkdir -p bin
      go build -trimpath -o bin/tailscale2otel ./cmd/tailscale2otel
      go build ./...
    else
      go build -C '{{ module }}' ./...
    fi

# build the runtime container image from deploy/Dockerfile
[group('build')]
image tag="tailscale2otel:dev":
    docker buildx build --load -f deploy/Dockerfile -t '{{ tag }}' --build-arg VERSION=dev .

# cross-compile every release target with goreleaser; no publish, no sign, no sbom
[group('build')]
snapshot:
    goreleaser release --snapshot --clean --skip=publish,sign,sbom

# remove build output that `just setup` + `just build` can reproduce
[group('build')]
clean:
    rm -rf bin dist coverage.out

# run the exporter against a local config (LONG-RUNNING; Ctrl-C to stop)
[group('dev')]
run config="config.yaml": build
    ./bin/tailscale2otel -config '{{ config }}'

# load and validate a config file without starting the exporter
[group('dev')]
validate config="config.yaml": build
    ./bin/tailscale2otel -config '{{ config }}' -validate

# required CI for a commit, read from each workflow's newest run: exit 0 green, 1 red, 2 pending or unreadable
[group('infra')]
[no-exit-message]
ci-status sha:
    @uv run --locked python -B scripts/ci_status.py {{ quote(sha) }}

# grafana-sync outcome for a commit on main: exit 0 passed, 1 failed, 2 not run yet or unreadable
[group('infra')]
[no-exit-message]
deploy-status sha:
    #!/usr/bin/env bash
    set -uo pipefail
    runs=$(gh run list --repo rknightion/tailscale2otel --workflow grafana-sync.yml --event push \
        --commit {{ quote(sha) }} --json status,conclusion,createdAt 2>/dev/null) || exit 2
    verdict=$(jq -r 'sort_by(.createdAt) | last | if . == null then "none"
        elif .status != "completed" then "pending" else .conclusion end' <<<"$runs") || exit 2
    echo "grafana-sync {{ sha }}: $verdict"
    case "$verdict" in
        success) exit 0 ;;
        failure|cancelled|timed_out|startup_failure|action_required) exit 1 ;;
        *) exit 2 ;;
    esac

# report drift between the live Grafana stack and what this repo ships (read-only)
[group('infra')]
[no-exit-message]
verify-deploy context="":
    TS2OTEL_GCX_CONTEXT='{{ context }}' uv run --locked python scripts/verify_deployment.py

# verify a saved Grafana ruler read-back after a known publication boundary
[group('infra')]
verify-rule-evaluations published_at status_file:
    uv run --locked python deploy/alerts/gen/verify_evaluations.py --published-at '{{ published_at }}' --status-file '{{ status_file }}' --json

# DELETE alert/recording rules on the live Grafana stack that this repo no longer defines
[confirm('This DELETES rules on the LIVE Grafana stack. Continue?')]
[group('infra')]
prune-rules folder keep_file:
    uv run --locked python scripts/grafana-prune-rules.py --folder '{{ folder }}' --keep-file '{{ keep_file }}'

# regenerate THIRD_PARTY_NOTICES.md for the shipped binary (release artifact, never committed)
[group('release')]
notices:
    scripts/notices.sh

# write SPDX + CycloneDX SBOMs for the built binary into dist/sbom (release artifact)
[group('release')]
sbom: build
    scripts/sbom.sh

# assert every expected asset is attached to a published release
[group('release')]
[no-exit-message]
release-check version tag:
    uv run --locked python scripts/check_release_assets.py --version '{{ version }}' --tag '{{ tag }}'

# block until a release tag is fetchable from the Go module proxy and sumdb
[group('release')]
wait-for-proxy version="":
    scripts/wait-for-module-proxy.sh {{ version }}

# rewrite the Go module path to a new major version (v2+ semantic import versioning)
[confirm('This rewrites the module path across every Go file. Continue?')]
[group('release')]
bump-major major="":
    scripts/bump-module-major.sh {{ major }}

# GitHub issues and the rknightion Project; maintainers only (needs the tracker tools and credentials)
[group('tracker')]
[positional-arguments]
tracker *args:
    #!/usr/bin/env bash
    set -euo pipefail
    export TRACKER_REPO=rknightion/tailscale2otel TRACKER_PROJECT_OWNER=rknightion TRACKER_PROJECT=7
    export TRACKER_ISSUE_IDENTITY=app TRACKER_PROJECT_IDENTITY=user
    exec tracker-with-token "$@"

# print the issue a legacy board id (TSO-0001) became
[group('tracker')]
issue id:
    TRACKER_REPO=rknightion/tailscale2otel tracker legacy {{ quote(id) }}

# Compile the packages under the race detector so CI can save the race build cache when the tests are skipped.
[group('build')]
warm-race-cache:
    CGO_ENABLED=1 go build -race ./...
