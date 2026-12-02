package cluster

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const describeSecretValue = "hunter2-do-not-print"

func describeServer(t *testing.T) *Session {
	t.Helper()
	return apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/namespaces/ns/configmaps/demo":
			writeJSON(t, w, map[string]any{
				"apiVersion": "v1", "kind": "ConfigMap",
				"metadata": map[string]any{"name": "demo", "namespace": "ns"},
				"data":     map[string]any{"greeting": "hello"},
			})
		case "/api/v1/namespaces/ns/secrets/db":
			writeJSON(t, w, map[string]any{
				"apiVersion": "v1", "kind": "Secret", "type": "Opaque",
				"metadata": map[string]any{
					"name": "db", "namespace": "ns",
					"annotations":   map[string]any{lastAppliedAnnotation: `{"data":{"password":"` + describeSecretValue + `"}}`, "team": "core"},
					"managedFields": []any{map[string]any{"manager": "kubectl"}},
				},
				"data": map[string]any{"password": "aHVudGVyMi1kby1ub3QtcHJpbnQ="},
			})
		case "/api/v1/namespaces/ns/events":
			writeJSON(t, w, map[string]any{"apiVersion": "v1", "kind": "EventList", "metadata": map[string]any{}, "items": []any{}})
		default:
			writeNotFound(w, "unknown", r.URL.Path)
		}
	}))
}

func TestDescribeConfigMap(t *testing.T) {
	s := describeServer(t)
	out, err := s.Describe(context.Background(), Identity{Kind: "ConfigMap", Namespace: "ns", Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Name:") || !strings.Contains(out, "demo") || !strings.Contains(out, "greeting") {
		t.Fatalf("describe output:\n%s", out)
	}
}

func TestDescribeSecretPrintsSizesOnly(t *testing.T) {
	s := describeServer(t)
	out, err := s.Describe(context.Background(), Identity{Kind: "Secret", Namespace: "ns", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "bytes") {
		t.Fatalf("describe output has no size:\n%s", out)
	}
	if strings.Contains(out, describeSecretValue) || strings.Contains(out, "aHVudGVy") {
		t.Fatalf("describe printed the secret value:\n%s", out)
	}
}

func TestDescribeReturnsWhenContextEnds(t *testing.T) {
	release := make(chan struct{})
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		writeNotFound(w, "configmaps", "demo")
	}))
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := s.Describe(ctx, Identity{Kind: "ConfigMap", Namespace: "ns", Name: "demo"})
	if err != context.DeadlineExceeded || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %v, want DeadlineExceeded promptly", err, time.Since(start))
	}
}

func TestGetObjectRedactsSecret(t *testing.T) {
	s := describeServer(t)
	obj, err := s.GetObject(context.Background(), Identity{Kind: "Secret", Namespace: "ns", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	dump := fmt.Sprintf("%v", obj.Object)
	if strings.Contains(dump, describeSecretValue) || strings.Contains(dump, "aHVudGVy") {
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

func TestDescribeRequiresContext(t *testing.T) {
	s := NewSession()
	if _, err := s.Describe(context.Background(), Identity{Kind: "ConfigMap", Namespace: "ns", Name: "demo"}); err != ErrNoContext {
		t.Fatalf("err = %v, want ErrNoContext", err)
	}
}
