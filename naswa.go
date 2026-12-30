package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// naswaRadioCountryListJSON embeds the NASWA Radio Country List 2026 so every
// build (production, development and tests) has the same canonical country
// database without depending on a file next to the binary.
//
//go:embed naswa_radio_country_list_2026.json
var naswaRadioCountryListJSON []byte

type NASWACountry struct {
	ID             int      `json:"id"`
	Name           string   `json:"name"`
	Aliases        []string `json:"aliases"`
	Continent      string   `json:"continent"`
	ContinentCode  string   `json:"continent_code"`
	Status         string   `json:"status"`
	Active         bool     `json:"active"`
	Inactive       bool     `json:"inactive"`
	ListedInBoth   bool     `json:"listed_in_both"`
	GazetteerNotes string   `json:"gazetteer_notes"`
}

type naswaFile struct {
	Countries []NASWACountry `json:"countries"`
}

var (
	naswaOnce      sync.Once
	naswaCountries []NASWACountry
	naswaErr       error
)

func loadNASWACountries() ([]NASWACountry, error) {
	naswaOnce.Do(func() {
		var f naswaFile
		if err := json.Unmarshal(naswaRadioCountryListJSON, &f); err != nil {
			naswaErr = fmt.Errorf("read embedded NASWA country list: %w", err)
			return
		}
		if len(f.Countries) == 0 {
			naswaErr = fmt.Errorf("embedded NASWA country list is empty")
			return
		}
		naswaCountries = f.Countries
	})
	return naswaCountries, naswaErr
}

