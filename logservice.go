package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
	maxModeLength        = 16 // longest value in frontend/src/lib/modes.json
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
	Country    string `json:"country"`
	CountryID  int64  `json:"countryId"`
	Continent  string `json:"continent"`
	MapCountry string `json:"mapCountry"`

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

	// QSL Sent/Rcvd and the attachment flags cover the remaining QSL
	// columns in the loggings table.
	QSLSent        int `json:"qslSent"`
	QSLRcvd        int `json:"qslRcvd"`
	HasQSLAttach   int `json:"hasQslAttach"`
	HasAudioAttach int `json:"hasAudioAttach"`

	// QSLReqType records how the QSL was requested (Mail, eMail, Forum, Other).
	QSLReqType string `json:"qslReqType"`
	// QSLResponseType records the response received (Paper QSL or eMail QSL).
	QSLResponseType string `json:"qslResponseType"`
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

	attachMu         sync.Mutex
	attachAdds       []pendingQSLAttachment
	attachDeletes    map[int64]bool
	nextAttachTempID int64

	audioMu         sync.Mutex
	audioPending    []byte
	audioPendingSet bool
	audioDelete     bool
	audioName       string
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

// Close releases the database connection.
func (s *LogService) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// migrate creates the current schema for a new database and otherwise opens
// the current database without running legacy schema conversions.
func (s *LogService) migrate() error {
	var tableCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='loggings'`).Scan(&tableCount); err != nil {
		return fmt.Errorf("read database tables: %w", err)
	}
	if tableCount == 0 {
		return s.createFreshDatabase()
	}
	var version string
	if err := s.db.QueryRow(`SELECT value FROM app_meta WHERE key = 'schema_version'`).Scan(&version); err != nil {
		return fmt.Errorf("unsupported database schema: %w", err)
	}
	if version == "28" {
		if _, err := s.db.Exec(`ALTER TABLE countries ADD COLUMN map_country TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add countries.map_country: %w", err)
		}
		if _, err := s.db.Exec(`INSERT INTO app_meta(key, value) VALUES('schema_version', '29')
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
			return fmt.Errorf("record schema version: %w", err)
		}
		version = "29"
	}
	if version == "29" {
		if _, err := s.db.Exec(`ALTER TABLE stations ADD COLUMN pirate INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("add stations.pirate: %w", err)
		}
		if _, err := s.db.Exec(`INSERT INTO app_meta(key, value) VALUES('schema_version', '30')
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
			return fmt.Errorf("record schema version: %w", err)
		}
		version = "30"
	}
	if version == "30" {
		if _, err := s.db.Exec(`ALTER TABLE loggings ADD COLUMN qsl_req_type TEXT`); err != nil {
			return fmt.Errorf("add loggings.qsl_req_type: %w", err)
		}
		if _, err := s.db.Exec(`INSERT INTO app_meta(key, value) VALUES('schema_version', '31')
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
			return fmt.Errorf("record schema version: %w", err)
		}
		version = "31"
	}
	if version == "31" {
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("start qsl response type migration: %w", err)
		}
		defer tx.Rollback()
		steps := []struct {
			what string
			sql  string
		}{
			{"add loggings.qsl_response_type", `ALTER TABLE loggings ADD COLUMN qsl_response_type TEXT`},
			{"populate loggings.qsl_response_type", `UPDATE loggings SET qsl_response_type = CASE
				WHEN COALESCE(qsl_paper, 0) <> 0 THEN 'Paper QSL'
				WHEN COALESCE(qsl_email, 0) <> 0 THEN 'eMail QSL'
				ELSE '' END`},
			{"drop loggings.qsl_email", `ALTER TABLE loggings DROP COLUMN qsl_email`},
			{"drop loggings.qsl_paper", `ALTER TABLE loggings DROP COLUMN qsl_paper`},
			{"record schema version", `INSERT INTO app_meta(key, value) VALUES('schema_version', '32')
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`},
		}
		for _, step := range steps {
			if _, err := tx.Exec(step.sql); err != nil {
				return fmt.Errorf("%s: %w", step.what, err)
			}
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("finish qsl response type migration: %w", err)
		}
		version = "32"
	}
	if version == "32" {
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("start QSL attachments migration: %w", err)
		}
		defer tx.Rollback()
		steps := []struct {
			what string
			sql  string
		}{
			{"create qsl_attachments table", qslAttachmentsDDLFinal()},
			{"migrate existing QSL attachments", `INSERT INTO qsl_attachments(logging_id, name, data, created_at)
				SELECT id, '', qsl_attach, COALESCE(created_at, '') FROM loggings
				WHERE qsl_attach IS NOT NULL AND length(qsl_attach) > 0`},
			{"drop loggings.qsl_attach", `ALTER TABLE loggings DROP COLUMN qsl_attach`},
			{"record schema version", `INSERT INTO app_meta(key, value) VALUES('schema_version', '33')
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`},
		}
		for _, step := range steps {
			if _, err := tx.Exec(step.sql); err != nil {
				return fmt.Errorf("%s: %w", step.what, err)
			}
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("finish QSL attachments migration: %w", err)
		}
		version = "33"
	}
	if version != "33" {
		return fmt.Errorf("unsupported database schema version %s (expected 33)", version)
	}
	return s.checkForeignKeys()
}

