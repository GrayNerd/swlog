package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SWLog data folder layout:
//
//	Logging.csv    one row per logged catch (the logbook itself)
//	Station.csv    station Counter -> Name and its Country Counter
//	Country.csv    Country Counter -> Name and Continent abbreviation
//	Continent.csv  Continent abbreviation -> Name
//	Clubs.csv      clubs / listening groups
//	Choices.csv    fixed lists used by the old program
const (
	defaultImportPath   = "/home/ken/Documents/SWL/SWLog/SWLog_copy.csv"
	maxImportWarnings   = 20
	importLogFileName   = "Logging.csv"
	importStationName   = "Station.csv"
	importCountryName   = "Country.csv"
	importContinentName = "Continent.csv"
	importClubsName     = "Clubs.csv"
	importChoicesName   = "Choices.csv"
	importMDBName       = "SWLog.mdb"
)

// ImportResult summarises what happened during a CSV import.
type ImportResult struct {
	Source              string   `json:"source"`
	LogFile             string   `json:"logFile"`
	Total               int      `json:"total"`
	Imported            int      `json:"imported"`
	Replaced            int      `json:"replaced"`
	Skipped             int      `json:"skipped"`
	Failed              int      `json:"failed"`
	Stations            int      `json:"stations"`
	Countries           int      `json:"countries"`
	Continents          int      `json:"continents"`
	Clubs               int      `json:"clubs"`
	Choices             int      `json:"choices"`
	SignalCount         int      `json:"signalCount"`
	CSVColumns          int      `json:"csvColumns"`
	CSVColumnsStored    int      `json:"csvColumnsStored"`
	CSVHeaders          []string `json:"csvHeaders"`
	TotalEntries        int      `json:"totalEntries"`
	UnresolvedCountries []string `json:"unresolvedCountries"`
	Warnings            []string `json:"warnings"`
}

// csvColumnDef is one column of Logging.csv and the database column that keeps
// its raw value in loggings.
type csvColumnDef struct {
	Header string
	Column string
}

// csvColumnDefs lists every column of Logging.csv, in the order they appear
// in the header. All of them are stored as raw text in their own csv_* column.
// The last one, Signal, holds the SINPO signal quality (for example 25232).
var csvColumnDefs = []csvColumnDef{
	{"Counter", "csv_counter"},
	{"Station", "station_counter"},
	{"Date", "csv_date"},
	{"Frequency", "csv_frequency"},
	{"Mode", "csv_mode"},
	{"Language", "csv_language"},
	{"Clubs", "csv_clubs"},
	{"DateSent", "csv_date_sent"},
	{"DateRcvd", "csv_date_rcvd"},
	{"Enclosures", "csv_enclosures"},
	{"VeriType", "csv_veri_type"},
	{"Receiver", "csv_receiver"},
	{"Antenna", "csv_antenna"},
	{"Location", "csv_location"},
	{"Postage", "csv_postage"},
	{"VeriSigner", "csv_veri_signer"},
	{"Notes", "csv_notes"},
	{"Followup", "csv_followup"},
	{"QSL", "csv_qsl"},
	{"QSL Description", "csv_qsl_description"},
	{"StartTime", "csv_start_time"},
	{"QSLID", "csv_qsl_id"},
	{"Comments", "csv_comments"},
	{"EndTime", "csv_end_time"},
	{"Signal", "csv_signal"},
}

// rawCSVValues returns the cleaned value of every Logging.csv column for one
// row, in csvColumnDefs order. The Signal column is read by its header name;
// when an export has no Signal header, the last cell of the row is used.
func rawCSVValues(table *csvTable, row []string) []string {
	out := make([]string, len(csvColumnDefs))
	for i, def := range csvColumnDefs {
		if strings.EqualFold(def.Header, "Signal") {
			if table.Has(def.Header) {
				out[i] = table.Get(row, def.Header)
			} else {
				out[i] = lastColumnValue(row)
			}
			continue
		}
		out[i] = table.Get(row, def.Header)
	}
	return out
}

// SuggestedImportPath returns the SWLog data folder found on this computer, if any.
func SuggestedImportPath() string {
	candidates := []string{strings.TrimSpace(os.Getenv("SWLOG_IMPORT_PATH")), defaultImportPath}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// SuggestImportPath tells the interface which folder to suggest in the import window.
func (s *LogService) SuggestImportPath() string {
	return SuggestedImportPath()
}

// PickImportFolder opens the system folder chooser and returns the selected
// folder (or an empty text when the chooser was cancelled).
func (s *LogService) PickImportFolder() (string, error) {
	if s.app == nil {
		return "", errors.New("the folder chooser is not available")
	}
	selected, err := s.app.Dialog.OpenFile().
		SetTitle("Choose the SWLog data folder").
		SetMessage("Choose the folder that contains Logging.csv, Station.csv and Country.csv").
		CanChooseDirectories(true).
		CanChooseFiles(true).
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("choose folder: %w", err)
	}
	return selected, nil
}

