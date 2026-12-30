package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNASWACountryListIsSeededAndAliasesResolve(t *testing.T) {
	svc, _ := newTestService(t)
	lookups, err := svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups: %v", err)
	}
	if len(lookups.Countries) != 267 {
		t.Fatalf("expected 267 NASWA countries, got %d", len(lookups.Countries))
	}
	var finland, eswatini *CountryRecord
	for i := range lookups.Countries {
		switch lookups.Countries[i].Name {
		case "Finland":
			finland = &lookups.Countries[i]
		case "Eswatini":
			eswatini = &lookups.Countries[i]
		}
	}
	if finland == nil || eswatini == nil {
		t.Fatalf("missing expected NASWA countries")
	}
	// Built-in alias: Swaziland resolves to ESWATINI.
	rec, err := svc.ResolveCountryName("Swaziland")
	if err != nil || rec == nil || rec.ID != eswatini.ID {
		t.Fatalf("ResolveCountryName(Swaziland) = %+v, %v", rec, err)
	}
	// A saved custom alias is reused in future lookups.
	if err := svc.SaveCountryMapping("Old Narnia", finland.ID); err != nil {
		t.Fatalf("SaveCountryMapping: %v", err)
	}
	rec, err = svc.ResolveCountryName("old narnia")
	if err != nil || rec == nil || rec.ID != finland.ID {
		t.Fatalf("saved mapping not reused: %+v, %v", rec, err)
	}
}

func TestCSVImportUsesSavedNASWAMapping(t *testing.T) {
	svc, _ := newTestService(t)
	lookups, _ := svc.GetLookups()
	var finlandID int64
	for _, c := range lookups.Countries {
		if c.Name == "Finland" {
			finlandID = c.ID
		}
	}
	if finlandID == 0 {
		t.Fatal("FINLAND not found")
	}
	if err := svc.SaveCountryMapping("Testland", finlandID); err != nil {
		t.Fatalf("SaveCountryMapping: %v", err)
	}
	dir := t.TempDir()
	files := map[string]string{
		"Logging.csv": "Counter,Station,Date,Frequency,Mode,Language,StartTime,Signal\n1,10,01/02/2020,6070,AM,English,1200,45444\n",
		"Station.csv": "Country,Name,Counter\n10,Radio Testland,10\n",
		"Country.csv": "Counter,Name,Continent\n10,Testland,EU\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	unresolved, err := svc.CheckImportCountries(dir)
	if err != nil || len(unresolved) != 0 {
		t.Fatalf("saved mapping should resolve import country: %v, %v", unresolved, err)
	}
	if _, err := svc.ImportCSV(dir); err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	entries, err := svc.ListEntries(LogFilter{})
	if err != nil || len(entries) != 1 {
		t.Fatalf("ListEntries: %v, %d", err, len(entries))
	}
	if entries[0].Country != "Finland" {
		t.Fatalf("imported country = %q, want Finland", entries[0].Country)
	}
}

func TestProperCountryName(t *testing.T) {
	cases := map[string]string{
		"UNITED STATES OF AMERICA":            "United States of America",
		"BOSNIA-HERZEGOVINA":                  "Bosnia-Herzegovina",
		"GERMANY, FED. REP.":                  "Germany, Fed. Rep.",
		"GERMANY, FED REP. - D.D.R.":          "Germany, Fed Rep. - D.D.R.",
		"CONGO, PEOPLE'S REP.":                "Congo, People's Rep.",
		"COTE D'IVOIRE":                       "Cote d'Ivoire",
		"MICRONESIA, FEDERATED STATES OF":     "Micronesia, Federated States of",
		"INDIA - ANDAMAN AND NICOBAR ISLANDS": "India - Andaman and Nicobar Islands",
		"PAPUA NEW GUINEA - ADMIRALTY IS.":    "Papua New Guinea - Admiralty Is.",
		"KOREA, DEM. PEOPLE'S REP.":           "Korea, Dem. People's Rep.",
		"TRISTAN DA CUNHA":                    "Tristan da Cunha",
		"ST. HELENA":                          "St. Helena",
		"SOMALIA, FED. REP. OF - BRITISH":     "Somalia, Fed. Rep. of - British",
		"NETHERLANDS ANTILLES - BONAIRE":      "Netherlands Antilles - Bonaire",
		"UNITED ARAB EMIRATES - ABU DHABI":    "United Arab Emirates - Abu Dhabi",
		"TURKS AND CAICOS ISLANDS":            "Turks and Caicos Islands",
	}
	for in, want := range cases {
		if got := ProperCountryName(in); got != want {
			t.Errorf("ProperCountryName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAliasCountryEntryDisplaysMappedCountryWithoutNewMapping(t *testing.T) {
	svc, _ := newTestService(t)
	var before int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM country_mappings`).Scan(&before); err != nil {
		t.Fatalf("count mappings: %v", err)
	}
	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-27", TimeUTC: "12:00", Frequency: 6070,
		Station: "Alias Test Station", Country: "Eire", Mode: "AM",
	})
	if err != nil {
		t.Fatalf("SaveEntry alias: %v", err)
	}
	if saved.Country != "Ireland" {
		t.Fatalf("mapped country display = %q, want Ireland", saved.Country)
	}
	var after int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM country_mappings`).Scan(&after); err != nil {
		t.Fatalf("count mappings after: %v", err)
	}
	if after != before {
		t.Fatalf("alias entry added %d country mapping row(s), want none", after-before)
	}
}
