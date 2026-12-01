// Package otel holds helpers shared across the toolkit's three OTel
// signal packages (tracing, metrics, logging) — code that would
// otherwise be duplicated three times. Internal-only: not part of the
// public API surface.
package otel

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Build composes a *resource.Resource from the toolkit defaults plus
// caller-supplied extras.
//
// Service identity (serviceName, serviceVersion) is written as
// semconv attributes only when non-empty. Standard env var overrides
// (OTEL_SERVICE_NAME, OTEL_RESOURCE_ATTRIBUTES) take precedence over
// these values when set.
//
// The toolkit defaults run first (so caller-supplied attributes can
// override them where the SDK respects last-write semantics): semconv
// ServiceName/Version, the process detectors, WithOS, WithContainer,
// WithFromEnv. Caller extras follow. process.command_args is not
// detected: a command line can carry secrets passed as flags.
//
// Resource attributes describe the process; none is needed to serve.
// resource.New returns the attributes of every detector that succeeded
// together with the errors of those that failed, so a detection error
// goes to the OpenTelemetry error handler (otel.Handle) and the
// resource is used as detected.
func Build(ctx context.Context, serviceName, serviceVersion string, extra []resource.Option) *resource.Resource {
	var attrs []attribute.KeyValue
	if serviceName != "" {
		attrs = append(attrs, semconv.ServiceName(serviceName))
	}
	if serviceVersion != "" {
		attrs = append(attrs, semconv.ServiceVersion(serviceVersion))
	}
	opts := []resource.Option{
		resource.WithAttributes(attrs...),
		resource.WithProcessPID(),
		resource.WithProcessExecutableName(),
		resource.WithProcessExecutablePath(),
		resource.WithProcessOwner(),
		resource.WithProcessRuntimeName(),
		resource.WithProcessRuntimeVersion(),
		resource.WithProcessRuntimeDescription(),
		resource.WithOS(),
		resource.WithContainer(),
		resource.WithFromEnv(),
	}
	opts = append(opts, extra...)
	res, err := resource.New(ctx, opts...)
	if err != nil {
		otel.Handle(fmt.Errorf("otel resource: %w", err))
	}
	return res
}
