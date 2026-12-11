package api

import (
	_ "embed"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

//go:embed openapi.yaml
var rawSpec []byte // copy of contract/openapi.yaml as text (generate.sh puts it here and CI compares it); not the generator's base64 blob, which the guardian's scanners read as noise

var spec = sync.OnceValues(func() (*openapi3.T, error) {
	return openapi3.NewLoader().LoadFromData(rawSpec)
})

// GetSpec: the contract the server is built from, parsed once. Callers must not modify it.
func GetSpec() (*openapi3.T, error) { return spec() }
