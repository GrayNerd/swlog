package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The reference lists from the original SWLog database. The old program let a
// listener edit them in its "Edit Country List", "Edit Station List" and
// "Setup Choices" windows; the rebuild keeps them in SQLite and manages them
// from the Reference Lists page.

// ContinentRecord is one row of the old Continent table.
type ContinentRecord struct {
	ID     int64  `json:"id"`
	Abbrev string `json:"abbrev"`
	Name   string `json:"name"`
}

// CountryRecord is one row of the old Country table. It links to its
// continent record instead of repeating the continent name.
type CountryRecord struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	Aliases        []string `json:"aliases"`
	Continent      string   `json:"continent"`
	Status         string   `json:"status"`
	Active         bool     `json:"active"`
	Inactive       bool     `json:"inactive"`
	ListedInBoth   bool     `json:"listedInBoth"`
	GazetteerNotes string   `json:"gazetteerNotes"`
	Arabic         bool     `json:"arabic"`
	Tropical       bool     `json:"tropical"`
	Utility        bool     `json:"utility"`
	MapCountry     string   `json:"mapCountry"`
	StationCount   int      `json:"stationCount"`
}

// StationRecord is one row of the old Station table. It links to its country
// record instead of repeating the country name.
type StationRecord struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	CountryID        int64  `json:"countryId"`
	Country          string `json:"country"`
	StationTime      bool   `json:"stationTime"`
	StationReligious bool   `json:"stationReligious"`
	Utility          bool   `json:"utility"`
	Pirate           bool   `json:"pirate"`
	EntryCount       int    `json:"entryCount"`
}

// ChoiceRecord is one row of the old Choices table: a fixed list value for a
// field such as Mode, Language, Receiver, Antenna, Location, VeriType or Postage.
type ChoiceRecord struct {
	Field  string `json:"field"`
	Choice string `json:"choice"`
}

// LookupData holds every reference list in one package for the interface.
type LookupData struct {
	Continents   []ContinentRecord `json:"continents"`
	Countries    []CountryRecord   `json:"countries"`
	Stations     []StationRecord   `json:"stations"`
	Choices      []ChoiceRecord    `json:"choices"`
	ChoiceFields []string          `json:"choiceFields"`
}