// createFreshDatabase creates a new database with the current tables, indexes
// and foreign keys, plus the embedded NASWA country reference list.
func (s *LogService) createFreshDatabase() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start fresh database: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(freshSchemaDDL); err != nil {
		return fmt.Errorf("create database tables: %w", err)
	}
	if _, err := tx.Exec(logEntriesTableDDLFinal()); err != nil {
		return fmt.Errorf("create loggings table: %w", err)
	}
	if _, err := tx.Exec(logEntriesIndexesDDLFinal()); err != nil {
		return fmt.Errorf("create loggings indexes: %w", err)
	}
	if _, err := tx.Exec(qslAttachmentsDDLFinal()); err != nil {
		return fmt.Errorf("create qsl_attachments table: %w", err)
	}
	if err := seedNASWACountries(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO app_meta(key, value) VALUES('schema_version', '33')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish fresh database: %w", err)
	}
	return s.checkForeignKeys()
}

const freshSchemaDDL = `
CREATE TABLE countries (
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
	tropical        INTEGER NOT NULL DEFAULT 0,
	utility         INTEGER NOT NULL DEFAULT 0,
	map_country     TEXT NOT NULL DEFAULT ''
);
CREATE TABLE stations (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	name              TEXT NOT NULL DEFAULT '',
	country_id        INTEGER REFERENCES countries(id) ON DELETE SET NULL,
	station_time      INTEGER NOT NULL DEFAULT 0,
	station_religious INTEGER NOT NULL DEFAULT 0,
	utility           INTEGER NOT NULL DEFAULT 0,
	pirate            INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE choices (
	field  TEXT NOT NULL,
	choice TEXT NOT NULL,
	PRIMARY KEY (field, choice)
);
CREATE TABLE country_mappings (
	station_key  TEXT NOT NULL DEFAULT '',
	display_name TEXT NOT NULL DEFAULT '',
	country_id   INTEGER NOT NULL REFERENCES countries(id) ON DELETE CASCADE,
	created_at   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (station_key, display_name)
);
CREATE TABLE app_meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE INDEX idx_countries_name ON countries(name COLLATE NOCASE);
CREATE INDEX idx_stations_name ON stations(name COLLATE NOCASE);
`

