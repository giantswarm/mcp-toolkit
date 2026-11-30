package openapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// Config is huma's default configuration for an API named title at version,
// without the documentation UI, the document and schema routes, and the
// response transformer that adds `$schema` members and Link headers.
func Config(title, version string) huma.Config {
	config := huma.DefaultConfig(title, version)
	config.DocsPath = ""
	config.OpenAPIPath = ""
	config.SchemasPath = ""
	config.CreateHooks = nil
	return config
}

// New registers an API configured by [Config] on mux.
func New(mux *http.ServeMux, title, version string) huma.API {
	return humago.New(mux, Config(title, version))
}

// Document renders the API's OpenAPI 3.1 document as YAML.
func Document(api huma.API) ([]byte, error) {
	return api.OpenAPI().YAML()
}
