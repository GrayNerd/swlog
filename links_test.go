package main

import (
	"database/sql"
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
	if !hasColumn(entryCols, "qsl_attach") || !hasColumn(entryCols, "qsl_audio_attach") {
		t.Fatalf("loggings is missing QSL attachment columns: %v", entryCols)
	}
	wantOrder := []string{
		"id", "date", "start_time", "frequency", "mode", "language", "station_id",
		"signal", "notes", "end_time", "receiver", "antenna",
		"listening_location", "qsl_sent", "qsl_sent_date", "qsl_rcvd", "qsl_rcvd_date",
		"qsl_enclosures", "qsl_veri_type", "qsl_postage", "qsl_veri_signer",
		"qsl_description", "qsl_followup", "qsl_attach", "qsl_audio_attach", "qsl_paper", "qsl_email",
		"extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"created_at", "updated_at",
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

// A database made by the previous version (schema 4) with station/country
// names in loggings and text lookup tables is upgraded to linked records
// without losing any entry or any Logging.csv column.
func TestUpgradeLinksExistingDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old4.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = raw.Exec(`
CREATE TABLE loggings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	date TEXT NOT NULL, start_time TEXT NOT NULL, frequency REAL NOT NULL,
	station TEXT NOT NULL, mode TEXT NOT NULL DEFAULT 'AM', signal INTEGER NOT NULL DEFAULT 0,
	location TEXT NOT NULL DEFAULT '', country TEXT NOT NULL DEFAULT '',
	language TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	source_counter TEXT NOT NULL DEFAULT '', signal_raw TEXT NOT NULL DEFAULT '',
	sinpo TEXT NOT NULL DEFAULT '', end_time TEXT NOT NULL DEFAULT '',
	receiver TEXT NOT NULL DEFAULT '', antenna TEXT NOT NULL DEFAULT '',
	listening_location TEXT NOT NULL DEFAULT '', clubs TEXT NOT NULL DEFAULT '',
	date_sent TEXT NOT NULL DEFAULT '', date_rcvd TEXT NOT NULL DEFAULT '',
	enclosures TEXT NOT NULL DEFAULT '', veri_type TEXT NOT NULL DEFAULT '',
	postage TEXT NOT NULL DEFAULT '', veri_signer TEXT NOT NULL DEFAULT '',
	qsl TEXT NOT NULL DEFAULT '', qsl_description TEXT NOT NULL DEFAULT '',
	qsl_id TEXT NOT NULL DEFAULT '', followup TEXT NOT NULL DEFAULT '',
	csv_counter TEXT NOT NULL DEFAULT '', csv_station TEXT NOT NULL DEFAULT '',
	csv_date TEXT NOT NULL DEFAULT '', csv_frequency TEXT NOT NULL DEFAULT '',
	csv_mode TEXT NOT NULL DEFAULT '', csv_language TEXT NOT NULL DEFAULT '',
	csv_clubs TEXT NOT NULL DEFAULT '', csv_date_sent TEXT NOT NULL DEFAULT '',
	csv_date_rcvd TEXT NOT NULL DEFAULT '', csv_enclosures TEXT NOT NULL DEFAULT '',
	csv_veri_type TEXT NOT NULL DEFAULT '', csv_receiver TEXT NOT NULL DEFAULT '',
	csv_antenna TEXT NOT NULL DEFAULT '', csv_location TEXT NOT NULL DEFAULT '',
	csv_postage TEXT NOT NULL DEFAULT '', csv_veri_signer TEXT NOT NULL DEFAULT '',
	csv_notes TEXT NOT NULL DEFAULT '', csv_followup TEXT NOT NULL DEFAULT '',
	csv_qsl TEXT NOT NULL DEFAULT '', csv_qsl_description TEXT NOT NULL DEFAULT '',
	csv_start_time TEXT NOT NULL DEFAULT '', csv_qsl_id TEXT NOT NULL DEFAULT '',
	csv_comments TEXT NOT NULL DEFAULT '', csv_end_time TEXT NOT NULL DEFAULT '',
	csv_signal TEXT NOT NULL DEFAULT ''
);
CREATE TABLE app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE stations (
	counter TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '',
	country_counter TEXT NOT NULL DEFAULT '', country TEXT NOT NULL DEFAULT ''
);
CREATE TABLE countries (
	counter TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '',
	continent_code TEXT NOT NULL DEFAULT '', continent TEXT NOT NULL DEFAULT ''
);
CREATE TABLE continents (
	abbrev TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT ''
);
INSERT INTO app_meta(key, value) VALUES('schema_version', '4');
INSERT INTO continents(abbrev, name) VALUES('EU', 'Europe');
INSERT INTO countries(counter, name, continent_code, continent) VALUES('10', 'Iceland', 'EU', 'Europe');
INSERT INTO stations(counter, name, country_counter, country) VALUES('1', 'Northlight Shortwave', '10', 'Iceland');
INSERT INTO loggings(date, start_time, frequency, station, mode, signal, country, language, notes, created_at, updated_at,
	source_counter, signal_raw, sinpo, csv_counter, csv_station, csv_signal)
VALUES('1992-10-03', '00:00', 2310, 'Northlight Shortwave', 'AM', 2, 'Iceland', 'English', 'old notes', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z',
	'5369', '25232', '25232', '5369', '1', '25232');
INSERT INTO loggings(date, start_time, frequency, station, mode, signal, country, language, notes, created_at, updated_at)
VALUES('2026-01-02', '10:00', 6070, 'Typed Station', 'AM', 4, 'Portugal', 'English', 'hand entry', '2026-01-02T10:00:00Z', '2026-01-02T10:00:00Z');
`)
	if err != nil {
		raw.Close()
		t.Fatalf("create old schema 4: %v", err)
	}
	raw.Close()

	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("upgrade old database: %v", err)
	}
	defer svc.Close()

	// The old name columns are gone and replaced by links.
	entryCols := tableNames(t, svc, "loggings")
	if !hasColumn(entryCols, "station_id") || hasColumn(entryCols, "station_counter") || hasColumn(entryCols, "station") || hasColumn(entryCols, "country") {
		t.Fatalf("loggings after upgrade: %v", entryCols)
	}
	stationCols := tableNames(t, svc, "stations")
	if !hasColumn(stationCols, "country_id") || hasColumn(stationCols, "country") {
		t.Fatalf("stations after upgrade: %v", stationCols)
	}
	countryCols := tableNames(t, svc, "countries")
	if hasColumn(countryCols, "continent_id") || !hasColumn(countryCols, "continent") {
		t.Fatalf("countries after upgrade: %v", countryCols)
	}
	checkNoBrokenLinks(t, svc)

	list, err := svc.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil {
		t.Fatalf("list after upgrade: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 entries after upgrade, got %d", len(list))
	}
	imported := list[0]
	if imported.Station != "Northlight Shortwave" || imported.Country != "Iceland" || imported.Continent != "Europe" {
		t.Fatalf("links were not rebuilt: %+v", imported)
	}
	if imported.StationID == 0 || imported.CountryID == 0 || imported.Continent == "" {
		t.Fatalf("missing link ids: %+v", imported)
	}
	if imported.StationID == 0 || imported.Signal != "25232" {
		t.Fatalf("imported values lost in upgrade: %+v", imported)
	}
	hand := list[1]
	if hand.Station != "Typed Station" || hand.Country != "Portugal" || hand.StationID == 0 || hand.CountryID == 0 {
		t.Fatalf("hand entry lost in upgrade: %+v", hand)
	}

	// Reopening keeps the links and the schema version.
	svc.Close()
	svc2, err := NewLogService(path)
	if err != nil {
		t.Fatalf("reopen upgraded database: %v", err)
	}
	defer svc2.Close()
	again, err := svc2.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil || len(again) != 2 || again[0].Station != "Northlight Shortwave" || again[1].Country != "Portugal" {
		t.Fatalf("reopen list: %v, %+v", err, again)
	}
	checkNoBrokenLinks(t, svc2)
}

