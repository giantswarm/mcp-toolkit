package otel_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	mcptoolkitotel "github.com/giantswarm/mcp-toolkit/telemetry/internal/otel"
)

func TestBuild_EmptyServiceFieldsOmitSemconvAttrs(t *testing.T) {
	res := mcptoolkitotel.Build(context.Background(), "", "", nil)
	require.NotNil(t, res)

	_, hasName := res.Set().Value(semconv.ServiceNameKey)
	require.False(t, hasName, "empty serviceName must not write service.name")
	_, hasVersion := res.Set().Value(semconv.ServiceVersionKey)
	require.False(t, hasVersion, "empty serviceVersion must not write service.version")
}

func TestBuild_ServiceNameAndVersionWritten(t *testing.T) {
	res := mcptoolkitotel.Build(context.Background(), "muster", "1.2.3", nil)

	name, hasName := res.Set().Value(semconv.ServiceNameKey)
	require.True(t, hasName)
	require.Equal(t, "muster", name.AsString())
	version, hasVersion := res.Set().Value(semconv.ServiceVersionKey)
	require.True(t, hasVersion)
	require.Equal(t, "1.2.3", version.AsString())
}

func TestBuild_CallerExtrasAppendAndOverride(t *testing.T) {
	// Caller-supplied attributes apply after toolkit defaults. With
	// resource.WithAttributes last-write-wins, an extra attribute can
	// override an earlier-set value with the same key.
	res := mcptoolkitotel.Build(context.Background(), "muster", "1.2.3", []resource.Option{
		resource.WithAttributes(
			attribute.String("deployment.environment", "production"),
			attribute.String("service.version", "1.2.3-override"),
		),
	})

	env, hasEnv := res.Set().Value(attribute.Key("deployment.environment"))
	require.True(t, hasEnv, "caller extras must land on the Resource")
	require.Equal(t, "production", env.AsString())
	version, hasVersion := res.Set().Value(semconv.ServiceVersionKey)
	require.True(t, hasVersion)
	require.Equal(t, "1.2.3-override", version.AsString(),
		"caller extras run after defaults — last write wins")
}

func TestBuild_TolerantOfPartialResourceError(t *testing.T) {
	// resource.WithFromEnv parses OTEL_RESOURCE_ATTRIBUTES; a malformed
	// value triggers ErrPartialResource. Build must swallow it and
	// return the partial result rather than failing the whole init.
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "missing-equals-sign-here")
	res := mcptoolkitotel.Build(context.Background(), "muster", "1.0.0", nil)
	require.NotNil(t, res)
	// service.name still landed despite the partial-resource error.
	name, hasName := res.Set().Value(semconv.ServiceNameKey)
	require.True(t, hasName)
	require.Equal(t, "muster", name.AsString())
}

func TestBuild_ProcessAttributesWithoutCommandLine(t *testing.T) {
	res := mcptoolkitotel.Build(t.Context(), "muster", "1.0.0", nil)

	_, hasArgs := res.Set().Value(semconv.ProcessCommandArgsKey)
	require.False(t, hasArgs, "process.command_args must not be detected")
	for _, key := range []attribute.Key{semconv.ProcessPIDKey, semconv.ProcessExecutableNameKey, semconv.ProcessRuntimeNameKey} {
		_, has := res.Set().Value(key)
		require.True(t, has, "%s must be detected", key)
	}
}

type failingDetector struct{}

func (failingDetector) Detect(context.Context) (*resource.Resource, error) {
	return nil, errors.New("user: Current requires cgo or $USER set in environment")
}

func TestBuild_FailedDetectorIsHandledNotReturned(t *testing.T) {
	var handled []error
	previous := otel.GetErrorHandler()
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { handled = append(handled, err) }))
	t.Cleanup(func() { otel.SetErrorHandler(previous) })

	res := mcptoolkitotel.Build(t.Context(), "muster", "1.0.0", []resource.Option{resource.WithDetectors(failingDetector{})})

	require.NotNil(t, res)
	name, hasName := res.Set().Value(semconv.ServiceNameKey)
	require.True(t, hasName, "the attributes of the detectors that succeeded stay")
	require.Equal(t, "muster", name.AsString())
	_, hasPID := res.Set().Value(semconv.ProcessPIDKey)
	require.True(t, hasPID)
	require.Len(t, handled, 1)
	require.ErrorContains(t, handled[0], "requires cgo")
}
