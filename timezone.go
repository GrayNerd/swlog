package main

import (
	"strings"
	"time"

	// Embed the IANA time zone database so daylight saving conversions work
	// on platforms without a system zoneinfo (notably Windows).
	_ "time/tzdata"
)

// legacyTimeZoneAliases maps the old friendly Settings keys to the IANA IDs
// now stored in settings.json, so existing files migrate on load.
var legacyTimeZoneAliases = map[string]string{
	"Newfoundland":    TimeZoneNewfoundland,
	"Atlantic":        TimeZoneAtlantic,
	"Eastern":         TimeZoneEastern,
	"Central":         TimeZoneCentral,
	"Mountain":        TimeZoneMountain,
	"Pacific":         TimeZonePacific,
	"Alaska":          TimeZoneAlaska,
	"Hawaii-Aleutian": TimeZoneHawaiiAleutian,
	"Saskatchewan":    TimeZoneSaskatchewan,
	"Alberta":         TimeZoneAlberta,
	"BritishColumbia": TimeZoneBritishColumbia,
	"Yukon":           TimeZoneYukon,
	"Arizona":         TimeZoneArizona,
}

// canonicalTimeZone returns the canonical IANA ID for a stored or legacy
// time-zone value, or "" when the value is not a valid IANA zone.
func canonicalTimeZone(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if mapped, ok := legacyTimeZoneAliases[trimmed]; ok {
		return mapped
	}
	if strings.EqualFold(trimmed, "Local") {
		return ""
	}
	if _, err := time.LoadLocation(trimmed); err != nil {
		return ""
	}
	return trimmed
}

// timeZoneFallbackOffsets is used only if loading the embedded IANA database
// fails for a configured zone.
var timeZoneFallbackOffsets = map[string]int{
	TimeZoneUTC:             0,
	TimeZoneNewfoundland:    -210,
	TimeZoneAtlantic:        -240,
	TimeZoneEastern:         -300,
	TimeZoneCentral:         -360,
	TimeZoneMountain:        -420,
	TimeZonePacific:         -480,
	TimeZoneAlaska:          -540,
	TimeZoneHawaiiAleutian:  -600,
	TimeZoneSaskatchewan:    -360,
	TimeZoneAlberta:         -360,
	TimeZoneBritishColumbia: -420,
	TimeZoneYukon:           -420,
	TimeZoneArizona:         -420,
}
