package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/duration"
)

const (
	tableAccept    = "application/json;as=Table;v=v1;g=meta.k8s.io,application/json"
	tablePageLimit = "500"
)

// TableColumn is one server-side printer column. Priority above zero marks
// a column kubectl shows only with -o wide.
type TableColumn struct {
	Name        string
	Type        string
	Format      string
	Description string
	Priority    int32
}

// TableRow is one listed object. It has no annotations field: the
// last-applied-configuration annotation embeds Secret data.
type TableRow struct {
	Name      string
	Namespace string
	Created   time.Time
	Labels    map[string]string
	// Owner is "Kind/name" of the controller ownerRef, or "".
	Owner string
	// Cells line up with ResourceTable.Columns. A nil cell is "".
	Cells []string
}

// ResourceTable is a server-printed list. The server's leading Name column
// is dropped, because Name is a field of every row.
type ResourceTable struct {
	Columns []TableColumn
	Rows    []TableRow
}

// ListTable lists gvr in namespace ("" means all) as the server prints it,
// so CRD additionalPrinterColumns arrive with no per-kind code.
//
// Secrets: the request asks for metadata only, and a row copies only name,
// namespace, creation time, labels, and the controller owner. Data, string
// data, and annotations never enter a row. Partial failure: pages are
// followed with continue tokens, and an error on any page returns the error
// with no rows, so a partial list never stands in for the whole. NotFound and
// NoMatch errors are returned unchanged for the "CRD is not installed"
// notice. An API that does not print tables falls back to ListGeneric with
// one Age column. It does not write.
func (s *Session) ListTable(ctx context.Context, gvr schema.GroupVersionResource, namespace string) (*ResourceTable, error) {
	cs, err := s.clientset()
	if err != nil {
		return nil, err
	}
	rc := cs.Discovery().RESTClient()
	if rc == nil {
		return nil, errors.New("table transport is unavailable")
	}
	path := tablePath(gvr, namespace)
	out := &ResourceTable{}
	cont := ""
	for first := true; first || cont != ""; first = false {
		req := rc.Get().AbsPath(path...).
			SetHeader("Accept", tableAccept).
			Param("includeObject", string(metav1.IncludeMetadata)).
			Param("limit", tablePageLimit)
		if cont != "" {
			req = req.Param("continue", cont)
		}
		raw, err := req.Do(ctx).Raw()
		if err != nil {
			return nil, err
		}
		page, isTable, err := decodeTable(raw)
		if err != nil {
			return nil, err
		}
		if !isTable {
			return s.tableFromGeneric(ctx, gvr, namespace)
		}
		if first {
			out.Columns = page.Columns
		}
		out.Rows = append(out.Rows, page.Rows...)
		cont = page.cont
	}
	return out, nil
}

func tablePath(gvr schema.GroupVersionResource, namespace string) []string {
	var path []string
	if gvr.Group == "" {
		path = []string{"api", gvr.Version}
	} else {
		path = []string{"apis", gvr.Group, gvr.Version}
	}
	if namespace != "" {
		path = append(path, "namespaces", namespace)
	}
	return append(path, gvr.Resource)
}

type tablePage struct {
	Columns []TableColumn
	Rows    []TableRow
	cont    string
}

// decodeTable maps one Table page. isTable is false when the server
// answered with a plain list instead.
func decodeTable(raw []byte) (*tablePage, bool, error) {
	var head metav1.TypeMeta
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, false, errors.New("table response could not be read")
	}
	if head.Kind != "Table" {
		return nil, false, nil
	}
	var table metav1.Table
	if err := json.Unmarshal(raw, &table); err != nil {
		return nil, false, errors.New("table response could not be read")
	}
	skip := len(table.ColumnDefinitions) > 0 && table.ColumnDefinitions[0].Name == "Name"
	page := &tablePage{cont: table.Continue}
	for i, col := range table.ColumnDefinitions {
		if skip && i == 0 {
			continue
		}
		page.Columns = append(page.Columns, TableColumn{
			Name:        col.Name,
			Type:        col.Type,
			Format:      col.Format,
			Description: col.Description,
			Priority:    col.Priority,
		})
	}
	page.Rows = make([]TableRow, 0, len(table.Rows))
	for i := range table.Rows {
		row, err := tableRow(&table.Rows[i], skip, len(page.Columns))
		if err != nil {
			return nil, false, err
		}
		page.Rows = append(page.Rows, row)
	}
	return page, true, nil
}

func tableRow(src *metav1.TableRow, skip bool, width int) (TableRow, error) {
	row := TableRow{Cells: make([]string, width)}
	cells := src.Cells
	if skip && len(cells) > 0 {
		if name, ok := cells[0].(string); ok {
			row.Name = name
		}
		cells = cells[1:]
	}
	for i := range min(width, len(cells)) {
		if cells[i] != nil {
			row.Cells[i] = fmt.Sprint(cells[i])
		}
	}
	if len(src.Object.Raw) == 0 {
		return row, nil
	}
	var meta metav1.PartialObjectMetadata
	if err := json.Unmarshal(src.Object.Raw, &meta); err != nil {
		return TableRow{}, errors.New("table row metadata could not be read")
	}
	row.Name = meta.Name
	row.Namespace = meta.Namespace
	row.Created = meta.CreationTimestamp.Time
	if len(meta.Labels) > 0 {
		row.Labels = make(map[string]string, len(meta.Labels))
		for k, v := range meta.Labels {
			row.Labels[k] = v
		}
	}
	if ref := metav1.GetControllerOfNoCopy(&meta); ref != nil {
		row.Owner = ref.Kind + "/" + ref.Name
	}
	return row, nil
}

func (s *Session) tableFromGeneric(ctx context.Context, gvr schema.GroupVersionResource, namespace string) (*ResourceTable, error) {
	rows, err := s.ListGeneric(ctx, gvr, namespace)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := &ResourceTable{Columns: []TableColumn{{Name: "Age", Type: "string"}}}
	out.Rows = make([]TableRow, 0, len(rows))
	for _, r := range rows {
		age := ""
		if !r.Created.IsZero() {
			age = duration.HumanDuration(r.Age(now))
		}
		out.Rows = append(out.Rows, TableRow{
			Name:      r.Name,
			Namespace: r.Namespace,
			Created:   r.Created,
			Cells:     []string{age},
		})
	}
	return out, nil
}
