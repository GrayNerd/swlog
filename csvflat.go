package main

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CSVExportResult summarises a flat CSV export.
type CSVExportResult struct {
	Path string `json:"path"`
	Rows int    `json:"rows"`
}

// CSVImportResult summarises a flat CSV import.
type CSVImportResult struct {
	Source          string   `json:"source"`
	Total           int      `json:"total"`
	Imported        int      `json:"imported"`
	Failed          int      `json:"failed"`
	StationsCreated int      `json:"stationsCreated"`
	StationsReused  int      `json:"stationsReused"`
	Warnings        []string `json:"warnings"`
	TotalEntries    int      `json:"totalEntries"`
}

var csvFlatHeader = []string{
	"ID", "Date", "StartTime", "EndTime", "Frequency", "Mode", "Language",
	"Station", "Country", "Continent", "Signal", "Receiver", "Antenna",
	"HeardAt", "QSLSent", "DateSent", "QSLRcvd", "DateRcvd", "RequestType",
	"ResponseType", "QSLDescription", "Enclosures", "VeriType", "VeriSigner",
	"Postage", "Followup", "Notes", "Extra1", "Extra2", "Extra3", "Extra4",
	"Report1", "Report2", "Report3", "Report4", "Report5", "Report6",
	"CreatedAt", "UpdatedAt",
}

// ExportCSV writes all loggings as one flat CSV file with joined station,
// country and continent names.
func (s *LogService) ExportCSV(path string) (CSVExportResult, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return CSVExportResult{}, errors.New("choose a file to export to")
	}
	file, err := os.Create(path)
	if err != nil {
		return CSVExportResult{}, fmt.Errorf("could not create the CSV file: %w", err)
	}
	w := csv.NewWriter(file)
	writeErr := w.Write(csvFlatHeader)

	rows, err := s.db.Query(`SELECT e.id, e.date, e.start_time, COALESCE(e.end_time, ''),
		e.frequency, e.mode, COALESCE(e.language, ''), COALESCE(st.name, ''),
		COALESCE(co.name, ''), COALESCE(co.continent, ''), COALESCE(e.signal, ''),
		COALESCE(e.receiver, ''), COALESCE(e.antenna, ''), COALESCE(e.listening_location, ''),
		COALESCE(e.qsl_sent, 0), COALESCE(e.qsl_sent_date, ''),
		COALESCE(e.qsl_rcvd, 0), COALESCE(e.qsl_rcvd_date, ''),
		COALESCE(e.qsl_req_type, ''), COALESCE(e.qsl_response_type, ''),
		COALESCE(e.qsl_description, ''), COALESCE(e.qsl_enclosures, ''),
		COALESCE(e.qsl_veri_type, ''), COALESCE(e.qsl_veri_signer, ''),
		COALESCE(e.qsl_postage, ''), COALESCE(e.qsl_followup, ''),
		COALESCE(e.notes, ''), COALESCE(e.extra1, ''), COALESCE(e.extra2, ''),
		COALESCE(e.extra3, ''), COALESCE(e.extra4, ''),
		COALESCE(e.report1, 0), COALESCE(e.report2, 0), COALESCE(e.report3, 0),
		COALESCE(e.report4, 0), COALESCE(e.report5, 0), COALESCE(e.report6, 0),
		COALESCE(e.created_at, ''), COALESCE(e.updated_at, '')
		FROM loggings e
		LEFT JOIN stations st ON st.id = e.station_id
		LEFT JOIN countries co ON co.id = st.country_id
		ORDER BY e.id`)
	if err != nil {
		file.Close()
		return CSVExportResult{}, fmt.Errorf("read loggings for export: %w", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var id int64
		var date, startTime, endTime, mode, language, station, country, continent string
		var signal, receiver, antenna, heardAt, dateSent, dateRcvd string
		var requestType, responseType, qslDescription, enclosures string
		var veriType, veriSigner, postage, followup, notes string
		var extra1, extra2, extra3, extra4 string
		var createdAt, updatedAt string
		var frequency float64
		var qslSent, qslRcvd, report1, report2, report3, report4, report5, report6 int
		if err := rows.Scan(&id, &date, &startTime, &endTime, &frequency, &mode,
			&language, &station, &country, &continent, &signal, &receiver,
			&antenna, &heardAt, &qslSent, &dateSent, &qslRcvd, &dateRcvd,
			&requestType, &responseType, &qslDescription, &enclosures,
			&veriType, &veriSigner, &postage, &followup, &notes,
			&extra1, &extra2, &extra3, &extra4,
			&report1, &report2, &report3, &report4, &report5, &report6,
			&createdAt, &updatedAt); err != nil {
			file.Close()
			return CSVExportResult{}, fmt.Errorf("read logging for export: %w", err)
		}
		record := []string{
			strconv.FormatInt(id, 10), date, strings.ReplaceAll(startTime, ":", ""),
			strings.ReplaceAll(endTime, ":", ""), strconv.FormatFloat(frequency, 'f', -1, 64),
			mode, language, station, country, continent, signal, receiver, antenna,
			heardAt, flagString(qslSent), dateSent, flagString(qslRcvd), dateRcvd,
			requestType, responseType, qslDescription, enclosures, veriType,
			veriSigner, postage, followup, notes, extra1, extra2, extra3, extra4,
			flagString(report1), flagString(report2), flagString(report3),
			flagString(report4), flagString(report5), flagString(report6),
			createdAt, updatedAt,
		}
		if err := w.Write(record); err != nil {
			writeErr = err
			break
		}
		count++
	}
	if err := rows.Err(); err != nil && writeErr == nil {
		writeErr = err
	}
	w.Flush()
	if writeErr == nil {
		writeErr = w.Error()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return CSVExportResult{}, fmt.Errorf("write CSV export: %w", writeErr)
	}
	if closeErr != nil {
		return CSVExportResult{}, fmt.Errorf("write CSV export: %w", closeErr)
	}
	return CSVExportResult{Path: path, Rows: count}, nil
}