// countryMatchKey normalises a country or station name for mapping lookups:
// accents and punctuation are ignored, case is folded and whitespace is
// collapsed. This makes "Cote d'Ivoire", "COTE D'IVOIRE" and "cote d ivoire"
// the same key, and also strips stray leading characters such as "?Kenya".
func countryMatchKey(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	lastSpace := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// legacyCountryKeyMap indexes legacyCountryToNASWA by normalised key.
var (
	legacyKeyOnce sync.Once
	legacyKeyMap  map[string]string
)

func legacyTargetName(oldName string) string {
	legacyKeyOnce.Do(func() {
		legacyKeyMap = make(map[string]string, len(legacyCountryToNASWA))
		for name, target := range legacyCountryToNASWA {
			legacyKeyMap[countryMatchKey(name)] = target
		}
	})
	if target, ok := legacyCountryToNASWA[oldName]; ok {
		return target
	}
	return legacyKeyMap[countryMatchKey(oldName)]
}

func legacyStationTarget(oldCountry, stationName string) string {
	ck, sk := countryMatchKey(oldCountry), countryMatchKey(stationName)
	for _, item := range legacyStationCountryOverrides {
		if countryMatchKey(item.Country) == ck && countryMatchKey(item.Station) == sk {
			return item.Target
		}
	}
	return ""
}

// stationNameCountryOverride applies station-name based NASWA country rules
// that are independent of the old country text (for example every station
// with "Lvov" in its name is in UKRAINE).
func stationNameCountryOverride(stationName string) string {
	sk := " " + countryMatchKey(stationName) + " "
	if strings.Contains(sk, " lvov ") {
		return "UKRAINE"
	}
	return ""
}

// naswaCountriesDDL is the new country table: one row per NASWA radio country,
// with the JSON id used as the primary key so mappings stay stable.
const naswaCountriesDDL = `
CREATE TABLE IF NOT EXISTS countries_new (
	id              INTEGER PRIMARY KEY,
	name            TEXT NOT NULL DEFAULT '',
	aliases         TEXT NOT NULL DEFAULT '[]',
	continent       TEXT NOT NULL DEFAULT '',
	status          TEXT NOT NULL DEFAULT '',
	active          INTEGER NOT NULL DEFAULT 0,
	inactive        INTEGER NOT NULL DEFAULT 0,
	listed_in_both  INTEGER NOT NULL DEFAULT 0,
	gazetteer_notes TEXT NOT NULL DEFAULT '',
	arabic          INTEGER NOT NULL DEFAULT 0,
	tropical        INTEGER NOT NULL DEFAULT 0
);`

const countryMappingsDDL = `
CREATE TABLE IF NOT EXISTS country_mappings (
	station_key  TEXT NOT NULL DEFAULT '',
	display_name TEXT NOT NULL DEFAULT '',
	country_id   INTEGER NOT NULL REFERENCES countries(id) ON DELETE CASCADE,
	created_at   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (station_key, display_name)
);`

// migrateNASWACountries replaces the old SWLog Country table with the NASWA
// list, remaps every station and logging to a NASWA country, and saves all
// legacy name mappings for future imports and station entries.
func (s *LogService) migrateNASWACountries() error {
	countries, err := loadNASWACountries()
	if err != nil {
		return err
	}

	// Read the old country table and its references before replacing it.
	oldCountries := map[int64]string{}
	oldCountryIDs := []int64{}
	if ok, _ := s.tableExists("countries"); ok {
		rows, err := s.db.Query(`SELECT id, name FROM countries ORDER BY id`)
		if err != nil {
			return fmt.Errorf("read old countries: %w", err)
		}
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return fmt.Errorf("read old country: %w", err)
			}
			oldCountries[id] = name
			oldCountryIDs = append(oldCountryIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	type oldStation struct {
		ID           int64
		Name         string
		OldCountryID int64
	}
	var oldStations []oldStation
	if ok, _ := s.tableExists("stations"); ok {
		rows, err := s.db.Query(`SELECT id, COALESCE(name, ''), COALESCE(country_id, 0) FROM stations`)
		if err != nil {
			return fmt.Errorf("read old stations: %w", err)
		}
		for rows.Next() {
			var st oldStation
			if err := rows.Scan(&st.ID, &st.Name, &st.OldCountryID); err != nil {
				rows.Close()
				return fmt.Errorf("read old station: %w", err)
			}
			oldStations = append(oldStations, st)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	type oldEntry struct {
		ID             int64
		OldCountryID   int64
		StationCounter string
	}
	var oldEntries []oldEntry
	hasEntryStationID := false
	if ok, _ := s.tableExists("loggings"); ok {
		if cols, cerr := s.tableColumns("loggings"); cerr == nil {
			hasEntryStationID = cols["station_id"]
		}
		stationExpr := "0"
		if hasEntryStationID {
			stationExpr = "COALESCE(station_id, 0)"
		}
		rows, err := s.db.Query(`SELECT id, ` + stationExpr + `, COALESCE(station_counter, '') FROM loggings`)
		if err != nil {
			return fmt.Errorf("read old entries: %w", err)
		}
		for rows.Next() {
			var e oldEntry
			if err := rows.Scan(&e.ID, &e.OldCountryID, &e.StationCounter); err != nil {
				rows.Close()
				return fmt.Errorf("read old entry: %w", err)
			}
			oldEntries = append(oldEntries, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	// Build clean name -> JSON id lookups.
	nameToID := map[string]int64{}
	for _, c := range countries {
		nameToID[strings.TrimSpace(c.Name)] = int64(c.ID)
	}
	naswaNameByID := map[int64]string{}
	for _, c := range countries {
		naswaNameByID[int64(c.ID)] = c.Name
	}
	targetIDFor := func(name string) int64 {
		name = strings.TrimSpace(name)
		if name == "" {
			return 0
		}
		return nameToID[name]
	}

	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare country migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start country migration: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(lookupTablesDDL); err != nil {
		return fmt.Errorf("ensure lookup tables: %w", err)
	}

	if _, err := tx.Exec(naswaCountriesDDL); err != nil {
		return fmt.Errorf("create NASWA country table: %w", err)
	}
	for _, c := range countries {
		aliases, _ := json.Marshal(c.Aliases)
		if len(c.Aliases) == 0 {
			aliases = []byte("[]")
		}
		if _, err := tx.Exec(`INSERT INTO countries_new
			(id, name, aliases, continent, status, active, inactive, listed_in_both, gazetteer_notes, arabic, tropical)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0)`,
			c.ID, c.Name, string(aliases), c.Continent,
			c.Status, boolInt(c.Active), boolInt(c.Inactive), boolInt(c.ListedInBoth), c.GazetteerNotes); err != nil {
			return fmt.Errorf("insert NASWA country %s: %w", c.Name, err)
		}
	}

	oldCountryDefaultNewID := map[int64]int64{}
	for _, oldID := range oldCountryIDs {
		oldName := oldCountries[oldID]
		var target int64
		if oldName != "" {
			target = targetIDFor(legacyTargetName(oldName))
			if target == 0 {
				target = resolveCountryAgainstNASWA(countries, oldName, "")
			}
		}
		oldCountryDefaultNewID[oldID] = target
	}

	stationNewCountry := map[int64]int64{}
	stationOldCountry := map[int64]int64{}
	stationByCounter := map[string]int64{}
	for _, st := range oldStations {
		stationOldCountry[st.ID] = st.OldCountryID
		oldName := oldCountries[st.OldCountryID]
		var target int64
		if override := stationNameCountryOverride(st.Name); override != "" {
			target = targetIDFor(override)
		}
		if target == 0 && oldName != "" {
			if override := legacyStationTarget(oldName, st.Name); override != "" {
				target = targetIDFor(override)
			}
		}
		if target == 0 {
			if oldName != "" {
				target = resolveCountryAgainstNASWA(countries, oldName, st.Name)
			}
		}
		if target == 0 {
			target = oldCountryDefaultNewID[st.OldCountryID]
		}
		stationNewCountry[st.ID] = target
		// Use the station's counter stored on the row too.
		var counter string
		if err := tx.QueryRow(`SELECT COALESCE(counter, '') FROM stations WHERE id = ?`, st.ID).Scan(&counter); err == nil && counter != "" {
			stationByCounter[counter] = st.ID
		}
	}

	// Update stations to the new NASWA country ids.
	for _, st := range oldStations {
		if _, err := tx.Exec(`UPDATE stations SET country_id = ? WHERE id = ?`,
			nullableID(stationNewCountry[st.ID]), st.ID); err != nil {
			return fmt.Errorf("remap station %d: %w", st.ID, err)
		}
	}
	// Update log entries: follow their station when it belongs to the same old
	// country (this splits ?Russia and Equatorial Guinea by station); otherwise
	// use the old country's default mapping.
	for _, e := range oldEntries {
		target := int64(0)
		if stID, ok := stationByCounter[strings.TrimSpace(e.StationCounter)]; ok && stationNewCountry[stID] > 0 &&
			stationOldCountry[stID] == e.OldCountryID {
			target = stationNewCountry[stID]
		} else {
			target = oldCountryDefaultNewID[e.OldCountryID]
		}
		if hasEntryStationID {
			if _, err := tx.Exec(`UPDATE loggings SET station_id = ? WHERE id = ?`, nullableID(target), e.ID); err != nil {
				return fmt.Errorf("remap logging %d: %w", e.ID, err)
			}
		}
	}

	if _, err := tx.Exec(`DROP TABLE countries`); err != nil {
		return fmt.Errorf("replace old country table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE countries_new RENAME TO countries`); err != nil {
		return fmt.Errorf("rename NASWA country table: %w", err)
	}
	if _, err := tx.Exec(`
CREATE INDEX IF NOT EXISTS idx_countries_name ON countries(name COLLATE NOCASE);
CREATE TABLE IF NOT EXISTS country_mappings (
	station_key  TEXT NOT NULL DEFAULT '',
	display_name TEXT NOT NULL DEFAULT '',
	country_id   INTEGER NOT NULL REFERENCES countries(id) ON DELETE CASCADE,
	created_at   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (station_key, display_name)
);`); err != nil {
		return fmt.Errorf("create country mapping table: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	// Save every legacy country name -> NASWA match, plus station-specific
	// matches for the two old countries that span several NASWA entries.
	for _, oldName := range sortedStringKeys(legacyCountryToNASWA) {
		targetName := legacyCountryToNASWA[oldName]
		if targetName == "" {
			continue
		}
		targetID := targetIDFor(targetName)
		if targetID == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO country_mappings(station_key, display_name, country_id, created_at)
			VALUES('', ?, ?, ?)
			ON CONFLICT(station_key, display_name) DO UPDATE SET country_id = excluded.country_id`,
			oldName, targetID, now); err != nil {
			return fmt.Errorf("save country mapping %s: %w", oldName, err)
		}
	}
	for _, item := range legacyStationCountryOverrides {
		targetID := targetIDFor(item.Target)
		if targetID == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO country_mappings(station_key, display_name, country_id, created_at)
			VALUES(?, ?, ?, ?)
			ON CONFLICT(station_key, display_name) DO UPDATE SET country_id = excluded.country_id`,
			countryMatchKey(item.Station), item.Country, targetID, now); err != nil {
			return fmt.Errorf("save station country mapping %s: %w", item.Station, err)
		}
	}
	_ = naswaNameByID

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish country migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// resolveCountryAgainstNASWA matches a raw country text against the NASWA
// list in memory: primary names first, then aliases, then the built-in legacy
// SWLog country map. A station-specific legacy override wins first.
func resolveCountryAgainstNASWA(countries []NASWACountry, country, station string) int64 {
	key := countryMatchKey(country)
	if key == "" {
		return 0
	}
	if station != "" {
		override := stationNameCountryOverride(station)
		if override == "" {
			override = legacyStationTarget(country, station)
		}
		if override != "" {
			for _, c := range countries {
				if strings.TrimSpace(c.Name) == override {
					return int64(c.ID)
				}
			}
		}
	}
	for _, c := range countries {
		if countryMatchKey(c.Name) == key {
			return int64(c.ID)
		}
	}
	var aliasMatches []int64
	for _, c := range countries {
		for _, a := range c.Aliases {
			if countryMatchKey(a) == key {
				aliasMatches = append(aliasMatches, int64(c.ID))
				break
			}
		}
	}
	if len(aliasMatches) == 1 {
		return aliasMatches[0]
	}
	targetName := legacyTargetName(country)
	if targetName != "" {
		tkey := countryMatchKey(targetName)
		for _, c := range countries {
			if countryMatchKey(c.Name) == tkey {
				return int64(c.ID)
			}
		}
	}
	return 0
}

func lookupCountryMapping(db sqlExecer, countryKey, stationKey string) (int64, error) {
	key := countryMatchKey(countryKey)
	if key == "" {
		return 0, nil
	}
	rows, err := db.Query(`SELECT station_key, display_name, country_id FROM country_mappings WHERE station_key = ?`, stationKey)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var sk, display string
		var id int64
		if err := rows.Scan(&sk, &display, &id); err != nil {
			return 0, err
		}
		if countryMatchKey(display) == key {
			return id, nil
		}
	}
	return 0, rows.Err()
}

func isNoRowsError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no rows in result set")
}

// resolveCountryByStation finds the NASWA country id for raw country text,
// consulting saved mappings first (station-specific then general), then NASWA
// names and aliases, then the built-in legacy SWLog mappings.
func resolveCountryByStation(db sqlExecer, country, station string) (int64, error) {
	key := countryMatchKey(country)
	if key == "" {
		return 0, nil
	}
	if station != "" {
		if override := stationNameCountryOverride(station); override != "" {
			var id int64
			if err := db.QueryRow(`SELECT id FROM countries WHERE name = ? COLLATE NOCASE`, override).Scan(&id); err == nil && id > 0 {
				return id, nil
			}
		}
		id, err := lookupCountryMapping(db, key, countryMatchKey(station))
		if err != nil {
			return 0, err
		}
		if id > 0 {
			return id, nil
		}
	}
	if id, err := lookupCountryMapping(db, key, ""); err != nil {
		return 0, err
	} else if id > 0 {
		return id, nil
	}

	rows, err := db.Query(`SELECT id, name, aliases FROM countries`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type countryRow struct {
		id      int64
		name    string
		aliases string
	}
	var list []countryRow
	for rows.Next() {
		var c countryRow
		if err := rows.Scan(&c.id, &c.name, &c.aliases); err != nil {
			return 0, err
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	// Exact primary name first.
	for _, c := range list {
		if countryMatchKey(c.name) == key {
			return c.id, nil
		}
	}
	// Unique alias match.
	var aliasMatches []int64
	for _, c := range list {
		var aliases []string
		_ = json.Unmarshal([]byte(c.aliases), &aliases)
		for _, a := range aliases {
			if countryMatchKey(a) == key {
				aliasMatches = append(aliasMatches, c.id)
				break
			}
		}
	}
	if len(aliasMatches) == 1 {
		return aliasMatches[0], nil
	}
	// Built-in legacy map (fresh databases or names not saved yet).
	targetName := legacyTargetName(country)
	if targetName != "" {
		tkey := countryMatchKey(targetName)
		for _, c := range list {
			if countryMatchKey(c.name) == tkey {
				return c.id, nil
			}
		}
	}
	return 0, nil
}

// saveCountryMapping records a raw country name -> NASWA country match so it
// is reused automatically in later CSV imports and station entries.
func saveCountryMapping(db sqlExecer, source, station string, countryID int64) error {
	key := countryMatchKey(source)
	if key == "" || countryID <= 0 {
		return nil
	}
	stationKey := ""
	if station != "" {
		stationKey = countryMatchKey(station)
	}
	display := strings.TrimSpace(source)
	now := time.Now().UTC().Format(time.RFC3339)
	rows, err := db.Query(`SELECT rowid, display_name FROM country_mappings WHERE station_key = ?`, stationKey)
	if err != nil {
		return fmt.Errorf("read country mapping: %w", err)
	}
	var existingRowID int64
	for rows.Next() {
		var rowID int64
		var name string
		if err := rows.Scan(&rowID, &name); err != nil {
			rows.Close()
			return fmt.Errorf("read country mapping: %w", err)
		}
		if countryMatchKey(name) == key {
			existingRowID = rowID
			break
		}
	}
	rows.Close()
	if existingRowID > 0 {
		if _, err := db.Exec(`UPDATE country_mappings SET display_name = ?, country_id = ?, created_at = ? WHERE rowid = ?`,
			display, countryID, now, existingRowID); err != nil {
			return fmt.Errorf("save country mapping: %w", err)
		}
		return nil
	}
	if _, err := db.Exec(`INSERT INTO country_mappings(station_key, display_name, country_id, created_at)
		VALUES(?, ?, ?, ?)
		ON CONFLICT(station_key, display_name) DO UPDATE SET country_id = excluded.country_id, created_at = excluded.created_at`,
		stationKey, display, countryID, now); err != nil {
		return fmt.Errorf("save country mapping: %w", err)
	}
	return nil
}

// countryMatchesNameOrAlias reports whether text already matches the country
// name or one of its aliases, so no extra mapping row needs to be saved.
func countryMatchesNameOrAlias(db sqlExecer, text string, countryID int64) bool {
	key := countryMatchKey(text)
	if key == "" || countryID <= 0 {
		return false
	}
	var name, aliasJSON string
	err := db.QueryRow(`SELECT name, COALESCE(aliases, '[]') FROM countries WHERE id = ?`, countryID).Scan(&name, &aliasJSON)
	if err != nil {
		return false
	}
	if countryMatchKey(name) == key {
		return true
	}
	var aliases []string
	if err := json.Unmarshal([]byte(aliasJSON), &aliases); err != nil {
		return false
	}
	for _, alias := range aliases {
		if countryMatchKey(alias) == key {
			return true
		}
	}
	return false
}

// SaveCountryMapping stores a mapping from a user-entered/imported country
// name to a NASWA country record and returns it for future use.
func (s *LogService) SaveCountryMapping(alias string, countryID int64) error {
	if strings.TrimSpace(alias) == "" {
		return fmt.Errorf("enter a country name to map")
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM countries WHERE id = ?`, countryID).Scan(&n); err != nil {
		return fmt.Errorf("check NASWA country: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("the chosen NASWA country no longer exists")
	}
	return saveCountryMapping(s.db, alias, "", countryID)
}

// ResolveCountryName resolves raw country text to a NASWA country record using
// saved mappings, NASWA names/aliases and legacy SWLog mappings. It returns nil
// when no match is known.
func (s *LogService) ResolveCountryName(name string) (*CountryRecord, error) {
	id, err := resolveCountryByStation(s.db, name, "")
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, nil
	}
	rec, err := s.getCountryRecord(id)
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// UnresolvedCountriesError is returned when a CSV import contains country
// names that cannot be matched to the NASWA list yet. Callers can map them
// with SaveCountryMapping (or the interactive CLI prompt) and run the import
// again.
type UnresolvedCountriesError struct {
	Names []string
}

func (e *UnresolvedCountriesError) Error() string {
	return "unmapped countries need a NASWA match: " + strings.Join(e.Names, ", ")
}

// CountryMapping is one saved raw-name -> NASWA-country match.
type CountryMapping struct {
	SourceKey   string `json:"sourceKey"`
	StationKey  string `json:"stationKey"`
	CountryID   int64  `json:"countryId"`
	Country     string `json:"country"`
	DisplayName string `json:"displayName"`
	CreatedAt   string `json:"createdAt"`
}

// GetCountryMappings returns all saved country-name mappings.
func (s *LogService) GetCountryMappings() ([]CountryMapping, error) {
	rows, err := s.db.Query(`SELECT m.station_key, m.country_id, COALESCE(c.name, ''), m.display_name, m.created_at
		FROM country_mappings m LEFT JOIN countries c ON c.id = m.country_id
		ORDER BY m.station_key, m.display_name`)
	if err != nil {
		return nil, fmt.Errorf("read country mappings: %w", err)
	}
	defer rows.Close()
	out := []CountryMapping{}
	for rows.Next() {
		var m CountryMapping
		if err := rows.Scan(&m.StationKey, &m.CountryID, &m.Country, &m.DisplayName, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("read country mapping: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// migrateContinentToText replaces countries.continent_id (and the old
// continents lookup table) with the continent name stored directly in
// countries.continent.
func (s *LogService) migrateContinentToText() error {
	cols, err := s.tableColumns("countries")
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare continent migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start continent migration: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DROP TABLE IF EXISTS countries_new`); err != nil {
		return fmt.Errorf("prepare country table: %w", err)
	}
	if _, err := tx.Exec(naswaCountriesDDL); err != nil {
		return fmt.Errorf("create country table: %w", err)
	}
	continentExpr := "''"
	if cols["continent_id"] {
		var continentTable int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='continents'`).Scan(&continentTable)
		if continentTable > 0 {
			continentExpr = "COALESCE((SELECT name FROM continents WHERE id = countries.continent_id), '')"
		}
	} else if cols["continent"] {
		continentExpr = "COALESCE(continent, '')"
	}
	aliasExpr := "'[]'"
	if cols["aliases"] {
		aliasExpr = "COALESCE(aliases, '[]')"
	}
	textCol := func(name string) string {
		if cols[name] {
			return "COALESCE(" + name + ", '')"
		}
		return "''"
	}
	intCol := func(name string) string {
		if cols[name] {
			return "COALESCE(" + name + ", 0)"
		}
		return "0"
	}
	copySQL := `INSERT INTO countries_new
		(id, name, aliases, continent, status, active, inactive, listed_in_both, gazetteer_notes, arabic, tropical)
		SELECT id, ` + textCol("name") + `, ` + aliasExpr + `, ` + continentExpr + `,
		` + textCol("status") + `, ` + intCol("active") + `, ` + intCol("inactive") + `, ` + intCol("listed_in_both") + `,
		` + textCol("gazetteer_notes") + `, ` + intCol("arabic") + `, ` + intCol("tropical") + `
		FROM countries`
	if _, err := tx.Exec(copySQL); err != nil {
		return fmt.Errorf("copy countries: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE countries`); err != nil {
		return fmt.Errorf("replace country table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE countries_new RENAME TO countries`); err != nil {
		return fmt.Errorf("rename country table: %w", err)
	}
	if _, err := tx.Exec(`
CREATE INDEX IF NOT EXISTS idx_countries_name ON countries(name COLLATE NOCASE);`); err != nil {
		return fmt.Errorf("recreate country indexes: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE IF EXISTS continents`); err != nil {
		return fmt.Errorf("remove continents table: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish continent migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateDropCountryMappingSourceKey rebuilds country_mappings without
// its old source_key column. The key is derived from display_name instead.
func (s *LogService) migrateDropCountryMappingSourceKey() error {
	if ok, _ := s.tableExists("country_mappings"); !ok {
		return nil
	}
	cols, err := s.tableColumns("country_mappings")
	if err != nil {
		return err
	}
	if !cols["source_key"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare country mapping migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start country mapping migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS country_mappings_new`); err != nil {
		return fmt.Errorf("prepare country mapping table: %w", err)
	}
	if _, err := tx.Exec(`CREATE TABLE country_mappings_new (
		station_key  TEXT NOT NULL DEFAULT '',
		display_name TEXT NOT NULL DEFAULT '',
		country_id   INTEGER NOT NULL REFERENCES countries(id) ON DELETE CASCADE,
		created_at   TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (station_key, display_name)
	);`); err != nil {
		return fmt.Errorf("create country mapping table: %w", err)
	}
	// For station-specific rows the old display_name was "Country / Station";
	// keep just the country part so display_name is the country source again.
	if _, err := tx.Exec(`INSERT OR IGNORE INTO country_mappings_new(station_key, display_name, country_id, created_at)
		SELECT station_key,
			CASE
				WHEN station_key <> '' AND INSTR(display_name, ' / ') > 0 THEN SUBSTR(display_name, 1, INSTR(display_name, ' / ') - 1)
				ELSE display_name
			END,
			country_id, created_at
		FROM country_mappings`); err != nil {
		return fmt.Errorf("copy country mappings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE country_mappings`); err != nil {
		return fmt.Errorf("replace country mapping table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE country_mappings_new RENAME TO country_mappings`); err != nil {
		return fmt.Errorf("rename country mapping table: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish country mapping migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateDropCountryCounter rebuilds the countries table without its legacy
// counter column. Country references now use id everywhere.
func (s *LogService) migrateDropCountryCounter() error {
	cols, err := s.tableColumns("countries")
	if err != nil {
		return err
	}
	if !cols["counter"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare country counter migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start country counter migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS countries_new`); err != nil {
		return fmt.Errorf("prepare countries table: %w", err)
	}
	if _, err := tx.Exec(naswaCountriesDDL); err != nil {
		return fmt.Errorf("create countries table: %w", err)
	}
	textCol := func(name string) string {
		if cols[name] {
			return "COALESCE(" + name + ", '')"
		}
		return "''"
	}
	intCol := func(name string) string {
		if cols[name] {
			return "COALESCE(" + name + ", 0)"
		}
		return "0"
	}
	aliasExpr := "'[]'"
	if cols["aliases"] {
		aliasExpr = "COALESCE(aliases, '[]')"
	}
	copySQL := `INSERT INTO countries_new
		(id, name, aliases, continent, status, active, inactive, listed_in_both, gazetteer_notes, arabic, tropical)
		SELECT id, ` + textCol("name") + `, ` + aliasExpr + `, ` + textCol("continent") + `,
		` + textCol("status") + `, ` + intCol("active") + `, ` + intCol("inactive") + `, ` + intCol("listed_in_both") + `,
		` + textCol("gazetteer_notes") + `, ` + intCol("arabic") + `, ` + intCol("tropical") + `
		FROM countries`
	if _, err := tx.Exec(copySQL); err != nil {
		return fmt.Errorf("copy countries: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE countries`); err != nil {
		return fmt.Errorf("replace countries table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE countries_new RENAME TO countries`); err != nil {
		return fmt.Errorf("rename countries table: %w", err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_countries_name ON countries(name COLLATE NOCASE)`); err != nil {
		return fmt.Errorf("recreate country index: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish country counter migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}