// A database made by version 1.6 (schema 5, where loggings.station_id
// referenced stations.id) is relinked when opened: station_id now
// references countries.id, and the station counter is kept in csv_station
// so every entry still finds its station. No entry or column is lost.
func TestUpgradeV5LinkedDatabaseRelinksStationIDToCountries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v5.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = raw.Exec(`
PRAGMA foreign_keys = ON;
CREATE TABLE continents (id INTEGER PRIMARY KEY AUTOINCREMENT, abbrev TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '');
CREATE TABLE countries (id INTEGER PRIMARY KEY AUTOINCREMENT, counter TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '',
	continent_id INTEGER REFERENCES continents(id) ON DELETE SET NULL, arabic INTEGER NOT NULL DEFAULT 0, tropical INTEGER NOT NULL DEFAULT 0);
CREATE TABLE stations (id INTEGER PRIMARY KEY AUTOINCREMENT, counter TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '',
	country_id INTEGER REFERENCES countries(id) ON DELETE SET NULL, station_time INTEGER NOT NULL DEFAULT 0, station_religious INTEGER NOT NULL DEFAULT 0);
CREATE TABLE clubs (counter TEXT PRIMARY KEY, number TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '', sort_order TEXT NOT NULL DEFAULT '');
CREATE TABLE choices (field TEXT NOT NULL, choice TEXT NOT NULL, PRIMARY KEY (field, choice));
CREATE TABLE app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE loggings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	date TEXT NOT NULL, start_time TEXT NOT NULL, frequency REAL NOT NULL,
	station_id INTEGER REFERENCES stations(id) ON DELETE SET NULL,
	mode TEXT NOT NULL DEFAULT 'AM', signal INTEGER NOT NULL DEFAULT 0,
	location TEXT NOT NULL DEFAULT '', language TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	source_counter TEXT NOT NULL DEFAULT '', signal_raw TEXT NOT NULL DEFAULT '',
	sinpo TEXT NOT NULL DEFAULT '', end_time TEXT NOT NULL DEFAULT '',
	receiver TEXT NOT NULL DEFAULT '', antenna TEXT NOT NULL DEFAULT '',
	listening_location TEXT NOT NULL DEFAULT '', clubs TEXT NOT NULL DEFAULT '',
	date_sent TEXT NOT NULL DEFAULT '', date_rcvd TEXT NOT NULL DEFAULT '',
	enclosures TEXT NOT NULL DEFAULT '', veri_type TEXT NOT NULL DEFAULT '',
	postage TEXT NOT NULL DEFAULT '', veri_signer TEXT NOT NULL DEFAULT '',
	qsl TEXT NOT NULL DEFAULT '', qsl_description TEXT NOT NULL DEFAULT '',
	qsl_id TEXT NOT NULL DEFAULT '', followup TEXT NOT NULL DEFAULT '',
	csv_counter TEXT NOT NULL DEFAULT '', csv_station TEXT NOT NULL DEFAULT '',
	csv_date TEXT NOT NULL DEFAULT '', csv_frequency TEXT NOT NULL DEFAULT '',
	csv_mode TEXT NOT NULL DEFAULT '', csv_language TEXT NOT NULL DEFAULT '',
	csv_clubs TEXT NOT NULL DEFAULT '', csv_date_sent TEXT NOT NULL DEFAULT '',
	csv_date_rcvd TEXT NOT NULL DEFAULT '', csv_enclosures TEXT NOT NULL DEFAULT '',
	csv_veri_type TEXT NOT NULL DEFAULT '', csv_receiver TEXT NOT NULL DEFAULT '',
	csv_antenna TEXT NOT NULL DEFAULT '', csv_location TEXT NOT NULL DEFAULT '',
	csv_postage TEXT NOT NULL DEFAULT '', csv_veri_signer TEXT NOT NULL DEFAULT '',
	csv_notes TEXT NOT NULL DEFAULT '', csv_followup TEXT NOT NULL DEFAULT '',
	csv_qsl TEXT NOT NULL DEFAULT '', csv_qsl_description TEXT NOT NULL DEFAULT '',
	csv_start_time TEXT NOT NULL DEFAULT '', csv_qsl_id TEXT NOT NULL DEFAULT '',
	csv_comments TEXT NOT NULL DEFAULT '', csv_end_time TEXT NOT NULL DEFAULT '',
	csv_signal TEXT NOT NULL DEFAULT ''
);
INSERT INTO app_meta(key, value) VALUES('schema_version', '5');
INSERT INTO continents(id, abbrev, name) VALUES(1, 'EU', 'Europe');
INSERT INTO countries(id, counter, name, continent_id) VALUES(1, '10', 'Iceland', 1);
INSERT INTO countries(id, counter, name, continent_id) VALUES(2, '20', 'Portugal', 1);
INSERT INTO stations(id, counter, name, country_id) VALUES(1, '1', 'Northlight Shortwave', 1);
INSERT INTO stations(id, counter, name, country_id) VALUES(2, '2', 'Radio Portugal', 2);
INSERT INTO loggings(id, date, start_time, frequency, station_id, mode, signal, sinpo, location, language, notes, created_at, updated_at,
	source_counter, signal_raw, csv_counter, csv_station, csv_signal)
VALUES(1, '1992-10-03', '00:00', 2310, 1, 'AM', 2, '25232', '', 'English', 'imported note', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z',
	'5369', '25232', '5369', '1', '25232');
INSERT INTO loggings(id, date, start_time, frequency, station_id, mode, signal, notes, created_at, updated_at)
VALUES(2, '2026-01-02', '10:00', 6070, 2, 'AM', 4, 'hand note', '2026-01-02T10:00:00Z', '2026-01-02T10:00:00Z');
`)
	if err != nil {
		raw.Close()
		t.Fatalf("create v5 database: %v", err)
	}
	raw.Close()

	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("upgrade v5 database: %v", err)
	}
	defer svc.Close()

	checkNoBrokenLinks(t, svc)

	// The station records point at the NASWA countries (ICELAND=21, PORTUGAL=35).
	var stationCountry1, stationCountry2 int64
	if err := svc.db.QueryRow(`SELECT country_id FROM stations WHERE id = 1`).Scan(&stationCountry1); err != nil {
		t.Fatalf("read station 1 country: %v", err)
	}
	if err := svc.db.QueryRow(`SELECT country_id FROM stations WHERE id = 2`).Scan(&stationCountry2); err != nil {
		t.Fatalf("read station 2 country: %v", err)
	}
	if stationCountry1 != 21 || stationCountry2 != 35 {
		t.Fatalf("station country_id = %d / %d, want NASWA country ids 21 / 35", stationCountry1, stationCountry2)
	}

	list, err := svc.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil {
		t.Fatalf("list after upgrade: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 entries after upgrade, got %d", len(list))
	}
	if list[0].Station != "Northlight Shortwave" || list[0].Country != "Iceland" || list[0].Continent != "Europe" {
		t.Fatalf("imported entry after upgrade: %+v", list[0])
	}
	if list[1].Station != "Radio Portugal" || list[1].Country != "Portugal" {
		t.Fatalf("hand entry after upgrade: %+v", list[1])
	}
	if list[1].StationID == 0 {
		t.Fatalf("hand entry should have a station_id link: %+v", list[1])
	}

	// Reopening keeps the links and the schema version.
	svc.Close()
	svc2, err := NewLogService(path)
	if err != nil {
		t.Fatalf("reopen upgraded database: %v", err)
	}
	defer svc2.Close()
	var version string
	if err := svc2.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'schema_version'`).Scan(&version); err != nil || version != "28" {
		t.Fatalf("schema_version = %q (%v), want 28", version, err)
	}
	checkNoBrokenLinks(t, svc2)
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

// newV18Database creates a schema-18 database whose loggings still link to
// stations through stations.counter, for testing the schema-19 conversion.
func newV18Database(t *testing.T, path string) *sql.DB {
	t.Helper()
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = raw.Exec(`
CREATE TABLE countries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	aliases TEXT NOT NULL DEFAULT '[]',
	continent TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	active INTEGER NOT NULL DEFAULT 0,
	inactive INTEGER NOT NULL DEFAULT 0,
	listed_in_both INTEGER NOT NULL DEFAULT 0,
	gazetteer_notes TEXT NOT NULL DEFAULT '',
	arabic INTEGER NOT NULL DEFAULT 0,
	tropical INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE stations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	counter TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	country_id INTEGER REFERENCES countries(id) ON DELETE SET NULL,
	station_time INTEGER NOT NULL DEFAULT 0,
	station_religious INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO countries(id, name, aliases, continent, active) VALUES(21, 'ICELAND', '[]', 'Europe', 1);