func flagString(v int) string {
	if v != 0 {
		return "1"
	}
	return "0"
}

// ChooseCSVExportFile opens the save dialog for the Export CSV window.
func (s *LogService) ChooseCSVExportFile() (string, error) {
	return chooseSaveFile("Export CSV", "loggings.csv", s.currentSettings().ExportCSVLocation, true, []fileDialogFilter{
		{name: "CSV files", patterns: []string{"*.csv"}},
		{name: "All files", patterns: []string{"*"}},
	}, "csvexport")
}

// ChooseCSVImportFile opens the file picker for the Import CSV window.
func (s *LogService) ChooseCSVImportFile() (string, error) {
	return chooseFile("Import CSV", s.currentSettings().ImportCSVLocation, []fileDialogFilter{
		{name: "CSV files", patterns: []string{"*.csv"}},
		{name: "All files", patterns: []string{"*"}},
	}, "csvimport")
}

func normalizeCSVFieldName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if r == '_' || r == '-' || r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func csvFlatFieldMap(header []string, settings Settings) map[string]int {
	aliases := map[string]string{
		"id": "id", "date": "date", "dateheard": "date",
		"starttime": "start_time", "time": "start_time", "timeutc": "start_time",
		"endtime":   "end_time",
		"frequency": "frequency", "freq": "frequency", "frequencykhz": "frequency",
		"mode": "mode", "language": "language",
		"station": "station", "stationname": "station", "callsign": "station",
		"country": "country", "countryname": "country", "continent": "continent",
		"signal": "signal", "signalraw": "signal",
		"receiver": "receiver", "antenna": "antenna",
		"heardat": "heard_at", "location": "heard_at",
		"listeninglocation": "heard_at", "listeningfrom": "heard_at",
		"qslsent": "qsl_sent", "datesent": "date_sent", "qslsentdate": "date_sent",
		"qslrcvd": "qsl_rcvd", "qslreceived": "qsl_rcvd",
		"datercvd": "date_rcvd", "datereceived": "date_rcvd", "qslrcvddate": "date_rcvd",
		"requesttype": "qsl_req_type", "qslreqtype": "qsl_req_type",
		"responsetype": "qsl_response_type", "qslresponsetype": "qsl_response_type",
		"qsldescription": "qsl_description", "qslinfo": "qsl_description",
		"enclosures": "enclosures", "veritype": "veri_type", "verificationtype": "veri_type",
		"verisigner": "veri_signer", "verifiedby": "veri_signer",
		"postage": "postage", "followup": "followup",
		"notes": "notes", "comments": "comments",
		"extra1": "extra1", "extra2": "extra2", "extra3": "extra3", "extra4": "extra4",
		"report1": "report1", "report2": "report2", "report3": "report3",
		"report4": "report4", "report5": "report5", "report6": "report6",
		"createdat": "created_at", "updatedat": "updated_at",
	}
	for _, pair := range [][2]string{
		{settings.Extra1, "extra1"}, {settings.Extra2, "extra2"},
		{settings.Extra3, "extra3"}, {settings.Extra4, "extra4"},
	} {
		if key := normalizeCSVFieldName(pair[0]); key != "" {
			if _, exists := aliases[key]; !exists {
				aliases[key] = pair[1]
			}
		}
	}
	for _, pair := range [][2]string{
		{settings.Report1, "report1"}, {settings.Report2, "report2"},
		{settings.Report3, "report3"}, {settings.Report4, "report4"},
		{settings.Report5, "report5"}, {settings.Report6, "report6"},
	} {
		if key := normalizeCSVFieldName(pair[0]); key != "" {
			if _, exists := aliases[key]; !exists {
				aliases[key] = pair[1]
			}
		}
	}
	fields := map[string]int{}
	for i, h := range header {
		key := normalizeCSVFieldName(h)
		canonical, ok := aliases[key]
		if !ok {
			continue
		}
		if _, exists := fields[canonical]; !exists {
			fields[canonical] = i
		}
	}
	return fields
}

