package cluster

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const objectSecretValue = "hunter2-do-not-print"

func objectServer(t *testing.T) *Session {
	t.Helper()
	return apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/namespaces/ns/secrets/db":
			writeJSON(t, w, map[string]any{
				"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
				"metadata": map[string]any{
					"name": "db", "namespace": "ns",
					"annotations":   map[string]any{lastAppliedAnnotation: `{"data":{"password":"` + objectSecretValue + `"}}`, "team": "core"},
					"managedFields": []any{map[string]any{"manager": "kubectl"}},
				},
				"data": map[string]any{"password": "aHVudGVyMi1kby1ub3QtcHJpbnQ="},
			})
		default:
			writeNotFound(w, "unknown", r.URL.Path)
		}
	}))
}

func TestGetObjectRedactsSecret(t *testing.T) {
	s := objectServer(t)
	obj, err := s.GetObject(context.Background(), Identity{Kind: "Secret", Namespace: "ns", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	dump := fmt.Sprintf("%v", obj.Object)
	if strings.Contains(dump, objectSecretValue) || strings.Contains(dump, "aHVudGVy") {
		t.Fatalf("GetObject leaked secret material: %s", dump)
	}
	if _, ok := obj.Object["data"]; ok {
		t.Fatal("data was not removed")
	}
	if len(obj.GetManagedFields()) != 0 {
		t.Fatal("managedFields were not removed")
	}
	if obj.GetAnnotations()["team"] != "core" {
		t.Fatalf("unrelated annotations were dropped: %v", obj.GetAnnotations())
	}
}
