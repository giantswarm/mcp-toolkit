package problem_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/httpx"
	"github.com/giantswarm/mcp-toolkit/problem"
)

func TestTypes(t *testing.T) {
	page, err := os.ReadFile("../docs/problems.md")
	require.NoError(t, err)
	documented := map[string]string{}
	for _, section := range regexp.MustCompile(`(?m)^## ([a-z_]+)\n\n(\d{3})\.`).FindAllStringSubmatch(string(page), -1) {
		documented[section[1]] = section[2]
	}

	types := map[string]struct {
		problemType problem.Type
		status      string
	}{
		"invalid_request":   {problem.InvalidRequest, "400"},
		"invalid_token":     {problem.InvalidToken, "401"},
		"forbidden":         {problem.Forbidden, "403"},
		"grant_required":    {problem.GrantRequired, "403"},
		"auth_required":     {problem.AuthRequired, "403"},
		"not_found":         {problem.NotFound, "404"},
		"conflict":          {problem.Conflict, "409"},
		"gitops_owned":      {problem.GitOpsOwned, "409"},
		"request_too_large": {problem.RequestTooLarge, "413"},
		"unsupported":       {problem.Unsupported, "501"},
		"backend_error":     {problem.BackendError, "502"},
		"unavailable":       {problem.Unavailable, "503"},
	}
	require.Len(t, documented, len(types))
	for code, want := range types {
		t.Run(code, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			httpx.WriteProblem(recorder, want.problemType.New("what failed"))

			var body map[string]any
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
			require.Equal(t, want.status, documented[code])
			require.Equal(t, want.status, strings.Fields(recorder.Result().Status)[0])
			require.Equal(t, map[string]any{
				"type":   "https://github.com/giantswarm/mcp-toolkit/blob/main/docs/problems.md#" + code,
				"title":  want.problemType.Title,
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