func csvFlatCell(row []string, fields map[string]int, name string) string {
	idx, ok := fields[name]
	if !ok || idx < 0 || idx >= len(row) {
		return ""
	}
	return cleanCell(row[idx])
}

func csvFlatRowNonEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return true
		}
	}
	return false
}

func csvFlatUnresolved(s *LogService, table *csvTable, fields map[string]int) ([]string, error) {
	unresolved := map[string]bool{}
	for _, row := range table.Rows {
		if !csvFlatRowNonEmpty(row) {
			continue
		}
		station := csvFlatCell(row, fields, "station")
		if station == "" {
			station = "Unknown station"
		}
		country := csvFlatCell(row, fields, "country")
		if country == "" {
			continue
		}
		id, err := resolveCountryByStation(s.db, country, station)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			unresolved[country] = true
		}
	}
	names := make([]string, 0, len(unresolved))
	for name := range unresolved {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// CheckCSVImportCountries returns unresolved country names from a flat CSV
// file. It does not modify the database.
func (s *LogService) CheckCSVImportCountries(path string) ([]string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("choose a CSV file to import")
	}
	table, _, err := readCSVTable(path)
	if err != nil {
		return nil, err
	}
	fields := csvFlatFieldMap(table.Header, s.currentSettings())
	for _, required := range []struct{ key, name string }{
		{"station", "Station"}, {"date", "Date"}, {"frequency", "Frequency"},
	} {
		if _, ok := fields[required.key]; !ok {
			return nil, fmt.Errorf("CSV is missing the required %s column", required.name)
		}
	}
	return csvFlatUnresolved(s, table, fields)
}

func resolveCSVFlatStation(tx *sql.Tx, name string, countryID int64) (id int64, created bool, warning string, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Unknown station"
	}
	if countryID > 0 {
		err = tx.QueryRow(`SELECT id FROM stations WHERE name = ? COLLATE NOCASE AND country_id = ? ORDER BY id LIMIT 1`,
			name, countryID).Scan(&id)
		if err == nil {
			return id, false, "", nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, false, "", err
		}
		err = tx.QueryRow(`SELECT id FROM stations WHERE name = ? COLLATE NOCASE AND country_id IS NULL ORDER BY id LIMIT 1`,
			name).Scan(&id)
		if err == nil {
			if _, uerr := tx.Exec(`UPDATE stations SET country_id = ? WHERE id = ?`, countryID, id); uerr != nil {
				return 0, false, "", uerr
			}
			return id, false, "", nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, false, "", err
		}
		res, ierr := tx.Exec(`INSERT INTO stations(name, country_id) VALUES(?, ?)`, name, countryID)
		if ierr != nil {
			return 0, false, "", ierr
		}
		id, ierr = res.LastInsertId()
		return id, true, "", ierr
	}
	err = tx.QueryRow(`SELECT id FROM stations WHERE name = ? COLLATE NOCASE ORDER BY id LIMIT 1`, name).Scan(&id)
	if err == nil {
		return id, false, "", nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, "", err
	}
	res, ierr := tx.Exec(`INSERT INTO stations(name, country_id) VALUES(?, NULL)`, name)
	if ierr != nil {
		return 0, false, "", ierr
	}
	id, ierr = res.LastInsertId()
	return id, true, fmt.Sprintf("Station %q was created without a country", name), ierr
}