// ---------------------------------------------------------------------------
// Reading CSV files
// ---------------------------------------------------------------------------

type csvTable struct {
	Header []string
	Rows   [][]string
	index  map[string]int
	path   string
}

// Get returns the cleaned value of the named column (column names are
// compared without regard to case).
func (t *csvTable) Get(row []string, column string) string {
	i, ok := t.index[strings.ToLower(column)]
	if !ok || i < 0 || i >= len(row) {
		return ""
	}
	return cleanCell(row[i])
}

func (t *csvTable) Has(column string) bool {
	_, ok := t.index[strings.ToLower(column)]
	return ok
}

// cleanCell normalises whitespace padding and line endings in a CSV cell.
func cleanCell(s string) string {
	if strings.ContainsAny(s, "\r\n") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return strings.TrimSpace(s)
}

// parseFlag reads the Yes/No fields of the old Access tables ("1", "0",
// "true", "-1" and similar).
func parseFlag(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "y", "-1", "on":
		return true
	default:
		return false
	}
}

func readCSVTable(path string) (*csvTable, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	r := csv.NewReader(bufio.NewReader(f))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = false

	header, err := r.Read()
	if err == io.EOF {
		return nil, nil, fmt.Errorf("%s is empty", filepath.Base(path))
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	for i := range header {
		header[i] = strings.TrimSpace(header[i])
	}

	table := &csvTable{Header: header, path: path, index: map[string]int{}}
	for i, h := range header {
		key := strings.ToLower(strings.TrimSpace(h))
		if _, exists := table.index[key]; !exists {
			table.index[key] = i
		}
	}

	var warnings []string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				warnings = append(warnings, fmt.Sprintf("%s line %d: %v", filepath.Base(path), pe.Line, pe.Err))
				continue
			}
			return nil, warnings, fmt.Errorf("read %s: %w", filepath.Base(path), err)
		}
		table.Rows = append(table.Rows, rec)
	}
	return table, warnings, nil
}

// findFileInDir looks for a file by name, ignoring upper/lower case.
func findFileInDir(dir, name string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read folder %s: %w", dir, err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", nil
}

// findCSVInDir looks for a CSV file by name, ignoring upper/lower case.
func findCSVInDir(dir, name string) (string, error) {
	return findFileInDir(dir, name)
}

// isAccessDatabase reports whether path names a Microsoft Access database.
func isAccessDatabase(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".mdb" || ext == ".accdb"
}

// ResolveImportSource accepts the SWLog data folder, its Logging.csv file or
// its SWLog.mdb Access database and returns the folder and the log file.
func ResolveImportSource(raw string) (folder, logFile string, err error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", "", errors.New("choose the SWLog data folder, its Logging.csv file or its SWLog.mdb database")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, herr := os.UserHomeDir(); herr == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", "", fmt.Errorf("use path %s: %w", p, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", "", fmt.Errorf("nothing was found at %s", abs)
		}
		return "", "", fmt.Errorf("open %s: %w", abs, err)
	}
	if info.IsDir() {
		folder = abs
		logFile, err = findFileInDir(folder, importLogFileName)
		if err != nil {
			return "", "", err
		}
		if logFile != "" {
			return folder, logFile, nil
		}
		mdb, err := findFileInDir(folder, importMDBName)
		if err != nil {
			return "", "", err
		}
		if mdb != "" {
			return folder, mdb, nil
		}
		return "", "", fmt.Errorf("no Logging.csv or SWLog.mdb was found in %s. Choose the folder that contains the SWLog data.", folder)
	}
	if strings.EqualFold(filepath.Ext(abs), ".csv") || isAccessDatabase(abs) {
		return filepath.Dir(abs), abs, nil
	}
	return "", "", fmt.Errorf("%s is not a CSV file or an Access database. Choose the SWLog data folder, its Logging.csv file or its SWLog.mdb database.", abs)
}

// mdbTables lists the tables of SWLog.mdb and the CSV file each is exported to.
var mdbTables = []struct {
	Table string
	File  string
}{
	{"Logging", importLogFileName},
	{"Station", importStationName},
	{"Country", importCountryName},
	{"Continent", importContinentName},
	{"Clubs", importClubsName},
	{"Choices", importChoicesName},
}

