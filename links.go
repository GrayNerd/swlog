package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The logbook keeps its country, station and continent in separate records
// linked to each other instead of repeating names:
//
//	loggings.station_id    -> stations.id
//	stations.country_id    -> countries.id
//	countries.continent    -> continent name stored on the country record
//
// The legacy helper functions in this file that use stations.counter remain
// for upgrading old databases; current records are linked by numeric ids only.

// sqlExecer is implemented by both *sql.DB and *sql.Tx, so the record helpers
// work inside or outside a transaction.
type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func nullableID(id int64) any {
	if id > 0 {
		return id
	}
	return nil
}

// localCounterPrefix marks counters made up by this app for stations the
// listener types in by hand (for example "L1"). SWLog's own Station.Counter is
// a number, so a "L…" counter can never collide with an imported station.
const localCounterPrefix = "L"

// localCountryCounterPrefix is the same idea for countries added by hand.
const localCountryCounterPrefix = "LC"

// nextStationCounter returns the next unused local counter for stations.
func nextStationCounter(db sqlExecer) (string, error) {
	var maxNum int
	if err := db.QueryRow(`SELECT COALESCE(MAX(CAST(counter AS INTEGER)), 0) FROM stations`).Scan(&maxNum); err != nil {
		return "", err
	}
	for n := maxNum + 1; ; n++ {
		candidate := localCounterPrefix + strconv.Itoa(n)
		var exists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM stations WHERE counter = ?`, candidate).Scan(&exists); err != nil {
			return "", err
		}
		if exists == 0 {
			return candidate, nil
		}
	}
}

// ensureStationCounter makes sure a station record has a non-empty counter and
// returns it. The counter is what loggings.station_counter matches on.
func ensureStationCounter(db sqlExecer, stationID int64) (string, error) {
	var counter string
	if err := db.QueryRow(`SELECT COALESCE(counter, '') FROM stations WHERE id = ?`, stationID).Scan(&counter); err != nil {
		return "", err
	}
	if strings.TrimSpace(counter) != "" {
		return counter, nil
	}
	counter, err := nextStationCounter(db)
	if err != nil {
		return "", err
	}
	if _, err := db.Exec(`UPDATE stations SET counter = ? WHERE id = ?`, counter, stationID); err != nil {
		return "", err
	}
	return counter, nil
}

// findOrCreateContinent returns the id of the continent record for the given
// abbreviation (or name) and creates or updates it.
func findOrCreateContinent(db sqlExecer, abbrev, name string) (int64, error) {
	abbrev = strings.TrimSpace(abbrev)
	name = strings.TrimSpace(name)
	if abbrev == "" && name == "" {
		return 0, nil
	}
	var id int64
	var existingName string
	if abbrev != "" {
		err := db.QueryRow(`SELECT id, name FROM continents WHERE abbrev = ?`, abbrev).Scan(&id, &existingName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if id == 0 && name != "" {
		err := db.QueryRow(`SELECT id, name FROM continents WHERE name = ? COLLATE NOCASE ORDER BY id LIMIT 1`, name).Scan(&id, &existingName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if id != 0 {
		newName := name
		if newName == "" {
			newName = existingName
		}
		if _, err := db.Exec(`UPDATE continents SET abbrev = CASE WHEN abbrev = '' AND ? <> '' THEN ? ELSE abbrev END, name = ? WHERE id = ?`,
			abbrev, abbrev, newName, id); err != nil {
			return 0, err
		}
		return id, nil
	}
	res, err := db.Exec(`INSERT INTO continents(abbrev, name) VALUES(?, ?)`, abbrev, name)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// findOrCreateCountry returns the id of the country record for the given
// counter (or name) and links it to continentID when one is known.
func findOrCreateCountry(db sqlExecer, counter, name string, continentID int64) (int64, error) {
	counter = strings.TrimSpace(counter)
	name = strings.TrimSpace(name)
	if counter == "" && name == "" {
		return 0, nil
	}
	var id int64
	var existingName string
	if counter != "" {
		err := db.QueryRow(`SELECT id, name FROM countries WHERE counter = ?`, counter).Scan(&id, &existingName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	// Only match by name when no SWLog counter was given. A counter identifies
	// one exact old record; two countries or stations may share a name.
	if id == 0 && counter == "" && name != "" {
		err := db.QueryRow(`SELECT id, name FROM countries WHERE name = ? COLLATE NOCASE ORDER BY id LIMIT 1`, name).Scan(&id, &existingName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if id != 0 {
		newName := name
		if newName == "" {
			newName = existingName
		}
		if continentID != 0 {
			if _, err := db.Exec(`UPDATE countries SET counter = CASE WHEN counter = '' AND ? <> '' THEN ? ELSE counter END,
				name = ?, continent_id = ? WHERE id = ?`, counter, counter, newName, continentID, id); err != nil {
				return 0, err
			}
		} else {
			if _, err := db.Exec(`UPDATE countries SET counter = CASE WHEN counter = '' AND ? <> '' THEN ? ELSE counter END,
				name = ? WHERE id = ?`, counter, counter, newName, id); err != nil {
				return 0, err
			}
		}
		return id, nil
	}
	res, err := db.Exec(`INSERT INTO countries(counter, name, continent_id) VALUES(?, ?, ?)`,
		counter, name, nullableID(continentID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// findOrCreateStationByName returns the id of a station with this name and
// country, creating it when needed. Current schemas have no counter column.
func findOrCreateStationByName(db sqlExecer, name string, countryID int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, nil
	}
	var id int64
	var err error
	if countryID != 0 {
		err = db.QueryRow(`SELECT id FROM stations WHERE name = ? COLLATE NOCASE AND COALESCE(country_id, 0) = ? ORDER BY id LIMIT 1`,
			name, countryID).Scan(&id)
	} else {
		err = db.QueryRow(`SELECT id FROM stations WHERE name = ? COLLATE NOCASE ORDER BY id LIMIT 1`, name).Scan(&id)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if id != 0 {
		return id, nil
	}
	res, err := db.Exec(`INSERT INTO stations(name, country_id) VALUES(?, ?)`, name, nullableID(countryID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// findOrCreateStation returns the id of the station record for the given
// counter (or name) and links it to countryID when one is known. Every station
// record gets a non-empty counter.
func findOrCreateStation(db sqlExecer, counter, name string, countryID int64) (int64, error) {
	counter = strings.TrimSpace(counter)
	name = strings.TrimSpace(name)
	if counter == "" && name == "" {
		return 0, nil
	}
	var id int64
	var existingName string
	if counter != "" {
		err := db.QueryRow(`SELECT id, name FROM stations WHERE counter = ?`, counter).Scan(&id, &existingName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	// Only match by name when no SWLog counter was given. The old Station
	// table has several different records with the same name (for example AWR
	// in two countries), each with its own counter.
	if id == 0 && counter == "" && name != "" {
		err := db.QueryRow(`SELECT id, name FROM stations WHERE name = ? COLLATE NOCASE ORDER BY id LIMIT 1`, name).Scan(&id, &existingName)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if id != 0 {
		newName := name
		if newName == "" {
			newName = existingName
		}
		if countryID != 0 {
			if _, err := db.Exec(`UPDATE stations SET counter = CASE WHEN counter = '' AND ? <> '' THEN ? ELSE counter END,
				name = ?, country_id = ? WHERE id = ?`, counter, counter, newName, countryID, id); err != nil {
				return 0, err
			}
		} else {
			if _, err := db.Exec(`UPDATE stations SET counter = CASE WHEN counter = '' AND ? <> '' THEN ? ELSE counter END,
				name = ? WHERE id = ?`, counter, counter, newName, id); err != nil {
				return 0, err
			}
		}
		_, err := ensureStationCounter(db, id)
		return id, err
	}
	if counter == "" {
		var err error
		counter, err = nextStationCounter(db)
		if err != nil {
			return 0, err
		}
	}
	if name == "" {
		name = "Station " + counter
	}
	res, err := db.Exec(`INSERT INTO stations(counter, name, country_id) VALUES(?, ?, ?)`,
		counter, name, nullableID(countryID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// resolveEntryStation finds or creates the station record for a log entry
// being saved from the editor. It returns the country record id and the
// station record id (the value stored in loggings.station_id).
func resolveEntryStation(db sqlExecer, e *LogEntry) (countryID int64, stationID int64, err error) {
	// Countries are the NASWA radio countries; raw names and saved aliases are
	// translated to a NASWA country record rather than creating new countries.
	if strings.TrimSpace(e.Country) != "" {
		countryID, err = resolveCountryByStation(db, e.Country, e.Station)
		if err != nil {
			return 0, 0, err
		}
		if countryID == 0 {
			return 0, 0, fmt.Errorf("country %q is not in the NASWA radio country list", strings.TrimSpace(e.Country))
		}
		if !countryMatchesNameOrAlias(db, e.Country, countryID) {
			if err := saveCountryMapping(db, e.Country, e.Station, countryID); err != nil {
				return 0, 0, err
			}
		}
	}
	if countryID == 0 && e.CountryID > 0 {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM countries WHERE id = ?`, e.CountryID).Scan(&n); err != nil {
			return 0, 0, err
		}
		if n > 0 {
			countryID = e.CountryID
		}
	}

	stationID = int64(0)
	if e.StationID > 0 {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM stations WHERE id = ?`, e.StationID).Scan(&n); err != nil {
			return 0, 0, err
		}
		if n > 0 {
			stationID = e.StationID
		}
	}
	if stationID == 0 {
		stationID, err = findOrCreateStationByName(db, e.Station, countryID)
		if err != nil {
			return 0, 0, err
		}
	}

	// A station that already belongs to a country supplies the country link
	// when the entry did not name a country itself.
	if countryID == 0 {
		var sc sql.NullInt64
		if err := db.QueryRow(`SELECT country_id FROM stations WHERE id = ?`, stationID).Scan(&sc); err != nil {
			return 0, 0, err
		}
		if sc.Valid {
			countryID = sc.Int64
		}
	}

	if _, err := db.Exec(`UPDATE stations SET name = ?, country_id = ? WHERE id = ?`,
		e.Station, nullableID(countryID), stationID); err != nil {
		return 0, 0, err
	}
	return countryID, stationID, nil
}

// repairStationLinks restores station records an older import lost. That
// import matched stations by name, so when the original Station table had two
// different records with the same name (for example AWR in two countries) only
// the first was kept; the log entries that pointed at the other counter then
// showed no station name.
//
// It runs when the database is opened and does nothing when every counter in
// loggings.station_counter has its station record. The name and country are read
// again from the last import source (Station.csv / Country.csv); when that
// source is gone the record is called "Unknown station" and keeps the country
// the entry already points at, so no entry is left with a blank name.
func (s *LogService) repairStationLinks() error {
	rows, err := s.db.Query(`SELECT DISTINCT e.station_counter
		FROM loggings e
		WHERE COALESCE(e.station_counter, '') <> ''
		  AND NOT EXISTS (SELECT 1 FROM stations st WHERE st.counter = e.station_counter)
		ORDER BY e.station_counter`)
	if err != nil {
		return err
	}
	var counters []string
	for rows.Next() {
		var counter string
		if err := rows.Scan(&counter); err != nil {
			rows.Close()
			return err
		}
		counters = append(counters, counter)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(counters) == 0 {
		return nil
	}

	var source string
	_ = s.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'last_import_source'`).Scan(&source)
	stations := map[string]importStation{}
	countryNames := map[string]string{}
	if source != "" {
		if list, _, err := loadStations(source); err == nil {
			for _, st := range list {
				if counter := strings.TrimSpace(st.Counter); counter != "" {
					stations[counter] = st
				}
			}
		}
		if list, _, err := loadCountries(source); err == nil {
			for _, c := range list {
				if counter := strings.TrimSpace(c.Counter); counter != "" {
					countryNames[counter] = strings.TrimSpace(c.Name)
				}
			}
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, counter := range counters {
		st, known := stations[counter]
		name := ""
		var countryID int64
		if known {
			name = strings.TrimSpace(st.Name)
			if name == "" {
				name = "Station " + counter
			}
			if cc := strings.TrimSpace(st.CountryCounter); cc != "" {
				if cname := countryNames[cc]; cname != "" {
					countryID, _ = resolveCountryByStation(tx, cname, st.Name)
				}
			}
		}
		if name == "" {
			name = "Unknown station"
		}
		if _, err := findOrCreateStation(tx, counter, name, countryID); err != nil {
			return fmt.Errorf("restore station %s: %w", counter, err)
		}
	}

	return tx.Commit()
}
