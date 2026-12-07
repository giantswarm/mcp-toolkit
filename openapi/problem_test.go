package openapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/openapi"
)

const (
	problemURI         = "https://example.com/problems/"
	conflictCode       = "conflict"
	invalidRequestCode = "invalid_request"
	refusedValue       = "SENTINEL-VALUE"
	refusedLocation    = "body.secret"
	refusedMessage     = "unexpected property"
	conflictDetail     = "Already exists."
	unavailableCode    = "unavailable"
	boundedPath        = "/bounded"
	grantPath          = "/grant"
)

var conflictType = openapi.ProblemType{
	URI: problemURI + conflictCode, Title: "Resource conflict", Status: http.StatusConflict, Code: conflictCode,
}

type serviceProblem struct {
	openapi.Problem
	Apps         []string `json:"apps,omitempty"`
	PullRequests []string `json:"pullRequests,omitempty"`
}

func preserveErrorFactory(t *testing.T) {
	t.Helper()
	newError, newErrorWithContext := huma.NewError, huma.NewErrorWithContext
	t.Cleanup(func() {
		huma.NewError, huma.NewErrorWithContext = newError, newErrorWithContext
	})
}

func classifyProblem(_ context.Context, refused *huma.ErrorModel) *serviceProblem {
	problemType := openapi.ProblemType{
		URI: problemURI + invalidRequestCode, Title: "Invalid request", Status: refused.Status, Code: invalidRequestCode,
	}
	if refused.Status == http.StatusConflict {
		problemType = conflictType
	}
	if refused.Status >= http.StatusInternalServerError {
		problemType = openapi.ProblemType{
			URI: problemURI + unavailableCode, Title: "Service unavailable", Status: http.StatusServiceUnavailable, Code: unavailableCode,
		}
		return &serviceProblem{Problem: *problemType.New("Please retry later.")}
	}
	problem := problemType.New(refused.Detail)
	problem.Errors = refused.Errors
	return &serviceProblem{Problem: *problem}
}

func TestProblemTypeNewCopiesDetailsWithoutValues(t *testing.T) {
	original := &huma.ErrorDetail{Message: refusedMessage, Location: refusedLocation, Value: refusedValue}
	problem := conflictType.New(conflictDetail, original, fmt.Errorf("wrapped: %w", original), errors.New("plain error"), nil, (*huma.ErrorDetail)(nil))

	require.Equal(t, conflictType.URI, problem.Type)
	require.Equal(t, conflictType.Title, problem.Title)
	require.Equal(t, conflictType.Code, problem.Code)
	require.Equal(t, http.StatusConflict, problem.GetStatus())
	require.Equal(t, conflictDetail, problem.Error())
	require.Same(t, problem, problem.ProblemDetails())
	require.Equal(t, "application/problem+json", problem.ContentType("application/json"))
	require.Equal(t, "application/problem+cbor", problem.ContentType("application/cbor"))
	require.Equal(t, []*huma.ErrorDetail{
		{Message: original.Message, Location: original.Location},
		{Message: original.Message, Location: original.Location},
		{Message: "plain error"},
	}, problem.Errors)
	require.Equal(t, refusedValue, original.Value)
	encoded, err := json.Marshal(problem)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), refusedValue)
	require.NotContains(t, string(encoded), `"value"`)

	problem.Errors[0].Message = "changed"
	require.Equal(t, refusedMessage, original.Message)
}

func TestErrorFactoryStripsValuesBeforeAndAfterClassification(t *testing.T) {
	preserveErrorFactory(t)
	original := &huma.ErrorDetail{Message: refusedMessage, Location: refusedLocation, Value: refusedValue}
	openapi.SetErrorFactory(func(ctx context.Context, refused *huma.ErrorModel) *serviceProblem {
		require.NotNil(t, ctx)
		require.Equal(t, http.StatusConflict, refused.Status)
		require.Equal(t, http.StatusText(http.StatusConflict), refused.Title)
		require.Equal(t, conflictDetail, refused.Detail)
		require.Nil(t, refused.Errors[0].Value)
		require.NotContains(t, refused.Errors[0].Error(), refusedValue)
		problem := classifyProblem(ctx, refused)
		problem.Errors = append(problem.Errors, nil, original)
		return problem
	})
	for name, construct := range map[string]func() huma.StatusError{
		"without context": func() huma.StatusError {
			return huma.NewError(http.StatusConflict, conflictDetail, original)
		},
		"nil context": func() huma.StatusError {
			return huma.NewErrorWithContext(nil, http.StatusConflict, conflictDetail, original)
		},
	} {
		t.Run(name, func(t *testing.T) {
			problem, ok := construct().(*serviceProblem)
			require.True(t, ok)
			require.Equal(t, conflictType.URI, problem.Type)
			for _, detail := range problem.Errors {
				if detail != nil {
					require.Nil(t, detail.Value)
				}
			}
			require.Equal(t, refusedValue, original.Value)
		})
	}
}

