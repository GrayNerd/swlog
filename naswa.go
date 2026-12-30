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

// seedNASWACountries populates a fresh database with the embedded NASWA
// country list and the built-in legacy name mappings.
func seedNASWACountries(db sqlExecer) error {
	countries, err := loadNASWACountries()
	if err != nil {
		return err
	}
	nameToID := make(map[string]int64, len(countries))
	for _, c := range countries {
		name := ProperCountryName(strings.TrimSpace(c.Name))
		aliases, _ := json.Marshal(c.Aliases)
		if len(c.Aliases) == 0 {
			aliases = []byte("[]")
		}
		if _, err := db.Exec(`INSERT INTO countries
			(id, name, aliases, continent, status, active, inactive, listed_in_both, gazetteer_notes, arabic, tropical, utility)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0)`,
			c.ID, name, string(aliases), c.Continent, c.Status,
			boolInt(c.Active), boolInt(c.Inactive), boolInt(c.ListedInBoth), c.GazetteerNotes); err != nil {
			return fmt.Errorf("insert NASWA country %s: %w", name, err)
		}
		nameToID[countryMatchKey(name)] = int64(c.ID)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, oldName := range sortedStringKeys(legacyCountryToNASWA) {
		targetName := legacyCountryToNASWA[oldName]
		if targetName == "" {
			continue
		}
		targetID := nameToID[countryMatchKey(targetName)]
		if targetID == 0 {
			continue
		}
		if _, err := db.Exec(`INSERT INTO country_mappings(station_key, display_name, country_id, created_at)
			VALUES('', ?, ?, ?)
			ON CONFLICT(station_key, display_name) DO UPDATE SET country_id = excluded.country_id`,
			oldName, targetID, now); err != nil {
			return fmt.Errorf("save country mapping %s: %w", oldName, err)
		}
	}
	for _, item := range legacyStationCountryOverrides {
		targetID := nameToID[countryMatchKey(item.Target)]
		if targetID == 0 {
			continue
		}
		if _, err := db.Exec(`INSERT INTO country_mappings(station_key, display_name, country_id, created_at)
			VALUES(?, ?, ?, ?)
			ON CONFLICT(station_key, display_name) DO UPDATE SET country_id = excluded.country_id`,
			countryMatchKey(item.Station), item.Country, targetID, now); err != nil {
			return fmt.Errorf("save station country mapping %s: %w", item.Station, err)
		}
	}
	return nil
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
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
