package openapitest_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/openapi"
	"github.com/giantswarm/mcp-toolkit/openapi/openapitest"
)

// recorder is a testing.TB that records failures instead of failing.
type recorder struct {
	testing.TB
	errors, fatals []string
}

func (r *recorder) Helper() {}

func (r *recorder) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.fatals = append(r.fatals, fmt.Sprintf(format, args...))
}

type pingOutput struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

func newAPI(path string) huma.API {
	api := openapi.New(http.NewServeMux(), "pinger", "v1")
	huma.Register(api, huma.Operation{OperationID: "ping", Method: http.MethodGet, Path: path}, func(context.Context, *struct{}) (*pingOutput, error) {
		return &pingOutput{}, nil
	})
	return api
}

func TestAssertDocument_WritesThenPasses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openapi.yaml")
	t.Setenv(openapitest.UpdateEnv, "1")
	openapitest.AssertDocument(t, newAPI("/v1/ping"), path)
	want, err := openapi.Document(newAPI("/v1/ping"))
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

func TestAssertDocument_FailsWhenStale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openapi.yaml")
	document, err := openapi.Document(newAPI("/v1/ping"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, document, 0o600))
	stale := &recorder{TB: t}
	openapitest.AssertDocument(stale, newAPI("/v1/health"), path)
	require.Len(t, stale.errors, 1)
	require.Contains(t, stale.errors[0], openapitest.UpdateEnv)
}

func TestAssertDocument_FailsWhenMissing(t *testing.T) {
	missing := &recorder{TB: t}
	openapitest.AssertDocument(missing, newAPI("/v1/ping"), filepath.Join(t.TempDir(), "openapi.yaml"))
	require.Len(t, missing.fatals, 1)
	require.Contains(t, missing.fatals[0], "does not exist")
}