// exportAccessDatabase reads SWLog.mdb with mdbtools' mdb-export and writes its
// tables as CSV files in a temporary folder. The caller removes the folder.
func exportAccessDatabase(mdbPath string) (string, error) {
	exporter, err := exec.LookPath("mdb-export")
	if err != nil {
		return "", errors.New("reading an Access database needs the mdb-export program (mdbtools). Install mdbtools or export the data to CSV first")
	}
	tmp, err := os.MkdirTemp("", "swlog-mdb-")
	if err != nil {
		return "", fmt.Errorf("create temporary folder: %w", err)
	}
	for _, table := range mdbTables {
		cmd := exec.Command(exporter, mdbPath, table.Table)
		var out, errOut bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errOut
		runErr := cmd.Run()
		if runErr != nil {
			if table.Table == "Logging" {
				_ = os.RemoveAll(tmp)
				msg := strings.TrimSpace(errOut.String())
				if msg == "" {
					msg = runErr.Error()
				}
				return "", fmt.Errorf("read the Logging table from %s: %s", filepath.Base(mdbPath), msg)
			}
			// Station / Country / Continent / Clubs / Choices are optional.
			continue
		}
		if err := os.WriteFile(filepath.Join(tmp, table.File), out.Bytes(), 0o600); err != nil {
			_ = os.RemoveAll(tmp)
			return "", fmt.Errorf("write temporary %s: %w", table.File, err)
		}
	}
	return tmp, nil
}

// prepareImportSource resolves the source and, for an Access database,
// exports it to a temporary CSV folder. cleanup is always safe to call.
func prepareImportSource(raw string) (folder, logFile string, cleanup func(), err error) {
	folder, logFile, err = ResolveImportSource(raw)
	if err != nil {
		return "", "", func() {}, err
	}
	if !isAccessDatabase(logFile) {
		return folder, logFile, func() {}, nil
	}
	tmp, err := exportAccessDatabase(logFile)
	if err != nil {
		return "", "", func() {}, err
	}
	return tmp, filepath.Join(tmp, importLogFileName), func() { _ = os.RemoveAll(tmp) }, nil
}

// ---------------------------------------------------------------------------
// Turning SWLog values into logbook values
// ---------------------------------------------------------------------------

// ParseSWLogDate converts an SWLog date such as "10/03/92 00:00:00" (month/day/year)
// into the logbook's YYYY-MM-DD form.
func ParseSWLogDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("the date is empty")
	}
	layouts := []string{
		"01/02/06 15:04:05",
		"01/02/06",
		"1/2/06 15:04:05",
		"1/2/06",
		"01/02/2006 15:04:05",
		"01/02/2006",
		"1/2/2006 15:04:05",
		"1/2/2006",
		"2006-01-02 15:04:05",
		"2006-01-02",
		"2006/01/02",
		"02-01-2006",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("%q is not a date", raw)
}

func normalizeOptionalDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if iso, err := ParseSWLogDate(s); err == nil {
		return iso
	}
	return s
}

// ParseSWLogTime converts an SWLog time such as "0402" (or "04:02") into HH:MM.
func ParseSWLogTime(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	if len(s) == 4 && allDigits(s) {
		h, _ := strconv.Atoi(s[:2])
		m, _ := strconv.Atoi(s[2:])
		if h >= 0 && h < 24 && m >= 0 && m < 60 {
			return fmt.Sprintf("%02d:%02d", h, m), true
		}
		return "", false
	}
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("15:04"), true
		}
	}
	return "", false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func clampSignal(v int) int {
	if v < 0 {
		return 0
	}
	if v > 5 {
		return 5
	}
	return v
}

// SINPO is the five-part reception report stored in the last column of
// Logging.csv: S (signal strength), I (interference), N (noise),
// P (propagation disturbance) and O (overall merit). Each part is rated 1-5;
// 0 means that part was not recorded.
type SINPO struct {
	Code string `json:"code"`
	S    int    `json:"s"`
	I    int    `json:"i"`
	N    int    `json:"n"`
	P    int    `json:"p"`
	O    int    `json:"o"`
}

// ParseSINPO reads a SINPO code such as "33333" or "45444". The first digit
// (S) is the signal strength. A few older rows have three or four digits; the
// digits that exist are read from the left and the missing ones stay 0.
func ParseSINPO(raw string) (SINPO, bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 3 || len(s) > 5 || !allDigits(s) {
		return SINPO{}, false
	}
	for _, r := range s {
		if r < '0' || r > '5' {
			return SINPO{}, false
		}
	}
	d := make([]int, 5)
	for i, r := range s {
		d[i] = int(r - '0')
	}
	return SINPO{Code: s, S: d[0], I: d[1], N: d[2], P: d[3], O: d[4]}, true
}

