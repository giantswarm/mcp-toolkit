package tracing_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	"github.com/giantswarm/mcp-toolkit/telemetry/tracing"
)

func TestHTTPHandler_RedactsSensitiveQueryValues(t *testing.T) {
	for name, tc := range map[string]struct{ query, want string }{
		"other values are kept":            {"source=https%3A%2F%2Fgithub.com%2Fo%2Fr&refresh=true", "source=https%3A%2F%2Fgithub.com%2Fo%2Fr&refresh=true"},
		"OAuth redirection":                {"code=s3cret&state=s3cret&iss=https%3A%2F%2Fdex", "code=REDACTED&state=REDACTED&iss=https%3A%2F%2Fdex"},
		"among other parameters":           {"a=1&access_token=s3cret&b=2", "a=1&access_token=REDACTED&b=2"},
		"connect link":                     {"link=s3cret", "link=REDACTED"},
		"repeated":                         {"code=s3cret&code=s3cret", "code=REDACTED&code=REDACTED"},
		"escaped name":                     {"c%6fde=s3cret", "c%6fde=REDACTED"},
		"another case":                     {"Token=s3cret", "Token=REDACTED"},
		"otelhttp's own":                   {"X-Amz-Signature=s3cret&a=1", "X-Amz-Signature=REDACTED&a=1"},
		"value with separators":            {"code=s3cret=s3cret;s3cret?s3cret&a=1", "code=REDACTED&a=1"},
		"after a semicolon":                {"a=1;code=s3cret;b=s3cret&c=3", "a=1;code=REDACTED&c=3"},
		"after a question mark":            {"next=/x?code=s3cret&a=1", "next=/x?code=REDACTED&a=1"},
		"name without a value":             {"code&a=1", "code&a=1"},
		"a name that contains a sensitive": {"postcode=75001", "postcode=75001"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := recordSpans(t)
			var got string
			serve(tracing.HTTPHandler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.URL.RawQuery
			}), "svc"), "/path?"+tc.query, nil)

			require.Equal(t, tc.query, got, "the handler reads the query as sent")
			spans := rec.Ended()
			require.Len(t, spans, 1)
			require.Contains(t, spans[0].Attributes(), semconv.URLQuery(tc.want))
			for _, attribute := range spans[0].Attributes() {
				require.NotContains(t, attribute.Value.String(), "s3cret", attribute.Key)
			}
		})
	}
}

func TestHTTPHandler_RecordsNoQueryWithoutOne(t *testing.T) {
	rec := recordSpans(t)
	serve(tracing.HTTPHandler(http.NotFoundHandler(), "svc"), "/path", nil)
	require.Len(t, rec.Ended(), 1)
	for _, attribute := range rec.Ended()[0].Attributes() {
		require.NotEqual(t, semconv.URLQueryKey, attribute.Key)
	}
}
