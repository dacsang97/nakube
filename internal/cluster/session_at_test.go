package cluster

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNewSessionAtWritesOnlyItsStatePath(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "config")
	if err := os.WriteFile(kubeconfig, []byte(twoContextKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", kubeconfig)
	// Point the default state location at an empty temp tree, so a write to
	// it would be visible here instead of landing in the user's config.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	statePath := filepath.Join(dir, "state", "context")
	s := NewSessionAt(statePath)
	if err := s.Use(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	name, ok, err := ReadSelectedContext(statePath)
	if err != nil || !ok || name != "b" {
		t.Fatalf("state %q ok=%v err=%v", name, ok, err)
	}
	def, err := StatePath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(def); !os.IsNotExist(err) {
		t.Fatalf("default state file %s was written (err=%v)", def, err)
	}
}
