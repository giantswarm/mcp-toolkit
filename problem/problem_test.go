package problem_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/httpx"
	"github.com/giantswarm/mcp-toolkit/problem"
)

func TestTypes(t *testing.T) {
	const docs = "https://github.com/giantswarm/mcp-toolkit/blob/main/docs/problems.md#"

	page, err := os.ReadFile("../docs/problems.md")
	require.NoError(t, err)
	type entry struct{ uri, status string }
	documented := map[string]entry{}
	for _, section := range regexp.MustCompile(`(?m)^## ([a-z_]+)\n\n(\d{3})\.`).FindAllStringSubmatch(string(page), -1) {
		documented[section[1]] = entry{docs + section[1], section[2]}
	}
	for _, row := range regexp.MustCompile("(?m)^\\| (\\d{3}) \\| `([a-z_]+)` \\|").FindAllStringSubmatch(string(page), -1) {
		documented[row[2]] = entry{"about:blank", row[1]}
	}

	types := map[string]problem.Type{
		"grant_required":    problem.GrantRequired,
		"auth_required":     problem.AuthRequired,
		"gitops_owned":      problem.GitOpsOwned,
		"already_exists":    problem.AlreadyExists,
		"invalid_request":   problem.InvalidRequest,
		"invalid_token":     problem.InvalidToken,
		"forbidden":         problem.Forbidden,
		"not_found":         problem.NotFound,
		"conflict":          problem.Conflict,
		"request_too_large": problem.RequestTooLarge,
		"unsupported":       problem.Unsupported,
		"backend_error":     problem.BackendError,
		"unavailable":       problem.Unavailable,
	}
	require.Len(t, documented, len(types))
	for code, problemType := range types {
		t.Run(code, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			httpx.WriteProblem(recorder, problemType.New("what failed"))

			var body map[string]any
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
			require.Equal(t, documented[code], entry{problemType.URI, strconv.Itoa(recorder.Code)})
			if problemType.URI == "about:blank" {
				require.Equal(t, http.StatusText(recorder.Code), problemType.Title)
			}
			require.Equal(t, map[string]any{
				"type":   problemType.URI,
				"title":  problemType.Title,
				"status": float64(recorder.Code),
				"detail": "what failed",
				"code":   code,
			}, body)
		})
	}
}

func TestOccurrencesDoNotShareExtensions(t *testing.T) {
	first := problem.GrantRequired.New("grant it")
	first.Extensions["apps"] = []string{"github"}
	require.Equal(t, http.StatusForbidden, first.Status)
	require.NotContains(t, problem.GrantRequired.New("grant it").Extensions, "apps")
}