// SINPOForText returns the SINPO code stored in raw, or "" when it is a
// free-text signal remark instead of a code.
func SINPOForText(raw string) string {
	if code, ok := ParseSINPO(raw); ok {
		return code.Code
	}
	return ""
}

// SignalForText turns the last column of Logging.csv into the logbook's
// 0-5 signal strength. For a SINPO code that is the S (first) digit. Free-text
// remarks such as "good", "fair" or "weak/static" are mapped onto the same
// 1-5 scale.
func SignalForText(raw string) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0
	}
	if code, ok := ParseSINPO(s); ok {
		return clampSignal(code.S)
	}
	if strings.HasPrefix(s, "s/") {
		rest := strings.TrimSpace(strings.TrimPrefix(s, "s/"))
		if rest != "" && rest[0] >= '0' && rest[0] <= '9' {
			sMeter := int(rest[0] - '0')
			switch {
			case sMeter >= 8:
				return 5
			case sMeter >= 6:
				return 4
			case sMeter >= 4:
				return 3
			case sMeter >= 2:
				return 2
			default:
				return 1
			}
		}
	}
	switch {
	case strings.Contains(s, "excellent"):
		return 5
	case strings.Contains(s, "very strong"):
		return 5
	case strings.Contains(s, "very good"):
		return 5
	case strings.Contains(s, "strong"):
		return 5
	case strings.Contains(s, "good"):
		return 4
	case strings.Contains(s, "weak but clear"):
		return 2
	case strings.Contains(s, "very weak"):
		return 1
	case strings.Contains(s, "weak"):
		return 2
	case strings.Contains(s, "fair"):
		return 3
	case strings.Contains(s, "very poor"):
		return 1
	case strings.Contains(s, "poor"):
		return 1
	}
	return 0
}

// lastColumnValue returns the last non-empty cell of a row. The last column of
// Logging.csv is the SINPO signal report; reading it by position keeps the
// import right even if an export has an extra column or a different header.
func lastColumnValue(row []string) string {
	if len(row) == 0 {
		return ""
	}
	return cleanCell(row[len(row)-1])
}

// joinNotes merges SWLog's "Notes" and "Comments" columns into the logbook's notes.
func joinNotes(notes, comments string) string {
	notes = strings.TrimSpace(notes)
	comments = strings.TrimSpace(comments)
	switch {
	case notes != "" && comments != "":
		return notes + "\n" + comments
	case notes != "":
		return notes
	default:
		return comments
	}
}

// resolveStation turns a Station Counter into a station name and country name.
func resolveStation(counter string, stations map[string]importStation) (stationName, countryName string) {
	counter = strings.TrimSpace(counter)
	if counter == "" {
		return "Unknown station", ""
	}
	if st, ok := stations[counter]; ok {
		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = "Station " + counter
		}
		return name, strings.TrimSpace(st.CountryName)
	}
	return "Station " + counter, ""
}

type importStation struct {
	Counter          string
	Name             string
	CountryCounter   string
	CountryName      string
	StationTime      bool
	StationReligious bool
}

type importCountry struct {
	Counter       string
	Name          string
	ContinentCode string
	ContinentName string
	Arabic        bool
	Tropical      bool
}

type importContinent struct {
	Abbrev string
	Name   string
}

type importClub struct {
	Counter string
	Number  string
	Name    string
	Order   string
}

type importChoice struct {
	Field  string
	Choice string
}

// ---------------------------------------------------------------------------
// Loading the lookup tables
// ---------------------------------------------------------------------------

func loadStations(folder string) ([]importStation, []string, error) {
	path, err := findCSVInDir(folder, importStationName)
	if err != nil {
		return nil, nil, err
	}
	if path == "" {
		return nil, nil, nil
	}
	table, warns, err := readCSVTable(path)
	if err != nil {
		return nil, warns, err
	}
	out := make([]importStation, 0, len(table.Rows))
	for _, row := range table.Rows {
		st := importStation{
			Counter:          table.Get(row, "counter"),
			Name:             table.Get(row, "name"),
			CountryCounter:   table.Get(row, "country"),
			StationTime:      parseFlag(table.Get(row, "stationtime")),
			StationReligious: parseFlag(table.Get(row, "stationreligious")),
		}
		if st.Counter == "" && st.Name == "" {
			continue
		}
		out = append(out, st)
	}
	return out, warns, nil
}

