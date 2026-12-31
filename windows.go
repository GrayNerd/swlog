package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// ServiceStartup loads settings, adopts or starts the rig daemon and starts the
// radio poll loop once the Wails application is running.
func (a *LogService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.ctx = ctx
	if a.pollWake == nil {
		a.pollWake = make(chan struct{}, 1)
	}
	a.settings = loadSettings()
	a.config.Address = a.settings.RadioAddress
	a.config.Model = a.settings.RigModel
	applyThemeBackground(a.settings.Theme)
	if err := a.ensureDaemon(); err != nil {
		log.Printf("rigctld: %v", err)
	}
	go a.pollRadioFrequency()
	return nil
}

func (a *LogService) ServiceShutdown() error {
	a.stopDaemon()
	if a.db != nil {
		_ = a.db.Close()
	}
	return nil
}

// Shutdown saves window geometry, stops the owned rig daemon and quits.
func (a *LogService) Shutdown() {
	a.saveWindowGeometryOnExit()
	a.stopDaemon()
	if a.db != nil {
		_ = a.db.Close()
	}
	if app := application.Get(); app != nil {
		app.Quit()
	}
}

func (a *LogService) windowBackground() application.RGBA {
	return themeBackground(a.currentSettings().Theme)
}

// ShowAddLoggingWindow opens the Add Logging form window (or focuses it). When
// id is greater than zero the logging is loaded for editing instead.
func (a *LogService) ShowAddLoggingWindow(id int64) error {
	app := application.Get()
	if app == nil {
		return fmt.Errorf("the application is not available")
	}
	if w, exists := app.Window.GetByName("addlogging"); exists {
		if id > 0 {
			a.pendingEditID = id
			emitEvent("editLogging", id)
		}
		w.Show()
		w.Focus()
		return nil
	}
	a.pendingEditID = id
	title := "Add Logging"
	if id > 0 {
		title = "Edit Logging"
	}
	opts := application.WebviewWindowOptions{
		Name:             "addlogging",
		Title:            title,
		Width:            1024,
		Height:           600,
		MinWidth:         1024,
		MinHeight:        200,
		DisableResize:    true,
		InitialPosition:  application.WindowCentered,
		URL:              "/#addlogging",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	win := app.Window.NewWithOptions(opts)
	configureSettingsWindow(win)
	return nil
}

// TakePendingEdit returns (and clears) the logging queued for editing by the
// Add Logging window.
func (a *LogService) TakePendingEdit() (*LogEntry, error) {
	id := a.pendingEditID
	a.pendingEditID = 0
	if id <= 0 {
		return nil, nil
	}
	e, err := a.GetEntry(id)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (a *LogService) ShowSettingsDialog() {
	app := application.Get()
	if w, exists := app.Window.GetByName("settings"); exists {
		w.Show()
		w.Focus()
		return
	}
	opts := application.WebviewWindowOptions{
		Name:             "settings",
		Title:            "Settings",
		Width:            640,
		Height:           640,
		InitialPosition:  application.WindowCentered,
		URL:              "/#settings",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	applySavedWindowGeometry("settings", &opts)
	win := app.Window.NewWithOptions(opts)
	configureSettingsWindow(win)
}

func (a *LogService) ShowMapWindow() {
	app := application.Get()
	if w, exists := app.Window.GetByName("map"); exists {
		w.Show()
		w.Focus()
		return
	}
	opts := application.WebviewWindowOptions{
		Name:             "map",
		Title:            "Map",
		Width:            1024,
		Height:           768,
		InitialPosition:  application.WindowCentered,
		URL:              "/#map",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	applySavedWindowGeometry("map", &opts)
	app.Window.NewWithOptions(opts)
}

func (a *LogService) ShowReportsWindow() {
	app := application.Get()
	if w, exists := app.Window.GetByName("reports"); exists {
		w.Show()
		w.Focus()
		return
	}
	opts := application.WebviewWindowOptions{
		Name:             "reports",
		Title:            "Reports",
		Width:            680,
		Height:           620,
		MinWidth:         480,
		MinHeight:        400,
		InitialPosition:  application.WindowCentered,
		URL:              "/#reports",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	applySavedWindowGeometry("reports", &opts)
	app.Window.NewWithOptions(opts)
}

// ShowCSVImportWindow opens the flat CSV import window (or focuses it).
func (a *LogService) ShowCSVImportWindow() {
	app := application.Get()
	if app == nil {
		return
	}
	if w, exists := app.Window.GetByName("csvimport"); exists {
		w.Show()
		w.Focus()
		return
	}
	opts := application.WebviewWindowOptions{
		Name:             "csvimport",
		Title:            "Import CSV",
		Width:            600,
		Height:           520,
		MinWidth:         480,
		MinHeight:        360,
		InitialPosition:  application.WindowCentered,
		URL:              "/#csvimport",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	applySavedWindowGeometry("csvimport", &opts)
	app.Window.NewWithOptions(opts)
}

// ShowCSVExportWindow opens the flat CSV export window (or focuses it).
func (a *LogService) ShowCSVExportWindow() {
	app := application.Get()
	if app == nil {
		return
	}
	if w, exists := app.Window.GetByName("csvexport"); exists {
		w.Show()
		w.Focus()
		return
	}
	opts := application.WebviewWindowOptions{
		Name:             "csvexport",
		Title:            "Export CSV",
		Width:            520,
		Height:           260,
		MinWidth:         420,
		MinHeight:        220,
		InitialPosition:  application.WindowCentered,
		URL:              "/#csvexport",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	applySavedWindowGeometry("csvexport", &opts)
	app.Window.NewWithOptions(opts)
}

func (a *LogService) ShowAboutDialog() {
	app := application.Get()
	if w, exists := app.Window.GetByName("about"); exists {
		w.Show()
		w.Focus()
		return
	}
	opts := application.WebviewWindowOptions{
		Name:             "about",
		Title:            "About SWLog",
		Width:            640,
		Height:           600,
		MinWidth:         480,
		MinHeight:        420,
		InitialPosition:  application.WindowCentered,
		URL:              "/#about",
		BackgroundColour: a.windowBackground(),
		Linux:            application.LinuxWindow{Menu: application.NewMenu()},
	}
	applySavedWindowGeometry("about", &opts)
	app.Window.NewWithOptions(opts)
}

// setupMenu builds the hamburger menu for the main (Logbook) window.
func (a *LogService) setupMenu() *application.Menu {
	appMenu := application.NewMenu()
	appMenu.Add("Add Logging").
		SetAccelerator("CmdOrCtrl+n").
		OnClick(func(ctx *application.Context) { _ = a.ShowAddLoggingWindow(0) })
	appMenu.Add("Map").
		SetAccelerator("CmdOrCtrl+m").
		OnClick(func(ctx *application.Context) { a.ShowMapWindow() })
	appMenu.Add("Reports").
		SetAccelerator("CmdOrCtrl+r").
		OnClick(func(ctx *application.Context) { a.ShowReportsWindow() })
	appMenu.Add("Import CSV").
		SetAccelerator("CmdOrCtrl+i").
		OnClick(func(ctx *application.Context) { a.ShowCSVImportWindow() })
	appMenu.Add("Export CSV").
		SetAccelerator("CmdOrCtrl+e").
		OnClick(func(ctx *application.Context) { a.ShowCSVExportWindow() })
	appMenu.Add("Settings").
		SetAccelerator("CmdOrCtrl+s").
		OnClick(func(ctx *application.Context) { a.ShowSettingsDialog() })
	appMenu.Add("About").
		OnClick(func(ctx *application.Context) { a.ShowAboutDialog() })
	appMenu.Add("Exit").
		SetAccelerator("CmdOrCtrl+q").
		OnClick(func(ctx *application.Context) { a.Shutdown() })
	return appMenu
}

// OpenMainWindow creates the main Logbook window with the application menu.
func (a *LogService) OpenMainWindow(url string) *application.WebviewWindow {
	app := application.Get()
	opts := application.WebviewWindowOptions{
		Name:               "main",
		Title:              "SWLog",
		Width:              1200,
		Height:             800,
		MinWidth:           900,
		MinHeight:          600,
		BackgroundColour:   a.windowBackground(),
		URL:                url,
		UseApplicationMenu: true,
		Linux: application.LinuxWindow{
			MenuStyle: application.LinuxMenuStylePrimaryMenu,
		},
	}
	applySavedWindowGeometry("main", &opts)
	mainWindow := app.Window.NewWithOptions(opts)
	mainWindow.RegisterHook(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		a.saveWindowGeometryOnExit()
	})
	mainWindow.OnWindowEvent(events.Common.WindowShow, func(_ *application.WindowEvent) {
		movePrimaryMenuToEnd(mainWindow)
	})
	mainWindow.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		for _, window := range app.Window.GetAll() {
			if window.ID() != mainWindow.ID() {
				window.Close()
			}
		}
	})
	return mainWindow
}

// GetCurrentDateTime returns today's UTC date and time (YYYY-MM-DD, HHMM).
func (a *LogService) GetCurrentDateTime() string {
	now := time.Now().UTC()
	return now.Format("2006-01-02") + "," + now.Format("1504")
}

// Health helper for frontend startup checks.
func (a *LogService) Ping() string {
	return strings.TrimSpace(appVersion)
}

// IsDevelopment reports whether this is a development build (no production tag).
func (a *LogService) IsDevelopment() bool {
	return isDevelopmentBuild()
}
