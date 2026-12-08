package main

import (
	"context"
	"log"
	"os"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	updaternative "github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/desktop"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		runMCP()
		return
	}
	cluster.PreparePath()
	mygo.Use(updaternative.Plugin)

	app := desktop.New(cluster.NewSession())
	app.RestoreAppearance()
	app.RestoreRail()
	mygo.App.WhenReady(func() {
		installMacUpdateMenu()
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "NaKube",
			Width:     1100,
			Height:    720,
			MinWidth:  800,
			MinHeight: 560,
			StateKey:  "main",
			Content:   ui.View(app.View),
		})
		app.Attach(win)
		go app.Bootstrap(context.Background())
		go app.StartPhoneListener(context.Background())
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// installMacUpdateMenu keeps the standard macOS menu bar while adding the
// updater's manual check to the application menu. Other platforms keep the
// default menu and the updater's automatic checks.
func installMacUpdateMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	}))
}
