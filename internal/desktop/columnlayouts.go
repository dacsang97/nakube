package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

// Screen IDs identify list tabs across launches; the tab strip's runtime IDs don't.
func columnLayoutsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "nakube", "column-layouts.json"), nil
}

func (a *App) columnLayouts() map[string]ui.TableLayout {
	if a.savedColumnLayouts == nil {
		if path, err := columnLayoutsPath(); err == nil {
			if data, err := os.ReadFile(path); err == nil {
				var layouts map[string]ui.TableLayout
				if json.Unmarshal(data, &layouts) == nil {
					a.savedColumnLayouts = layouts
				}
			}
		}
		if a.savedColumnLayouts == nil {
			a.savedColumnLayouts = make(map[string]ui.TableLayout)
		}
	}
	return a.savedColumnLayouts
}

func writeColumnLayouts(path string, layouts map[string]ui.TableLayout) error {
	data, err := json.Marshal(layouts)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".column-layouts-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
