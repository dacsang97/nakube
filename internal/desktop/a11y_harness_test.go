package desktop

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/egoist/mygo/ui"
)

// mygo v0.7.4's Tester builds the tree assistive technology reads (its
// platform.AccessTree, the one VoiceOver, Orca and Narrator get) but has
// no API for it, and the platform package is internal to mygo. This
// harness reads it by reflection, as mygo's own tests read tt.h.access
// after rt.accessibilityOn: it turns the description on, reads the last
// frame's nodes, and presses a node as engine.accessAction does for
// AccessPress on a clickable element (s.clicks++, then a frame). A field
// renamed in a later mygo fails here by name.

type axNode struct {
	ID                        uint64
	Parent                    int
	Role                      ui.Role
	Label, Value, Description string
	States, Actions           uint64
}

// The platform's bits, as of mygo v0.7.4 (internal/platform/access.go).
const (
	axFocusable = 1 << 0 // AccessFocusable
	axChecked   = 1 << 2 // AccessChecked
	axExpanded  = 1 << 5 // AccessExpanded
	axPress     = 1 << 0 // ActionPress
)

type axTree struct {
	Nodes []axNode
	Focus uint64
}

func axField(t *testing.T, v reflect.Value, name string) reflect.Value {
	t.Helper()
	f := v.FieldByName(name)
	if !f.IsValid() {
		t.Fatalf("mygo's %s has no field %q: update the accessibility harness", v.Type(), name)
	}
	return f
}

func axWritable(f reflect.Value) reflect.Value {
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
}

func axEngine(t *testing.T, tt *ui.Tester) reflect.Value {
	t.Helper()
	return axField(t, reflect.ValueOf(tt).Elem(), "rt").Elem()
}

// readAX builds a frame with assistive technology reading the window and
// returns what it reads.
func readAX(t *testing.T, tt *ui.Tester) axTree {
	t.Helper()
	axWritable(axField(t, axEngine(t, tt), "access")).SetBool(true)
	tt.Frame()
	h := axField(t, reflect.ValueOf(tt).Elem(), "h").Elem()
	p := axField(t, h, "access")
	if p.IsNil() {
		t.Fatal("no accessibility tree after a frame")
	}
	tree := p.Elem()
	nodes := axField(t, tree, "Nodes")
	out := axTree{Focus: axField(t, tree, "Focus").Uint()}
	for i := range nodes.Len() {
		n := nodes.Index(i)
		out.Nodes = append(out.Nodes, axNode{
			ID:          axField(t, n, "ID").Uint(),
			Parent:      int(axField(t, n, "Parent").Int()),
			Role:        ui.Role(axField(t, n, "Role").Uint()) + ui.RoleGroup,
			Label:       axField(t, n, "Label").String(),
			Value:       axField(t, n, "Value").String(),
			Description: axField(t, n, "Description").String(),
			States:      axField(t, n, "States").Uint(),
			Actions:     axField(t, n, "Actions").Uint(),
		})
	}
	return out
}

// node returns the node of role named label.
func (tr axTree) node(role ui.Role, label string) (axNode, bool) {
	for _, n := range tr.Nodes {
		if n.Role == role && n.Label == label {
			return n, true
		}
	}
	return axNode{}, false
}

func (tr axTree) mustNode(t *testing.T, role ui.Role, label string) axNode {
	t.Helper()
	n, ok := tr.node(role, label)
	if !ok {
		t.Fatalf("assistive technology finds no %v %q in:\n%s", role, label, tr)
	}
	return n
}

// mustNodeIn returns the node of role named label inside the node named
// scope.
func (tr axTree) mustNodeIn(t *testing.T, role ui.Role, label, scope string) axNode {
	t.Helper()
	for _, n := range tr.Nodes {
		if n.Role == role && n.Label == label && tr.within(n.ID, scope) {
			return n
		}
	}
	t.Fatalf("assistive technology finds no %v %q in %q:\n%s", role, label, scope, tr)
	return axNode{}
}

// inside returns the nodes of role inside the node named scope.
func (tr axTree) inside(role ui.Role, scope string) []axNode {
	var out []axNode
	for _, n := range tr.Nodes {
		if n.Role == role && tr.within(n.ID, scope) {
			out = append(out, n)
		}
	}
	return out
}

// within reports whether the node with id is inside the node named label.
func (tr axTree) within(id uint64, label string) bool {
	for i, n := range tr.Nodes {
		if n.ID != id {
			continue
		}
		for p := i; p >= 0; p = tr.Nodes[p].Parent {
			if tr.Nodes[p].Label == label {
				return true
			}
		}
	}
	return false
}

func (tr axTree) String() string {
	var b strings.Builder
	for _, n := range tr.Nodes {
		b.WriteString("  ")
		b.WriteString(strings.TrimSpace(n.Label + " = " + n.Value))
		b.WriteByte('\n')
	}
	return b.String()
}

// axActivate presses the element as assistive technology does.
func axActivate(t *testing.T, tt *ui.Tester, n axNode) {
	t.Helper()
	if n.Actions&axPress == 0 {
		t.Fatalf("%q takes no press", n.Label)
	}
	s := axField(t, axEngine(t, tt), "states").MapIndex(reflect.ValueOf(n.ID))
	if !s.IsValid() || s.IsNil() {
		t.Fatalf("%q has no element", n.Label)
	}
	clicks := axWritable(axField(t, s.Elem(), "clicks"))
	clicks.SetInt(clicks.Int() + 1)
	tt.Frame()
}

// focusVisible reports whether the focus shows its ring, as it does when
// the keyboard moved it.
func focusVisible(t *testing.T, tt *ui.Tester) bool {
	t.Helper()
	return axField(t, axEngine(t, tt), "focusVisible").Bool()
}
