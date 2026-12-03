package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCreateButtonOpensNewResourceEditor(t *testing.T) {
	a := isolatedApp(t)
	a.router.Push("/configmaps")
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("+ Create"); err != nil {
		t.Fatalf("no create button on a table list: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("New resource") || !tt.HasText("Deployment") {
		t.Fatalf("create editor not shown: %v", tt.Texts())
	}
	if a.yaml == nil || !a.yaml.Create {
		t.Fatalf("yaml screen = %+v", a.yaml)
	}

	a.router.Push("/helm")
	tt.Frame()
	if tt.HasText("+ Create") {
		t.Fatal("the Helm releases list offered a resource create")
	}
}