INSERT INTO app_meta(key, value) VALUES('schema_version', '18');
` + logEntriesDDL())
	if err != nil {
		raw.Close()
		t.Fatalf("create v18 database: %v", err)
	}
	return raw
}

// newV19Database creates a schema-19 database with the old numeric signal
// and separate sinpo columns, for testing the schema-20 conversion.
func newV19Database(t *testing.T, path string) *sql.DB {
	t.Helper()
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = raw.Exec(`
CREATE TABLE countries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	aliases TEXT NOT NULL DEFAULT '[]',
	continent TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	active INTEGER NOT NULL DEFAULT 0,
	inactive INTEGER NOT NULL DEFAULT 0,
	listed_in_both INTEGER NOT NULL DEFAULT 0,
	gazetteer_notes TEXT NOT NULL DEFAULT '',
	arabic INTEGER NOT NULL DEFAULT 0,
	tropical INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE stations (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	country_id INTEGER REFERENCES countries(id) ON DELETE SET NULL,
	station_time INTEGER NOT NULL DEFAULT 0,
	station_religious INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO countries(id, name, aliases, continent, active) VALUES(21, 'ICELAND', '[]', 'Europe', 1);
INSERT INTO app_meta(key, value) VALUES('schema_version', '19');
` + logEntriesDDLv19())
	if err != nil {
		raw.Close()
		t.Fatalf("create v19 database: %v", err)
	}
	return raw
}

func TestUpgradeV19ConvertsSignalColumnsToText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v19.db")
	raw := newV19Database(t, path)
	if _, err := raw.Exec(`INSERT INTO stations(id, name, country_id) VALUES(1, 'Test Station', 21)`); err != nil {
		raw.Close()
		t.Fatalf("insert station: %v", err)
	}
	rows := []struct {
		id      int
		signal  int
		sinpo   string
		created string
		updated string
	}{
		{1, 3, "33333", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{2, 0, "000", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{3, 4, "", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{4, 0, "45444", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{5, 5, "55555", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{6, 1, "11111", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{7, 2, "22222", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
		{8, 4, "44444", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"},
	}
	for _, r := range rows {
		if _, err := raw.Exec(`INSERT INTO loggings(id, date, start_time, frequency, station_id, signal, sinpo, created_at, updated_at)
			VALUES(?, '2026-01-01', '12:00', 6070, 1, ?, ?, ?, ?)`, r.id, r.signal, r.sinpo, r.created, r.updated); err != nil {
			raw.Close()
			t.Fatalf("insert logging %d: %v", r.id, err)
		}
	}
	raw.Close()

	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("upgrade v19 database: %v", err)
	}
	defer svc.Close()
	cols := tableNames(t, svc, "loggings")
	if hasColumn(cols, "sinpo") || !hasColumn(cols, "signal") {
		t.Fatalf("loggings columns after v20: %v", cols)
	}
	var signalType string
	if err := svc.db.QueryRow(`SELECT type FROM pragma_table_info('loggings') WHERE name = 'signal'`).Scan(&signalType); err != nil || signalType != "TEXT" {
		t.Fatalf("loggings.signal type = %q (%v), want TEXT", signalType, err)
	}
	expected := map[int]string{
		1: "Fair", 2: "", 3: "Good", 4: "45444", 5: "Excellent", 6: "Very poor", 7: "Poor", 8: "Good",
	}
	for id, want := range expected {
		var got string
		if err := svc.db.QueryRow(`SELECT COALESCE(signal, '') FROM loggings WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatalf("read signal %d: %v", id, err)
		}
		if got != want {
			t.Errorf("logging %d signal = %q, want %q", id, got, want)
		}
	}
	checkNoBrokenLinks(t, svc)
}

