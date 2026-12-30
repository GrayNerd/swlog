package main

import (
	_ "embed"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	appCopyright = "(c) 2026, Kenneth W. Boyd"
	appHomepage  = "https://github.com/"
)

//go:embed LICENSE
var licenceText string

var thirdPartyCredits = []string{
	"Wails v3 (MIT) - desktop application framework - https://wails.io/",
	"Svelte (MIT) - user interface framework - https://svelte.dev/",
	"Tabulator (MIT) - data tables - https://tabulator.info/",
	"OpenLayers (BSD-2-Clause) - map window - https://openlayers.org/",
	"Hamlib (LGPL-2.1) - radio control, used through rigctld - https://hamlib.github.io/",
	"go-sqlite3 (MIT) - database driver - https://github.com/mattn/go-sqlite3",
	"Map data (c) OpenStreetMap contributors (ODbL) - https://www.openstreetmap.org/copyright",
}

type LicenceInfo struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Copyright   string   `json:"copyright"`
	Homepage    string   `json:"homepage"`
	LicenseName string   `json:"licenseName"`
	LicenseText string   `json:"licenseText"`
	Credits     []string `json:"credits"`
}

func (a *LogService) GetLicenceInfo() LicenceInfo {
	return LicenceInfo{
		Name:        "SWLog",
		Version:     appVersion,
		Description: "Shortwave radio listening logbook",
		Copyright:   appCopyright,
		Homepage:    appHomepage,
		LicenseName: "MIT License",
		LicenseText: strings.TrimSpace(licenceText),
		Credits:     append([]string(nil), thirdPartyCredits...),
	}
}

func (a *LogService) OpenProjectHomepage() error {
	return application.Get().Browser.OpenURL(appHomepage)
}