func loadCountries(folder string) ([]importCountry, []string, error) {
	path, err := findCSVInDir(folder, importCountryName)
	if err != nil {
		return nil, nil, err
	}
	if path == "" {
		return nil, nil, nil
	}
	table, warns, err := readCSVTable(path)
	if err != nil {
		return nil, warns, err
	}
	out := make([]importCountry, 0, len(table.Rows))
	for _, row := range table.Rows {
		c := importCountry{
			Counter:       table.Get(row, "counter"),
			Name:          table.Get(row, "name"),
			ContinentCode: table.Get(row, "continent"),
			Arabic:        parseFlag(table.Get(row, "arabic")),
			Tropical:      parseFlag(table.Get(row, "tropical")),
		}
		if c.Counter == "" && c.Name == "" {
			continue
		}
		out = append(out, c)
	}
	return out, warns, nil
}

func loadContinents(folder string) ([]importContinent, []string, error) {
	path, err := findCSVInDir(folder, importContinentName)
	if err != nil {
		return nil, nil, err
	}
	if path == "" {
		return nil, nil, nil
	}
	table, warns, err := readCSVTable(path)
	if err != nil {
		return nil, warns, err
	}
	out := make([]importContinent, 0, len(table.Rows))
	for _, row := range table.Rows {
		c := importContinent{Abbrev: table.Get(row, "abbrev"), Name: table.Get(row, "name")}
		if c.Abbrev == "" && c.Name == "" {
			continue
		}
		out = append(out, c)
	}
	return out, warns, nil
}

func loadClubs(folder string) ([]importClub, []string, error) {
	path, err := findCSVInDir(folder, importClubsName)
	if err != nil {
		return nil, nil, err
	}
	if path == "" {
		return nil, nil, nil
	}
	table, warns, err := readCSVTable(path)
	if err != nil {
		return nil, warns, err
	}
	out := make([]importClub, 0, len(table.Rows))
	for _, row := range table.Rows {
		c := importClub{
			Counter: table.Get(row, "counter"),
			Number:  table.Get(row, "number"),
			Name:    table.Get(row, "name"),
			Order:   table.Get(row, "order"),
		}
		if c.Counter == "" && c.Name == "" {
			continue
		}
		out = append(out, c)
	}
	return out, warns, nil
}

