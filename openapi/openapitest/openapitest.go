// Package openapitest keeps a server's committed OpenAPI document current in
// its tests: the document [openapi.Document] renders, compared with the file,
// and written to it when the update switch is set.
//
//	func TestOpenAPIDocumentIsCurrent(t *testing.T) {
//		openapitest.AssertDocument(t, newAPI(), "../../api/openapi.yaml")
//	}
//
// Run the test with OPENAPI_UPDATE=1 to write the document.
package openapitest

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/giantswarm/mcp-toolkit/openapi"
)

// UpdateEnv is the environment variable that makes the assertion write the
// document instead of only comparing it.
const UpdateEnv = "OPENAPI_UPDATE"

// AssertDocument fails t unless the file at path holds the document
// [openapi.Document] renders for api. With [UpdateEnv] set it writes the
// document first.
func AssertDocument(t testing.TB, api huma.API, path string) {
	t.Helper()
	want, err := openapi.Document(api)
	if err != nil {
		t.Fatalf("render %s: %v", path, err)
		return
	}
	if os.Getenv(UpdateEnv) != "" {
		if err := os.WriteFile(path, want, 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
			return
		}
	}
	got, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s does not exist; run the test with %s=1 to write it", path, UpdateEnv)
		return
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
		return
	}
	if string(got) != string(want) {
		t.Errorf("%s is out of date; run the test with %s=1 to rewrite it", path, UpdateEnv)
	}
}
