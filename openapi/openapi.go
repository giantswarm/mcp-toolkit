package openapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// Config is huma's default configuration for an API named title at version,
// without the documentation UI, the document and schema routes, and the
// response transformer that adds `$schema` members and Link headers. Errors
// never repeat the values of the request that caused them.
func Config(title, version string) huma.Config {
	config := huma.DefaultConfig(title, version)
	config.DocsPath = ""
	config.OpenAPIPath = ""
	config.SchemasPath = ""
	config.CreateHooks = nil
	config.Transformers = append(config.Transformers, withoutValues)
	return config
}

// withoutValues drops the request values huma copies into validation errors: for a missing or
// unexpected property it is the whole request object, which can carry secrets and personal data
// the caller sent. The location and message still say what is wrong.
func withoutValues(_ huma.Context, _ string, body any) (any, error) {
	if problem, ok := body.(*huma.ErrorModel); ok {
		for _, detail := range problem.Errors {
			if detail != nil {
				detail.Value = nil
			}
		}
	}
	return body, nil
}

// New registers an API configured by [Config] on mux.
func New(mux *http.ServeMux, title, version string) huma.API {
	return humago.New(mux, Config(title, version))
}

// Document renders the API's OpenAPI 3.1 document as YAML.
func Document(api huma.API) ([]byte, error) {
	return api.OpenAPI().YAML()
}
