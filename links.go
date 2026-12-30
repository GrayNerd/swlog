package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// The logbook keeps its country, station and continent in separate records
// linked to each other instead of repeating names:
//
//	loggings.station_id    -> stations.id
//	stations.country_id    -> countries.id
//	countries.continent    -> continent name stored on the country record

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
