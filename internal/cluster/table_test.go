package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func tableObject(t *testing.T, meta metav1.ObjectMeta) runtime.RawExtension {
	t.Helper()
	raw, err := json.Marshal(metav1.PartialObjectMetadata{
		TypeMeta:   metav1.TypeMeta{Kind: "PartialObjectMetadata", APIVersion: "meta.k8s.io/v1"},
		ObjectMeta: meta,
	})
	if err != nil {
		t.Fatal(err)
	}
	return runtime.RawExtension{Raw: raw}
}

func testTable(cont string, cols []string, rows ...metav1.TableRow) metav1.Table {
	defs := make([]metav1.TableColumnDefinition, len(cols))
	for i, c := range cols {
		defs[i] = metav1.TableColumnDefinition{Name: c, Type: "string"}
	}
	if len(defs) > 2 {
		defs[2].Priority = 1
	}
	return metav1.Table{
		TypeMeta:          metav1.TypeMeta{Kind: "Table", APIVersion: "meta.k8s.io/v1"},
		ListMeta:          metav1.ListMeta{Continue: cont},
		ColumnDefinitions: defs,
		Rows:              rows,
	}
}

func TestListTableMapsColumnsAndRows(t *testing.T) {
	var accept, include string
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/apps/v1/namespaces/web/deployments" {
			t.Errorf("path = %s", r.URL.Path)
		}
		accept = r.Header.Get("Accept")
		include = r.URL.Query().Get("includeObject")
		isController := true
		writeJSON(t, w, testTable("", []string{"Name", "Ready", "Images"}, metav1.TableRow{
			Cells: []any{"api", "1/1", nil},
			Object: tableObject(t, metav1.ObjectMeta{
				Name: "api", Namespace: "web", Labels: map[string]string{"app": "api"},
				OwnerReferences: []metav1.OwnerReference{{Kind: "Release", Name: "r1", Controller: &isController}},
			}),
		}))
	}))
	gvr := schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	table, err := s.ListTable(context.Background(), gvr, "web")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(accept, "as=Table") || include != "Metadata" {
		t.Fatalf("accept=%q includeObject=%q", accept, include)
	}
	if len(table.Columns) != 2 || table.Columns[0].Name != "Ready" || table.Columns[1].Priority != 1 {
		t.Fatalf("columns = %+v", table.Columns)
	}
	if len(table.Rows) != 1 {
		t.Fatalf("rows = %+v", table.Rows)
	}
	row := table.Rows[0]
	if row.Name != "api" || row.Namespace != "web" || row.Owner != "Release/r1" || row.Labels["app"] != "api" {
		t.Fatalf("row = %+v", row)
	}
	if len(row.Cells) != 2 || row.Cells[0] != "1/1" || row.Cells[1] != "" {
		t.Fatalf("cells = %q", row.Cells)
	}
}

func TestListTableFollowsContinue(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Query().Get("continue"))
		mu.Unlock()
		if r.URL.Query().Get("limit") != "500" {
			t.Errorf("limit = %q", r.URL.Query().Get("limit"))
		}
		switch r.URL.Query().Get("continue") {
		case "":
			writeJSON(t, w, testTable("next", []string{"Name", "Age"}, metav1.TableRow{Cells: []any{"a", "1m"}, Object: tableObject(t, metav1.ObjectMeta{Name: "a"})}))
		case "next":
			writeJSON(t, w, testTable("", []string{"Name", "Age"}, metav1.TableRow{Cells: []any{"b", "2m"}, Object: tableObject(t, metav1.ObjectMeta{Name: "b"})}))
		default:
			t.Errorf("continue = %q", r.URL.Query().Get("continue"))
		}
	}))
	table, err := s.ListTable(context.Background(), schema.GroupVersionResource{Version: "v1", Resource: "nodes"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Rows) != 2 || table.Rows[0].Name != "a" || table.Rows[1].Name != "b" {
		t.Fatalf("rows = %+v", table.Rows)
	}
	if len(seen) != 2 || seen[1] != "next" {
		t.Fatalf("continue tokens = %q", seen)
	}
}

func TestListTablePaths(t *testing.T) {
	cases := []struct {
		gvr  schema.GroupVersionResource
		ns   string
		want string
	}{
		{schema.GroupVersionResource{Version: "v1", Resource: "pods"}, "", "/api/v1/pods"},
		{schema.GroupVersionResource{Version: "v1", Resource: "pods"}, "web", "/api/v1/namespaces/web/pods"},
		{schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}, "", "/apis/apiextensions.k8s.io/v1/customresourcedefinitions"},
	}
	for _, c := range cases {
		if got := "/" + strings.Join(tablePath(c.gvr, c.ns), "/"); got != c.want {
			t.Errorf("tablePath(%v, %q) = %s, want %s", c.gvr, c.ns, got, c.want)
		}
	}
}

func TestListTableSecretValuesNeverReachRows(t *testing.T) {
	const value = "c3VwZXItc2VjcmV0"
	lastApplied := fmt.Sprintf(`{"apiVersion":"v1","kind":"Secret","data":{"password":%q}}`, value)
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A misbehaving server that sends the full object must not leak either.
		raw, _ := json.Marshal(map[string]any{
			"apiVersion": "v1", "kind": "Secret",
			"metadata": map[string]any{
				"name": "db", "namespace": "ns",
				"annotations": map[string]any{lastAppliedAnnotation: lastApplied},
			},
			"data": map[string]any{"password": value},
		})
		writeJSON(t, w, testTable("", []string{"Name", "Type", "Data"}, metav1.TableRow{
			Cells:  []any{"db", "Opaque", 1},
			Object: runtime.RawExtension{Raw: raw},
		}))
	}))
	table, err := s.ListTable(context.Background(), schema.GroupVersionResource{Version: "v1", Resource: "secrets"}, "ns")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Rows) != 1 || table.Rows[0].Name != "db" || table.Rows[0].Cells[1] != "1" {
		t.Fatalf("rows = %+v", table.Rows)
	}
	encoded, _ := json.Marshal(table)
	dump := fmt.Sprintf("%#v %s", table, encoded)
	if strings.Contains(dump, value) || strings.Contains(dump, "last-applied") {
		t.Fatalf("secret material leaked into the table: %s", dump)
	}
}

func TestListTableNotFoundPropagates(t *testing.T) {
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeNotFound(w, "widgets", "")
	}))
	_, err := s.ListTable(context.Background(), schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}, "")
	if !apierrors.IsNotFound(err) {
		t.Fatalf("err = %v, want NotFound", err)
	}
}

func TestListTableFallsBackWhenServerSendsAList(t *testing.T) {
	s := apiServerSession(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, map[string]any{
			"apiVersion": "v1", "kind": "ConfigMapList", "metadata": map[string]any{},
			"items": []any{map[string]any{
				"apiVersion": "v1", "kind": "ConfigMap",
				"metadata": map[string]any{"name": "cfg", "namespace": "ns", "creationTimestamp": "2026-01-01T00:00:00Z"},
			}},
		})
	}))
	table, err := s.ListTable(context.Background(), schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}, "ns")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Columns) != 1 || table.Columns[0].Name != "Age" || len(table.Rows) != 1 || table.Rows[0].Name != "cfg" || table.Rows[0].Cells[0] == "" {
		t.Fatalf("table = %+v", table)
	}
}