func (s *LogService) checkForeignKeys() error {
	checkRows, err := s.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("check database links: %w", err)
	}
	defer checkRows.Close()
	if checkRows.Next() {
		return errors.New("database contains a record pointing at a missing record")
	}
	return checkRows.Err()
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
		&e.Continent, &e.MapCountry,
		&e.EndTime, &e.Receiver, &e.Antenna, &e.ListeningFrom,
		&e.DateSent, &e.DateRcvd, &e.Enclosures, &e.VeriType, &e.Postage, &e.VeriSigner,
		&e.QSLDescription, &e.Followup,
		&e.Extra1, &e.Extra2, &e.Extra3, &e.Extra4,
		&e.Report1, &e.Report2, &e.Report3, &e.Report4, &e.Report5, &e.Report6,
		&e.QSLSent, &e.QSLRcvd, &e.HasQSLAttach, &e.HasAudioAttach,
		&e.QSLReqType, &e.QSLResponseType)
	if err != nil {
		return e, err
	}
	e.Band = BandForFrequency(e.Frequency)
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
	COALESCE(co.continent, ''), COALESCE(co.map_country, ''),
	COALESCE(e.end_time, ''), COALESCE(e.receiver, ''), COALESCE(e.antenna, ''), COALESCE(e.listening_location, ''),
	COALESCE(e.qsl_sent_date, ''), COALESCE(e.qsl_rcvd_date, ''), COALESCE(e.qsl_enclosures, ''), COALESCE(e.qsl_veri_type, ''), COALESCE(e.qsl_postage, ''), COALESCE(e.qsl_veri_signer, ''),
	COALESCE(e.qsl_description, ''), COALESCE(e.qsl_followup, ''),
	COALESCE(e.extra1, ''), COALESCE(e.extra2, ''), COALESCE(e.extra3, ''), COALESCE(e.extra4, ''),
	COALESCE(e.report1, 0), COALESCE(e.report2, 0), COALESCE(e.report3, 0), COALESCE(e.report4, 0), COALESCE(e.report5, 0), COALESCE(e.report6, 0),
	COALESCE(e.qsl_sent, 0), COALESCE(e.qsl_rcvd, 0),
	CASE WHEN EXISTS (SELECT 1 FROM qsl_attachments qa WHERE qa.logging_id = e.id) THEN 1 ELSE 0 END,
	CASE WHEN e.qsl_audio_attach IS NOT NULL AND length(e.qsl_audio_attach) > 0 THEN 1 ELSE 0 END,
	COALESCE(e.qsl_req_type, ''), COALESCE(e.qsl_response_type, '')`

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
	e.Enclosures = strings.TrimSpace(e.Enclosures)
	e.VeriType = strings.TrimSpace(e.VeriType)
	e.Postage = strings.TrimSpace(e.Postage)
	e.VeriSigner = strings.TrimSpace(e.VeriSigner)
	e.QSLDescription = strings.TrimSpace(e.QSLDescription)
	e.QSLReqType = strings.TrimSpace(e.QSLReqType)
	e.QSLResponseType = strings.TrimSpace(e.QSLResponseType)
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
	audioMode, audioData := s.pendingAudioForSave()
	if entry.ID == 0 {
		var audioArg any
		if audioMode == 1 {
			audioArg = audioData
		}
		res, err := s.db.Exec(`INSERT INTO loggings
			(date, start_time, frequency, mode, signal, language, notes, created_at, updated_at,
			 end_time, receiver, antenna, listening_location, qsl_sent_date, qsl_rcvd_date,
			 qsl_enclosures, qsl_veri_type, qsl_postage, qsl_veri_signer, qsl_description, qsl_followup, station_id,
			 extra1, extra2, extra3, extra4, report1, report2, report3, report4, report5, report6,
			 qsl_sent, qsl_rcvd, qsl_req_type, qsl_response_type, qsl_audio_attach)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.Date, entry.TimeUTC, entry.Frequency, entry.Mode, entry.Signal,
			entry.Language, entry.Notes, now, now,
			entry.EndTime, entry.Receiver, entry.Antenna, entry.ListeningFrom,
			entry.DateSent, entry.DateRcvd, entry.Enclosures, entry.VeriType, entry.Postage,
			entry.VeriSigner, entry.QSLDescription, entry.Followup, stationID,
			entry.Extra1, entry.Extra2, entry.Extra3, entry.Extra4,
			boolInt(entry.Report1 > 0), boolInt(entry.Report2 > 0), boolInt(entry.Report3 > 0),
			boolInt(entry.Report4 > 0), boolInt(entry.Report5 > 0), boolInt(entry.Report6 > 0),
			boolInt(entry.QSLSent > 0), boolInt(entry.QSLRcvd > 0),
			entry.QSLReqType, entry.QSLResponseType, audioArg)
		if err != nil {
			return LogEntry{}, fmt.Errorf("save log entry: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return LogEntry{}, fmt.Errorf("save log entry: %w", err)
		}
		if err := s.applyQSLAttachmentDraft(id); err != nil {
			return LogEntry{}, err
		}
		s.clearAudioDraft()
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
		report5 = ?, report6 = ?, qsl_sent = ?, qsl_rcvd = ?, qsl_req_type = ?, qsl_response_type = ?,
		qsl_audio_attach = CASE WHEN ? = 1 THEN ? WHEN ? = 2 THEN NULL ELSE qsl_audio_attach END
		WHERE id = ?`,
		entry.Date, entry.TimeUTC, entry.Frequency, entry.Mode, entry.Signal,
		entry.Language, entry.Notes, now,
		entry.EndTime, entry.Receiver, entry.Antenna, entry.ListeningFrom,
		entry.DateSent, entry.DateRcvd, entry.Enclosures, entry.VeriType, entry.Postage,
		entry.VeriSigner, entry.QSLDescription, entry.Followup, stationID,
		entry.Extra1, entry.Extra2, entry.Extra3, entry.Extra4,
		boolInt(entry.Report1 > 0), boolInt(entry.Report2 > 0), boolInt(entry.Report3 > 0),
		boolInt(entry.Report4 > 0), boolInt(entry.Report5 > 0), boolInt(entry.Report6 > 0),
		boolInt(entry.QSLSent > 0), boolInt(entry.QSLRcvd > 0),
		entry.QSLReqType, entry.QSLResponseType, audioMode, audioData, audioMode, entry.ID)
	if err != nil {
		return LogEntry{}, fmt.Errorf("update log entry: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return LogEntry{}, fmt.Errorf("entry %d was not found", entry.ID)
	}
	if err := s.applyQSLAttachmentDraft(entry.ID); err != nil {
		return LogEntry{}, err
	}
	s.clearAudioDraft()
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
	qsl_audio_attach     BLOB,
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
	updated_at       TEXT,
	qsl_req_type     TEXT,
	qsl_response_type TEXT
)`
}

func logEntriesIndexesDDLFinal() string {
	return `
CREATE INDEX idx_loggings_date ON loggings(date DESC, start_time DESC);
CREATE INDEX idx_loggings_station_id ON loggings(station_id);
CREATE INDEX idx_loggings_frequency ON loggings(frequency);`
}

func qslAttachmentsDDLFinal() string {
	return `
CREATE TABLE qsl_attachments (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	logging_id INTEGER NOT NULL REFERENCES loggings(id) ON DELETE CASCADE,
	name       TEXT NOT NULL DEFAULT '',
	data       BLOB NOT NULL,
	created_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_qsl_attachments_logging_id ON qsl_attachments(logging_id);`
}