func TestProblemFactoryResponsesAndDocument(t *testing.T) {
	preserveErrorFactory(t)
	type contextKey struct{}
	openapi.SetErrorFactory(func(ctx context.Context, refused *huma.ErrorModel) *serviceProblem {
		if refused.Status != 0 && refused.Status != http.StatusConflict {
			require.Equal(t, "caller", ctx.Value(contextKey{}))
		}
		for _, detail := range refused.Errors {
			require.Nil(t, detail.Value)
		}
		return classifyProblem(ctx, refused)
	})
	mux := http.NewServeMux()
	api := newAPI(mux)
	huma.Register(api, huma.Operation{OperationID: "bounded", Method: http.MethodPost, Path: boundedPath, MaxBodyBytes: 64}, func(context.Context, *greetingInput) (*greetingOutput, error) {
		return nil, errors.New("SENTINEL-INTERNAL-ERROR")
	})
	huma.Register(api, huma.Operation{OperationID: "grant", Method: http.MethodGet, Path: grantPath, Errors: []int{http.StatusConflict}}, func(context.Context, *struct{}) (*greetingOutput, error) {
		problem := &serviceProblem{
			Problem: *conflictType.New(conflictDetail), Apps: []string{"provider"}, PullRequests: []string{"https://example.com/pulls/1"},
		}
		problem.Errors = []*huma.ErrorDetail{nil, {Location: refusedLocation, Message: refusedMessage, Value: refusedValue}}
		return nil, huma.ErrorWithHeaders(problem, http.Header{"Retry-After": {"60"}})
	})
	huma.Register(api, huma.Operation{OperationID: "query", Method: http.MethodGet, Path: "/query"}, func(context.Context, *struct {
		Limit int `query:"limit" minimum:"1"`
	}) (*greetingOutput, error) {
		return nil, nil
	})

	for name, test := range map[string]struct {
		method string
		path   string
		body   string
		status int
		code   string
	}{
		"handler":        {http.MethodPost, greetingsPath, `{"name":"nobody"}`, http.StatusConflict, conflictCode},
		"unknown member": {http.MethodPost, greetingsPath, `{"name":"alice","secret":"SENTINEL-VALUE"}`, http.StatusUnprocessableEntity, invalidRequestCode},
		"missing member": {http.MethodPost, greetingsPath, `{"secret":"SENTINEL-VALUE"}`, http.StatusUnprocessableEntity, invalidRequestCode},
		"wrong type":     {http.MethodPost, greetingsPath, `{"name":["SENTINEL-VALUE"]}`, http.StatusUnprocessableEntity, invalidRequestCode},
		"malformed JSON": {http.MethodPost, greetingsPath, `{"name":`, http.StatusBadRequest, invalidRequestCode},
		"body limit":     {http.MethodPost, boundedPath, `{"name":"` + strings.Repeat("x", 100) + `"}`, http.StatusRequestEntityTooLarge, invalidRequestCode},
		"internal error": {http.MethodPost, boundedPath, `{"name":"alice"}`, http.StatusServiceUnavailable, unavailableCode},
		"typed fields":   {http.MethodGet, grantPath, "", http.StatusConflict, conflictCode},
		"query":          {http.MethodGet, "/query?limit=0", "", http.StatusUnprocessableEntity, invalidRequestCode},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.WithValue(t.Context(), contextKey{}, "caller")
			request := httptest.NewRequestWithContext(ctx, test.method, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)
			require.Equal(t, test.status, response.Code, response.Body.String())
			require.Equal(t, "application/problem+json", response.Header().Get("Content-Type"))
			require.NotContains(t, response.Body.String(), "SENTINEL")
			require.NotContains(t, response.Body.String(), `"value"`)
			var problem serviceProblem
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &problem))
			require.Equal(t, response.Code, problem.Status)
			require.Equal(t, test.code, problem.Code)
			require.Equal(t, problemURI+test.code, problem.Type)
			require.NotEmpty(t, problem.Title)
			if name == "typed fields" {
				require.Equal(t, []string{"provider"}, problem.Apps)
				require.Equal(t, []string{"https://example.com/pulls/1"}, problem.PullRequests)
				require.Equal(t, "60", response.Header().Get("Retry-After"))
				require.Equal(t, refusedLocation, problem.Errors[1].Location)
			}
			if test.status == http.StatusUnprocessableEntity {
				require.NotEmpty(t, problem.Errors)
				require.NotEmpty(t, problem.Errors[0].Location)
				require.NotEmpty(t, problem.Errors[0].Message)
			}
		})
	}

	schemas := api.OpenAPI().Components.Schemas.Map()
	problemSchema := schemas["ServiceProblem"]
	require.NotNil(t, problemSchema)
	for _, field := range []string{"type", "title", "status", "detail", "instance", "errors", "code", "apps", "pullRequests"} {
		require.Contains(t, problemSchema.Properties, field)
	}
	for _, response := range []*huma.Response{
		api.OpenAPI().Paths[greetingsPath].Post.Responses["default"],
		api.OpenAPI().Paths[grantPath].Get.Responses["409"],
	} {
		require.NotNil(t, response)
		content := response.Content["application/problem+json"]
		require.NotNil(t, content)
		require.Equal(t, "#/components/schemas/ServiceProblem", content.Schema.Ref)
	}
}

func TestErrorFactoryPreservesRequestContext(t *testing.T) {
	preserveErrorFactory(t)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	ctx := humago.NewContext(&huma.Operation{}, request, httptest.NewRecorder())
	openapi.SetErrorFactory(func(received context.Context, refused *huma.ErrorModel) *openapi.Problem {
		require.Equal(t, request.Context(), received)
		return conflictType.New(refused.Detail)
	})
	problem := huma.NewErrorWithContext(ctx, http.StatusConflict, conflictDetail)
	require.Equal(t, http.StatusConflict, problem.GetStatus())
}