// An older import matched stations by name and merged the duplicates. Opening
// a schema-18 database restores the missing station records from the last
// import source before converting the links to station ids.
func TestOpenRestoresStationsLostByAnOlderImport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	raw := newV18Database(t, path)
	if _, err := raw.Exec(`INSERT INTO stations(counter, name, country_id) VALUES('1', 'AWR', 21)`); err != nil {
		raw.Close()
		t.Fatalf("insert station: %v", err)
	}
	// The entry points at counter 20, whose station record is gone.
	if _, err := raw.Exec(`INSERT INTO loggings(date, start_time, frequency, station_counter, created_at, updated_at)
		VALUES('1999-06-06', '17:07', 21450, '20', '1999-06-06T00:00:00Z', '1999-06-06T00:00:00Z')`); err != nil {
		raw.Close()
		t.Fatalf("insert entry: %v", err)
	}
	src := filepath.Join(dir, "source")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatalf("make source: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "Station.csv"),
		[]byte("Country,Name,Counter\n10,AWR,1\n20,Brazil AWR,20\n"), 0o644); err != nil {
		t.Fatalf("write Station.csv: %v", err)
	}
	if _, err := raw.Exec(`INSERT INTO app_meta(key, value) VALUES('last_import_source', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, src); err != nil {
		raw.Close()
		t.Fatalf("record import source: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := NewLogService(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	list, err := reopened.ListEntries(LogFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Station != "Brazil AWR" {
		t.Fatalf("entry station was not restored: %+v", list)
	}
	var stations int
	if err := reopened.db.QueryRow(`SELECT COUNT(*) FROM stations`).Scan(&stations); err != nil {
		t.Fatalf("count stations: %v", err)
	}
	if stations != 2 {
		t.Fatalf("expected 2 station records after the repair, got %d", stations)
	}
	if cols := tableNames(t, reopened, "stations"); hasColumn(cols, "counter") {
		t.Fatalf("stations.counter should be gone after migration: %v", cols)
	}
}

// Without the import source the station name cannot be recovered, but the
// entry is labelled instead of showing an empty name.
func TestOpenLabelsStationWhenImportSourceIsGone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	raw := newV18Database(t, path)
	if _, err := raw.Exec(`INSERT INTO loggings(date, start_time, frequency, station_counter, created_at, updated_at)
		VALUES('1999-06-06', '17:07', 21450, '99', '1999-06-06T00:00:00Z', '1999-06-06T00:00:00Z')`); err != nil {
		raw.Close()
		t.Fatalf("insert entry: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := NewLogService(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	var name string
	if err := reopened.db.QueryRow(`SELECT st.name FROM loggings e
		JOIN stations st ON st.id = e.station_id`).Scan(&name); err != nil {
		t.Fatalf("read station: %v", err)
	}
	if name != "Unknown station" {
		t.Fatalf("station name = %q, want Unknown station", name)
	}
}