func loadChoices(folder string) ([]importChoice, []string, error) {
	path, err := findCSVInDir(folder, importChoicesName)
	if err != nil {
		return nil, nil, err
	}
	if path == "" {
		return nil, nil, nil
	}
	table, warns, err := readCSVTable(path)
	if err != nil {
		return nil, warns, err
	}
	out := make([]importChoice, 0, len(table.Rows))
	seen := map[string]bool{}
	for _, row := range table.Rows {
		c := importChoice{Field: table.Get(row, "field"), Choice: table.Get(row, "choice")}
		if c.Field == "" && c.Choice == "" {
			continue
		}
		key := strings.ToLower(c.Field) + "\x00" + c.Choice
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out, warns, nil
}

// ---------------------------------------------------------------------------
// The import itself
// ---------------------------------------------------------------------------

// ImportCSV reads an SWLog CSV export (the data folder or its Logging.csv),
// resolves station and country names with Station.csv / Country.csv and adds
// every row to the logbook.
func (s *LogService) ImportCSV(path string) (ImportResult, error) {
	return s.importCSV(path)
}

func (s *LogService) importCSV(path string) (ImportResult, error) {
	origFolder, origLog, origErr := ResolveImportSource(path)
	storageSource := origFolder
	if origErr == nil && isAccessDatabase(origLog) {
		storageSource = origLog
	}
	folder, logFile, cleanup, err := prepareImportSource(path)
	if err != nil {
		return ImportResult{}, err
	}
	defer cleanup()
	res := ImportResult{Source: storageSource, LogFile: origLog, Warnings: []string{}}

	// Lookup tables (all optional except Station/Country which give the names).
	stations, _, err := loadStations(folder)
	if err != nil {
		return res, fmt.Errorf("read %s: %w", importStationName, err)
	}
	countries, _, err := loadCountries(folder)
	if err != nil {
		return res, fmt.Errorf("read %s: %w", importCountryName, err)
	}
	continents, _, err := loadContinents(folder)
	if err != nil {
		return res, fmt.Errorf("read %s: %w", importContinentName, err)
	}
	clubs, _, err := loadClubs(folder)
	if err != nil {
		return res, fmt.Errorf("read %s: %w", importClubsName, err)
	}
	choices, _, err := loadChoices(folder)
	if err != nil {
		return res, fmt.Errorf("read %s: %w", importChoicesName, err)
	}
	res.Stations = len(stations)
	res.Countries = len(countries)
	res.Continents = len(continents)
	res.Clubs = len(clubs)
	res.Choices = len(choices)

	continentNames := map[string]string{}
	for _, c := range continents {
		continentNames[strings.ToUpper(c.Abbrev)] = c.Name
	}
	for i := range countries {
		if name, ok := continentNames[strings.ToUpper(countries[i].ContinentCode)]; ok {
			countries[i].ContinentName = name
		}
	}
	countryByCounter := map[string]importCountry{}
	for _, c := range countries {
		countryByCounter[c.Counter] = c
	}
	for i := range stations {
		if c, ok := countryByCounter[stations[i].CountryCounter]; ok {
			stations[i].CountryName = c.Name
		}
	}

	// Resolve every CSV country against the NASWA radio country list (using
	// saved mappings, NASWA aliases and the built-in legacy names). Auto
	// matches are saved so future imports and station entries reuse them.
	unresolved := map[string]bool{}
	for _, c := range countries {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		id, err := resolveCountryByStation(s.db, name, "")
		if err != nil {
			return res, fmt.Errorf("resolve country %q: %w", name, err)
		}
		if id == 0 {
			unresolved[name] = true
			continue
		}
		if err := saveCountryMapping(s.db, name, "", id); err != nil {
			return res, err
		}
	}
	for _, st := range stations {
		name := strings.TrimSpace(st.CountryName)
		if name == "" {
			continue
		}
		id, err := resolveCountryByStation(s.db, name, st.Name)
		if err != nil {
			return res, fmt.Errorf("resolve station country %q: %w", name, err)
		}
		if id == 0 {
			unresolved[name] = true
			continue
		}
		// Remember station-specific and general matches (e.g. ?Russia /
		// Radio Tashkent -> UZBEKISTAN).
		if err := saveCountryMapping(s.db, name, st.Name, id); err != nil {
			return res, err
		}
	}
	if len(unresolved) > 0 {
		names := make([]string, 0, len(unresolved))
		for name := range unresolved {
			names = append(names, name)
		}
		sort.Strings(names)
		res.UnresolvedCountries = names
	}

	logTable, warns, err := readCSVTable(logFile)
	if err != nil {
		return res, err
	}
	res.Warnings = append(res.Warnings, warns...)
	res.CSVColumns = len(logTable.Header)
	res.CSVHeaders = append([]string{}, logTable.Header...)
	known := map[string]bool{}
	for _, d := range csvColumnDefs {
		known[strings.ToLower(d.Header)] = true
	}
	for _, h := range logTable.Header {
		if known[strings.ToLower(strings.TrimSpace(h))] {
			res.CSVColumnsStored++
		}
	}
	for _, required := range []string{"station", "date", "frequency"} {
		if !logTable.Has(required) {
			return res, fmt.Errorf("%s does not look like an SWLog log file: the %s column is missing", filepath.Base(logFile), required)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return res, fmt.Errorf("start import: %w", err)
	}
	defer tx.Rollback()

	lookup, err := writeLookupTables(tx, stations, countries, continents, clubs, choices)
	if err != nil {
		return res, err
	}
	insertColumns := []string{
		"date", "start_time", "frequency", "mode", "signal",
		"language", "notes", "created_at", "updated_at",
		"end_time", "receiver", "antenna", "listening_location",
		"qsl_sent_date", "qsl_rcvd_date", "qsl_enclosures", "qsl_veri_type", "qsl_postage", "qsl_veri_signer",
		"qsl_description", "qsl_followup", "station_id",
	}
	placeholders := make([]string, len(insertColumns))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	insertSQL := `INSERT INTO loggings (` + strings.Join(insertColumns, ", ") +
		`) VALUES (` + strings.Join(placeholders, ", ") + `)`
	stmt, err := tx.Prepare(insertSQL)
	if err != nil {
		return res, fmt.Errorf("prepare import: %w", err)
	}
	defer stmt.Close()

	signalIndex := 0
	for i, d := range csvColumnDefs {
		if strings.EqualFold(d.Header, "Signal") {
			signalIndex = i
			break
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	droppedWarnings := 0
	addWarning := func(format string, args ...any) {
		if len(res.Warnings) < maxImportWarnings {
			res.Warnings = append(res.Warnings, fmt.Sprintf(format, args...))
		} else {
			droppedWarnings++
		}
	}
	for _, name := range res.UnresolvedCountries {
		addWarning("Country %q is not in the NASWA Radio Country List; matching loggings were imported without a country", name)
	}

	for i, row := range logTable.Rows {
		rowNumber := i + 2 // line 1 is the header
		nonEmpty := false
		for _, cell := range row {
			if strings.TrimSpace(cell) != "" {
				nonEmpty = true
				break
			}
		}
		if !nonEmpty {
			continue
		}
		res.Total++

		// The station and its country live in their own records; each log
		// entry links directly to its station record by stations.id. CSV
		// counters are used only in memory during this import.
		counter := logTable.Get(row, "counter")
		stationID, err := lookup.stationFor(tx, logTable.Get(row, "station"))
		if err != nil {
			return res, fmt.Errorf("save station record: %w", err)
		}

		date, err := ParseSWLogDate(logTable.Get(row, "date"))
		if err != nil {
			res.Failed++
			addWarning("Row %d (Counter %s): %v; the row was skipped", rowNumber, counter, err)
			continue
		}

		freqRaw := strings.ReplaceAll(logTable.Get(row, "frequency"), ",", ".")
		freq, err := strconv.ParseFloat(strings.TrimSpace(freqRaw), 64)
		if err != nil || math.IsNaN(freq) || math.IsInf(freq, 0) || freq <= 0 || freq >= 100000000 {
			res.Failed++
			addWarning("Row %d (Counter %s): %q is not a usable frequency; the row was skipped", rowNumber, counter, freqRaw)
			continue
		}

		timeUTC := "00:00"
		if raw := logTable.Get(row, "starttime"); raw != "" {
			if t, ok := ParseSWLogTime(raw); ok {
				timeUTC = t
			} else {
				addWarning("Row %d (Counter %s): start time %q could not be read; 00:00 was used", rowNumber, counter, raw)
			}
		}
		endTime := ""
		if raw := logTable.Get(row, "endtime"); raw != "" {
			if t, ok := ParseSWLogTime(raw); ok {
				endTime = t
			}
		}

		mode := logTable.Get(row, "mode")
		if mode == "" {
			mode = "AM"
		}
		language := logTable.Get(row, "language")
		// The Signal column (the last column of the header) holds a SINPO
		// code or a free-text signal report.
		rawValues := rawCSVValues(logTable, row)
		signal := NormalizeSignalText(rawValues[signalIndex])
		notes := joinNotes(logTable.Get(row, "notes"), logTable.Get(row, "comments"))

		args := []any{
			date, timeUTC, roundFrequency(freq), mode, signal,
			language, notes, now, now,
			endTime,
			logTable.Get(row, "receiver"),
			logTable.Get(row, "antenna"),
			logTable.Get(row, "location"),
			normalizeOptionalDate(logTable.Get(row, "datesent")),
			normalizeOptionalDate(logTable.Get(row, "datercvd")),
			logTable.Get(row, "enclosures"),
			logTable.Get(row, "veritype"),
			logTable.Get(row, "postage"),
			logTable.Get(row, "verisigner"),
			logTable.Get(row, "qsl description"),
			logTable.Get(row, "followup"),
			stationID,
		}
		_, err = stmt.Exec(args...)
		if err != nil {
			return res, fmt.Errorf("save row %d: %w", rowNumber, err)
		}
		res.Imported++
		if signal != "" {
			res.SignalCount++
		}
	}

	if droppedWarnings > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("…and %d more warnings", droppedWarnings))
	}

	if _, err := tx.Exec(`INSERT INTO app_meta(key, value) VALUES('last_import_source', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, storageSource); err != nil {
		return res, fmt.Errorf("save import details: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO app_meta(key, value) VALUES('last_import_at', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, now); err != nil {
		return res, fmt.Errorf("save import details: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO app_meta(key, value) VALUES('csv_refresh_needed', '0')
		ON CONFLICT(key) DO UPDATE SET value = '0'`); err != nil {
		return res, fmt.Errorf("save import details: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("finish import: %w", err)
	}

	if err := s.db.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&res.TotalEntries); err != nil {
		return res, fmt.Errorf("count entries after import: %w", err)
	}
	return res, nil
}

// lookupIndex keeps the record ids created while reading the lookup tables,
// so each imported log entry can be linked to its station record quickly.
type lookupIndex struct {
	stationIDs map[string]int64
	countryIDs map[string]int64
}

// stationFor returns the station record id for a Station.csv counter. The
// counter is only a temporary key held for the duration of the import and is
// never stored in the database. A counter missing from Station.csv gets a
// placeholder station record.
func (l *lookupIndex) stationFor(tx *sql.Tx, counter string) (int64, error) {
	counter = strings.TrimSpace(counter)
	if counter != "" {
		if id, ok := l.stationIDs[counter]; ok {
			return id, nil
		}
	}
	name := "Unknown station"
	if counter != "" {
		name = "Station " + counter
	}
	id, err := findOrCreateStationByName(tx, name, 0)
	if err != nil {
		return 0, err
	}
	if counter != "" {
		l.stationIDs[counter] = id
	}
	return id, nil
}

// boolInt turns a true/false flag into the 1 or 0 stored in SQLite.
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// writeLookupTables saves the station, country and continent records and the
// clubs and choices, with each record linked to the record one level up:
// station -> country -> continent.
func writeLookupTables(tx *sql.Tx, stations []importStation, countries []importCountry, continents []importContinent, clubs []importClub, choices []importChoice) (lookupIndex, error) {
	lookup := lookupIndex{
		stationIDs: map[string]int64{},
		countryIDs: map[string]int64{},
	}
	extraSchema := `
CREATE TABLE IF NOT EXISTS choices (
	field  TEXT NOT NULL,
	choice TEXT NOT NULL,
	PRIMARY KEY (field, choice)
);
`
	if _, err := tx.Exec(extraSchema); err != nil {
		return lookup, fmt.Errorf("create import tables: %w", err)
	}
	for _, c := range countries {
		// Countries are the embedded NASWA list; imported names only map to
		// an existing NASWA record, never create extra country rows.
		id, err := resolveCountryByStation(tx, c.Name, "")
		if err != nil {
			return lookup, fmt.Errorf("resolve country %q: %w", c.Name, err)
		}
		if id == 0 {
			continue
		}
		if _, err := tx.Exec(`UPDATE countries SET arabic = ?, tropical = ? WHERE id = ?`,
			boolInt(c.Arabic), boolInt(c.Tropical), id); err != nil {
			return lookup, fmt.Errorf("save country details: %w", err)
		}
		if c.Counter != "" {
			lookup.countryIDs[c.Counter] = id
		}
	}
	for _, st := range stations {
		var countryID int64
		if st.CountryName != "" {
			id, err := resolveCountryByStation(tx, st.CountryName, st.Name)
			if err != nil {
				return lookup, fmt.Errorf("resolve station country %q: %w", st.CountryName, err)
			}
			countryID = id
		}
		if countryID == 0 && st.CountryCounter != "" {
			countryID = lookup.countryIDs[st.CountryCounter]
		}
		stationName := strings.TrimSpace(st.Name)
		if stationName == "" {
			stationName = "Unknown station"
			if strings.TrimSpace(st.Counter) != "" {
				stationName = "Station " + strings.TrimSpace(st.Counter)
			}
		}
		id, err := findOrCreateStationByName(tx, stationName, countryID)
		if err != nil {
			return lookup, fmt.Errorf("save stations: %w", err)
		}
		if _, err := tx.Exec(`UPDATE stations SET name = ?, country_id = ?, station_time = ?, station_religious = ? WHERE id = ?`,
			stationName, nullableID(countryID), boolInt(st.StationTime), boolInt(st.StationReligious), id); err != nil {
			return lookup, fmt.Errorf("save station details: %w", err)
		}
		if st.Counter != "" {
			lookup.stationIDs[st.Counter] = id
		}
	}
	for _, c := range choices {
		if _, err := tx.Exec(`INSERT INTO choices(field, choice) VALUES(?, ?)
			ON CONFLICT(field, choice) DO NOTHING`, c.Field, c.Choice); err != nil {
			return lookup, fmt.Errorf("save choices: %w", err)
		}
	}
	return lookup, nil
}

// CheckImportCountries inspects a CSV/SWLog import source and returns the
// country names that do not yet match the NASWA country list (directly, by
// alias, or through saved mappings). Callers can ask the user to map them with
// SaveCountryMapping before running ImportCSV.
func (s *LogService) CheckImportCountries(path string) ([]string, error) {
	folder, _, cleanup, err := prepareImportSource(path)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if strings.TrimSpace(folder) == "" {
		return []string{}, nil
	}
	stations, _, err := loadStations(folder)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", importStationName, err)
	}
	countries, _, err := loadCountries(folder)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", importCountryName, err)
	}
	countryByCounter := map[string]importCountry{}
	for _, c := range countries {
		countryByCounter[c.Counter] = c
	}
	for i := range stations {
		if c, ok := countryByCounter[stations[i].CountryCounter]; ok {
			stations[i].CountryName = c.Name
		}
	}
	unresolved := map[string]bool{}
	for _, c := range countries {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		id, err := resolveCountryByStation(s.db, name, "")
		if err != nil {
			return nil, err
		}
		if id == 0 {
			unresolved[name] = true
		}
	}
	for _, st := range stations {
		name := strings.TrimSpace(st.CountryName)
		if name == "" {
			continue
		}
		id, err := resolveCountryByStation(s.db, name, st.Name)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			unresolved[name] = true
		}
	}
	names := make([]string, 0, len(unresolved))
	for name := range unresolved {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
