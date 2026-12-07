package openapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/openapi"
)

const greetingsPath = "/v1/greetings"

type greetingInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" doc:"Who to greet."`
	}
}

type greetingOutput struct {
	Body struct {
		Message string `json:"message"`
	}
}

func newAPI(mux *http.ServeMux) huma.API {
	api := openapi.New(mux, "greeter", "v1")
	huma.Register(api, huma.Operation{OperationID: "greet", Method: http.MethodPost, Path: greetingsPath}, func(_ context.Context, input *greetingInput) (*greetingOutput, error) {
		if input.Body.Name == "nobody" {
			return nil, huma.Error409Conflict("nobody is already greeted")
		}
		output := &greetingOutput{}
		output.Body.Message = "hello " + input.Body.Name
		return output, nil
	})
	return api
}

func serve(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	return recorder
}

func TestResponsesAreTheDeclaredTypesOnly(t *testing.T) {
	mux := http.NewServeMux()
	newAPI(mux)
	response := serve(t, mux, http.MethodPost, greetingsPath, `{"name":"alice"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.JSONEq(t, `{"message":"hello alice"}`, response.Body.String())
	require.Empty(t, response.Header().Get("Link"))
}

func TestErrorsAreProblemDetails(t *testing.T) {
	mux := http.NewServeMux()
	newAPI(mux)
	for name, test := range map[string]struct {
		body   string
		status int
	}{
		"handler error":    {`{"name":"nobody"}`, http.StatusConflict},
		"schema violation": {`{"name":""}`, http.StatusUnprocessableEntity},
		"unknown member":   {`{"name":"alice","admin":true}`, http.StatusUnprocessableEntity},
		"malformed body":   {`{"name":`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			response := serve(t, mux, http.MethodPost, greetingsPath, test.body)
			require.Equal(t, test.status, response.Code, response.Body.String())
			require.Equal(t, "application/problem+json", response.Header().Get("Content-Type"))
			var problem struct {
				Status int    `json:"status"`
				Title  string `json:"title"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &problem))
			require.Equal(t, test.status, problem.Status)
			require.NotEmpty(t, problem.Title)
		})
	}
}

func TestNoDocumentationOrSchemaRoutes(t *testing.T) {
	mux := http.NewServeMux()
	newAPI(mux)
	for _, path := range []string{"/docs", "/openapi.json", "/openapi.yaml", "/openapi-3.0.json", "/schemas/GreetInputBody.json"} {
		require.Equal(t, http.StatusNotFound, serve(t, mux, http.MethodGet, path, "").Code, path)
	}
}

func TestDocumentDescribesTheOperations(t *testing.T) {
	document, err := openapi.Document(newAPI(http.NewServeMux()))
	require.NoError(t, err)
	text := string(document)
	require.Contains(t, text, "openapi: 3.1.0")
	require.Contains(t, text, "/v1/greetings:")
	require.Contains(t, text, "operationId: greet")
	require.Contains(t, text, "Who to greet.")
	require.Contains(t, text, "application/problem+json")
}

func TestErrorsNeverRepeatRequestValues(t *testing.T) {
	mux := http.NewServeMux()
	newAPI(mux)
	for name, body := range map[string]string{
		"unexpected member": `{"name":"alice","secret":"SENTINEL-VALUE"}`,
		"wrong type":        `{"name":"SENTINEL-VALUE","extra":{"nested":"SENTINEL-VALUE"}}`,
		"missing member":    `{"other":"SENTINEL-VALUE"}`,
	} {
		t.Run(name, func(t *testing.T) {
			response := serve(t, mux, http.MethodPost, greetingsPath, body)
			require.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
			require.NotContains(t, response.Body.String(), "SENTINEL-VALUE")
			require.Contains(t, response.Body.String(), `"location"`)
		})
	}
}
