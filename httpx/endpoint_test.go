package httpx_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/httpx"
)

const (
	endpointURL = "https://models.example.test/v1"
	userInfoURL = "https://person:hunter2@models.example.test" // #nosec G101 -- a made-up credential the check must refuse
)

func TestEndpointURL(t *testing.T) {
	for name, test := range map[string]struct {
		raw      string
		err      error
		redacted string
	}{
		"https":                     {raw: endpointURL, redacted: endpointURL},
		"http with port":            {raw: "http://ollama.models.svc:11434", redacted: "http://ollama.models.svc:11434"},
		"harmless query":            {raw: "https://models.example.test/v1?version=2&b=1", redacted: "https://models.example.test/v1?version=2&b=1"},
		"empty":                     {raw: "", err: httpx.ErrInvalidEndpointURL},
		"relative":                  {raw: "/v1", err: httpx.ErrInvalidEndpointURL, redacted: "/v1"},
		"no host":                   {raw: "https:///v1", err: httpx.ErrInvalidEndpointURL, redacted: "https:///v1"},
		"port only":                 {raw: "https://:8443/v1", err: httpx.ErrInvalidEndpointURL, redacted: "https://:8443/v1"},
		"other scheme":              {raw: "ftp://models.example.test", err: httpx.ErrInvalidEndpointURL, redacted: "ftp://models.example.test"},
		"does not parse":            {raw: userInfoURL + "/%zz", err: httpx.ErrInvalidEndpointURL},
		"user information":          {raw: userInfoURL + "/v1", err: httpx.ErrCredentialInEndpointURL, redacted: "https://REDACTED@models.example.test/v1"},
		"fragment":                  {raw: "https://models.example.test/v1#hunter2", err: httpx.ErrCredentialInEndpointURL, redacted: endpointURL},
		"credential parameter":      {raw: "https://models.example.test/v1?api_KEY=hunter2", err: httpx.ErrCredentialInEndpointURL, redacted: "https://models.example.test/v1?api_KEY=REDACTED"},
		"escaped parameter name":    {raw: "https://models.example.test/v1?to%6ben=hunter2", err: httpx.ErrCredentialInEndpointURL, redacted: "https://models.example.test/v1?token=REDACTED"},
		"repeated parameter":        {raw: "https://models.example.test/v1?key=hunter2&key=hunter2", err: httpx.ErrCredentialInEndpointURL, redacted: "https://models.example.test/v1?key=REDACTED"},
		"query that does not parse": {raw: "https://models.example.test/v1?a=1;hunter2", err: httpx.ErrCredentialInEndpointURL, redacted: "https://models.example.test/v1?REDACTED"},
	} {
		t.Run(name, func(t *testing.T) {
			err := httpx.ValidateEndpointURL(test.raw)
			require.ErrorIs(t, err, test.err)
			if err != nil {
				require.NotContains(t, err.Error(), "hunter2")
			}
			require.Equal(t, test.redacted, httpx.RedactEndpointURL(test.raw))
			require.NotContains(t, httpx.RedactEndpointURL(test.raw), "hunter2")
		})
	}
}
