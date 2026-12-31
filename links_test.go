package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tableNames returns the column names of a table in order.
func tableNames(t *testing.T, svc *LogService, table string) []string {
	t.Helper()
	rows, err := svc.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info %s: %v", table, err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	return names
}

func hasColumn(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// foreignKeys returns table -> foreign table pairs declared for a table.
func foreignKeys(t *testing.T, svc *LogService, table string) map[string]string {
	t.Helper()
	rows, err := svc.db.Query(`PRAGMA foreign_key_list(` + table + `)`)
	if err != nil {
		t.Fatalf("foreign_key_list %s: %v", table, err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, seq int
		var refTable, from, to, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			t.Fatalf("scan foreign_key_list %s: %v", table, err)
		}
		out[from] = refTable
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("foreign_key_list %s: %v", table, err)
	}
	return out
}

func checkNoBrokenLinks(t *testing.T, svc *LogService) {
	t.Helper()
	rows, err := svc.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check found a broken link")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
}

// The logbook stores links, not repeated names:
// loggings.station_id -> stations.id,
// stations.country_id -> countries.id,
// countries.continent stores the continent text.
func TestLogEntriesLinkToStationCountryContinentRecords(t *testing.T) {
	svc, _ := newTestService(t)

	// loggings has station_id, and no station or country name columns.
	entryCols := tableNames(t, svc, "loggings")
	if !hasColumn(entryCols, "station_id") {
		t.Fatalf("loggings is missing station_id: %v", entryCols)
	}
	if hasColumn(entryCols, "station") {
		t.Fatalf("loggings must not store the station name: %v", entryCols)
	}
	if hasColumn(entryCols, "country") {
		t.Fatalf("loggings must not store the country name: %v", entryCols)
	}
	if hasColumn(entryCols, "station_counter") {
		t.Fatalf("loggings still has station_counter: %v", entryCols)
	}
	if hasColumn(entryCols, "qsl") {
		t.Fatalf("loggings still has qsl: %v", entryCols)
	}
	if !hasColumn(entryCols, "qsl_sent_date") || !hasColumn(entryCols, "qsl_rcvd_date") ||
		hasColumn(entryCols, "qsl_date_sent") || hasColumn(entryCols, "qsl_date_rcvd") {
		t.Fatalf("loggings QSL date columns have wrong names: %v", entryCols)
	}
	if hasColumn(entryCols, "qsl_id") || !hasColumn(entryCols, "qsl_sent") || !hasColumn(entryCols, "qsl_rcvd") {
		t.Fatalf("loggings should not have qsl_id and should have qsl_sent/qsl_rcvd: %v", entryCols)
	}
	if hasColumn(entryCols, "qsl_attach") || !hasColumn(entryCols, "qsl_audio_attach") {
		t.Fatalf("loggings should use qsl_attachments table and keep qsl_audio_attach: %v", entryCols)
	}
	wantOrder := []string{
		"id", "date", "start_time", "frequency", "mode", "language", "station_id",
		"signal", "notes", "end_time", "receiver", "antenna",
		"listening_location", "qsl_sent", "qsl_sent_date", "qsl_rcvd", "qsl_rcvd_date",
		"qsl_enclosures", "qsl_veri_type", "qsl_postage", "qsl_veri_signer",
		"qsl_description", "qsl_followup", "qsl_audio_attach",
		"extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"created_at", "updated_at", "qsl_req_type", "qsl_response_type",
	}
	if len(entryCols) != len(wantOrder) {
		t.Fatalf("loggings columns = %v, want %v", entryCols, wantOrder)
	}
	for i := range wantOrder {
		if entryCols[i] != wantOrder[i] {
			t.Fatalf("loggings column order = %v, want %v", entryCols, wantOrder)
		}
	}
	for _, name := range entryCols {
		if strings.HasPrefix(name, "csv_") {
			t.Fatalf("loggings still has legacy CSV column %s: %v", name, entryCols)
		}
	}

	// The station record links to the country record, not the country name.
	stationCols := tableNames(t, svc, "stations")
	if !hasColumn(stationCols, "country_id") || hasColumn(stationCols, "country") || hasColumn(stationCols, "country_counter") || hasColumn(stationCols, "counter") {
		t.Fatalf("stations should link with country_id and have no counter: %v", stationCols)
	}
	// The country record stores the continent name directly; the old
	// continent lookup table and continent_id column are gone.
	countryCols := tableNames(t, svc, "countries")
	if !hasColumn(countryCols, "continent") || hasColumn(countryCols, "continent_id") || hasColumn(countryCols, "continent_code") {
		t.Fatalf("countries should store continent text directly: %v", countryCols)
	}
	var continentTables int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='continents'`).Scan(&continentTables); err != nil || continentTables != 0 {
		t.Fatalf("continents table should be removed, count=%d err=%v", continentTables, err)
	}

	if fk := foreignKeys(t, svc, "stations"); fk["country_id"] != "countries" {
		t.Fatalf("stations.country_id should reference countries, got %v", fk)
	}
	if fk := foreignKeys(t, svc, "loggings"); fk["station_id"] != "stations" {
		t.Fatalf("loggings.station_id should reference stations, got %v", fk)
	}
	checkNoBrokenLinks(t, svc)

	// Saving an entry creates the linked records.
	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-26", TimeUTC: "12:00", Frequency: 6070,
		Station: "Northlight Shortwave", Mode: "AM", Signal: "Good",
		Country: "Iceland",
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.StationID == 0 || saved.CountryID == 0 {
		t.Fatalf("saved entry should carry its station and country record ids: %+v", saved)
	}
	// The station record carries the country record.
	var stationCountryID int64
	if err := svc.db.QueryRow(`SELECT COALESCE(country_id, 0) FROM stations WHERE id = ?`, saved.StationID).Scan(&stationCountryID); err != nil {
		t.Fatalf("read station country: %v", err)
	}
	if stationCountryID != saved.CountryID {
		t.Fatalf("stations.country_id = %d, want %d", stationCountryID, saved.CountryID)
	}
	// Following the links from the entry gives the station, country and continent names.
	var stationName, countryName string
	var continentName string
	if err := svc.db.QueryRow(`SELECT st.name, COALESCE(co.name, ''), COALESCE(co.continent, '')
		FROM loggings e
		JOIN stations st ON st.id = e.station_id
		LEFT JOIN countries co ON co.id = st.country_id
		WHERE e.id = ?`, saved.ID).Scan(&stationName, &countryName, &continentName); err != nil {
		t.Fatalf("follow links: %v", err)
	}
	if stationName != "Northlight Shortwave" || countryName != "Iceland" || continentName != "Europe" {
		t.Fatalf("linked names = %q / %q / %q", stationName, countryName, continentName)
	}
	got, err := svc.GetEntry(saved.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Station != "Northlight Shortwave" || got.Country != "Iceland" || got.StationID != saved.StationID || got.CountryID != saved.CountryID {
		t.Fatalf("entry read through the links = %+v", got)
	}
	checkNoBrokenLinks(t, svc)

	// Editing the station name keeps the same station record.
	saved.Station = "Northlight Radio"
	updated, err := svc.SaveEntry(saved)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.StationID != saved.StationID || updated.Station != "Northlight Radio" {
		t.Fatalf("station record was not kept on update: %+v", updated)
	}
}

// Importing a CSV links each entry to a station record, that station to a
// country record and that country to a continent record.
func TestImportLinksEntryToStationCountryContinentRecords(t *testing.T) {
	dir := t.TempDir()
	writeSWLogFixture(t, dir)
	svc, _ := newTestService(t)

	res, err := svc.ImportCSV(dir)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Imported != 3 {
		t.Fatalf("unexpected import result: %+v", res)
	}
	list, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(list))
	}
	first := list[0]
	if first.StationID == 0 || first.CountryID == 0 || first.Continent == "" {
		t.Fatalf("entry should be linked to its station, country and continent: %+v", first)
	}
	if first.Station != "Tropic Signal Radio" || first.Country != "Brazil" || first.Continent != "South America" {
		t.Fatalf("link names = %q / %q / %q", first.Station, first.Country, first.Continent)
	}
	var stationName, countryName, continentName string
	if err := svc.db.QueryRow(`SELECT st.name, co.name, co.continent
		FROM loggings e
		JOIN stations st ON st.id = e.station_id
		JOIN countries co ON co.id = st.country_id
		WHERE e.id = ?`, first.ID).Scan(&stationName, &countryName, &continentName); err != nil {
		t.Fatalf("follow links: %v", err)
	}
	if stationName != "Tropic Signal Radio" || countryName != "Brazil" || continentName != "South America" {
		t.Fatalf("followed links = %q / %q / %q", stationName, countryName, continentName)
	}
	// The entry is linked to the station record, not a stored CSV counter.
	if first.StationID == 0 {
		t.Fatalf("station link missing: %+v", first)
	}
	// Unknown station counters still get their own station record.
	checkNoBrokenLinks(t, svc)
}

// Station counts, statistics and the delete guard follow the station counter
// (loggings.csv_station = stations.counter), as the original's
// "Select count(*) as count from logging where station = <counter>" does
// (FUN_0043bfb0 @ 0x43bfb0), not the country id stored in station_id.
func TestStationCountsAndDeleteGuardUseStationID(t *testing.T) {
	svc, _ := newTestService(t)

	countryA, err := svc.SaveCountry(CountryRecord{Name: "Iceland"})
	if err != nil {
		t.Fatalf("SaveCountry A: %v", err)
	}
	countryB, err := svc.SaveCountry(CountryRecord{Name: "Portugal"})
	if err != nil {
		t.Fatalf("SaveCountry B: %v", err)
	}
	countryC, err := svc.SaveCountry(CountryRecord{Name: "Japan"})
	if err != nil {
		t.Fatalf("SaveCountry C: %v", err)
	}
	// Station A (id 1) belongs to country B (id 2), so the station record id
	// and the country id in loggings.station_id are different.
	stationA, err := svc.SaveStation(StationRecord{Name: "Northlight Shortwave", CountryID: countryB.ID})
	if err != nil {
		t.Fatalf("SaveStation A: %v", err)
	}
	stationB, err := svc.SaveStation(StationRecord{Name: "Tropic Signal", CountryID: countryC.ID})
	if err != nil {
		t.Fatalf("SaveStation B: %v", err)
	}
	if stationA.ID == countryB.ID || stationA.ID == stationB.ID {
		t.Fatalf("test needs distinct ids: stationA=%d stationB=%d countryB=%d", stationA.ID, stationB.ID, countryB.ID)
	}
	if countryA.ID == countryB.ID {
		t.Fatal("countries need distinct ids")
	}

	entry, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-27", TimeUTC: "10:30", Frequency: 9840,
		Station: stationA.Name, Country: countryB.Name, Mode: "AM",
	})
	if err != nil {
		t.Fatalf("SaveEntry: %v", err)
	}
	if entry.StationID != stationA.ID || entry.CountryID != countryB.ID {
		t.Fatalf("entry links = station %d / country %d, want %d / %d", entry.StationID, entry.CountryID, stationA.ID, countryB.ID)
	}

	lookups, err := svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups: %v", err)
	}
	counts := map[string]int{}
	for _, st := range lookups.Stations {
		counts[st.Name] = st.EntryCount
	}
	if counts[stationA.Name] != 1 || counts[stationB.Name] != 0 {
		t.Fatalf("station entry counts = %v, want %s=1 and %s=0", counts, stationA.Name, stationB.Name)
	}

	stats, err := svc.GetStats()
	if err != nil {
		t.Fatalf("GetStats: %v", err)
	}
	if len(stats.TopStations) != 1 || stats.TopStations[0].Station != stationA.Name || stats.TopStations[0].Count != 1 {
		t.Fatalf("top stations = %+v, want %s x1", stats.TopStations, stationA.Name)
	}

	if err := svc.DeleteStation(stationA.ID); err == nil || err.Error() != "Loggings exist, can not delete station!" {
		t.Fatalf("deleting a station with log entries should fail with the old message, got %v", err)
	}
	if err := svc.DeleteStation(stationB.ID); err != nil {
		t.Fatalf("deleting an unused station should work: %v", err)
	}
}

func TestNewEntryUsesOriginalFormDefaults(t *testing.T) {
	svc, _ := newTestService(t)
	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-27", TimeUTC: "10:00", Frequency: 6070,
		Station: "Northlight Shortwave", Country: "Iceland", Mode: "AM",
	})
	if err != nil {
		t.Fatalf("SaveEntry: %v", err)
	}
	if saved.Receiver != "Kenwood R5000" || saved.Antenna != "20 m T2FD" || saved.ListeningFrom != "Truesdale" {
		t.Fatalf("new entry defaults = receiver %q, antenna %q, location %q", saved.Receiver, saved.Antenna, saved.ListeningFrom)
	}

	// Editing an existing entry can still clear any of the fields.
	saved.Receiver = ""
	saved.Antenna = ""
	saved.ListeningFrom = ""
	updated, err := svc.SaveEntry(saved)
	if err != nil {
		t.Fatalf("update cleared entry: %v", err)
	}
	if updated.Receiver != "" || updated.Antenna != "" || updated.ListeningFrom != "" {
		t.Fatalf("cleared fields were re-filled: %+v", updated)
	}
}

// The original Station table holds several records with the same name (16
// names appear twice, e.g. AWR in two countries), each with its own counter.
// An import must keep them apart: entries that point at either counter show a
// station name.
func TestImportKeepsStationsWithTheSameName(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Logging.csv": `Counter,Station,Date,Frequency,Mode
1,10,10/03/92 00:00:00,6.07000000e+03,AM
2,20,10/04/92 00:00:00,9.84000000e+03,AM
`,
		"Station.csv": `Country,Name,Counter,StationTime,StationReligious
1,AWR,10,0,0
2,AWR,20,0,0
`,
		"Country.csv": `Counter,Name,Continent,Arabic,Tropical
1,Iceland,EU,0,0
2,Brazil,SA,0,0
`,
		"Continent.csv": `Abbrev,Name
EU,Europe
SA,South America
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	svc, _ := newTestService(t)
	if _, err := svc.ImportCSV(dir); err != nil {
		t.Fatalf("import: %v", err)
	}
	var stations int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM stations WHERE name = 'AWR'`).Scan(&stations); err != nil {
		t.Fatalf("count stations: %v", err)
	}
	if stations != 2 {
		t.Fatalf("AWR should stay two station records, got %d", stations)
	}
	list, err := svc.ListEntries(LogFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, e := range list {
		if e.Station != "AWR" {
			t.Fatalf("entry %d lost its station name: %+v", e.ID, e)
		}
	}
}
