package helm

import (
	"strings"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Chart is one installable chart from a repository. Empty fields are unknown.
type Chart struct {
	Repo        string
	Name        string
	Version     string
	AppVersion  string
	Description string
}

// ChartBrowser is the searchable chart list. A nil Query hides the search
// box; a nil OnInstall hides the Install buttons.
type ChartBrowser struct {
	Query     *string
	Charts    []Chart
	Loading   bool
	Err       string
	OnInstall func(Chart)
}

// FilterCharts returns the charts whose name, repo-qualified name or
// description contains query, ignoring case. A blank query keeps all.
func FilterCharts(charts []Chart, query string) []Chart {
	query = strings.ToLower(strings.TrimSpace(query))
	out := make([]Chart, 0, len(charts))
	for _, ch := range charts {
		if query == "" ||
			strings.Contains(strings.ToLower(ch.Name), query) ||
			strings.Contains(strings.ToLower(ch.Repo+"/"+ch.Name), query) ||
			strings.Contains(strings.ToLower(ch.Description), query) {
			out = append(out, ch)
		}
	}
	return out
}

// DrawChartBrowser paints the search box and chart table. It does not call
// Helm.
func DrawChartBrowser(c *ui.Context, t *ui.Theme, b ChartBrowser) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Charts").FontSize(16).Bold()
		if b.Query != nil {
			ui.SearchField(c, b.Query).Grow(1).MinWidth(160).Label("Search charts")
		}
	})
	if b.Err != "" {
		ui.Text(c, b.Err).TextColor(t.Danger)
	}
	if b.Loading && len(b.Charts) == 0 {
		kit.Status(c, "Loading").Children(func() {
			kit.Block(c, t, 120, 8)
		})
		return
	}
	query := ""
	if b.Query != nil {
		query = *b.Query
	}
	charts := FilterCharts(b.Charts, query)
	if len(charts) == 0 {
		if b.Err == "" {
			text := "No charts"
			if len(b.Charts) > 0 {
				text = "No matches"
			}
			ui.Text(c, text).TextColor(t.TextMuted)
		}
		return
	}
	cols := []ui.TableColumn{
		{Title: "Name", Width: 200},
		{Title: "Version", Width: 90},
		{Title: "App Version", Width: 100},
		{Title: "Description"},
	}
	if b.OnInstall != nil {
		cols = append(cols, ui.TableColumn{Title: "", Width: 90})
	}
	ui.Table(c, &ui.ListState{}, cols, len(charts), func(i, col int) {
		ch := charts[i]
		kit.Cell(c, nil, i, func() {
			switch col {
			case 0:
				name := ch.Name
				if ch.Repo != "" {
					name = ch.Repo + "/" + ch.Name
				}
				ui.Text(c, dash(name))
			case 1:
				ui.Text(c, dash(ch.Version))
			case 2:
				ui.Text(c, dash(ch.AppVersion))
			case 3:
				ui.Text(c, dash(ch.Description))
			default:
				if ui.Button(c, "Install").Clicked() {
					b.OnInstall(ch)
				}
			}
		})
	}).Height(240)
}

// Repo is one configured chart repository.
type Repo struct {
	Name string
	URL  string
}

// Repos manages repositories. Name and URL are the add-form inputs, owned
// by the shell. Each nil callback hides its controls. OnUpdate("") updates
// every repository.
type Repos struct {
	Repos    []Repo
	Name     *string
	URL      *string
	Err      string
	OnAdd    func(name, url string)
	OnRemove func(name string)
	OnUpdate func(name string)
}

// DrawRepos paints the add form, the repository rows and Update all.
func DrawRepos(c *ui.Context, t *ui.Theme, r Repos) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Repositories").FontSize(16).Bold()
		if r.OnUpdate != nil && ui.Button(c, "Update all").Clicked() {
			r.OnUpdate("")
		}
	})
	if r.OnAdd != nil && r.Name != nil && r.URL != nil {
		ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
			ui.TextInput(c, r.Name).Placeholder("name").Label("Name").Width(140)
			ui.TextInput(c, r.URL).Placeholder("https://…").Label("URL").Grow(1).MinWidth(160)
			if ui.Button(c, "Add").Clicked() && strings.TrimSpace(*r.Name) != "" && strings.TrimSpace(*r.URL) != "" {
				r.OnAdd(strings.TrimSpace(*r.Name), strings.TrimSpace(*r.URL))
			}
		})
	}
	if r.Err != "" {
		ui.Text(c, r.Err).TextColor(t.Danger)
	}
	if len(r.Repos) == 0 {
		ui.Text(c, "No repositories").TextColor(t.TextMuted)
		return
	}
	for _, repo := range r.Repos {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, dash(repo.Name)).Bold().Width(140).Shrink(0)
			ui.Text(c, dash(repo.URL)).Grow(1).MinWidth(0).TextColor(t.TextMuted)
			if r.OnUpdate != nil && ui.Button(c, "Update").Shrink(0).Clicked() {
				r.OnUpdate(repo.Name)
			}
			if r.OnRemove != nil {
				if ui.Button(c, "Remove").Shrink(0).TextColor(t.Danger).Clicked() {
					r.OnRemove(repo.Name)
				}
			}
		})
	}
}
