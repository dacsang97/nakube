package helm

import (
	"sort"
	"strconv"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Revision is one entry in a release's history. Empty strings are unknown.
type Revision struct {
	Revision    int
	Updated     string
	Status      string
	Chart       string
	AppVersion  string
	Description string
}

// History is the revision table with a Rollback button per row. Rows are
// shown newest first whatever order Revisions arrive in. A nil OnRollback
// hides the buttons.
type History struct {
	Revisions  []Revision
	OnRollback func(rev int)
}

// Newest returns a copy of revs ordered by revision number, highest first.
func Newest(revs []Revision) []Revision {
	out := append([]Revision(nil), revs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Revision > out[j].Revision })
	return out
}

// DrawHistory paints the history table. It does not call Helm. No revisions
// draws nothing.
func DrawHistory(c *ui.Context, t *ui.Theme, h History) {
	if len(h.Revisions) == 0 {
		return
	}
	rows := Newest(h.Revisions)
	cols := []ui.TableColumn{
		{Title: "Revision", Width: 80},
		{Title: "Updated", Width: 150},
		{Title: "Status", Width: 100},
		{Title: "Chart", Width: 160},
		{Title: "App Version", Width: 100},
		{Title: "Description"},
	}
	if h.OnRollback != nil {
		cols = append(cols, ui.TableColumn{Title: "", Width: 90})
	}
	kit.Heading(c, t, "History")
	ui.Table(c, &ui.ListState{}, cols, len(rows), func(i, col int) {
		r := rows[i]
		kit.Cell(c, nil, i, func() {
			switch col {
			case 0:
				ui.Text(c, strconv.Itoa(r.Revision))
			case 1:
				ui.Text(c, dash(r.Updated))
			case 2:
				ui.Text(c, dash(r.Status))
			case 3:
				ui.Text(c, dash(r.Chart))
			case 4:
				ui.Text(c, dash(r.AppVersion))
			case 5:
				ui.Text(c, dash(r.Description))
			default:
				if ui.Button(c, "Rollback").Clicked() {
					h.OnRollback(r.Revision)
				}
			}
		})
	}).Height(180)
}

// ReleaseDetail is a release's read-only text. An empty string hides that
// section.
type ReleaseDetail struct {
	Notes    string
	Manifest string
	Values   string
}

// DrawReleaseDetail paints Notes, Manifest and Values as selectable-size text
// blocks, skipping empty ones.
func DrawReleaseDetail(c *ui.Context, t *ui.Theme, d ReleaseDetail) {
	for _, s := range []struct{ title, body string }{
		{"Notes", d.Notes},
		{"Manifest", d.Manifest},
		{"Values", d.Values},
	} {
		if s.body == "" {
			continue
		}
		kit.Heading(c, t, s.title)
		ui.Text(c, s.body).FontSize(12)
	}
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
