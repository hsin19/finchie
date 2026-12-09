package api

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestJSONIsTheContractWithItsKeysInOrder(t *testing.T) {
	asJSON, err := JSON()
	if err != nil {
		t.Fatal(err)
	}

	var spec struct {
		OpenAPI string                     `json:"openapi"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(asJSON, &spec); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if spec.OpenAPI == "" || spec.Paths["/api/openapi.json"] == nil {
		t.Fatalf("openapi = %q, %d paths, /api/openapi.json missing or not", spec.OpenAPI, len(spec.Paths))
	}
	// The top level as openapi.yaml writes it, not sorted. JSON is YAML, which keeps the order.
	if got, want := topKeys(t, asJSON), topKeys(t, document); !slices.Equal(got, want) {
		t.Fatalf("top-level keys = %v, want %v", got, want)
	}
}

func TestJSONKeepsScalarsAsWritten(t *testing.T) {
	var root yaml.Node
	source := []byte(`
responses:
  200: { description: ok }
example: 2026-01-31
limit: 500
exact: true
amount: "-6552.97"
none: ~
`)
	if err := yaml.Unmarshal(source, &root); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := writeJSON(&out, &root); err != nil {
		t.Fatal(err)
	}
	want := `{"responses":{"200":{"description":"ok"}},"example":"2026-01-31","limit":500,"exact":true,"amount":"-6552.97","none":null}`
	if out.String() != want {
		t.Fatalf("got  %s\nwant %s", out.String(), want)
	}
}

func topKeys(t *testing.T, document []byte) []string {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal(document, &root); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for i := 0; i < len(root.Content[0].Content); i += 2 {
		keys = append(keys, root.Content[0].Content[i].Value)
	}
	return keys
}
