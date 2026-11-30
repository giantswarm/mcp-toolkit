// Package openapi builds a server's REST API with huma, so the OpenAPI 3.1
// document, request validation and RFC 9457 problem details all come from the
// Go input and output types of each operation.
//
//	mux := http.NewServeMux()
//	api := openapi.New(mux, "model-manager", "v1")
//	huma.Register(api, huma.Operation{OperationID: "listModels", Method: http.MethodGet, Path: "/v1/models"}, listModels)
//
// The API serves no documentation UI, schema routes or document route, and
// adds nothing to response bodies: the document is generated into the
// repository with package openapitest, and a server that publishes it serves
// those bytes itself. Errors are huma's RFC 9457 problem details, the same
// format as httpx.WriteProblem writes for routes outside the API.
//
// Routes that are not huma operations stay on the same mux and are not in the
// document.
package openapi
