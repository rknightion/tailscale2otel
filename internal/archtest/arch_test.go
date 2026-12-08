// Package archtest enforces repository-wide Go import and layering boundaries
// via AST inspection. Mechanising these rules here and in .golangci.yml's
// depguard keeps AGENTS.md free of enforceable import prose.
package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modulePrefix = "github.com/rknightion/tailscale2otel/v5/"

// archViolations checks a single parsed Go file's imports against the
// repository's layering rules. rel is a slash-separated path from repo root.
func archViolations(rel string, file *ast.File) []string {
	isTest := strings.HasSuffix(rel, "_test.go")
	var violations []string
	for _, spec := range file.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if reason := checkImport(rel, isTest, imp); reason != "" {
			violations = append(violations, fmt.Sprintf("%s: forbidden import %q (%s)", rel, imp, reason))
		}
	}
	return violations
}

func checkImport(rel string, isTest bool, imp string) string {
	// 1. Standard-library testing only (everywhere, including tests).
	if imp == "github.com/stretchr/testify" || strings.HasPrefix(imp, "github.com/stretchr/testify/") {
		return "use standard-library testing only, not testify"
	}

	// 2. Leaf semconv packages never import other internal packages.
	if strings.HasPrefix(rel, "internal/semconv/") || strings.HasPrefix(rel, "internal/telemetry/semconv/") {
		if !isTest && strings.HasPrefix(imp, modulePrefix+"internal/") {
			return "semconv packages are leaf packages and must not import internal packages"
		}
	}

	// 3. Catalog layering: internal/catalog and internal/appcatalog must never import internal/app.
	if strings.HasPrefix(rel, "internal/catalog/") || strings.HasPrefix(rel, "internal/appcatalog/") {
		if imp == modulePrefix+"internal/app" || strings.HasPrefix(imp, modulePrefix+"internal/app/") {
			return "catalog packages must not import internal/app"
		}
	}

	if isTest {
		return ""
	}

	// 4. OTLP / OTel SDK isolation: only internal/telemetry and internal/telemetrytest touch OTLP or metric/log SDKs.
	inTelemetry := strings.HasPrefix(rel, "internal/telemetry/") || strings.HasPrefix(rel, "internal/telemetrytest/")
	if !inTelemetry {
		switch {
		case imp == "go.opentelemetry.io/otel":
			return "only internal/telemetry may import root go.opentelemetry.io/otel"
		case strings.HasPrefix(imp, "go.opentelemetry.io/otel/exporters/"):
			return "only internal/telemetry may import OTel exporters"
		case strings.HasPrefix(imp, "go.opentelemetry.io/otel/sdk/"):
			return "only internal/telemetry may import OTel SDK packages"
		case imp == "go.opentelemetry.io/otel/metric" || strings.HasPrefix(imp, "go.opentelemetry.io/otel/metric/"):
			return "emit metrics through telemetry.Emitter, not go.opentelemetry.io/otel/metric"
		case imp == "go.opentelemetry.io/otel/log" || strings.HasPrefix(imp, "go.opentelemetry.io/otel/log/"):
			return "emit logs through telemetry.Emitter, not go.opentelemetry.io/otel/log"
		case strings.HasPrefix(imp, "go.opentelemetry.io/proto/otlp/"):
			return "only internal/telemetry may import OTLP protobuf definitions"
		}
	}

	// 5. Collector isolation: collectors depend only on narrow interfaces/contracts.
	if strings.HasPrefix(rel, "internal/collector/") {
		for _, forbidden := range []string{"internal/app", "internal/catalog", "internal/config"} {
			full := modulePrefix + forbidden
			if imp == full || strings.HasPrefix(imp, full+"/") {
				return "collectors must not import " + forbidden
			}
		}
	}

	return ""
}

func TestImportBoundaries(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var violations []string
	files := 0
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			files++
			violations = append(violations, archViolations(filepath.ToSlash(rel), file)...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 {
		t.Fatal("arch guard scanned zero Go files")
	}
	if len(violations) != 0 {
		t.Fatalf("architecture boundary violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestImportBoundaries_NegativeSources(t *testing.T) {
	cases := map[string]struct {
		rel, source string
		wantBad     bool
	}{
		"clean collector": {
			rel:     "internal/collector/devices/devices.go",
			source:  "package devices\nimport \"github.com/rknightion/tailscale2otel/v5/internal/telemetry\"\n",
			wantBad: false,
		},
		"clean tracer API outside telemetry": {
			rel:     "internal/stream/stream.go",
			source:  "package stream\nimport \"go.opentelemetry.io/otel/trace\"\n",
			wantBad: false,
		},
		"testify in test": {
			rel:     "internal/app/foo_test.go",
			source:  "package app\nimport \"github.com/stretchr/testify/require\"\n",
			wantBad: true,
		},
		"otlp exporter outside telemetry": {
			rel:     "internal/collector/devices/devices.go",
			source:  "package devices\nimport \"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp\"\n",
			wantBad: true,
		},
		"otel sdk outside telemetry": {
			rel:     "internal/app/app.go",
			source:  "package app\nimport \"go.opentelemetry.io/otel/sdk/metric\"\n",
			wantBad: true,
		},
		"otel metric API outside telemetry": {
			rel:     "internal/flowlog/flowlog.go",
			source:  "package flowlog\nimport \"go.opentelemetry.io/otel/metric\"\n",
			wantBad: true,
		},
		"otel log API outside telemetry": {
			rel:     "internal/audit/audit.go",
			source:  "package audit\nimport \"go.opentelemetry.io/otel/log\"\n",
			wantBad: true,
		},
		"otel root outside telemetry": {
			rel:     "internal/collector/scheduler.go",
			source:  "package collector\nimport \"go.opentelemetry.io/otel\"\n",
			wantBad: true,
		},
		"otlp proto outside telemetry": {
			rel:     "internal/stream/stream.go",
			source:  "package stream\nimport \"go.opentelemetry.io/proto/otlp/collector/logs/v1\"\n",
			wantBad: true,
		},
		"collector imports app": {
			rel:     "internal/collector/devices/devices.go",
			source:  "package devices\nimport \"github.com/rknightion/tailscale2otel/v5/internal/app\"\n",
			wantBad: true,
		},
		"collector imports catalog": {
			rel:     "internal/collector/devices/devices.go",
			source:  "package devices\nimport \"github.com/rknightion/tailscale2otel/v5/internal/catalog\"\n",
			wantBad: true,
		},
		"collector imports config": {
			rel:     "internal/collector/devices/devices.go",
			source:  "package devices\nimport \"github.com/rknightion/tailscale2otel/v5/internal/config\"\n",
			wantBad: true,
		},
		"catalog imports app": {
			rel:     "internal/catalog/catalog.go",
			source:  "package catalog\nimport \"github.com/rknightion/tailscale2otel/v5/internal/app\"\n",
			wantBad: true,
		},
		"appcatalog imports app": {
			rel:     "internal/appcatalog/catalog.go",
			source:  "package appcatalog\nimport \"github.com/rknightion/tailscale2otel/v5/internal/app\"\n",
			wantBad: true,
		},
		"semconv imports internal": {
			rel:     "internal/semconv/attrs.go",
			source:  "package semconv\nimport \"github.com/rknightion/tailscale2otel/v5/internal/config\"\n",
			wantBad: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, tc.rel, tc.source, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			got := archViolations(tc.rel, file)
			if (len(got) != 0) != tc.wantBad {
				t.Fatalf("violations = %v, want bad=%v", got, tc.wantBad)
			}
		})
	}
}
