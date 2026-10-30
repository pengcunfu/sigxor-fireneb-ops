package docs

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOpenAPIDocumentParses(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(OpenAPI, &doc); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	if doc["openapi"] != "3.0.3" {
		t.Fatalf("openapi version = %v", doc["openapi"])
	}
	for _, name := range []string{"README.md", "API.md", "DEPLOY.md"} {
		data, err := FS.ReadFile(name)
		if err != nil {
			t.Fatalf("missing embedded doc %s: %v", name, err)
		}
		if len(data) == 0 {
			t.Fatalf("embedded doc %s is empty", name)
		}
	}
	paths, ok := doc["paths"].(map[string]any)
	if !ok || len(paths) == 0 {
		t.Fatalf("paths missing or empty")
	}
	for _, want := range []string{
		"/api/v1/backups", "/api/v1/backups/presign", "/api/v1/backups/complete",
		"/api/v1/heartbeat", "/api/health",
	} {
		if _, ok := paths[want]; !ok {
			t.Fatalf("missing path %s", want)
		}
	}
}
