package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const appVersion = "1.7.0"

// Defaults for a new logging entry, set by the original frmLogging setup
// routine FUN_00434120 @ 0x434120 (SWLog.exe): Receiver = "Kenwood R5000",
// Antenna = "20 m T2FD", Location = "Truesdale".
const (
	defaultReceiver = "Kenwood R5000"
	defaultAntenna  = "20 m T2FD"
	defaultLocation = "Truesdale"
)

// Field sizes of the original Access tables (SWLog.mdb), kept so a value that
// fit in the old program also fits here:
//
//	Logging.Station -> Station.Counter, Logging.Mode Text(10),
//	Logging.Language Text(15), Logging.Receiver Text(15),
//	Logging.Antenna Text(15), Logging.Location Text(15),
//	Logging.Postage Text(15), Logging.VeriSigner Text(20),
//	Logging.Enclosures Text(60), Logging.QSL Text(8),
//	Logging.[QSL Description] Text(40), Logging.QSLID Text(10),
//	Logging.Notes Text(255), Logging.Comments Text(255), Logging.Signal Text(60),
//	Station.Name Text(40), Country.Name Text(40).
const (
	maxStationNameLength = 40
	maxCountryNameLength = 40
	maxModeLength        = 10
	maxLanguageLength    = 80
	maxReceiverLength    = 15
	maxAntennaLength     = 15
	maxSignalLength      = 60
	maxLocationLength    = 15
	maxPostageLength     = 15
	maxVeriSignerLength  = 20
	maxEnclosuresLength  = 60
	maxQSLDescLength     = 40
	// Notes Text(255) and Comments Text(255) are kept in one notes field,
	// joined with a newline when both exist.
	maxNotesLength = 511
)

// LogEntry is one item in the shortwave listening log.
type LogEntry struct {
	ID        int64   `json:"id"`
	Date      string  `json:"date"`
	TimeUTC   string  `json:"timeUtc"`
	Frequency float64 `json:"frequency"`

	// Station is the name of the linked station record. StationID is the
	// stations.id stored directly in loggings.station_id.
	Station   string `json:"station"`
	StationID int64  `json:"stationId"`

	Mode   string `json:"mode"`
	Signal string `json:"signal"`

	// Country is the name of the country record linked through the entry's
	// station (loggings.station_id -> stations.id -> stations.country_id ->
	// countries.id), and Continent is the continent name stored directly on
	// that NASWA country record.
	Country   string `json:"country"`
	CountryID int64  `json:"countryId"`
	Continent string `json:"continent"`

	Language  string `json:"language"`
	Notes     string `json:"notes"`
	Band      string `json:"band"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`

	// Details carried over from an imported SWLog CSV record. All are optional.
	EndTime        string `json:"endTime"`
	Receiver       string `json:"receiver"`
	Antenna        string `json:"antenna"`
	ListeningFrom  string `json:"listeningFrom"`
	DateSent       string `json:"dateSent"`
	DateRcvd       string `json:"dateRcvd"`
	Enclosures     string `json:"enclosures"`
	VeriType       string `json:"veriType"`
	Postage        string `json:"postage"`
	VeriSigner     string `json:"veriSigner"`
	QSLDescription string `json:"qslDescription"`
	Followup       string `json:"followup"`

	// Extra1–Extra4 are user-defined custom fields labelled in Settings.
	Extra1 string `json:"extra1"`
	Extra2 string `json:"extra2"`
	Extra3 string `json:"extra3"`
	Extra4 string `json:"extra4"`

	// Report1–Report6 select which organization reports include this entry.
	Report1 int `json:"report1"`
	Report2 int `json:"report2"`
	Report3 int `json:"report3"`
	Report4 int `json:"report4"`
	Report5 int `json:"report5"`
	Report6 int `json:"report6"`

	// QSLPaper and QSLEmail record paper/electronic QSL confirmation.
	QSLPaper int `json:"qslPaper"`
	QSLEmail int `json:"qslEmail"`
}

// LoggingChange is the payload of the loggingsChanged event.
type LoggingChange struct {
	Action string `json:"action"`
	ID     int64  `json:"id"`
}

// LogFilter controls searching, filtering and sorting in the logbook.
type LogFilter struct {
	Search  string `json:"search"`
	Band    string `json:"band"`
	Mode    string `json:"mode"`
	Country string `json:"country"`
	Sort    string `json:"sort"`
}

// BandCount is the number of entries heard in a frequency band.
type BandCount struct {
	Band  string `json:"band"`
	Count int    `json:"count"`
}

// ModeCount is the number of entries heard in a transmission mode.
type ModeCount struct {
	Mode  string `json:"mode"`
	Count int    `json:"count"`
}

// StationCount is the number of times a station was logged.
type StationCount struct {
	Station string `json:"station"`
	Count   int    `json:"count"`
}

// Stats summarises the whole logbook.
type Stats struct {
	Total         int            `json:"total"`
	Stations      int            `json:"stations"`
	Countries     int            `json:"countries"`
	Bands         int            `json:"bands"`
	AverageSignal float64        `json:"averageSignal"`
	SignalCount   int            `json:"signalCount"`
	TopBand       string         `json:"topBand"`
	BandCounts    []BandCount    `json:"bandCounts"`
	ModeCounts    []ModeCount    `json:"modeCounts"`
	TopStations   []StationCount `json:"topStations"`
}

// FilterOptions lists distinct values available for filtering.
type FilterOptions struct {
	Bands     []string `json:"bands"`
	Modes     []string `json:"modes"`
	Countries []string `json:"countries"`
}

// AppInfo describes the running app and its database.
type AppInfo struct {
	Version    string `json:"version"`
	Database   string `json:"database"`
	EntryCount int    `json:"entryCount"`
	ImportPath string `json:"importPath"`
	ImportAt   string `json:"importAt"`
	CSVColumns int    `json:"csvColumns"`
}

// LogService is the bridge between the Svelte frontend and the SQLite database.
type LogService struct {
	db   *sql.DB
	path string
	app  *application.App

	ctx         context.Context
	config      RadioConfig
	isConnected bool
	lastMode    string

	settings   Settings
	settingsMu sync.Mutex
	pollWake   chan struct{}

	pendingEditID int64
}

// DefaultDatabasePath returns the per-user database location.
func DefaultDatabasePath() string {
	if v := strings.TrimSpace(os.Getenv("SWLOG_DB")); v != "" {
		return v
	}
	p, err := appDataPath("swlog.db")
	if err != nil {
		dir, _ := os.UserConfigDir()
		if dir == "" {
			dir = "."
		}
		return filepath.Join(dir, "swlog", appDataScopeName(), "swlog.db")
	}
	return p
}

// NewLogService opens (and creates if needed) the SQLite database.
func NewLogService(path string) (*LogService, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultDatabasePath()
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create database folder: %w", err)
		}
	}
	dsn := "file:" + path + "?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on"
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	svc := &LogService{db: db, path: path, pollWake: make(chan struct{}, 1)}
	if err := svc.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return svc, nil
}

// normalizeLegacyColumnNames renames the old loggings columns time_utc and
// frequency_khz to start_time and frequency.
func (s *LogService) normalizeLegacyColumnNames() error {
	ok, err := s.tableExists("loggings")
	if err != nil || !ok {
		return err
	}
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if cols["time_utc"] && !cols["start_time"] {
		if _, err := s.db.Exec(`ALTER TABLE loggings RENAME COLUMN time_utc TO start_time`); err != nil {
			return fmt.Errorf("rename time_utc column: %w", err)
		}
	}
	if cols["frequency_khz"] && !cols["frequency"] {
		if _, err := s.db.Exec(`ALTER TABLE loggings RENAME COLUMN frequency_khz TO frequency`); err != nil {
			return fmt.Errorf("rename frequency_khz column: %w", err)
		}
	}
	if cols["listening_from"] && !cols["listening_location"] {
		if _, err := s.db.Exec(`ALTER TABLE loggings RENAME COLUMN listening_from TO listening_location`); err != nil {
			return fmt.Errorf("rename listening_from column: %w", err)
		}
	}
	return nil
}