// ImportCSVFile imports one flat CSV file, linking/creating stations and
// resolving countries through saved mappings and the NASWA country list.
func (s *LogService) ImportCSVFile(path string) (CSVImportResult, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return CSVImportResult{}, errors.New("choose a CSV file to import")
	}
	table, readWarnings, err := readCSVTable(path)
	if err != nil {
		return CSVImportResult{}, err
	}
	res := CSVImportResult{
		Source:   path,
		Warnings: append([]string{}, readWarnings...),
	}
	settings := s.currentSettings()
	fields := csvFlatFieldMap(table.Header, settings)
	for _, required := range []struct{ key, name string }{
		{"station", "Station"}, {"date", "Date"}, {"frequency", "Frequency"},
	} {
		if _, ok := fields[required.key]; !ok {
			return res, fmt.Errorf("CSV is missing the required %s column", required.name)
		}
	}
	unresolved, err := csvFlatUnresolved(s, table, fields)
	if err != nil {
		return res, err
	}
	if len(unresolved) > 0 {
		return res, &UnresolvedCountriesError{Names: unresolved}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return res, fmt.Errorf("start CSV import: %w", err)
	}
	defer tx.Rollback()

	insertColumns := []string{
		"date", "start_time", "frequency", "mode", "signal", "language", "notes",
		"created_at", "updated_at", "end_time", "receiver", "antenna",
		"listening_location", "qsl_sent_date", "qsl_rcvd_date", "qsl_enclosures",
		"qsl_veri_type", "qsl_postage", "qsl_veri_signer", "qsl_description",
		"qsl_followup", "station_id", "extra1", "extra2", "extra3", "extra4",
		"report1", "report2", "report3", "report4", "report5", "report6",
		"qsl_sent", "qsl_rcvd", "qsl_req_type", "qsl_response_type",
	}
	placeholders := make([]string, len(insertColumns))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	stmt, err := tx.Prepare(`INSERT INTO loggings (` + strings.Join(insertColumns, ", ") +
		`) VALUES (` + strings.Join(placeholders, ", ") + `)`)
	if err != nil {
		return res, fmt.Errorf("prepare CSV import: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	droppedWarnings := 0
	addWarning := func(format string, args ...any) {
		if len(res.Warnings) < maxImportWarnings {
			res.Warnings = append(res.Warnings, fmt.Sprintf(format, args...))
		} else {
			droppedWarnings++
		}
	}

	for i, row := range table.Rows {
		if !csvFlatRowNonEmpty(row) {
			continue
		}
		res.Total++
		rowNumber := i + 2
		stationName := csvFlatCell(row, fields, "station")
		if stationName == "" {
			stationName = "Unknown station"
		}
		countryRaw := csvFlatCell(row, fields, "country")
		date, err := ParseSWLogDate(csvFlatCell(row, fields, "date"))
		if err != nil {
			res.Failed++
			addWarning("Row %d (Station %s): %v; the row was skipped", rowNumber, stationName, err)
			continue
		}
		freqRaw := strings.ReplaceAll(csvFlatCell(row, fields, "frequency"), ",", ".")
		freq, err := strconv.ParseFloat(strings.TrimSpace(freqRaw), 64)
		if err != nil || math.IsNaN(freq) || math.IsInf(freq, 0) || freq <= 0 || freq >= 100000000 {
			res.Failed++
			addWarning("Row %d (Station %s): %q is not a usable frequency; the row was skipped", rowNumber, stationName, freqRaw)
			continue
		}
		timeUTC := "00:00"
		if raw := csvFlatCell(row, fields, "start_time"); raw != "" {
			if parsed, ok := ParseSWLogTime(raw); ok {
				timeUTC = parsed
			} else {
				addWarning("Row %d (Station %s): start time %q could not be read; 00:00 was used", rowNumber, stationName, raw)
			}
		}
		endTime := ""
		if raw := csvFlatCell(row, fields, "end_time"); raw != "" {
			if parsed, ok := ParseSWLogTime(raw); ok {
				endTime = parsed
			} else {
				addWarning("Row %d (Station %s): end time %q could not be read", rowNumber, stationName, raw)
			}
		}

		var countryID int64
		if countryRaw != "" {
			countryID, err = resolveCountryByStation(tx, countryRaw, stationName)
			if err != nil {
				return res, err
			}
			if countryID == 0 {
				return res, &UnresolvedCountriesError{Names: []string{countryRaw}}
			}
			if !countryMatchesNameOrAlias(tx, countryRaw, countryID) {
				if err := saveCountryMapping(tx, countryRaw, "", countryID); err != nil {
					return res, err
				}
			}
		}
		stationID, created, stationWarning, err := resolveCSVFlatStation(tx, stationName, countryID)
		if err != nil {
			return res, fmt.Errorf("save station record: %w", err)
		}
		if created {
			res.StationsCreated++
			if stationWarning != "" {
				addWarning("Row %d: %s", rowNumber, stationWarning)
			}
		} else {
			res.StationsReused++
		}

		entry := LogEntry{
			Date:            date,
			TimeUTC:         timeUTC,
			Station:         stationName,
			Country:         countryRaw,
			EndTime:         endTime,
			Frequency:       roundFrequency(freq),
			Mode:            csvFlatCell(row, fields, "mode"),
			Language:        csvFlatCell(row, fields, "language"),
			Signal:          NormalizeSignalText(csvFlatCell(row, fields, "signal")),
			Notes:           joinNotes(csvFlatCell(row, fields, "notes"), csvFlatCell(row, fields, "comments")),
			Receiver:        csvFlatCell(row, fields, "receiver"),
			Antenna:         csvFlatCell(row, fields, "antenna"),
			ListeningFrom:   csvFlatCell(row, fields, "heard_at"),
			QSLSent:         boolInt(parseFlag(csvFlatCell(row, fields, "qsl_sent"))),
			DateSent:        normalizeOptionalDate(csvFlatCell(row, fields, "date_sent")),
			QSLRcvd:         boolInt(parseFlag(csvFlatCell(row, fields, "qsl_rcvd"))),
			DateRcvd:        normalizeOptionalDate(csvFlatCell(row, fields, "date_rcvd")),
			QSLReqType:      csvFlatCell(row, fields, "qsl_req_type"),
			QSLResponseType: csvFlatCell(row, fields, "qsl_response_type"),
			QSLDescription:  csvFlatCell(row, fields, "qsl_description"),
			Enclosures:      csvFlatCell(row, fields, "enclosures"),
			VeriType:        csvFlatCell(row, fields, "veri_type"),
			Postage:         csvFlatCell(row, fields, "postage"),
			VeriSigner:      csvFlatCell(row, fields, "veri_signer"),
			Followup:        csvFlatCell(row, fields, "followup"),
			Extra1:          csvFlatCell(row, fields, "extra1"),
			Extra2:          csvFlatCell(row, fields, "extra2"),
			Extra3:          csvFlatCell(row, fields, "extra3"),
			Extra4:          csvFlatCell(row, fields, "extra4"),
			Report1:         boolInt(parseFlag(csvFlatCell(row, fields, "report1"))),
			Report2:         boolInt(parseFlag(csvFlatCell(row, fields, "report2"))),
			Report3:         boolInt(parseFlag(csvFlatCell(row, fields, "report3"))),
			Report4:         boolInt(parseFlag(csvFlatCell(row, fields, "report4"))),
			Report5:         boolInt(parseFlag(csvFlatCell(row, fields, "report5"))),
			Report6:         boolInt(parseFlag(csvFlatCell(row, fields, "report6"))),
		}
		if err := validateEntry(&entry); err != nil {
			res.Failed++
			addWarning("Row %d (Station %s): %v; the row was skipped", rowNumber, stationName, err)
			continue
		}
		if _, err := stmt.Exec(
			entry.Date, entry.TimeUTC, entry.Frequency, entry.Mode, entry.Signal,
			entry.Language, entry.Notes, now, now, entry.EndTime, entry.Receiver,
			entry.Antenna, entry.ListeningFrom, entry.DateSent, entry.DateRcvd,
			entry.Enclosures, entry.VeriType, entry.Postage, entry.VeriSigner,
			entry.QSLDescription, entry.Followup, stationID,
			entry.Extra1, entry.Extra2, entry.Extra3, entry.Extra4,
			entry.Report1, entry.Report2, entry.Report3, entry.Report4,
			entry.Report5, entry.Report6, entry.QSLSent, entry.QSLRcvd,
			entry.QSLReqType, entry.QSLResponseType,
		); err != nil {
			return res, fmt.Errorf("save CSV row %d: %w", rowNumber, err)
		}
		res.Imported++
	}
	if droppedWarnings > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("…and %d more warnings", droppedWarnings))
	}
	if err := tx.Commit(); err != nil {
		return res, fmt.Errorf("finish CSV import: %w", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM loggings`).Scan(&res.TotalEntries); err != nil {
		return res, fmt.Errorf("count entries after import: %w", err)
	}
	return res, nil
}
