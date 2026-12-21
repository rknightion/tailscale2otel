package telemetry

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	otelconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// StartHTTPReceiver starts a server span for a matched, configured route.
// The receiver identifies the handler independently of its configured path.
func StartHTTPReceiver(r *http.Request, route, receiver string, tracer trace.Tracer, remoteParent string) (context.Context, trace.Span) {
	ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	ctx, parentOpts := RemoteParentContext(ctx, remoteParent)
	method := r.Method
	switch method {
	case http.MethodConnect, http.MethodDelete, http.MethodGet, http.MethodHead,
		http.MethodOptions, http.MethodPatch, http.MethodPost, http.MethodPut,
		http.MethodTrace, "QUERY":
	default:
		method = "_OTHER"
	}
	name := method
	if name == "_OTHER" {
		name = "HTTP"
	}
	if route != "" {
		name += " " + route
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	attrs := []attribute.KeyValue{
		SpanClassKey.String(SpanClassReceiver),
		attribute.String("tailscale2otel.receiver", receiver),
		otelconv.HTTPRequestMethodKey.String(method),
		otelconv.URLScheme(scheme),
	}
	if route != "" {
		attrs = append(attrs, otelconv.HTTPRoute(route))
	}
	// Keep the path for exact matches. A subtree match could carry arbitrary
	// caller input where the application only needs the configured route.
	if r.URL.Path == route && route != "" {
		attrs = append(attrs, otelconv.URLPath(route))
	}
	opts := append([]trace.SpanStartOption{
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(attrs...),
	}, parentOpts...)
	return tracer.Start(ctx, name, opts...)
}

// SetHTTPServerStatus records the final response. A server span leaves
// status unset on ordinary client rejections.
func SetHTTPServerStatus(span trace.Span, status int) {
	if !span.IsRecording() {
		return
	}
	span.SetAttributes(otelconv.HTTPResponseStatusCode(status))
	if status >= http.StatusInternalServerError {
		span.SetAttributes(otelconv.ErrorTypeKey.String(strconv.Itoa(status)))
		span.SetStatus(codes.Error, "")
	}
}

// SetHTTPClientAddress adds the requested HTTP origin as a host and port.
func SetHTTPClientAddress(span trace.Span, target *url.URL) {
	if !span.IsRecording() || target == nil || target.Hostname() == "" {
		return
	}
	span.SetAttributes(otelconv.ServerAddress(target.Hostname()))
	port := target.Port()
	switch {
	case port != "":
		if n, err := strconv.Atoi(port); err == nil && n > 0 && n <= 65535 {
			span.SetAttributes(otelconv.ServerPort(n))
		}
	case target.Scheme == "https":
		span.SetAttributes(otelconv.ServerPort(443))
	case target.Scheme == "http":
		span.SetAttributes(otelconv.ServerPort(80))
	}
}

// SetHTTPClientStatus records the response status and any application-provided
// bounded failure class. For errors represented solely by an HTTP response,
// the status code supplies the error type.
func SetHTTPClientStatus(span trace.Span, status int, errorType string) {
	if !span.IsRecording() {
		return
	}
	if status != 0 {
		span.SetAttributes(otelconv.HTTPResponseStatusCode(status))
	}
	if errorType == "" && status >= http.StatusBadRequest {
		errorType = strconv.Itoa(status)
	}
	if errorType != "" {
		span.SetAttributes(otelconv.ErrorTypeKey.String(errorType))
		span.SetStatus(codes.Error, "")
	}
}
