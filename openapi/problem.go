package openapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// ProblemType defines a problem's stable identity, summary and HTTP status.
// URI should be an absolute URI resolving to documentation for this type.
// Code is a convenience extension; URI is the primary identifier.
type ProblemType struct {
	URI    string
	Title  string
	Status int
	Code   string
}

// Problem is an RFC 9457 problem with a stable code. Embed it in a server's
// error type to add typed extension members to responses and OpenAPI schemas.
type Problem struct {
	huma.ErrorModel
	Code string `json:"code" doc:"Stable application error code; type is the primary problem identifier."`
}

// New constructs an occurrence of this problem type. Detail and error
// messages must be safe to disclose. Validation details are copied without
// their request values, leaving the original errors untouched.
func (problemType ProblemType) New(detail string, errs ...error) *Problem {
	return &Problem{
		ErrorModel: huma.ErrorModel{
			Type:   problemType.URI,
			Title:  problemType.Title,
			Status: problemType.Status,
			Detail: detail,
			Errors: errorDetails(errs),
		},
		Code: problemType.Code,
	}
}

// ProblemDetails returns the shared problem fields, including when Problem
// is embedded in a server's error type.
func (problem *Problem) ProblemDetails() *Problem { return problem }

// ProblemResponse is a problem, optionally with typed extension members.
// Embedding [Problem] supplies the required methods.
type ProblemResponse interface {
	huma.StatusError
	huma.ContentTypeFilter
	ProblemDetails() *Problem
}

// SetErrorFactory replaces huma.NewError and huma.NewErrorWithContext for
// the whole process. Call it once at startup, before registering operations
// or serving requests. All APIs in the process must use the same error type.
//
// Classify receives huma's error with request values removed. It must return
// a non-nil problem of the same concrete type for every call, including
// status zero, which huma uses to discover the OpenAPI error schema. Calls
// without a request use context.Background. Classify must be safe to call
// concurrently and must supply public-safe messages for application errors.
func SetErrorFactory[P ProblemResponse](classify func(context.Context, *huma.ErrorModel) P) {
	newError := func(ctx context.Context, status int, message string, errs ...error) huma.StatusError {
		refused := &huma.ErrorModel{Status: status, Title: http.StatusText(status), Detail: message, Errors: errorDetails(errs)}
		problem := classify(ctx, refused)
		details := problem.ProblemDetails()
		details.Errors = withoutDetailValues(details.Errors)
		return problem
	}
	huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
		return newError(context.Background(), status, message, errs...)
	}
	huma.NewErrorWithContext = func(ctx huma.Context, status int, message string, errs ...error) huma.StatusError {
		if ctx == nil {
			return newError(context.Background(), status, message, errs...)
		}
		return newError(ctx.Context(), status, message, errs...)
	}
}

func errorDetails(errs []error) []*huma.ErrorDetail {
	var details []*huma.ErrorDetail
	for _, err := range errs {
		if err == nil {
			continue
		}
		if located, ok := errors.AsType[interface {
			error
			huma.ErrorDetailer
		}](err); ok {
			detail := located.ErrorDetail()
			if detail != nil {
				details = append(details, &huma.ErrorDetail{Message: detail.Message, Location: detail.Location})
			}
			continue
		}
		details = append(details, &huma.ErrorDetail{Message: err.Error()})
	}
	return details
}

func withoutDetailValues(details []*huma.ErrorDetail) []*huma.ErrorDetail {
	if details == nil {
		return nil
	}
	sanitized := make([]*huma.ErrorDetail, len(details))
	for i, detail := range details {
		if detail != nil {
			sanitized[i] = &huma.ErrorDetail{Message: detail.Message, Location: detail.Location}
		}
	}
	return sanitized
}