// GetLookups returns the continent, country, station and choice lists.
func (s *LogService) GetLookups() (LookupData, error) {
	out := LookupData{
		Continents:   []ContinentRecord{},
		Countries:    []CountryRecord{},
		Stations:     []StationRecord{},
		Choices:      []ChoiceRecord{},
		ChoiceFields: []string{},
	}

	// Continents are stored directly on each country record now; expose the
	// distinct names for API compatibility.
	rows, err := s.db.Query(`SELECT DISTINCT continent FROM countries WHERE TRIM(COALESCE(continent,'')) <> '' ORDER BY continent COLLATE NOCASE`)
	if err != nil {
		return out, fmt.Errorf("read continents: %w", err)
	}
	idx := 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return out, fmt.Errorf("read continent: %w", err)
		}
		idx++
		out.Continents = append(out.Continents, ContinentRecord{ID: int64(idx), Name: name})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("read continents: %w", err)
	}

	rows, err = s.db.Query(`SELECT co.id, co.name, COALESCE(co.aliases, '[]'),
		COALESCE(co.continent, ''),
		COALESCE(co.status, ''), COALESCE(co.active, 0), COALESCE(co.inactive, 0),
		COALESCE(co.listed_in_both, 0), COALESCE(co.gazetteer_notes, ''),
		co.arabic, co.tropical, co.utility, COALESCE(co.map_country, ''),
		(SELECT COUNT(*) FROM stations st WHERE st.country_id = co.id)
		FROM countries co
		ORDER BY co.name COLLATE NOCASE, co.id`)
	if err != nil {
		return out, fmt.Errorf("read countries: %w", err)
	}
	for rows.Next() {
		var c CountryRecord
		var aliasJSON string
		var active, inactive, both, arabic, tropical, utility int
		if err := rows.Scan(&c.ID, &c.Name, &aliasJSON, &c.Continent,
			&c.Status, &active, &inactive, &both, &c.GazetteerNotes,
			&arabic, &tropical, &utility, &c.MapCountry, &c.StationCount); err != nil {
			rows.Close()
			return out, fmt.Errorf("read country: %w", err)
		}
		_ = json.Unmarshal([]byte(aliasJSON), &c.Aliases)
		if c.Aliases == nil {
			c.Aliases = []string{}
		}
		c.Active = active != 0
		c.Inactive = inactive != 0
		c.ListedInBoth = both != 0
		c.Arabic = arabic != 0
		c.Tropical = tropical != 0
		c.Utility = utility != 0
		out.Countries = append(out.Countries, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("read countries: %w", err)
	}

	rows, err = s.db.Query(`SELECT st.id, st.name,
		COALESCE(st.country_id, 0), COALESCE(co.name, ''),
		st.station_time, st.station_religious, st.utility, st.pirate,
		(SELECT COUNT(*) FROM loggings le WHERE le.station_id = st.id)
		FROM stations st
		LEFT JOIN countries co ON co.id = st.country_id
		ORDER BY st.name COLLATE NOCASE, st.id`)
	if err != nil {
		return out, fmt.Errorf("read stations: %w", err)
	}
	for rows.Next() {
		var st StationRecord
		var stTime, stRel, stUtility, stPirate int
		if err := rows.Scan(&st.ID, &st.Name, &st.CountryID, &st.Country,
			&stTime, &stRel, &stUtility, &stPirate, &st.EntryCount); err != nil {
			rows.Close()
			return out, fmt.Errorf("read station: %w", err)
		}
		st.StationTime = stTime != 0
		st.StationReligious = stRel != 0
		st.Utility = stUtility != 0
		st.Pirate = stPirate != 0
		out.Stations = append(out.Stations, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("read stations: %w", err)
	}

	rows, err = s.db.Query(`SELECT field, choice FROM choices ORDER BY field COLLATE NOCASE, choice COLLATE NOCASE`)
	if err != nil {
		return out, fmt.Errorf("read choices: %w", err)
	}
	fieldSeen := map[string]bool{}
	for rows.Next() {
		var c ChoiceRecord
		if err := rows.Scan(&c.Field, &c.Choice); err != nil {
			rows.Close()
			return out, fmt.Errorf("read choice: %w", err)
		}
		out.Choices = append(out.Choices, c)
		if c.Field != "" && !fieldSeen[c.Field] {
			fieldSeen[c.Field] = true
			out.ChoiceFields = append(out.ChoiceFields, c.Field)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("read choices: %w", err)
	}
	return out, nil
}

// SaveStation creates a station record when ID is 0 or updates an existing one.
func (s *LogService) SaveStation(rec StationRecord) (StationRecord, error) {
	rec.Name = strings.TrimSpace(rec.Name)
	if rec.Name == "" {
		return StationRecord{}, errors.New("please enter a station name")
	}
	if len([]rune(rec.Name)) > maxStationNameLength {
		return StationRecord{}, fmt.Errorf("station name is too long (at most %d characters, the size of the original Station.Name field)", maxStationNameLength)
	}
	if rec.CountryID == 0 && strings.TrimSpace(rec.Country) != "" {
		id, err := resolveCountryByStation(s.db, rec.Country, rec.Name)
		if err != nil {
			return StationRecord{}, fmt.Errorf("resolve country: %w", err)
		}
		rec.CountryID = id
		if id > 0 && !countryMatchesNameOrAlias(s.db, rec.Country, id) {
			_ = saveCountryMapping(s.db, rec.Country, rec.Name, id)
		}
	}
	if rec.CountryID > 0 {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM countries WHERE id = ?`, rec.CountryID).Scan(&n); err != nil {
			return StationRecord{}, fmt.Errorf("check country: %w", err)
		}
		if n == 0 {
			return StationRecord{}, errors.New("the chosen NASWA country record no longer exists")
		}
	} else {
		rec.CountryID = 0
	}
	if rec.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO stations(name, country_id, station_time, station_religious, utility, pirate)
			VALUES(?, ?, ?, ?, ?, ?)`, rec.Name, nullableID(rec.CountryID),
			boolInt(rec.StationTime), boolInt(rec.StationReligious), boolInt(rec.Utility), boolInt(rec.Pirate))
		if err != nil {
			return StationRecord{}, fmt.Errorf("add station: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return StationRecord{}, fmt.Errorf("add station: %w", err)
		}
		rec.ID = id
	} else {
		res, err := s.db.Exec(`UPDATE stations SET name = ?, country_id = ?,
			station_time = ?, station_religious = ?, utility = ?, pirate = ? WHERE id = ?`,
			rec.Name, nullableID(rec.CountryID),
			boolInt(rec.StationTime), boolInt(rec.StationReligious), boolInt(rec.Utility), boolInt(rec.Pirate), rec.ID)
		if err != nil {
			return StationRecord{}, fmt.Errorf("save station: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return StationRecord{}, fmt.Errorf("station %d was not found", rec.ID)
		}
	}
	return s.getStationRecord(rec.ID)
}

func (s *LogService) getStationRecord(id int64) (StationRecord, error) {
	var st StationRecord
	var stTime, stRel, stUtility, stPirate int
	err := s.db.QueryRow(`SELECT st.id, st.name, COALESCE(st.country_id, 0), COALESCE(co.name, ''),
		st.station_time, st.station_religious, st.utility, st.pirate,
		(SELECT COUNT(*) FROM loggings le WHERE le.station_id = st.id)
		FROM stations st LEFT JOIN countries co ON co.id = st.country_id
		WHERE st.id = ?`, id).Scan(&st.ID, &st.Name, &st.CountryID, &st.Country,
		&stTime, &stRel, &stUtility, &stPirate, &st.EntryCount)
	if errors.Is(err, sql.ErrNoRows) {
		return st, fmt.Errorf("station %d was not found", id)
	}
	if err != nil {
		return st, fmt.Errorf("read station: %w", err)
	}
	st.StationTime = stTime != 0
	st.StationReligious = stRel != 0
	st.Utility = stUtility != 0
	st.Pirate = stPirate != 0
	return st, nil
}

// DeleteStation removes a station record, except when log entries still point
// at it. This keeps every entry linked, as the old program did ("Loggings
// exist, can not delete station!").
func (s *LogService) DeleteStation(id int64) error {
	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM stations WHERE id = ?`, id).Scan(&exists); err != nil {
		return fmt.Errorf("read station: %w", err)
	}
	if exists == 0 {
		return fmt.Errorf("station %d was not found", id)
	}
	// The original guard is:
	//   Select count(*) as count from logging where station = <Station.Counter>
	// in FUN_0043bfb0 @ 0x43bfb0; current entries link by station_id.
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM loggings WHERE station_id = ?`, id).Scan(&count); err != nil {
		return fmt.Errorf("count log entries: %w", err)
	}
	if count > 0 {
		return errors.New("Loggings exist, can not delete station!")
	}
	res, err := s.db.Exec(`DELETE FROM stations WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete station: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("station %d was not found", id)
	}
	return nil
}

// SaveUtilityCountry creates a country for utility stations. Utility countries
// are only offered when the Utility Station option is selected.
func (s *LogService) SaveUtilityCountry(rec CountryRecord) (CountryRecord, error) {
	rec.Name = strings.TrimSpace(rec.Name)
	rec.Continent = strings.TrimSpace(rec.Continent)
	rec.MapCountry = strings.TrimSpace(rec.MapCountry)
	if rec.Name == "" {
		return CountryRecord{}, errors.New("please enter a country name")
	}
	if len([]rune(rec.Name)) > 80 {
		return CountryRecord{}, errors.New("country name is too long (at most 80 characters)")
	}
	if rec.MapCountry == "" {
		return CountryRecord{}, errors.New("please choose the map country")
	}
	var existing int64
	err := s.db.QueryRow(`SELECT id FROM countries WHERE name = ? COLLATE NOCASE`, rec.Name).Scan(&existing)
	if err == nil {
		return CountryRecord{}, fmt.Errorf("a country named %q already exists", rec.Name)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CountryRecord{}, fmt.Errorf("check country name: %w", err)
	}
	res, err := s.db.Exec(`INSERT INTO countries
		(name, aliases, continent, status, active, inactive, listed_in_both, gazetteer_notes, arabic, tropical, utility, map_country)
		VALUES(?, '[]', ?, '', 1, 0, 0, '', 0, 0, 1, ?)`, rec.Name, rec.Continent, rec.MapCountry)
	if err != nil {
		return CountryRecord{}, fmt.Errorf("add utility country: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return CountryRecord{}, fmt.Errorf("add utility country: %w", err)
	}
	return s.getCountryRecord(id)
}

// SaveCountry updates an existing NASWA country record. New countries cannot be
// invented: an ID of 0 is resolved by name/alias to its NASWA entry.
func (s *LogService) SaveCountry(rec CountryRecord) (CountryRecord, error) {
	rec.Name = strings.TrimSpace(rec.Name)
	if rec.ID == 0 {
		id, err := resolveCountryByStation(s.db, rec.Name, "")
		if err != nil {
			return CountryRecord{}, fmt.Errorf("find NASWA country: %w", err)
		}
		if id == 0 {
			return CountryRecord{}, fmt.Errorf("country must be chosen from the NASWA radio country list")
		}
		rec.ID = id
	}
	existing, err := s.getCountryRecord(rec.ID)
	if err != nil {
		return CountryRecord{}, err
	}
	if rec.Name == "" {
		rec.Name = existing.Name
	}
	if len([]rune(rec.Name)) > maxCountryNameLength && len([]rune(rec.Name)) > 80 {
		return CountryRecord{}, fmt.Errorf("country name is too long (at most 80 characters)")
	}
	if strings.TrimSpace(rec.Continent) == "" {
		rec.Continent = existing.Continent
	}
	if _, err := s.db.Exec(`UPDATE countries SET name = ?, continent = ?,
		arabic = ?, tropical = ?, map_country = ? WHERE id = ?`,
		rec.Name, rec.Continent,
		boolInt(rec.Arabic), boolInt(rec.Tropical), strings.TrimSpace(rec.MapCountry), rec.ID); err != nil {
		return CountryRecord{}, fmt.Errorf("save country: %w", err)
	}
	return s.getCountryRecord(rec.ID)
}

func (s *LogService) getCountryRecord(id int64) (CountryRecord, error) {
	var c CountryRecord
	var aliasJSON string
	var arabic, tropical, utility, active, inactive, both int
	err := s.db.QueryRow(`SELECT co.id, co.name, COALESCE(co.aliases, '[]'),
		COALESCE(co.continent, ''),
		COALESCE(co.status, ''), COALESCE(co.active, 0), COALESCE(co.inactive, 0),
		COALESCE(co.listed_in_both, 0), COALESCE(co.gazetteer_notes, ''),
		co.arabic, co.tropical, co.utility, COALESCE(co.map_country, ''),
		(SELECT COUNT(*) FROM stations st WHERE st.country_id = co.id)
		FROM countries co
		WHERE co.id = ?`, id).Scan(&c.ID, &c.Name, &aliasJSON, &c.Continent,
		&c.Status, &active, &inactive, &both, &c.GazetteerNotes, &arabic, &tropical, &utility, &c.MapCountry, &c.StationCount)
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("country %d was not found", id)
	}
	if err != nil {
		return c, fmt.Errorf("read country: %w", err)
	}
	_ = json.Unmarshal([]byte(aliasJSON), &c.Aliases)
	if c.Aliases == nil {
		c.Aliases = []string{}
	}
	c.Arabic = arabic != 0
	c.Tropical = tropical != 0
	c.Utility = utility != 0
	c.Active = active != 0
	c.Inactive = inactive != 0
	c.ListedInBoth = both != 0
	return c, nil
}

// DeleteCountry removes a country record that no station points at.
func (s *LogService) DeleteCountry(id int64) error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM stations WHERE country_id = ?`, id).Scan(&count); err != nil {
		return fmt.Errorf("count stations: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("%d station record(s) still belong to this country; move or delete them first", count)
	}
	res, err := s.db.Exec(`DELETE FROM countries WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete country: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("country %d was not found", id)
	}
	return nil
}

// SaveChoice adds a fixed list value for a field.
func (s *LogService) SaveChoice(rec ChoiceRecord) (ChoiceRecord, error) {
	rec.Field = strings.TrimSpace(rec.Field)
	rec.Choice = strings.TrimSpace(rec.Choice)
	if rec.Field == "" {
		return ChoiceRecord{}, errors.New("please enter the field name (for example Mode or Language)")
	}
	if rec.Choice == "" {
		return ChoiceRecord{}, errors.New("please enter a choice")
	}
	// Choices.Field is Text(10) and Choices.Choice Text(15) in SWLog.mdb.
	if len([]rune(rec.Field)) > 10 || len([]rune(rec.Choice)) > 15 {
		return ChoiceRecord{}, errors.New("the field name or choice is too long (at most 10 for the field and 15 for the choice, the size of the original Choices table)")
	}
	if _, err := s.db.Exec(`INSERT INTO choices(field, choice) VALUES(?, ?)
		ON CONFLICT(field, choice) DO NOTHING`, rec.Field, rec.Choice); err != nil {
		return ChoiceRecord{}, fmt.Errorf("add choice: %w", err)
	}
	return rec, nil
}

// DeleteChoice removes one value from a field's fixed list.
func (s *LogService) DeleteChoice(field, choice string) error {
	field = strings.TrimSpace(field)
	choice = strings.TrimSpace(choice)
	res, err := s.db.Exec(`DELETE FROM choices WHERE field = ? AND choice = ?`, field, choice)
	if err != nil {
		return fmt.Errorf("delete choice: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("choice %q was not found in %q", choice, field)
	}
	return nil
}
