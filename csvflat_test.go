package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFlatCSV(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.csv")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}
	return path
}

func TestCSVFlatExportImportRoundTripAndLinks(t *testing.T) {
	source, _ := newTestService(t)
	setTestReportSettings(source, func(s *Settings) {})
	if _, err := source.SaveEntry(LogEntry{
		Date: "2026-01-02", TimeUTC: "03:04", EndTime: "04:05", Frequency: 6070,
		Station: "Northlight", Country: "Iceland", Mode: "AM", Language: "English",
		Signal: "good", Receiver: "Radio A", Antenna: "Wire", ListeningFrom: "Spruce View",
		DateSent: "2026-01-03", DateRcvd: "2026-02-04", QSLSent: 1, QSLRcvd: 1,
		QSLReqType: "Mail", QSLResponseType: "Paper QSL", QSLDescription: "Card",
		Enclosures: "Letter", VeriType: "Full", Postage: "1 IRC", VeriSigner: "Op",
		Followup: "yes", Notes: "Line one\nLine two", Extra1: "E1", Report1: 1,
	}); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if _, err := source.SaveEntry(LogEntry{
		Date: "2026-01-05", TimeUTC: "20:00", Frequency: 9840,
		Station: "Northlight", Country: "Iceland", Mode: "USB",
	}); err != nil {
		t.Fatalf("save second: %v", err)
	}

	out := filepath.Join(t.TempDir(), "export.csv")
	res, err := source.ExportCSV(out)
	if err != nil || res.Rows != 2 {
		t.Fatalf("ExportCSV = %+v, %v", res, err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(string(raw)))
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(records[0], ",") != strings.Join(csvFlatHeader, ",") {
		t.Fatalf("unexpected export header: %v", records[0])
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 rows, got %d", len(records))
	}

	target, _ := newTestService(t)
	res2, err := target.ImportCSVFile(out)
	if err != nil {
		t.Fatalf("ImportCSVFile: %v", err)
	}
	if res2.Total != 2 || res2.Imported != 2 || res2.Failed != 0 || res2.StationsCreated != 1 || res2.StationsReused != 1 {
		t.Fatalf("unexpected import result: %+v", res2)
	}
	list, err := target.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil || len(list) != 2 {
		t.Fatalf("list imported: %+v, %v", list, err)
	}
	if list[0].Station != "Northlight" || list[0].Country != "Iceland" || list[0].Extra1 != "E1" || list[0].Report1 != 1 {
		t.Fatalf("imported row fields wrong: %+v", list[0])
	}
	if list[1].StationID != list[0].StationID || list[1].TimeUTC != "20:00" {
		t.Fatalf("same station was not reused: %+v", list[1])
	}
}

func TestCSVFlatCountryMappingAndUnresolvedFlow(t *testing.T) {
	svc, _ := newTestService(t)
	setTestReportSettings(svc, func(s *Settings) {})
	path := writeFlatCSV(t, "Station,Date,Frequency,Country\nMapped Station,2026-01-01,6070,Old Narnia\n")
	unresolved, err := svc.CheckCSVImportCountries(path)
	if err != nil || len(unresolved) != 1 || unresolved[0] != "Old Narnia" {
		t.Fatalf("CheckCSVImportCountries = %v, %v", unresolved, err)
	}
	if _, err := svc.ImportCSVFile(path); err == nil {
		t.Fatal("expected unresolved country error")
	}
	lookups, _ := svc.GetLookups()
	var iceland int64
	for _, c := range lookups.Countries {
		if c.Name == "Iceland" {
			iceland = c.ID
		}
	}
	if iceland == 0 {
		t.Fatal("Iceland country missing")
	}
	if err := svc.SaveCountryMapping("Old Narnia", iceland); err != nil {
		t.Fatalf("SaveCountryMapping: %v", err)
	}
	res, err := svc.ImportCSVFile(path)
	if err != nil || res.Imported != 1 || res.StationsCreated != 1 {
		t.Fatalf("ImportCSVFile mapped = %+v, %v", res, err)
	}
	list, _ := svc.ListEntries(LogFilter{})
	if len(list) != 1 || list[0].Country != "Iceland" || list[0].Station != "Mapped Station" {
		t.Fatalf("mapped import link wrong: %+v", list)
	}
	// The saved mapping is reused automatically for a new station in a later row.
	path2 := writeFlatCSV(t, "Station,Date,Frequency,Country\nSecond Station,2026-01-02,6070,Old Narnia\n")
	if res2, err := svc.ImportCSVFile(path2); err != nil || res2.Imported != 1 {
		t.Fatalf("second mapped import = %+v, %v", res2, err)
	}
	if list, _ = svc.ListEntries(LogFilter{Sort: "newest"}); len(list) != 2 || list[0].Country != "Iceland" {
		t.Fatalf("mapping was not reused: %+v", list)
	}
}

func TestCSVFlatStationCountryRules(t *testing.T) {
	svc, _ := newTestService(t)
	setTestReportSettings(svc, func(s *Settings) {})
	// Same station name in two countries creates two station records.
	path := writeFlatCSV(t, "Station,Date,Frequency,Country\nAWR,2026-01-01,6070,Iceland\nAWR,2026-01-02,6070,Brazil\n")
	res, err := svc.ImportCSVFile(path)
	if err != nil || res.StationsCreated != 2 || res.StationsReused != 0 {
		t.Fatalf("same-name stations = %+v, %v", res, err)
	}
	var awrCount int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM stations WHERE name = 'AWR'`).Scan(&awrCount); err != nil || awrCount != 2 {
		t.Fatalf("expected 2 AWR stations, got %d err=%v", awrCount, err)
	}
	// Existing station with NULL country is linked instead of duplicated.
	if _, err := svc.db.Exec(`INSERT INTO stations(name, country_id) VALUES('Orphan Station', NULL)`); err != nil {
		t.Fatal(err)
	}
	var orphanID int64
	if err := svc.db.QueryRow(`SELECT id FROM stations WHERE name = 'Orphan Station'`).Scan(&orphanID); err != nil {
		t.Fatal(err)
	}
	path2 := writeFlatCSV(t, "Station,Date,Frequency,Country\nOrphan Station,2026-01-03,6070,Iceland\n")
	res2, err := svc.ImportCSVFile(path2)
	if err != nil || res2.StationsCreated != 0 || res2.StationsReused != 1 {
		t.Fatalf("orphan station import = %+v, %v", res2, err)
	}
	var gotID, countryID int64
	if err := svc.db.QueryRow(`SELECT st.id, st.country_id FROM stations st WHERE st.name='Orphan Station'`).Scan(&gotID, &countryID); err != nil {
		t.Fatal(err)
	}
	if gotID != orphanID || countryID == 0 {
		t.Fatalf("orphan station was duplicated or not linked: id %d want %d, country %d", gotID, orphanID, countryID)
	}
	// Blank country + existing station uses that station's country.
	path3 := writeFlatCSV(t, "Station,Date,Frequency,Country\nOrphan Station,2026-01-04,6070,\n")
	list, err := svc.ListEntries(LogFilter{Sort: "newest"})
	_ = list
	_ = err
	if res3, err := svc.ImportCSVFile(path3); err != nil || res3.Imported != 1 {
		t.Fatalf("blank country existing station = %+v, %v", res3, err)
	}
	list, _ = svc.ListEntries(LogFilter{Sort: "newest"})
	if len(list) == 0 || list[0].Station != "Orphan Station" || list[0].Country != "Iceland" {
		t.Fatalf("blank country did not inherit station country: %+v", list[0])
	}
}

func TestCSVFlatInvalidRowsAndAliases(t *testing.T) {
	svc, _ := newTestService(t)
	setTestReportSettings(svc, func(s *Settings) {})
	path := writeFlatCSV(t, "station,date,freq,country\nGood Station,2026-01-01,6070,Iceland\nBad Date Station,notadate,6070,Iceland\nBad Freq Station,2026-01-02,nope,Iceland\n")
	res, err := svc.ImportCSVFile(path)
	if err != nil {
		t.Fatalf("ImportCSVFile aliases: %v", err)
	}
	if res.Total != 3 || res.Imported != 1 || res.Failed != 2 || len(res.Warnings) < 2 {
		t.Fatalf("invalid row handling wrong: %+v", res)
	}
}
