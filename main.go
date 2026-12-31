package main

import (
	"bufio"
	"embed"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[float64]("frequencyUpdate")
	application.RegisterEvent[string]("modeUpdate")
	application.RegisterEvent[bool]("connectionStatus")
	application.RegisterEvent[bool]("radioRestarted")
	application.RegisterEvent[string]("themeChanged")
	application.RegisterEvent[string]("distanceUnitChanged")
	application.RegisterEvent[string]("timeZoneChanged")
	application.RegisterEvent[LocationConfig]("locationChanged")
	application.RegisterEvent[string]("dateFormatChanged")
	application.RegisterEvent[string]("loggingListModeChanged")
	application.RegisterEvent[string]("referenceListModeChanged")
	application.RegisterEvent[string]("logbookModeChanged")
	application.RegisterEvent[LogbookFormatsPayload]("logbookFormatsChanged")
	application.RegisterEvent[CustomFields]("customFieldsChanged")
	application.RegisterEvent[ShackChoices]("shackChoicesChanged")
	application.RegisterEvent[int64]("editLogging")
	application.RegisterEvent[LoggingChange]("loggingsChanged")
}

type cliOptions struct {
	screenshotPath string
	dbPath         string
	importPath     string
	view           string
	replace        bool
}

func parseCLI(args []string) cliOptions {
	var opts cliOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--screenshot" && i+1 < len(args):
			opts.screenshotPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--screenshot="):
			opts.screenshotPath = strings.TrimPrefix(arg, "--screenshot=")
		case arg == "--db" && i+1 < len(args):
			opts.dbPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--db="):
			opts.dbPath = strings.TrimPrefix(arg, "--db=")
		case arg == "--import" && i+1 < len(args):
			opts.importPath = args[i+1]
			i++
		case strings.HasPrefix(arg, "--import="):
			opts.importPath = strings.TrimPrefix(arg, "--import=")
		case arg == "--view" && i+1 < len(args):
			opts.view = args[i+1]
			i++
		case strings.HasPrefix(arg, "--view="):
			opts.view = strings.TrimPrefix(arg, "--view=")
		case arg == "--replace":
			opts.replace = true
		}
	}
	return opts
}

func startURLForView(view string) string {
	switch strings.ToLower(strings.TrimSpace(view)) {
	case "addlogging", "map", "reports", "settings", "about", "csvimport", "csvexport":
		return "/#" + strings.ToLower(strings.TrimSpace(view))
	}
	return "/"
}

func main() {
	opts := parseCLI(os.Args[1:])
	screenshotMode := strings.TrimSpace(opts.screenshotPath) != ""
	importMode := strings.TrimSpace(opts.importPath) != ""

	dbPath := opts.dbPath
	var cleanupDir string
	if dbPath == "" {
		if screenshotMode {
			dir, err := os.MkdirTemp("", "swlog-screenshot-")
			if err != nil {
				log.Fatalf("create temporary database folder: %v", err)
			}
			cleanupDir = dir
			dbPath = dir + "/swlog.db"
		} else {
			dbPath = DefaultDatabasePath()
		}
	}

	if importMode && !screenshotMode {
		code := runImportCommand(dbPath, opts.importPath, opts.replace)
		if cleanupDir != "" {
			_ = os.RemoveAll(cleanupDir)
		}
		os.Exit(code)
	}

	service, err := NewLogService(dbPath)
	if err != nil {
		log.Fatalf("start SWLog: %v", err)
	}

	if screenshotMode && cleanupDir != "" {
		if src := SuggestedImportPath(); src != "" {
			if _, err := service.ImportCSV(src); err != nil {
				log.Printf("import data for the picture: %v", err)
				if err := service.SeedSampleData(); err != nil {
					log.Printf("seed sample data: %v", err)
				}
			}
		} else if err := service.SeedSampleData(); err != nil {
			log.Printf("seed sample data: %v", err)
		}
	}

	app := application.New(application.Options{
		Name:        "SWLog",
		Description: "Shortwave radio listening logbook",
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		OnShutdown: func() {
			_ = service.ServiceShutdown()
		},
	})
	service.app = app
	app.Menu.SetApplicationMenu(service.setupMenu())

	window := service.OpenMainWindow(startURLForView(opts.view))
	if screenshotMode {
		window.Hide()
	}

	exitCode := 0
	var shotDone <-chan struct{}
	if screenshotMode {
		shotDone = startScreenshotRoutine(app, window, opts.screenshotPath, &exitCode)
	}

	err = app.Run()
	if shotDone != nil {
		<-shotDone
	}
	if err != nil {
		log.Printf("SWLog stopped with an error: %v", err)
		exitCode = 1
	}
	if cleanupDir != "" {
		_ = os.RemoveAll(cleanupDir)
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func runImportCommand(dbPath, importPath string, replace bool) int {
	service, err := NewLogService(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "SWLog import failed: %v\n", err)
		return 1
	}
	defer service.Close()

	scanner := bufio.NewScanner(os.Stdin)
	lookups, _ := service.GetLookups()
	for {
		unresolved, err := service.CheckImportCountries(importPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "SWLog import failed: %v\n", err)
			return 1
		}
		if len(unresolved) == 0 {
			break
		}
		fmt.Println("These country names from the CSV do not match the NASWA Radio Country List:")
		for _, raw := range unresolved {
			mapped := false
			for !mapped {
				fmt.Printf("  Map %q to NASWA country (name or number): ", raw)
				if !scanner.Scan() {
					fmt.Fprintf(os.Stderr, "\nSWLog import failed: country %q could not be mapped\n", raw)
					return 1
				}
				input := strings.TrimSpace(scanner.Text())
				if input == "" {
					fmt.Println("    Enter a NASWA country name or number (or press Ctrl+C to cancel).")
					continue
				}
				var target *CountryRecord
				if n, perr := strconv.ParseInt(input, 10, 64); perr == nil {
					for i := range lookups.Countries {
						if lookups.Countries[i].ID == n {
							target = &lookups.Countries[i]
							break
						}
					}
				}
				if target == nil {
					if rec, rerr := service.ResolveCountryName(input); rerr == nil && rec != nil {
						target = rec
					}
				}
				if target == nil {
					fmt.Printf("    No NASWA country matches %q. Try again.\n", input)
					continue
				}
				if serr := service.SaveCountryMapping(raw, target.ID); serr != nil {
					fmt.Fprintf(os.Stderr, "SWLog import failed: %v\n", serr)
					return 1
				}
				fmt.Printf("    Saved mapping: %s -> %s\n", raw, target.Name)
				mapped = true
			}
		}
	}

	_ = replace
	res, err := service.ImportCSV(importPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "SWLog import failed: %v\n", err)
		return 1
	}
	fmt.Printf("Imported %d entries (%d skipped, %d failed)\n", res.Imported, res.Skipped, res.Failed)
	fmt.Printf("Stations: %d, Countries: %d, Continents: %d\n", res.Stations, res.Countries, res.Continents)
	for _, w := range res.Warnings {
		fmt.Println("warning:", w)
	}
	return 0
}