// normalizeLegacyTableNames renames the old swlog_-prefixed lookup tables to
// the current unprefixed names (stations, countries, choices, clubs,
// country_mappings and the legacy continents table).
func (s *LogService) normalizeLegacyTableNames() error {
	pairs := [][2]string{
		{"log_entries", "loggings"},
		{"swlog_stations", "stations"},
		{"swlog_countries", "countries"},
		{"swlog_choices", "choices"},
		{"swlog_clubs", "clubs"},
		{"swlog_country_mappings", "country_mappings"},
		{"swlog_continents", "continents"},
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare table rename: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	for _, pair := range pairs {
		oldName, newName := pair[0], pair[1]
		oldExists, err := s.tableExists(oldName)
		if err != nil {
			return err
		}
		if !oldExists {
			continue
		}
		newExists, err := s.tableExists(newName)
		if err != nil {
			return err
		}
		if newExists {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE ` + oldName + ` RENAME TO ` + newName); err != nil {
			return fmt.Errorf("rename table %s to %s: %w", oldName, newName, err)
		}
	}
	return nil
}

// Close releases the database connection.
func (s *LogService) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *LogService) migrate() error {
	if err := s.normalizeLegacyTableNames(); err != nil {
		return err
	}
	if err := s.normalizeLegacyColumnNames(); err != nil {
		return err
	}
	// Is there already a loggings table?
	var tableCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='loggings'`).Scan(&tableCount); err != nil {
		return fmt.Errorf("read database tables: %w", err)
	}
	if tableCount == 0 {
		// Fresh database: create the current tables directly.
		if _, err := s.db.Exec(lookupTablesDDL + logEntriesDDL() + `
CREATE TABLE IF NOT EXISTS app_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`); err != nil {
			return fmt.Errorf("create database tables: %w", err)
		}
	} else {
		// Existing database: add the newer columns first so no data is lost,
		// then make sure loggings.station_id links to countries.id.
		if err := s.ensureLogEntryColumns(); err != nil {
			return err
		}
		stationCols, _ := s.tableColumns("stations")
		if !(stationCols["name"] && !stationCols["counter"]) {
			if _, err := s.db.Exec(lookupTablesDDL); err != nil {
				return fmt.Errorf("create lookup tables: %w", err)
			}
		}
		if err := s.ensureLookupColumns(); err != nil {
			return err
		}
		cols, err := s.tableColumns("loggings")
		if err != nil {
			return err
		}
		fkTarget, err := s.foreignKeyTarget("loggings", "station_id")
		if err != nil {
			return err
		}
		switch {
		case cols["station_id"] && !cols["station_counter"] && fkTarget == "stations":
			// Current schema: loggings.station_id references stations.id.
		case !cols["station_id"] && !cols["station"] && !cols["country"]:
			// Previous schema: the station was found through its counter.
		case cols["station_id"] && !cols["station"] && fkTarget == "countries":
			// Earlier linked schema, upgraded to the current one later.
		case cols["station_id"] && !cols["station"]:
			// Linked schema from the previous version, where station_id
			// pointed at stations.id.
			if err := s.relinkStationIDToCountries(fkTarget == "stations"); err != nil {
				return err
			}
		default:
			// Older database that still stored station (and country) names.
			if err := s.normalizeLinks(); err != nil {
				return err
			}
		}
	}
	if err := s.ensureLookupColumns(); err != nil {
		return err
	}

	if err := s.dropLegacyCSVColumns(); err != nil {
		return err
	}
	entryCols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	dateRcvdColumn := "date_rcvd"
	if entryCols["qsl_date_rcvd"] {
		dateRcvdColumn = "qsl_date_rcvd"
	}
	if entryCols["qsl_rcvd_date"] {
		dateRcvdColumn = "qsl_rcvd_date"
	}
	if _, err := s.db.Exec(`UPDATE loggings SET qsl_paper = CASE WHEN TRIM(COALESCE(` + dateRcvdColumn + `, '')) <> '' THEN 1 ELSE 0 END`); err != nil {
		return fmt.Errorf("sync paper QSL flags: %w", err)
	}

	var schemaVersion string
	_ = s.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'schema_version'`).Scan(&schemaVersion)
	versionNumber, _ := strconv.Atoi(schemaVersion)
	if versionNumber < 8 {
		if err := s.migrateNASWACountries(); err != nil {
			return err
		}
	}
	if versionNumber < 9 {
		if err := s.migrateContinentToText(); err != nil {
			return err
		}
	}
	if versionNumber < 10 {
		if err := s.migrateDropCountryMappingSourceKey(); err != nil {
			return err
		}
	}
	if versionNumber < 11 {
		if err := s.migrateDropCountryCounter(); err != nil {
			return err
		}
	}
	if versionNumber < 12 {
		if err := s.migrateDropLogEntryStationID(); err != nil {
			return err
		}
	}
	if versionNumber < 13 {
		if err := s.migrateDropLoggingClubs(); err != nil {
			return err
		}
	}
	if versionNumber < 14 {
		if err := s.migrateDropSignalRaw(); err != nil {
			return err
		}
	}
	if versionNumber < 15 {
		if err := s.migrateDropSourceCounter(); err != nil {
			return err
		}
	}
	if versionNumber < 16 {
		if err := s.migrateLoggingsSchemaV16(); err != nil {
			return err
		}
	}
	if versionNumber < 18 {
		if err := s.migrateDropLoggingLocation(); err != nil {
			return err
		}
	}
	if versionNumber < 19 {
		if err := s.repairStationLinks(); err != nil {
			return fmt.Errorf("restore station names: %w", err)
		}
		if err := s.migrateStationIDV19(); err != nil {
			return err
		}
	}
	if versionNumber < 20 {
		if err := s.migrateSignalTextV20(); err != nil {
			return err
		}
	}
	if versionNumber < 21 {
		if err := s.migrateUtilityFlagsV21(); err != nil {
			return err
		}
	}
	if versionNumber < 22 {
		if err := s.migrateCountryNameCaseV22(); err != nil {
			return err
		}
	}
	if versionNumber < 23 {
		if err := s.migrateQSLColumnNamesV23(); err != nil {
			return err
		}
	}
	if versionNumber < 24 {
		if err := s.migrateDropLoggingQSLV24(); err != nil {
			return err
		}
	}
	if versionNumber < 25 {
		if err := s.migrateSentReceivedDateNamesV25(); err != nil {
			return err
		}
	}
	if versionNumber < 26 {
		if err := s.migrateLoggingsFinalSchemaV26(); err != nil {
			return err
		}
	}
	if versionNumber < 27 {
		if err := s.migrateLoggingsAttachmentsV27(); err != nil {
			return err
		}
	}
	if versionNumber < 28 {
		if err := s.migrateLoggingsTimestampsLastV28(); err != nil {
			return err
		}
	}
	// The continent lookup table is gone in the current schema; drop it even
	// if an older helper recreated it for a legacy upgrade.
	if _, err := s.db.Exec(`DROP TABLE IF EXISTS continents`); err != nil {
		return fmt.Errorf("remove legacy continents table: %w", err)
	}
	if _, err := s.db.Exec(`DROP TABLE IF EXISTS clubs`); err != nil {
		return fmt.Errorf("remove legacy clubs table: %w", err)
	}

	_, err = s.db.Exec(`INSERT INTO app_meta(key, value) VALUES('schema_version', '28')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}
	return nil
}

// dropLegacyCSVColumns removes the raw Logging.csv columns (csv_*) that older
// versions stored on loggings. The station link that used to live in
// station_counter is preserved in station_counter before the old columns are
// dropped, and every imported value already lives in the normalised columns.
func (s *LogService) dropLegacyCSVColumns() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if cols["csv_station"] {
		if !cols["station_counter"] && !cols["station_id"] {
			if _, err := s.db.Exec(`ALTER TABLE loggings ADD COLUMN station_counter TEXT NOT NULL DEFAULT ''`); err != nil {
				return fmt.Errorf("add station counter column: %w", err)
			}
		}
		if cols["station_counter"] {
			if _, err := s.db.Exec(`UPDATE loggings SET station_counter = csv_station WHERE station_counter = ''`); err != nil {
				return fmt.Errorf("copy station counters: %w", err)
			}
			cols["station_counter"] = true
		}
	}
	_, _ = s.db.Exec(`DROP INDEX IF EXISTS idx_loggings_csv_station`)
	for name := range cols {
		if !strings.HasPrefix(name, "csv_") {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE loggings DROP COLUMN ` + name); err != nil {
			return fmt.Errorf("remove legacy column %s: %w", name, err)
		}
	}
	return nil
}

// ensureLogEntryColumns adds the optional and raw Logging.csv columns to an
// older loggings table.
func (s *LogService) ensureLogEntryColumns() error {
	existing, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	stationCols, _ := s.tableColumns("stations")
	currentSchema := existing["station_id"] && !stationCols["counter"]
	renamedInCurrent := map[string][]string{
		"date_sent":   {"qsl_sent_date", "qsl_date_sent"},
		"date_rcvd":   {"qsl_rcvd_date", "qsl_date_rcvd"},
		"enclosures":  {"qsl_enclosures"},
		"veri_type":   {"qsl_veri_type"},
		"postage":     {"qsl_postage"},
		"veri_signer": {"qsl_veri_signer"},
		"followup":    {"qsl_followup"},
	}
	for _, col := range extraEntryColumns {
		if currentSchema {
			if col.name == "sinpo" || col.name == "qsl" || col.name == "qsl_id" {
				continue
			}
			if renamed, ok := renamedInCurrent[col.name]; ok {
				present := false
				for _, candidate := range renamed {
					if existing[candidate] {
						present = true
						break
					}
				}
				if present {
					continue
				}
			}
		}
		if existing[col.name] {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE loggings ADD COLUMN ` + col.name + ` ` + col.ddl); err != nil {
			return fmt.Errorf("upgrade database table: %w", err)
		}
	}
	if !existing["station_counter"] {
		if !(existing["station_id"] && !stationCols["counter"]) {
			if _, err := s.db.Exec(`ALTER TABLE loggings ADD COLUMN station_counter TEXT NOT NULL DEFAULT ''`); err != nil {
				return fmt.Errorf("upgrade database table: %w", err)
			}
		}
	}
	for _, col := range []struct{ name, ddl string }{
		{"extra1", "TEXT NOT NULL DEFAULT ''"},
		{"extra2", "TEXT NOT NULL DEFAULT ''"},
		{"extra3", "TEXT NOT NULL DEFAULT ''"},
		{"extra4", "TEXT NOT NULL DEFAULT ''"},
		{"report1", "INTEGER NOT NULL DEFAULT 0"},
		{"report2", "INTEGER NOT NULL DEFAULT 0"},
		{"report3", "INTEGER NOT NULL DEFAULT 0"},
		{"report4", "INTEGER NOT NULL DEFAULT 0"},
		{"report5", "INTEGER NOT NULL DEFAULT 0"},
		{"report6", "INTEGER NOT NULL DEFAULT 0"},
		{"qsl_paper", "INTEGER NOT NULL DEFAULT 0"},
		{"qsl_email", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if existing[col.name] {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE loggings ADD COLUMN ` + col.name + ` ` + col.ddl); err != nil {
			return fmt.Errorf("upgrade database table: %w", err)
		}
	}
	return nil
}

// tableColumns returns the column names of a table.
func (s *LogService) tableColumns(table string) (map[string]bool, error) {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, fmt.Errorf("read %s columns: %w", table, err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("read %s columns: %w", table, err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s columns: %w", table, err)
	}
	return cols, nil
}

func (s *LogService) tableExists(table string) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// foreignKeyTarget returns the referenced table of a column's foreign key, or
// "" when the column has no foreign key declared.
func (s *LogService) foreignKeyTarget(table, column string) (string, error) {
	rows, err := s.db.Query(`PRAGMA foreign_key_list(` + table + `)`)
	if err != nil {
		return "", fmt.Errorf("read %s foreign keys: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, seq int
		var refTable, from, to, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return "", err
		}
		if from == column {
			return refTable, nil
		}
	}
	return "", rows.Err()
}

// normalizeLinks upgrades an older database in which loggings stored the
// station name (and the country name) as plain text, and the lookup tables
// stored country and continent names as plain text.
//
// After the upgrade:
//   - loggings.station_id points to countries.id (no station or country name is stored in loggings)
//   - the station record is reached by its counter in loggings.station_counter -> stations.counter
//   - stations.country_id points to countries.id (no country name is stored in stations)
//   - countries.continent_id points to continents.id (no continent name is stored in countries)
func (s *LogService) normalizeLinks() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if cols["station_id"] && !cols["station"] {
		return nil
	}

	type oldContinent struct{ Abbrev, Name string }
	type oldCountry struct {
		Counter, Name           string
		ContinentCode, ContName string
	}
	type oldStation struct {
		Counter, Name            string
		CountryCounter, CtryName string
	}
	type oldEntry struct {
		ID             int64
		Station        string
		Country        string
		StationCounter string
	}

	var oldContinents []oldContinent
	var oldCountries []oldCountry
	var oldStations []oldStation
	var oldEntries []oldEntry

	// Read the old lookup tables, if they exist, before touching anything.
	if ok, err := s.tableExists("continents"); err != nil {
		return err
	} else if ok {
		c, err := s.tableColumns("continents")
		if err != nil {
			return err
		}
		if c["abbrev"] && c["name"] {
			rows, err := s.db.Query(`SELECT COALESCE(abbrev, ''), COALESCE(name, '') FROM continents`)
			if err != nil {
				return fmt.Errorf("read old continents: %w", err)
			}
			for rows.Next() {
				var x oldContinent
				if err := rows.Scan(&x.Abbrev, &x.Name); err != nil {
					rows.Close()
					return fmt.Errorf("read old continents: %w", err)
				}
				oldContinents = append(oldContinents, x)
			}
			rows.Close()
		}
	}
	if ok, err := s.tableExists("countries"); err != nil {
		return err
	} else if ok {
		c, err := s.tableColumns("countries")
		if err != nil {
			return err
		}
		if c["continent_id"] {
			// Already linked countries; read with the continent name.
			rows, err := s.db.Query(`SELECT COALESCE(co.counter,''), COALESCE(co.name,''), COALESCE(ct.abbrev,''), COALESCE(ct.name,'')
				FROM countries co LEFT JOIN continents ct ON ct.id = co.continent_id`)
			if err != nil {
				return fmt.Errorf("read old countries: %w", err)
			}
			for rows.Next() {
				var x oldCountry
				if err := rows.Scan(&x.Counter, &x.Name, &x.ContinentCode, &x.ContName); err != nil {
					rows.Close()
					return fmt.Errorf("read old countries: %w", err)
				}
				oldCountries = append(oldCountries, x)
			}
			rows.Close()
		} else if c["counter"] && c["name"] {
			continentCode := "''"
			if c["continent_code"] {
				continentCode = "COALESCE(continent_code, '')"
			}
			continentName := "''"
			if c["continent"] {
				continentName = "COALESCE(continent, '')"
			}
			rows, err := s.db.Query(`SELECT COALESCE(counter,''), COALESCE(name,''), ` + continentCode + `, ` + continentName + ` FROM countries`)
			if err != nil {
				return fmt.Errorf("read old countries: %w", err)
			}
			for rows.Next() {
				var x oldCountry
				if err := rows.Scan(&x.Counter, &x.Name, &x.ContinentCode, &x.ContName); err != nil {
					rows.Close()
					return fmt.Errorf("read old countries: %w", err)
				}
				oldCountries = append(oldCountries, x)
			}
			rows.Close()
		}
	}
	if ok, err := s.tableExists("stations"); err != nil {
		return err
	} else if ok {
		c, err := s.tableColumns("stations")
		if err != nil {
			return err
		}
		if c["country_id"] {
			rows, err := s.db.Query(`SELECT COALESCE(st.counter,''), COALESCE(st.name,''), COALESCE(co.counter,''), COALESCE(co.name,'')
				FROM stations st LEFT JOIN countries co ON co.id = st.country_id`)
			if err != nil {
				return fmt.Errorf("read old stations: %w", err)
			}
			for rows.Next() {
				var x oldStation
				if err := rows.Scan(&x.Counter, &x.Name, &x.CountryCounter, &x.CtryName); err != nil {
					rows.Close()
					return fmt.Errorf("read old stations: %w", err)
				}
				oldStations = append(oldStations, x)
			}
			rows.Close()
		} else if c["counter"] && c["name"] {
			countryCounter := "''"
			if c["country_counter"] {
				countryCounter = "COALESCE(country_counter, '')"
			}
			countryName := "''"
			if c["country"] {
				countryName = "COALESCE(country, '')"
			}
			rows, err := s.db.Query(`SELECT COALESCE(counter,''), COALESCE(name,''), ` + countryCounter + `, ` + countryName + ` FROM stations`)
			if err != nil {
				return fmt.Errorf("read old stations: %w", err)
			}
			for rows.Next() {
				var x oldStation
				if err := rows.Scan(&x.Counter, &x.Name, &x.CountryCounter, &x.CtryName); err != nil {
					rows.Close()
					return fmt.Errorf("read old stations: %w", err)
				}
				oldStations = append(oldStations, x)
			}
			rows.Close()
		}
	}

	// Read every entry's station name, country name and raw station counter.
	stationExpr := "''"
	if cols["station"] {
		stationExpr = "COALESCE(station, '')"
	}
	countryExpr := "''"
	if cols["country"] {
		countryExpr = "COALESCE(country, '')"
	}
	counterExpr := "''"
	if cols["station_counter"] && cols["csv_station"] {
		counterExpr = "COALESCE(NULLIF(station_counter, ''), csv_station, '')"
	} else if cols["station_counter"] {
		counterExpr = "COALESCE(station_counter, '')"
	} else if cols["csv_station"] {
		counterExpr = "COALESCE(csv_station, '')"
	}
	entryRows, err := s.db.Query(`SELECT id, ` + stationExpr + `, ` + countryExpr + `, ` + counterExpr + ` FROM loggings ORDER BY id`)
	if err != nil {
		return fmt.Errorf("read old log entries: %w", err)
	}
	for entryRows.Next() {
		var x oldEntry
		if err := entryRows.Scan(&x.ID, &x.Station, &x.Country, &x.StationCounter); err != nil {
			entryRows.Close()
			return fmt.Errorf("read old log entries: %w", err)
		}
		oldEntries = append(oldEntries, x)
	}
	entryRows.Close()
	if err := entryRows.Err(); err != nil {
		return fmt.Errorf("read old log entries: %w", err)
	}

	// Rebuild the lookup tables and loggings in one transaction with
	// foreign keys switched off (SQLite requires that outside a transaction).
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare database upgrade: %w", err)
	}
	defer func() {
		_, _ = s.db.Exec(`PRAGMA foreign_keys = ON`)
	}()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start database upgrade: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("upgrade log entries: %w", err)
	}
	for _, t := range []string{"stations", "countries", "continents"} {
		if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + t); err != nil {
			return fmt.Errorf("upgrade lookup tables: %w", err)
		}
	}
	if _, err := tx.Exec(lookupTablesDDL); err != nil {
		return fmt.Errorf("upgrade database tables: %w", err)
	}

	// Re-create continents, then countries (linked to continents), then
	// stations (linked to countries).
	continentByAbbrev := map[string]int64{}
	continentByName := map[string]int64{}
	for _, c := range oldContinents {
		id, err := findOrCreateContinent(tx, c.Abbrev, c.Name)
		if err != nil {
			return fmt.Errorf("upgrade continents: %w", err)
		}
		if id == 0 {
			continue
		}
		if c.Abbrev != "" {
			continentByAbbrev[strings.ToUpper(c.Abbrev)] = id
		}
		if c.Name != "" {
			continentByName[strings.ToLower(c.Name)] = id
		}
	}

	countryByCounter := map[string]int64{}
	countryByName := map[string]int64{}
	for _, c := range oldCountries {
		var continentID int64
		if c.ContinentCode != "" {
			continentID = continentByAbbrev[strings.ToUpper(strings.TrimSpace(c.ContinentCode))]
		}
		if continentID == 0 && c.ContName != "" {
			continentID = continentByName[strings.ToLower(strings.TrimSpace(c.ContName))]
		}
		if continentID == 0 && c.ContName != "" {
			id, err := findOrCreateContinent(tx, "", c.ContName)
			if err != nil {
				return fmt.Errorf("upgrade continents: %w", err)
			}
			if id > 0 {
				continentID = id
				continentByName[strings.ToLower(strings.TrimSpace(c.ContName))] = id
			}
		}
		id, err := findOrCreateCountry(tx, c.Counter, c.Name, continentID)
		if err != nil {
			return fmt.Errorf("upgrade countries: %w", err)
		}
		if id == 0 {
			continue
		}
		if c.Counter != "" {
			countryByCounter[c.Counter] = id
		}
		if c.Name != "" {
			countryByName[strings.ToLower(c.Name)] = id
		}
	}

	stationByCounter := map[string]int64{}
	stationByName := map[string]int64{}
	countryByStationID := map[int64]int64{}
	counterByStationID := map[int64]string{}
	for _, st := range oldStations {
		countryID := int64(0)
		if st.CountryCounter != "" {
			countryID = countryByCounter[st.CountryCounter]
		}
		if countryID == 0 && st.CtryName != "" {
			countryID = countryByName[strings.ToLower(strings.TrimSpace(st.CtryName))]
		}
		if countryID == 0 && st.CtryName != "" {
			id, err := findOrCreateCountry(tx, "", st.CtryName, 0)
			if err != nil {
				return fmt.Errorf("upgrade countries: %w", err)
			}
			if id > 0 {
				countryID = id
				countryByName[strings.ToLower(strings.TrimSpace(st.CtryName))] = id
			}
		}
		id, err := findOrCreateStation(tx, st.Counter, st.Name, countryID)
		if err != nil {
			return fmt.Errorf("upgrade stations: %w", err)
		}
		if id == 0 {
			continue
		}
		stCounter, err := ensureStationCounter(tx, id)
		if err != nil {
			return fmt.Errorf("station counter: %w", err)
		}
		countryByStationID[id] = countryID
		counterByStationID[id] = stCounter
		if stCounter != "" {
			stationByCounter[stCounter] = id
		}
		if st.Name != "" {
			stationByName[strings.ToLower(st.Name)] = id
		}
	}

	// Link every old entry to its country record (station_id -> countries.id)
	// and keep the station counter in station_counter so the station record is found too.
	if err := addColumnIfMissing(tx, "loggings_old", "station_id", "INTEGER"); err != nil {
		return fmt.Errorf("upgrade log entries: %w", err)
	}
	for _, e := range oldEntries {
		stationID := int64(0)
		counter := strings.TrimSpace(e.StationCounter)
		stationName := strings.TrimSpace(e.Station)
		countryName := strings.TrimSpace(e.Country)
		if counter != "" {
			stationID = stationByCounter[counter]
		}
		if stationID == 0 && stationName != "" {
			stationID = stationByName[strings.ToLower(stationName)]
		}
		countryID := int64(0)
		if countryName != "" {
			countryID = countryByName[strings.ToLower(countryName)]
			if countryID == 0 {
				id, err := findOrCreateCountry(tx, "", countryName, 0)
				if err != nil {
					return fmt.Errorf("upgrade countries: %w", err)
				}
				countryID = id
				countryByName[strings.ToLower(countryName)] = id
			}
		}
		if stationID == 0 {
			name := stationName
			if name == "" {
				if counter != "" {
					name = "Station " + counter
				} else {
					name = "Unknown station"
				}
			}
			id, err := findOrCreateStation(tx, counter, name, countryID)
			if err != nil {
				return fmt.Errorf("upgrade stations: %w", err)
			}
			stationID = id
			stCounter, err := ensureStationCounter(tx, stationID)
			if err != nil {
				return fmt.Errorf("station counter: %w", err)
			}
			counterByStationID[stationID] = stCounter
			if stCounter != "" {
				stationByCounter[stCounter] = stationID
			}
			if name != "" {
				stationByName[strings.ToLower(name)] = stationID
			}
		}
		if countryID == 0 {
			countryID = countryByStationID[stationID]
		}
		// Keep the station record's country in step with the entry.
		if countryID != 0 && countryByStationID[stationID] == 0 {
			if _, err := tx.Exec(`UPDATE stations SET country_id = ? WHERE id = ?`, countryID, stationID); err != nil {
				return fmt.Errorf("link station country: %w", err)
			}
			countryByStationID[stationID] = countryID
		}
		csvStation := counter
		if csvStation == "" {
			csvStation = counterByStationID[stationID]
		}
		if _, err := tx.Exec(`UPDATE loggings_old SET station_id = ?, station_counter = ? WHERE id = ?`,
			nullableID(countryID), csvStation, e.ID); err != nil {
			return fmt.Errorf("link log entry country: %w", err)
		}
	}

	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create upgraded loggings: %w", err)
	}
	oldCols, err := columnsIn(tx, "loggings_old")
	if err != nil {
		return err
	}
	newCols := map[string]bool{}
	for _, name := range logEntryColumnOrder() {
		newCols[name] = true
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if oldCols[name] && newCols[name] {
			copyCols = append(copyCols, name)
		}
	}
	quoted := make([]string, len(copyCols))
	for i, c := range copyCols {
		quoted[i] = `"` + c + `"`
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(quoted, ", ") + `) SELECT ` + strings.Join(quoted, ", ") + ` FROM loggings_old ORDER BY id`); err != nil {
		return fmt.Errorf("copy log entries: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("finish database upgrade: %w", err)
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create app settings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate log entry indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish database upgrade: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("turn on database links: %w", err)
	}
	return s.checkForeignKeys()
}

// addColumnIfMissing runs ALTER TABLE ... ADD COLUMN only when the column is absent.
func addColumnIfMissing(db sqlExecer, table, column, ddl string) error {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + ddl)
	return err
}

// columnsIn returns the column names of a table using the given transaction.
func columnsIn(db *sql.Tx, table string) (map[string]bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

// relinkStationIDToCountries upgrades a database that already had a numeric
// loggings.station_id column pointing at stations (or without a foreign
// key). Afterwards loggings.station_id references countries(id), and
// station_counter carries the station counter so the station record is still linked.
func (s *LogService) relinkStationIDToCountries(oldPointsToStations bool) error {
	// Make sure every station record has a counter to match station_counter against.
	emptyRows, err := s.db.Query(`SELECT id FROM stations WHERE COALESCE(counter, '') = ''`)
	if err != nil {
		return fmt.Errorf("find stations without counter: %w", err)
	}
	var emptyIDs []int64
	for emptyRows.Next() {
		var id int64
		if err := emptyRows.Scan(&id); err != nil {
			emptyRows.Close()
			return err
		}
		emptyIDs = append(emptyIDs, id)
	}
	emptyRows.Close()
	for _, id := range emptyIDs {
		if _, err := ensureStationCounter(s.db, id); err != nil {
			return fmt.Errorf("give station a counter: %w", err)
		}
	}

	type stInfo struct {
		counter   string
		countryID int64
	}
	stByID := map[int64]stInfo{}
	stByCounter := map[string]stInfo{}
	stRows, err := s.db.Query(`SELECT id, COALESCE(counter, ''), COALESCE(country_id, 0) FROM stations`)
	if err != nil {
		return fmt.Errorf("read stations for relink: %w", err)
	}
	for stRows.Next() {
		var id int64
		var info stInfo
		if err := stRows.Scan(&id, &info.counter, &info.countryID); err != nil {
			stRows.Close()
			return fmt.Errorf("read station for relink: %w", err)
		}
		stByID[id] = info
		if info.counter != "" {
			stByCounter[info.counter] = info
		}
	}
	stRows.Close()
	if err := stRows.Err(); err != nil {
		return err
	}

	validCountry := map[int64]bool{}
	coRows, err := s.db.Query(`SELECT id FROM countries`)
	if err != nil {
		return fmt.Errorf("read countries for relink: %w", err)
	}
	for coRows.Next() {
		var id int64
		if err := coRows.Scan(&id); err != nil {
			coRows.Close()
			return err
		}
		validCountry[id] = true
	}
	coRows.Close()

	type linkFix struct {
		id        int64
		countryID int64
		csvSta    string
	}
	var fixes []linkFix
	rows, err := s.db.Query(`SELECT id, COALESCE(station_id, 0), COALESCE(station_counter, '') FROM loggings ORDER BY id`)
	if err != nil {
		return fmt.Errorf("read entries for relink: %w", err)
	}
	for rows.Next() {
		var id, rawStationID int64
		var csvRaw string
		if err := rows.Scan(&id, &rawStationID, &csvRaw); err != nil {
			rows.Close()
			return err
		}
		csvStation := strings.TrimSpace(csvRaw)
		countryID := int64(0)
		if oldPointsToStations {
			if info, ok := stByID[rawStationID]; ok {
				countryID = info.countryID
				if csvStation == "" {
					csvStation = info.counter
				}
			}
		} else if validCountry[rawStationID] {
			countryID = rawStationID
		}
		if countryID == 0 && csvStation != "" {
			if info, ok := stByCounter[csvStation]; ok {
				countryID = info.countryID
			}
		}
		fixes = append(fixes, linkFix{id: id, countryID: countryID, csvSta: csvStation})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	return s.rebuildLogEntriesTable(func(tx *sql.Tx) error {
		for _, f := range fixes {
			if _, err := tx.Exec(`UPDATE loggings_old SET station_id = ?, station_counter = ? WHERE id = ?`,
				nullableID(f.countryID), f.csvSta, f.id); err != nil {
				return fmt.Errorf("relink entry %d: %w", f.id, err)
			}
		}
		return nil
	})
}

// rebuildLogEntriesTable rebuilds loggings from logEntriesDDL inside one
// transaction, runs fillNewLinks to populate loggings_old's link columns,
// then copies every shared column over and recreates all indexes.
func (s *LogService) rebuildLogEntriesTable(fillNewLinks func(tx *sql.Tx) error) error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare database upgrade: %w", err)
	}
	defer func() {
		_, _ = s.db.Exec(`PRAGMA foreign_keys = ON`)
	}()

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start database upgrade: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("upgrade log entries: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create upgraded loggings: %w", err)
	}
	if !cols["station_id"] {
		if _, err := tx.Exec(`ALTER TABLE loggings_old ADD COLUMN station_id INTEGER`); err != nil {
			return fmt.Errorf("add station_id to old log entries: %w", err)
		}
	}
	if fillNewLinks != nil {
		if err := fillNewLinks(tx); err != nil {
			return err
		}
	}

	oldCols := map[string]bool{}
	colRows, err := tx.Query(`PRAGMA table_info(loggings_old)`)
	if err != nil {
		return err
	}
	for colRows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := colRows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			colRows.Close()
			return err
		}
		oldCols[name] = true
	}
	colRows.Close()
	if err := colRows.Err(); err != nil {
		return err
	}

	newCols := map[string]bool{}
	for _, name := range logEntryColumnOrder() {
		newCols[name] = true
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if oldCols[name] && newCols[name] {
			copyCols = append(copyCols, name)
		}
	}
	quoted := make([]string, len(copyCols))
	for i, c := range copyCols {
		quoted[i] = `"` + c + `"`
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(quoted, ", ") + `) SELECT ` + strings.Join(quoted, ", ") + ` FROM loggings_old ORDER BY id`); err != nil {
		return fmt.Errorf("copy log entries: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("finish database upgrade: %w", err)
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create app settings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate log entry indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish database upgrade: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("turn on database links: %w", err)
	}
	return s.checkForeignKeys()
}

func (s *LogService) checkForeignKeys() error {
	checkRows, err := s.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("check database links: %w", err)
	}
	defer checkRows.Close()
	if checkRows.Next() {
		return errors.New("database upgrade left an entry pointing at a missing record")
	}
	return checkRows.Err()
}

func ensureLogEntryIndexes(db sqlExecer) error {
	_, err := db.Exec(`
CREATE INDEX IF NOT EXISTS idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX IF NOT EXISTS idx_loggings_station_counter ON loggings(station_counter);
CREATE INDEX IF NOT EXISTS idx_loggings_frequency ON loggings(frequency);
`)
	return err
}

// lookupTablesDDL creates the station, country and continent records.
// Each record has a numeric id and links to the record one level up:
//
//	stations.country_id   -> countries.id
//	countries.continent_id -> continents.id
const lookupTablesDDL = `
CREATE TABLE IF NOT EXISTS continents (
	id     INTEGER PRIMARY KEY AUTOINCREMENT,
	abbrev TEXT NOT NULL DEFAULT '',
	name   TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS countries (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	counter      TEXT NOT NULL DEFAULT '',
	name         TEXT NOT NULL DEFAULT '',
	continent_id INTEGER REFERENCES continents(id) ON DELETE SET NULL,
	arabic       INTEGER NOT NULL DEFAULT 0,
	tropical     INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS stations (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	counter           TEXT NOT NULL DEFAULT '',
	name              TEXT NOT NULL DEFAULT '',
	country_id        INTEGER REFERENCES countries(id) ON DELETE SET NULL,
	station_time      INTEGER NOT NULL DEFAULT 0,
	station_religious INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS choices (
	field  TEXT NOT NULL,
	choice TEXT NOT NULL,
	PRIMARY KEY (field, choice)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_continents_abbrev ON continents(abbrev) WHERE abbrev <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_stations_counter ON stations(counter) WHERE counter <> '';
CREATE INDEX IF NOT EXISTS idx_continents_name ON continents(name COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_countries_name ON countries(name COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_stations_name ON stations(name COLLATE NOCASE);
`

// ensureLookupColumns adds the SWLog Country and Station fields that were
// added after the first linked-record schema (Country.Arabic/Tropical and
// Station.StationTime/StationReligious).
func (s *LogService) ensureLookupColumns() error {
	extra := []struct {
		table string
		name  string
		ddl   string
	}{
		{"countries", "arabic", "INTEGER NOT NULL DEFAULT 0"},
		{"countries", "tropical", "INTEGER NOT NULL DEFAULT 0"},
		{"stations", "station_time", "INTEGER NOT NULL DEFAULT 0"},
		{"stations", "station_religious", "INTEGER NOT NULL DEFAULT 0"},
	}
	for _, col := range extra {
		cols, err := s.tableColumns(col.table)
		if err != nil {
			return err
		}
		if cols[col.name] {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE ` + col.table + ` ADD COLUMN ` + col.name + ` ` + col.ddl); err != nil {
			return fmt.Errorf("upgrade %s table: %w", col.table, err)
		}
	}
	return nil
}

// logEntriesDDL creates the logbook table. loggings.station_id links to the
// country record (countries.id) as the person asked; the station record
// is reached by its counter (loggings.station_counter -> stations.counter)
// and that station points at the same country record
// (stations.country_id -> countries.id). Neither the station name
// nor the country name is stored in loggings.
func logEntriesDDL() string {
	return `
CREATE TABLE IF NOT EXISTS loggings (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	date             TEXT    NOT NULL,
	start_time       TEXT    NOT NULL,
	frequency        REAL    NOT NULL,
	mode             TEXT    NOT NULL DEFAULT 'AM',
	language         TEXT    NOT NULL DEFAULT '',
	station_counter  TEXT    NOT NULL,
	signal           INTEGER,
	notes            TEXT,
	created_at       TEXT,
	updated_at       TEXT,
	sinpo            TEXT,
	end_time         TEXT,
	receiver         TEXT,
	antenna          TEXT,
	listening_location   TEXT,
	date_sent        TEXT,
	date_rcvd        TEXT,
	enclosures       TEXT,
	veri_type        TEXT,
	postage          TEXT,
	veri_signer      TEXT,
	qsl              TEXT,
	qsl_description  TEXT,
	qsl_id           TEXT,
	followup         TEXT,
	extra1           TEXT,
	extra2           TEXT,
	extra3           TEXT,
	extra4           TEXT,
	report1          INTEGER,
	report2          INTEGER,
	report3          INTEGER,
	report4          INTEGER,
	report5          INTEGER,
	report6          INTEGER,
	qsl_paper        INTEGER,
	qsl_email        INTEGER
);
CREATE INDEX IF NOT EXISTS idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX IF NOT EXISTS idx_loggings_station_counter ON loggings(station_counter);
CREATE INDEX IF NOT EXISTS idx_loggings_frequency ON loggings(frequency);
`
}

// logEntryColumnOrder lists the columns of the logbook table in the order
// they are created.
func logEntryColumnOrder() []string {
	cols := []string{
		"id", "date", "start_time", "frequency", "mode", "language", "station_counter",
		"signal", "notes", "created_at", "updated_at", "sinpo",
		"end_time", "receiver", "antenna", "listening_location", "date_sent", "date_rcvd",
		"enclosures", "veri_type", "postage", "veri_signer", "qsl", "qsl_description",
		"qsl_id", "followup", "extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"qsl_paper", "qsl_email",
	}
	return cols
}

// extraEntryColumns are the optional columns added for imported SWLog records.
var extraEntryColumns = []struct {
	name string
	ddl  string
}{
	{"sinpo", "TEXT NOT NULL DEFAULT ''"},
	{"end_time", "TEXT NOT NULL DEFAULT ''"},
	{"receiver", "TEXT NOT NULL DEFAULT ''"},
	{"antenna", "TEXT NOT NULL DEFAULT ''"},
	{"listening_location", "TEXT NOT NULL DEFAULT ''"},
	{"date_sent", "TEXT NOT NULL DEFAULT ''"},
	{"date_rcvd", "TEXT NOT NULL DEFAULT ''"},
	{"enclosures", "TEXT NOT NULL DEFAULT ''"},
	{"veri_type", "TEXT NOT NULL DEFAULT ''"},
	{"postage", "TEXT NOT NULL DEFAULT ''"},
	{"veri_signer", "TEXT NOT NULL DEFAULT ''"},
	{"qsl", "TEXT NOT NULL DEFAULT ''"},
	{"qsl_description", "TEXT NOT NULL DEFAULT ''"},
	{"qsl_id", "TEXT NOT NULL DEFAULT ''"},
	{"followup", "TEXT NOT NULL DEFAULT ''"},
}

// BandForFrequency maps a frequency in kHz to a familiar radio band name.
func BandForFrequency(khz float64) string {
	switch {
	case khz <= 0:
		return "Unknown"
	case khz < 30:
		return "VLF"
	case khz < 300:
		return "LF"
	case khz < 3000:
		return "MF / MW"
	case khz < 30000:
		switch {
		case khz >= 1750 && khz <= 2000:
			return "160m"
		case khz >= 3500 && khz <= 4000:
			return "80m"
		case khz >= 4750 && khz <= 5060:
			return "60m"
		case khz >= 5900 && khz <= 6200:
			return "49m"
		case khz >= 7200 && khz <= 7450:
			return "41m"
		case khz >= 9400 && khz <= 9900:
			return "31m"
		case khz >= 11600 && khz <= 12100:
			return "25m"
		case khz >= 13570 && khz <= 13870:
			return "22m"
		case khz >= 15100 && khz <= 15800:
			return "19m"
		case khz >= 17480 && khz <= 17900:
			return "16m"
		case khz >= 18900 && khz <= 19020:
			return "15m"
		case khz >= 21450 && khz <= 21850:
			return "13m"
		case khz >= 25670 && khz <= 26100:
			return "11m"
		default:
			return "HF"
		}
	case khz < 300000:
		return "VHF"
	default:
		return "UHF"
	}
}

func scanEntry(rows interface{ Scan(...any) error }) (LogEntry, error) {
	var e LogEntry
	err := rows.Scan(&e.ID, &e.Date, &e.TimeUTC, &e.Frequency, &e.StationID, &e.Station, &e.Mode,
		&e.Signal, &e.CountryID, &e.Country, &e.Language, &e.Notes, &e.CreatedAt, &e.UpdatedAt,
		&e.Continent,
		&e.EndTime, &e.Receiver, &e.Antenna, &e.ListeningFrom,
		&e.DateSent, &e.DateRcvd, &e.Enclosures, &e.VeriType, &e.Postage, &e.VeriSigner,
		&e.QSLDescription, &e.Followup,
		&e.Extra1, &e.Extra2, &e.Extra3, &e.Extra4,
		&e.Report1, &e.Report2, &e.Report3, &e.Report4, &e.Report5, &e.Report6,
		&e.QSLPaper, &e.QSLEmail)
	if err != nil {
		return e, err
	}
	e.Band = BandForFrequency(e.Frequency)
	// Paper QSL verification is recorded by date_rcvd: a non-empty received
	// date means the QSL was verified on paper.
	e.QSLPaper = boolInt(strings.TrimSpace(e.DateRcvd) != "")
	return e, nil
}

// entrySelectFrom joins each log entry to its station record
// (loggings.station_id -> stations.id) and its country record
// (stations.country_id -> countries.id).
const entrySelectFrom = `
	FROM loggings e
	LEFT JOIN stations st ON st.id = e.station_id
	LEFT JOIN countries co ON co.id = st.country_id`

var entryColumns = `e.id, e.date, e.start_time, e.frequency,
	e.station_id, COALESCE(st.name, ''), e.mode, COALESCE(e.signal, ''),
	COALESCE(st.country_id, 0), COALESCE(co.name, ''), e.language, COALESCE(e.notes, ''), COALESCE(e.created_at, ''), COALESCE(e.updated_at, ''),
	COALESCE(co.continent, ''),
	COALESCE(e.end_time, ''), COALESCE(e.receiver, ''), COALESCE(e.antenna, ''), COALESCE(e.listening_location, ''),
	COALESCE(e.qsl_sent_date, ''), COALESCE(e.qsl_rcvd_date, ''), COALESCE(e.qsl_enclosures, ''), COALESCE(e.qsl_veri_type, ''), COALESCE(e.qsl_postage, ''), COALESCE(e.qsl_veri_signer, ''),
	COALESCE(e.qsl_description, ''), COALESCE(e.qsl_followup, ''),
	COALESCE(e.extra1, ''), COALESCE(e.extra2, ''), COALESCE(e.extra3, ''), COALESCE(e.extra4, ''),
	COALESCE(e.report1, 0), COALESCE(e.report2, 0), COALESCE(e.report3, 0), COALESCE(e.report4, 0), COALESCE(e.report5, 0), COALESCE(e.report6, 0),
	COALESCE(e.qsl_paper, 0), COALESCE(e.qsl_email, 0)`

// ListEntries returns log entries matching the filter, sorted as requested.
func (s *LogService) ListEntries(filter LogFilter) ([]LogEntry, error) {
	search := strings.TrimSpace(filter.Search)
	mode := strings.TrimSpace(filter.Mode)
	band := strings.TrimSpace(filter.Band)
	country := strings.TrimSpace(filter.Country)

	query := `SELECT ` + entryColumns + entrySelectFrom + ` WHERE 1=1`
	args := make([]any, 0, 6)
	if search != "" {
		like := "%" + escapeLike(search) + "%"
		query += ` AND (COALESCE(st.name, '') LIKE ? ESCAPE '\'
			OR COALESCE(co.name, '') LIKE ? ESCAPE '\' OR COALESCE(co.continent, '') LIKE ? ESCAPE '\'
			OR e.language LIKE ? ESCAPE '\' OR e.notes LIKE ? ESCAPE '\' OR e.mode LIKE ? ESCAPE '\'
			OR CAST(e.frequency AS TEXT) LIKE ? ESCAPE '\' OR e.date LIKE ? ESCAPE '\'
			OR e.receiver LIKE ? ESCAPE '\' OR e.antenna LIKE ? ESCAPE '\' OR e.listening_location LIKE ? ESCAPE '\'
			OR e.qsl_description LIKE ? ESCAPE '\' OR e.qsl_veri_signer LIKE ? ESCAPE '\'
			OR e.signal LIKE ? ESCAPE '\')`
		for i := 0; i < 14; i++ {
			args = append(args, like)
		}
	}
	if mode != "" && !strings.EqualFold(mode, "all") {
		query += ` AND UPPER(e.mode) = UPPER(?)`
		args = append(args, mode)
	}
	if country != "" && !strings.EqualFold(country, "all") {
		query += ` AND UPPER(COALESCE(co.name, '')) = UPPER(?)`
		args = append(args, country)
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("read log entries: %w", err)
	}
	defer rows.Close()

	entries := make([]LogEntry, 0)
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("read log entry: %w", err)
		}
		if band != "" && !strings.EqualFold(band, "all") && !strings.EqualFold(e.Band, band) {
			continue
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read log entries: %w", err)
	}
	sortEntries(entries, filter.Sort)
	return entries, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func sortEntries(entries []LogEntry, order string) {
	less := func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Date != b.Date {
			return a.Date > b.Date
		}
		return a.TimeUTC > b.TimeUTC
	}
	switch order {
	case "oldest":
		less = func(i, j int) bool {
			a, b := entries[i], entries[j]
			if a.Date != b.Date {
				return a.Date < b.Date
			}
			return a.TimeUTC < b.TimeUTC
		}
	case "frequency_asc":
		less = func(i, j int) bool {
			if entries[i].Frequency != entries[j].Frequency {
				return entries[i].Frequency < entries[j].Frequency
			}
			return entries[i].TimeUTC < entries[j].TimeUTC
		}
	case "frequency_desc":
		less = func(i, j int) bool {
			if entries[i].Frequency != entries[j].Frequency {
				return entries[i].Frequency > entries[j].Frequency
			}
			return entries[i].TimeUTC < entries[j].TimeUTC
		}
	case "station":
		less = func(i, j int) bool {
			return strings.ToUpper(entries[i].Station) < strings.ToUpper(entries[j].Station)
		}
	case "signal":
		less = func(i, j int) bool { return strings.ToUpper(entries[i].Signal) > strings.ToUpper(entries[j].Signal) }
	}
	sort.SliceStable(entries, less)
}

// GetEntry returns a single entry by id.
func (s *LogService) GetEntry(id int64) (LogEntry, error) {
	var e LogEntry
	row := s.db.QueryRow(`SELECT `+entryColumns+entrySelectFrom+` WHERE e.id = ?`, id)
	e, err := scanEntry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return e, fmt.Errorf("entry %d was not found", id)
	}
	if err != nil {
		return e, fmt.Errorf("read log entry: %w", err)
	}
	return e, nil
}

func validateEntry(e *LogEntry) error {
	e.Date = strings.TrimSpace(e.Date)
	e.TimeUTC = strings.TrimSpace(e.TimeUTC)
	e.Station = strings.TrimSpace(e.Station)
	e.Mode = strings.TrimSpace(e.Mode)
	e.Signal = strings.TrimSpace(e.Signal)
	e.Country = strings.TrimSpace(e.Country)
	e.Language = strings.TrimSpace(e.Language)
	e.Notes = strings.TrimSpace(e.Notes)
	e.EndTime = strings.TrimSpace(e.EndTime)
	e.Receiver = strings.TrimSpace(e.Receiver)
	e.Antenna = strings.TrimSpace(e.Antenna)
	e.ListeningFrom = strings.TrimSpace(e.ListeningFrom)
	e.DateSent = strings.TrimSpace(e.DateSent)
	e.DateRcvd = strings.TrimSpace(e.DateRcvd)
	e.QSLPaper = boolInt(e.DateRcvd != "")
	e.Enclosures = strings.TrimSpace(e.Enclosures)
	e.VeriType = strings.TrimSpace(e.VeriType)
	e.Postage = strings.TrimSpace(e.Postage)
	e.VeriSigner = strings.TrimSpace(e.VeriSigner)
	e.QSLDescription = strings.TrimSpace(e.QSLDescription)
	e.Followup = strings.TrimSpace(e.Followup)
	e.Extra1 = strings.TrimSpace(e.Extra1)
	e.Extra2 = strings.TrimSpace(e.Extra2)
	e.Extra3 = strings.TrimSpace(e.Extra3)
	e.Extra4 = strings.TrimSpace(e.Extra4)
	for _, v := range []string{e.Extra1, e.Extra2, e.Extra3, e.Extra4} {
		if len([]rune(v)) > 60 {
			return errors.New("custom fields can be at most 60 characters")
		}
	}

	if e.Date == "" {
		e.Date = time.Now().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", e.Date); err != nil {
		return errors.New("please enter the date as YYYY-MM-DD")
	}
	if e.TimeUTC == "" {
		e.TimeUTC = "00:00"
	}
	normalizedTime, err := normalizeClockTime(e.TimeUTC)
	if err != nil {
		return errors.New("please enter the time (UTC) as HHMM or HH:MM")
	}
	e.TimeUTC = normalizedTime
	if e.EndTime != "" {
		normalizedEnd, err := normalizeClockTime(e.EndTime)
		if err != nil {
			return errors.New("please enter the end time as HHMM or HH:MM")
		}
		e.EndTime = normalizedEnd
	}
	if e.Frequency <= 0 {
		return errors.New("please enter a frequency greater than 0 kHz")
	}
	if e.Frequency >= 100000000 {
		return errors.New("frequency is too large; enter it in kHz")
	}
	if e.Station == "" {
		return errors.New("please enter a station name")
	}
	if len([]rune(e.Station)) > maxStationNameLength {
		return fmt.Errorf("station name is too long (at most %d characters, the size of the original Station.Name field)", maxStationNameLength)
	}
	if e.Mode == "" {
		e.Mode = "AM"
	}
	if len([]rune(e.Mode)) > maxModeLength {
		return fmt.Errorf("mode name is too long (at most %d characters, the size of the original Logging.Mode field)", maxModeLength)
	}
	// The remaining text fields are limited to the sizes of their original
	// Access columns (see the constants above).
	for _, f := range []struct {
		name   string
		value  string
		column string
		max    int
	}{
		{"language", e.Language, "Logging.Language", maxLanguageLength},
		{"receiver", e.Receiver, "Logging.Receiver", maxReceiverLength},
		{"antenna", e.Antenna, "Logging.Antenna", maxAntennaLength},
		{"signal", e.Signal, "Logging.Signal", maxSignalLength},
		{"heard from", e.ListeningFrom, "Logging.Location", maxLocationLength},
		{"postage", e.Postage, "Logging.Postage", maxPostageLength},
		{"verified by", e.VeriSigner, "Logging.VeriSigner", maxVeriSignerLength},
		{"enclosures", e.Enclosures, "Logging.Enclosures", maxEnclosuresLength},
		{"QSL description", e.QSLDescription, "Logging.[QSL Description]", maxQSLDescLength},
	} {
		if len([]rune(f.value)) > f.max {
			return fmt.Errorf("the %s is too long (at most %d characters, the size of the original %s field)", f.name, f.max, f.column)
		}
	}
	if len([]rune(e.Notes)) > maxNotesLength {
		return fmt.Errorf("notes are too long (at most %d characters: the original Notes and Comments fields)", maxNotesLength)
	}
	e.Frequency = roundFrequency(e.Frequency)
	return nil
}

func normalizeClockTime(value string) (string, error) {
	s := strings.TrimSpace(value)
	var layout string
	switch {
	case len(s) == 4 && allDigits(s):
		layout = "1504"
	case len(s) == 5 && s[2] == ':':
		layout = "15:04"
	case len(s) == 8 && s[2] == ':' && s[5] == ':':
		layout = "15:04:05"
	default:
		return "", errors.New("invalid time")
	}
	parsed, err := time.Parse(layout, s)
	if err != nil {
		return "", err
	}
	return parsed.Format("15:04"), nil
}

func roundFrequency(f float64) float64 {
	// Keep three decimals of a kHz (1 Hz resolution) without float noise.
	return float64(int64(f*1000+0.5)) / 1000
}

// SaveEntry creates a new entry (ID 0) or updates an existing one.
// loggings.station_id links directly to the resolved station record.
func (s *LogService) SaveEntry(entry LogEntry) (LogEntry, error) {
	// A new entry starts with the original form's default Receiver, Antenna
	// and Location (FUN_00434120 @ 0x434120). An existing entry is left as
	// edited, so clearing a field still saves it empty.
	if entry.ID == 0 {
		if strings.TrimSpace(entry.Receiver) == "" {
			entry.Receiver = defaultReceiver
		}
		if strings.TrimSpace(entry.Antenna) == "" {
			entry.Antenna = defaultAntenna
		}
		if strings.TrimSpace(entry.ListeningFrom) == "" {
			entry.ListeningFrom = defaultLocation
		}
	}
	if err := validateEntry(&entry); err != nil {
		return LogEntry{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, stationID, err := resolveEntryStation(s.db, &entry)
	if err != nil {
		return LogEntry{}, fmt.Errorf("save station record: %w", err)
	}
	if stationID == 0 {
		return LogEntry{}, errors.New("please enter a station name")
	}
	entry.StationID = stationID
	if entry.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO loggings
			(date, start_time, frequency, mode, signal, language, notes, created_at, updated_at,
			 end_time, receiver, antenna, listening_location, qsl_sent_date, qsl_rcvd_date,
			 qsl_enclosures, qsl_veri_type, qsl_postage, qsl_veri_signer, qsl_description, qsl_followup, station_id,
			 extra1, extra2, extra3, extra4, report1, report2, report3, report4, report5, report6, qsl_paper, qsl_email)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.Date, entry.TimeUTC, entry.Frequency, entry.Mode, entry.Signal,
			entry.Language, entry.Notes, now, now,
			entry.EndTime, entry.Receiver, entry.Antenna, entry.ListeningFrom,
			entry.DateSent, entry.DateRcvd, entry.Enclosures, entry.VeriType, entry.Postage,
			entry.VeriSigner, entry.QSLDescription, entry.Followup, stationID,
			entry.Extra1, entry.Extra2, entry.Extra3, entry.Extra4,
			boolInt(entry.Report1 > 0), boolInt(entry.Report2 > 0), boolInt(entry.Report3 > 0),
			boolInt(entry.Report4 > 0), boolInt(entry.Report5 > 0), boolInt(entry.Report6 > 0),
			boolInt(entry.QSLPaper > 0), boolInt(entry.QSLEmail > 0))
		if err != nil {
			return LogEntry{}, fmt.Errorf("save log entry: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return LogEntry{}, fmt.Errorf("save log entry: %w", err)
		}
		emitEvent("loggingsChanged", LoggingChange{Action: "added", ID: id})
		return s.GetEntry(id)
	}

	res, err := s.db.Exec(`UPDATE loggings SET
		date = ?, start_time = ?, frequency = ?, mode = ?, signal = ?,
		language = ?, notes = ?, updated_at = ?,
		end_time = ?, receiver = ?, antenna = ?, listening_location = ?,
		qsl_sent_date = ?, qsl_rcvd_date = ?, qsl_enclosures = ?, qsl_veri_type = ?, qsl_postage = ?,
		qsl_veri_signer = ?, qsl_description = ?, qsl_followup = ?, station_id = ?,
		extra1 = ?, extra2 = ?, extra3 = ?, extra4 = ?, report1 = ?, report2 = ?, report3 = ?, report4 = ?,
		report5 = ?, report6 = ?, qsl_paper = ?, qsl_email = ?
		WHERE id = ?`,
		entry.Date, entry.TimeUTC, entry.Frequency, entry.Mode, entry.Signal,
		entry.Language, entry.Notes, now,
		entry.EndTime, entry.Receiver, entry.Antenna, entry.ListeningFrom,
		entry.DateSent, entry.DateRcvd, entry.Enclosures, entry.VeriType, entry.Postage,
		entry.VeriSigner, entry.QSLDescription, entry.Followup, stationID,
		entry.Extra1, entry.Extra2, entry.Extra3, entry.Extra4,
		boolInt(entry.Report1 > 0), boolInt(entry.Report2 > 0), boolInt(entry.Report3 > 0),
		boolInt(entry.Report4 > 0), boolInt(entry.Report5 > 0), boolInt(entry.Report6 > 0),
		boolInt(entry.QSLPaper > 0), boolInt(entry.QSLEmail > 0), entry.ID)
	if err != nil {
		return LogEntry{}, fmt.Errorf("update log entry: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return LogEntry{}, fmt.Errorf("entry %d was not found", entry.ID)
	}
	emitEvent("loggingsChanged", LoggingChange{Action: "updated", ID: entry.ID})
	saved, err := s.GetEntry(entry.ID)
	if err != nil {
		return LogEntry{}, err
	}
	return saved, nil
}

// DeleteEntry removes a log entry.
func (s *LogService) DeleteEntry(id int64) error {
	res, err := s.db.Exec(`DELETE FROM loggings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete log entry: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("entry %d was not found", id)
	}
	emitEvent("loggingsChanged", LoggingChange{Action: "deleted", ID: id})
	return nil
}

// GetStats calculates summary numbers and breakdowns from the database.
func (s *LogService) GetStats() (Stats, error) {
	st := Stats{BandCounts: []BandCount{}, ModeCounts: []ModeCount{}, TopStations: []StationCount{}}

	row := s.db.QueryRow(`SELECT COUNT(*),
		COUNT(DISTINCT CASE WHEN COALESCE(st.name, '') <> '' THEN st.id END),
		COUNT(DISTINCT CASE WHEN COALESCE(co.name, '') <> '' THEN co.id END)
		` + entrySelectFrom)
	if err := row.Scan(&st.Total, &st.Stations, &st.Countries); err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	signalRows, err := s.db.Query(`SELECT COALESCE(signal, '') FROM loggings`)
	if err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	strengthSum, strengthCount := 0, 0
	for signalRows.Next() {
		var value string
		if err := signalRows.Scan(&value); err != nil {
			signalRows.Close()
			return st, fmt.Errorf("read statistics: %w", err)
		}
		if strings.TrimSpace(value) != "" {
			st.SignalCount++
		}
		if strength := SignalStrength(value); strength > 0 {
			strengthSum += strength
			strengthCount++
		}
	}
	signalRows.Close()
	if err := signalRows.Err(); err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	if strengthCount > 0 {
		st.AverageSignal = float64(strengthSum) / float64(strengthCount)
	}

	bandMap := map[string]int{}
	rows, err := s.db.Query(`SELECT frequency FROM loggings`)
	if err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	for rows.Next() {
		var f float64
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return st, fmt.Errorf("read statistics: %w", err)
		}
		bandMap[BandForFrequency(f)]++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	st.Bands = len(bandMap)
	for band, count := range bandMap {
		st.BandCounts = append(st.BandCounts, BandCount{Band: band, Count: count})
	}
	sort.Slice(st.BandCounts, func(i, j int) bool {
		if st.BandCounts[i].Count != st.BandCounts[j].Count {
			return st.BandCounts[i].Count > st.BandCounts[j].Count
		}
		return st.BandCounts[i].Band < st.BandCounts[j].Band
	})
	if len(st.BandCounts) > 0 {
		st.TopBand = st.BandCounts[0].Band
	}

	modeRows, err := s.db.Query(`SELECT UPPER(mode) AS m, COUNT(*) FROM loggings GROUP BY UPPER(mode) ORDER BY COUNT(*) DESC, UPPER(mode)`)
	if err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	for modeRows.Next() {
		var mc ModeCount
		if err := modeRows.Scan(&mc.Mode, &mc.Count); err != nil {
			modeRows.Close()
			return st, fmt.Errorf("read statistics: %w", err)
		}
		st.ModeCounts = append(st.ModeCounts, mc)
	}
	modeRows.Close()
	if err := modeRows.Err(); err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}

	// The station of an entry is found through loggings.station_id.
	stationRows, err := s.db.Query(`SELECT st.name, COUNT(*) AS c
		FROM loggings e JOIN stations st ON st.id = e.station_id
		WHERE COALESCE(st.name, '') <> '' GROUP BY st.id ORDER BY c DESC, UPPER(st.name) LIMIT 5`)
	if err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}
	for stationRows.Next() {
		var sc StationCount
		if err := stationRows.Scan(&sc.Station, &sc.Count); err != nil {
			stationRows.Close()
			return st, fmt.Errorf("read statistics: %w", err)
		}
		st.TopStations = append(st.TopStations, sc)
	}
	stationRows.Close()
	if err := stationRows.Err(); err != nil {
		return st, fmt.Errorf("read statistics: %w", err)
	}

	return st, nil
}

// GetFilterOptions returns the distinct bands, modes and countries in the logbook.
func (s *LogService) GetFilterOptions() (FilterOptions, error) {
	opts := FilterOptions{Bands: []string{}, Modes: []string{}, Countries: []string{}}
	entries, err := s.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		return opts, err
	}
	bandSet := map[string]bool{}
	modeSet := map[string]bool{}
	countrySet := map[string]bool{}
	for _, e := range entries {
		bandSet[e.Band] = true
		if e.Mode != "" {
			modeSet[strings.ToUpper(e.Mode)] = true
		}
		if e.Country != "" {
			countrySet[e.Country] = true
		}
	}
	for b := range bandSet {
		opts.Bands = append(opts.Bands, b)
	}
	for m := range modeSet {
		opts.Modes = append(opts.Modes, m)
	}
	for c := range countrySet {
		opts.Countries = append(opts.Countries, c)
	}
	sort.Strings(opts.Bands)
	sort.Strings(opts.Modes)
	sort.Strings(opts.Countries)
	return opts, nil
}

// GetAppInfo returns basic information about the app and its database.
func (s *LogService) GetAppInfo() (AppInfo, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&count); err != nil {
		return AppInfo{}, fmt.Errorf("read database info: %w", err)
	}
	info := AppInfo{Version: appVersion, Database: s.path, EntryCount: count}
	_ = s.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'last_import_source'`).Scan(&info.ImportPath)
	_ = s.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'last_import_at'`).Scan(&info.ImportAt)
	return info, nil
}

// SeedSampleData fills an empty logbook with a handful of example entries.
// It does nothing when the logbook already has entries.
func (s *LogService) SeedSampleData() error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&count); err != nil {
		return fmt.Errorf("read log entries: %w", err)
	}
	if count > 0 {
		return nil
	}
	samples := []LogEntry{
		{Date: "2026-12-26", TimeUTC: "21:40", Frequency: 6070, Station: "Northlight Shortwave", Mode: "AM", Signal: "45444", Country: "Iceland", Continent: "Europe", Language: "English", Notes: "Music hour followed by a clear world news bulletin. Fading near the end."},
		{Date: "2026-12-26", TimeUTC: "19:15", Frequency: 11780, Station: "Tropic Signal Radio", Mode: "AM", Signal: "Good", Country: "Brazil", Continent: "South America", Language: "Portuguese", Notes: "Football commentary, strong carrier with light local noise."},
		{Date: "2026-12-25", TimeUTC: "22:05", Frequency: 9840, Station: "Meridian World Service", Mode: "AM", Signal: "55544", Country: "Portugal", Continent: "Europe", Language: "English", Notes: "Evening magazine programme. Very steady signal, the best rating on peaks."},
		{Date: "2026-12-25", TimeUTC: "16:30", Frequency: 15330, Station: "Aurora International", Mode: "AM", Signal: "Fair", Country: "Japan", Continent: "Asia", Language: "Japanese", Notes: "Short feature about winter wildlife, then a weather report."},
		{Date: "2026-12-24", TimeUTC: "23:10", Frequency: 5960, Station: "Harbour Relay", Mode: "AM", Signal: "34333", Country: "Canada", Continent: "North America", Language: "English", Notes: "Faint maritime news bulletin; heard best on the long wire antenna."},
		{Date: "2026-12-24", TimeUTC: "18:45", Frequency: 13740, Station: "Cedar Radio Network", Mode: "AM", Signal: "43444", Country: "Germany", Continent: "Europe", Language: "German", Notes: "Jazz concert recording. Interference from a nearby utility signal."},
		{Date: "2026-12-23", TimeUTC: "20:20", Frequency: 7220, Station: "Pacific Voice Radio", Mode: "AM", Signal: "44445", Country: "Australia", Continent: "Oceania", Language: "English", Notes: "Listener letters and a station identification every ten minutes."},
		{Date: "2026-12-23", TimeUTC: "14:05", Frequency: 17850, Station: "Continental Broadcast", Mode: "AM", Signal: "22232", Country: "India", Continent: "Asia", Language: "Hindi", Notes: "Weak daytime signal, mostly speech. Worth retrying after sunset."},
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("save sample data: %w", err)
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO loggings
		(date, start_time, frequency, mode, signal, language, notes, created_at, updated_at, station_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("save sample data: %w", err)
	}
	defer stmt.Close()
	for _, e := range samples {
		var countryID int64
		if e.Country != "" {
			countryID, err = resolveCountryByStation(tx, e.Country, e.Station)
			if err != nil {
				return fmt.Errorf("save sample data: %w", err)
			}
		}
		stationID, err := findOrCreateStationByName(tx, e.Station, countryID)
		if err != nil {
			return fmt.Errorf("save sample data: %w", err)
		}
		if _, err := stmt.Exec(e.Date, e.TimeUTC, e.Frequency, e.Mode, e.Signal,
			e.Language, e.Notes, now, now, stationID); err != nil {
			return fmt.Errorf("save sample data: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save sample data: %w", err)
	}
	return nil
}

// migrateDropLogEntryStationID removes loggings.station_id: the country is
// derived through station_counter -> stations.counter -> stations.country_id.
func (s *LogService) migrateDropLogEntryStationID() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["station_id"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare loggings migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start loggings migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old`); err != nil {
		return fmt.Errorf("copy log entries: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate log entry indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish loggings migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateDropLoggingClubs removes the legacy clubs column from loggings.
func (s *LogService) migrateDropLoggingClubs() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["clubs"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare loggings clubs migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start loggings clubs migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish loggings clubs migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateDropSignalRaw removes the signal_raw column from loggings.
func (s *LogService) migrateDropSignalRaw() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["signal_raw"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare signal_raw migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start signal_raw migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish signal_raw migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateDropSourceCounter removes the legacy source_counter column.
func (s *LogService) migrateDropSourceCounter() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["source_counter"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare source_counter migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start source_counter migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP INDEX IF EXISTS idx_loggings_source_counter`); err != nil {
		return fmt.Errorf("drop source_counter index: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish source_counter migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateLoggingsSchemaV16 rebuilds loggings with the new column names and
// nullability rules (only date, start_time, frequency, mode, language and
// station_counter are NOT NULL).
func (s *LogService) migrateLoggingsSchemaV16() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare loggings schema migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start loggings schema migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish loggings schema migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateDropLoggingLocation removes the unused loggings.location column.
func (s *LogService) migrateDropLoggingLocation() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["location"] {
		return nil
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare location drop: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start location drop: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDL()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrder() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexes(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish location drop: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// logEntriesDDLv19 creates the current logbook table. station_id is a real
// foreign key to stations.id; stations.counter and loggings.station_counter are
// no longer used.
func logEntriesDDLv19() string {
	return `
CREATE TABLE IF NOT EXISTS loggings (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	date             TEXT    NOT NULL,
	start_time       TEXT    NOT NULL,
	frequency        REAL    NOT NULL,
	mode             TEXT    NOT NULL DEFAULT 'AM',
	language         TEXT    NOT NULL DEFAULT '',
	station_id       INTEGER NOT NULL REFERENCES stations(id) ON DELETE RESTRICT,
	signal           INTEGER,
	notes            TEXT,
	created_at       TEXT,
	updated_at       TEXT,
	sinpo            TEXT,
	end_time         TEXT,
	receiver         TEXT,
	antenna          TEXT,
	listening_location TEXT,
	date_sent        TEXT,
	date_rcvd        TEXT,
	enclosures       TEXT,
	veri_type        TEXT,
	postage          TEXT,
	veri_signer      TEXT,
	qsl              TEXT,
	qsl_description  TEXT,
	qsl_id           TEXT,
	followup         TEXT,
	extra1           TEXT,
	extra2           TEXT,
	extra3           TEXT,
	extra4           TEXT,
	report1          INTEGER,
	report2          INTEGER,
	report3          INTEGER,
	report4          INTEGER,
	report5          INTEGER,
	report6          INTEGER,
	qsl_paper        INTEGER,
	qsl_email        INTEGER
);
CREATE INDEX IF NOT EXISTS idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX IF NOT EXISTS idx_loggings_station_id ON loggings(station_id);
CREATE INDEX IF NOT EXISTS idx_loggings_frequency ON loggings(frequency);
`
}

// logEntryColumnOrderV19 lists the columns of the current loggings table.
func logEntryColumnOrderV19() []string {
	return []string{
		"id", "date", "start_time", "frequency", "mode", "language", "station_id",
		"signal", "notes", "created_at", "updated_at", "sinpo",
		"end_time", "receiver", "antenna", "listening_location", "date_sent", "date_rcvd",
		"enclosures", "veri_type", "postage", "veri_signer", "qsl", "qsl_description",
		"qsl_id", "followup", "extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"qsl_paper", "qsl_email",
	}
}

func ensureLogEntryIndexesV19(db sqlExecer) error {
	_, err := db.Exec(`
CREATE INDEX IF NOT EXISTS idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX IF NOT EXISTS idx_loggings_station_id ON loggings(station_id);
CREATE INDEX IF NOT EXISTS idx_loggings_frequency ON loggings(frequency);
`)
	return err
}

// migrateStationIDV19 converts loggings.station_counter (stations.counter) into
// loggings.station_id referencing stations.id, then removes stations.counter.
func (s *LogService) migrateStationIDV19() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	stationCols, err := s.tableColumns("stations")
	if err != nil {
		return err
	}
	if cols["station_id"] && !cols["station_counter"] && !stationCols["counter"] {
		return ensureLogEntryIndexesV19(s.db)
	}
	if !cols["station_counter"] && !cols["station_id"] {
		return errors.New("loggings has no station link to convert")
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare station_id migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start station_id migration: %w", err)
	}
	defer tx.Rollback()

	if cols["station_counter"] && stationCols["counter"] {
		// Ensure every old counter value has a station record to map to.
		rows, err := tx.Query(`SELECT DISTINCT COALESCE(l.station_counter, '')
			FROM loggings l
			WHERE NOT EXISTS (SELECT 1 FROM stations st WHERE st.counter = l.station_counter)`)
		if err != nil {
			return fmt.Errorf("read missing station links: %w", err)
		}
		var missing []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				rows.Close()
				return err
			}
			missing = append(missing, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range missing {
			name := "Unknown station"
			if strings.TrimSpace(c) != "" {
				name = "Station " + strings.TrimSpace(c)
			}
			if _, err := tx.Exec(`INSERT INTO stations(counter, name, country_id) VALUES(?, ?, NULL)`, c, name); err != nil {
				return fmt.Errorf("restore missing station %q: %w", c, err)
			}
		}
	}

	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDLv19()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var insertCols, selectCols []string
	for _, name := range logEntryColumnOrderV19() {
		if name == "station_id" {
			continue
		}
		if cols[name] {
			insertCols = append(insertCols, `"`+name+`"`)
			selectCols = append(selectCols, `"`+name+`"`)
		}
	}
	insertCols = append([]string{`"station_id"`}, insertCols...)
	selectCols = append([]string{`(SELECT st.id FROM stations st WHERE st.counter = loggings_old.station_counter LIMIT 1)`}, selectCols...)
	oldCount := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM loggings_old`).Scan(&oldCount); err != nil {
		return fmt.Errorf("count old loggings: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(insertCols, ", ") + `) SELECT ` + strings.Join(selectCols, ", ") + ` FROM loggings_old ORDER BY id`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	newCount := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&newCount); err != nil {
		return fmt.Errorf("count converted loggings: %w", err)
	}
	if newCount != oldCount {
		return fmt.Errorf("converted %d of %d loggings", newCount, oldCount)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexesV19(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}

	// Rebuild stations without the legacy counter column, preserving ids.
	if _, err := tx.Exec(`DROP TABLE IF EXISTS stations_new`); err != nil {
		return fmt.Errorf("prepare stations table: %w", err)
	}
	if _, err := tx.Exec(`CREATE TABLE stations_new (
		id                INTEGER PRIMARY KEY AUTOINCREMENT,
		name              TEXT NOT NULL DEFAULT '',
		country_id        INTEGER REFERENCES countries(id) ON DELETE SET NULL,
		station_time      INTEGER NOT NULL DEFAULT 0,
		station_religious INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		return fmt.Errorf("create stations table: %w", err)
	}
	countryExpr := "NULL"
	if stationCols["country_id"] {
		countryExpr = "COALESCE(country_id, NULL)"
	}
	stationTimeExpr := "0"
	if stationCols["station_time"] {
		stationTimeExpr = "COALESCE(station_time, 0)"
	}
	stationRelExpr := "0"
	if stationCols["station_religious"] {
		stationRelExpr = "COALESCE(station_religious, 0)"
	}
	if _, err := tx.Exec(`INSERT INTO stations_new (id, name, country_id, station_time, station_religious)
		SELECT id, COALESCE(name, ''), ` + countryExpr + `, ` + stationTimeExpr + `, ` + stationRelExpr + ` FROM stations ORDER BY id`); err != nil {
		return fmt.Errorf("copy stations: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE stations`); err != nil {
		return fmt.Errorf("remove old stations table: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE stations_new RENAME TO stations`); err != nil {
		return fmt.Errorf("rename stations table: %w", err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_stations_name ON stations(name COLLATE NOCASE)`); err != nil {
		return fmt.Errorf("create station index: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish station_id migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// NormalizeSignalText applies the signal display convention to a SINPO code
// or numeric strength. Repeated digits become words; all zeroes become blank.
func NormalizeSignalText(value string) string {
	s := strings.TrimSpace(value)
	if s == "" {
		return ""
	}
	allDigits := true
	same := true
	first := s[0]
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			allDigits = false
			break
		}
		if c != first {
			same = false
		}
	}
	if !allDigits || !same {
		return s
	}
	switch first {
	case '0':
		return ""
	case '1':
		return "Very poor"
	case '2':
		return "Poor"
	case '3':
		return "Fair"
	case '4':
		return "Good"
	case '5':
		return "Excellent"
	}
	return s
}

// SignalStrength turns a text signal report into the 1-5 strength scale for
// statistics. It recognizes numeric SINPO codes and the signal words.
func SignalStrength(value string) int {
	s := strings.ToLower(strings.TrimSpace(value))
	if s == "" {
		return 0
	}
	if code, ok := ParseSINPO(s); ok {
		return code.S
	}
	switch s {
	case "very poor":
		return 1
	case "poor":
		return 2
	case "fair":
		return 3
	case "good":
		return 4
	case "excellent":
		return 5
	}
	return SignalForText(s)
}

// logEntriesDDLv20 creates the current logbook table with a single text
// signal column. The old numeric signal and separate sinpo column are gone.
func logEntriesDDLv20() string {
	return `
CREATE TABLE IF NOT EXISTS loggings (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	date             TEXT    NOT NULL,
	start_time       TEXT    NOT NULL,
	frequency        REAL    NOT NULL,
	mode             TEXT    NOT NULL DEFAULT 'AM',
	language         TEXT    NOT NULL DEFAULT '',
	station_id       INTEGER NOT NULL REFERENCES stations(id) ON DELETE RESTRICT,
	signal           TEXT,
	notes            TEXT,
	created_at       TEXT,
	updated_at       TEXT,
	end_time         TEXT,
	receiver         TEXT,
	antenna          TEXT,
	listening_location TEXT,
	date_sent        TEXT,
	date_rcvd        TEXT,
	enclosures       TEXT,
	veri_type        TEXT,
	postage          TEXT,
	veri_signer      TEXT,
	qsl              TEXT,
	qsl_description  TEXT,
	qsl_id           TEXT,
	followup         TEXT,
	extra1           TEXT,
	extra2           TEXT,
	extra3           TEXT,
	extra4           TEXT,
	report1          INTEGER,
	report2          INTEGER,
	report3          INTEGER,
	report4          INTEGER,
	report5          INTEGER,
	report6          INTEGER,
	qsl_paper        INTEGER,
	qsl_email        INTEGER
);
CREATE INDEX IF NOT EXISTS idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX IF NOT EXISTS idx_loggings_station_id ON loggings(station_id);
CREATE INDEX IF NOT EXISTS idx_loggings_frequency ON loggings(frequency);
`
}

func logEntryColumnOrderV20() []string {
	return []string{
		"id", "date", "start_time", "frequency", "mode", "language", "station_id",
		"signal", "notes", "created_at", "updated_at",
		"end_time", "receiver", "antenna", "listening_location", "date_sent", "date_rcvd",
		"enclosures", "veri_type", "postage", "veri_signer", "qsl", "qsl_description",
		"qsl_id", "followup", "extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"qsl_paper", "qsl_email",
	}
}

// migrateSignalTextV20 replaces the numeric signal column and the separate
// sinpo text column with one text signal column.
func (s *LogService) migrateSignalTextV20() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["sinpo"] && cols["signal"] {
		return ensureLogEntryIndexesV19(s.db)
	}
	// Determine the new text value for every row while the old columns exist.
	values := map[int64]string{}
	rows, err := s.db.Query(`SELECT id, COALESCE(sinpo, ''), COALESCE(signal, 0) FROM loggings ORDER BY id`)
	if err != nil {
		return fmt.Errorf("read signal values: %w", err)
	}
	for rows.Next() {
		var id int64
		var sinpo string
		var numeric int
		if err := rows.Scan(&id, &sinpo, &numeric); err != nil {
			rows.Close()
			return fmt.Errorf("read signal value: %w", err)
		}
		raw := strings.TrimSpace(sinpo)
		if raw == "" && numeric > 0 {
			raw = strconv.Itoa(numeric)
		}
		values[id] = NormalizeSignalText(raw)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read signal values: %w", err)
	}

	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare signal migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start signal migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	oldCount := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&oldCount); err != nil {
		return fmt.Errorf("count loggings: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesDDLv20()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrderV20() {
		if name == "signal" {
			continue
		}
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old ORDER BY id`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	stmt, err := tx.Prepare(`UPDATE loggings SET signal = ? WHERE id = ?`)
	if err != nil {
		return fmt.Errorf("prepare signal update: %w", err)
	}
	for id, value := range values {
		if _, err := stmt.Exec(value, id); err != nil {
			stmt.Close()
			return fmt.Errorf("set signal for logging %d: %w", id, err)
		}
	}
	stmt.Close()
	newCount := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&newCount); err != nil {
		return fmt.Errorf("count converted loggings: %w", err)
	}
	if newCount != oldCount {
		return fmt.Errorf("converted %d of %d loggings", newCount, oldCount)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if err := ensureLogEntryIndexesV19(tx); err != nil {
		return fmt.Errorf("recreate logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish signal migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateUtilityFlagsV21 adds the utility flag to countries and stations.
// Utility countries are selectable only for utility stations.
func (s *LogService) migrateUtilityFlagsV21() error {
	for _, table := range []string{"countries", "stations"} {
		cols, err := s.tableColumns(table)
		if err != nil {
			return err
		}
		if cols["utility"] {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN utility INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("add %s.utility column: %w", table, err)
		}
	}
	return nil
}

var smallCountryNameWords = map[string]bool{
	"of": true, "and": true, "the": true, "in": true, "on": true,
	"at": true, "for": true, "to": true, "da": true, "de": true,
	"di": true, "du": true, "des": true, "la": true, "le": true,
}

// ProperCountryName converts an all-uppercase country name to proper case.
func ProperCountryName(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return strings.TrimSpace(name)
	}
	for i, token := range fields {
		fields[i] = properCountryWord(token, i == 0)
	}
	return strings.Join(fields, " ")
}

func properCountryWord(token string, first bool) string {
	if token == "-" || token == "--" || token == "" {
		return token
	}
	// Keep acronyms such as D.D.R. uppercase.
	if strings.Count(token, ".") >= 2 && token == strings.ToUpper(token) {
		letters := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				return r
			}
			return -1
		}, token)
		if letters != "" && letters == strings.ToUpper(letters) {
			return token
		}
	}
	if idx := strings.Index(token, "-"); idx > 0 && idx < len(token)-1 {
		parts := strings.Split(token, "-")
		for i, part := range parts {
			parts[i] = properCountryWord(part, first && i == 0)
		}
		return strings.Join(parts, "-")
	}
	suffix := ""
	for len(token) > 0 {
		last := token[len(token)-1]
		if last == ',' || last == ';' || last == ':' {
			suffix = string(last) + suffix
			token = token[:len(token)-1]
		} else {
			break
		}
	}
	if strings.Contains(token, "'") {
		upperToken := strings.ToUpper(token)
		if strings.HasSuffix(upperToken, "'S") && len(token) > 2 {
			base := token[:len(token)-2]
			return titleCountryWord(base) + "'s" + suffix
		}
		if tick := strings.Index(token, "'"); tick == 1 && len(token) > 2 {
			prefix := strings.ToLower(token[:1])
			if first {
				prefix = strings.ToUpper(prefix)
			}
			return prefix + "'" + titleCountryWord(token[2:]) + suffix
		} else if tick > 0 && tick < len(token)-1 {
			return titleCountryWord(token[:tick]) + "'" + titleCountryWord(token[tick+1:]) + suffix
		}
	}
	lower := strings.ToLower(token)
	if smallCountryNameWords[lower] && !first {
		return lower + suffix
	}
	return titleCountryWord(token) + suffix
}

func titleCountryWord(word string) string {
	if word == "" {
		return ""
	}
	runes := []rune(strings.ToLower(word))
	runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
	return string(runes)
}

// migrateCountryNameCaseV22 converts the uppercase NASWA country names to
// proper case while leaving already mixed-case utility country names alone.
func (s *LogService) migrateCountryNameCaseV22() error {
	rows, err := s.db.Query(`SELECT id, name FROM countries ORDER BY id`)
	if err != nil {
		return fmt.Errorf("read country names: %w", err)
	}
	updates := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return fmt.Errorf("read country name: %w", err)
		}
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || trimmed != strings.ToUpper(trimmed) {
			continue
		}
		if proper := ProperCountryName(trimmed); proper != name {
			updates[id] = proper
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read country names: %w", err)
	}
	if len(updates) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start country name update: %w", err)
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`UPDATE countries SET name = ? WHERE id = ?`)
	if err != nil {
		return fmt.Errorf("prepare country name update: %w", err)
	}
	for id, name := range updates {
		if _, err := stmt.Exec(name, id); err != nil {
			stmt.Close()
			return fmt.Errorf("update country %d name: %w", id, err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish country name update: %w", err)
	}
	return nil
}

// migrateQSLColumnNamesV23 prefixes the QSL/verification logging columns with qsl_.
func (s *LogService) migrateQSLColumnNamesV23() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	renames := [][2]string{
		{"date_sent", "qsl_date_sent"},
		{"date_rcvd", "qsl_date_rcvd"},
		{"enclosures", "qsl_enclosures"},
		{"veri_type", "qsl_veri_type"},
		{"postage", "qsl_postage"},
		{"veri_signer", "qsl_veri_signer"},
		{"followup", "qsl_followup"},
	}
	for _, pair := range renames {
		oldName, newName := pair[0], pair[1]
		if !cols[oldName] || cols[newName] {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE loggings RENAME COLUMN ` + oldName + ` TO ` + newName); err != nil {
			return fmt.Errorf("rename loggings.%s to %s: %w", oldName, newName, err)
		}
		cols[newName] = true
		delete(cols, oldName)
	}
	return nil
}

// migrateDropLoggingQSLV24 removes the legacy loggings.qsl column.
func (s *LogService) migrateDropLoggingQSLV24() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if !cols["qsl"] {
		return nil
	}
	if _, err := s.db.Exec(`ALTER TABLE loggings DROP COLUMN qsl`); err != nil {
		return fmt.Errorf("drop loggings.qsl: %w", err)
	}
	return nil
}

// migrateSentReceivedDateNamesV25 renames the QSL sent/received date columns.
func (s *LogService) migrateSentReceivedDateNamesV25() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	renames := [][2]string{
		{"qsl_date_sent", "qsl_sent_date"},
		{"qsl_date_rcvd", "qsl_rcvd_date"},
	}
	for _, pair := range renames {
		oldName, newName := pair[0], pair[1]
		if !cols[oldName] || cols[newName] {
			continue
		}
		if _, err := s.db.Exec(`ALTER TABLE loggings RENAME COLUMN ` + oldName + ` TO ` + newName); err != nil {
			return fmt.Errorf("rename loggings.%s to %s: %w", oldName, newName, err)
		}
		cols[newName] = true
		delete(cols, oldName)
	}
	return nil
}

// logEntriesTableDDLFinal is the current loggings table definition used for new
// databases and the final schema migration.
func logEntriesTableDDLFinal() string {
	return `
CREATE TABLE loggings (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	date             TEXT    NOT NULL,
	start_time       TEXT    NOT NULL,
	frequency        REAL    NOT NULL,
	mode             TEXT    NOT NULL DEFAULT 'AM',
	language         TEXT    NOT NULL DEFAULT '',
	station_id       INTEGER NOT NULL REFERENCES stations(id) ON DELETE RESTRICT,
	signal           TEXT,
	notes            TEXT,
	end_time         TEXT,
	receiver         TEXT,
	antenna          TEXT,
	listening_location TEXT,
	qsl_sent             INTEGER,
	qsl_sent_date        TEXT,
	qsl_rcvd             INTEGER,
	qsl_rcvd_date        TEXT,
	qsl_enclosures       TEXT,
	qsl_veri_type        TEXT,
	qsl_postage          TEXT,
	qsl_veri_signer      TEXT,
	qsl_description      TEXT,
	qsl_followup         TEXT,
	qsl_attach           BLOB,
	qsl_audio_attach     BLOB,
	qsl_paper        INTEGER,
	qsl_email        INTEGER,
	extra1           TEXT,
	extra2           TEXT,
	extra3           TEXT,
	extra4           TEXT,
	report1          INTEGER,
	report2          INTEGER,
	report3          INTEGER,
	report4          INTEGER,
	report5          INTEGER,
	report6          INTEGER,
	created_at       TEXT,
	updated_at       TEXT
)`
}

func logEntriesIndexesDDLFinal() string {
	return `
CREATE INDEX idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX idx_loggings_station_id ON loggings(station_id);
CREATE INDEX idx_loggings_frequency ON loggings(frequency);`
}

func logEntryColumnOrderFinal() []string {
	return []string{
		"id", "date", "start_time", "frequency", "mode", "language", "station_id",
		"signal", "notes", "end_time", "receiver", "antenna",
		"listening_location", "qsl_sent", "qsl_sent_date", "qsl_rcvd", "qsl_rcvd_date",
		"qsl_enclosures", "qsl_veri_type", "qsl_postage", "qsl_veri_signer",
		"qsl_description", "qsl_followup", "qsl_attach", "qsl_audio_attach", "qsl_paper", "qsl_email",
		"extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"created_at", "updated_at",
	}
}

// migrateLoggingsFinalSchemaV26 rebuilds loggings into the final column order,
// adds qsl_sent/qsl_rcvd, and removes qsl_id.
func (s *LogService) migrateLoggingsFinalSchemaV26() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("prepare final loggings migration: %w", err)
	}
	defer func() { _, _ = s.db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start final loggings migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS loggings_old`); err != nil {
		return fmt.Errorf("prepare loggings table: %w", err)
	}
	oldCount := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&oldCount); err != nil {
		return fmt.Errorf("count loggings: %w", err)
	}
	if _, err := tx.Exec(`ALTER TABLE loggings RENAME TO loggings_old`); err != nil {
		return fmt.Errorf("rename loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesTableDDLFinal()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	var copyCols []string
	for _, name := range logEntryColumnOrderFinal() {
		if cols[name] {
			copyCols = append(copyCols, `"`+name+`"`)
		}
	}
	if _, err := tx.Exec(`INSERT INTO loggings (` + strings.Join(copyCols, ", ") + `) SELECT ` + strings.Join(copyCols, ", ") + ` FROM loggings_old ORDER BY id`); err != nil {
		return fmt.Errorf("copy loggings: %w", err)
	}
	newCount := 0
	if err := tx.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&newCount); err != nil {
		return fmt.Errorf("count converted loggings: %w", err)
	}
	if newCount != oldCount {
		return fmt.Errorf("converted %d of %d loggings", newCount, oldCount)
	}
	if _, err := tx.Exec(`DROP TABLE loggings_old`); err != nil {
		return fmt.Errorf("remove old loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesIndexesDDLFinal()); err != nil {
		return fmt.Errorf("create logging indexes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish final loggings migration: %w", err)
	}
	if _, err := s.db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys: %w", err)
	}
	return s.checkForeignKeys()
}

// migrateLoggingsAttachmentsV27 adds the QSL attachment BLOB columns after
// qsl_followup, rebuilding the table so the column order stays as specified.
func (s *LogService) migrateLoggingsAttachmentsV27() error {
	cols, err := s.tableColumns("loggings")
	if err != nil {
		return err
	}
	if cols["qsl_attach"] && cols["qsl_audio_attach"] {
		return nil
	}
	return s.migrateLoggingsFinalSchemaV26()
}

// migrateLoggingsTimestampsLastV28 moves created_at and updated_at to the end
// of the loggings table after report6.
func (s *LogService) migrateLoggingsTimestampsLastV28() error {
	rows, err := s.db.Query(`SELECT name FROM pragma_table_info('loggings') ORDER BY cid`)
	if err != nil {
		return fmt.Errorf("read loggings columns: %w", err)
	}
	var actual []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		actual = append(actual, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	expected := logEntryColumnOrderFinal()
	if len(actual) == len(expected) {
		same := true
		for i := range expected {
			if actual[i] != expected[i] {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	return s.migrateLoggingsFinalSchemaV26()
}
