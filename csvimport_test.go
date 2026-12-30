package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSWLogDate(t *testing.T) {
	cases := map[string]string{
		"10/03/92 00:00:00": "1992-10-03",
		"11/02/00 00:00:00": "2000-11-02",
		"4/5/71 00:00:00":   "1971-04-05",
		"1999-12-31":        "1999-12-31",
	}
	for in, want := range cases {
		got, err := ParseSWLogDate(in)
		if err != nil {
			t.Errorf("ParseSWLogDate(%q) error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseSWLogDate(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "not a date", "13/45/2020"} {
		if _, err := ParseSWLogDate(bad); err == nil {
			t.Errorf("ParseSWLogDate(%q) should fail", bad)
		}
	}
}

func TestParseSWLogTime(t *testing.T) {
	cases := map[string]string{
		"0402":     "04:02",
		"2359":     "23:59",
		"0000":     "00:00",
		"14:30":    "14:30",
		"14:30:15": "14:30",
	}
	for in, want := range cases {
		got, ok := ParseSWLogTime(in)
		if !ok || got != want {
			t.Errorf("ParseSWLogTime(%q) = %q, %v; want %q, true", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "2500", "1260", "abc"} {
		if got, ok := ParseSWLogTime(bad); ok {
			t.Errorf("ParseSWLogTime(%q) = %q, should fail", bad, got)
		}
	}
}

func TestParseSINPO(t *testing.T) {
	cases := map[string]SINPO{
		"33333": {Code: "33333", S: 3, I: 3, N: 3, P: 3, O: 3},
		"45444": {Code: "45444", S: 4, I: 5, N: 4, P: 4, O: 4},
		"25232": {Code: "25232", S: 2, I: 5, N: 2, P: 3, O: 2},
		"00444": {Code: "00444", S: 0, I: 0, N: 4, P: 4, O: 4},
		"3333":  {Code: "3333", S: 3, I: 3, N: 3, P: 3, O: 0},
		"343":   {Code: "343", S: 3, I: 4, N: 3, P: 0, O: 0},
	}
	for in, want := range cases {
		got, ok := ParseSINPO(in)
		if !ok || got != want {
			t.Errorf("ParseSINPO(%q) = %+v, %v; want %+v, true", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "good", "33336", "12", "33333x"} {
		if got, ok := ParseSINPO(bad); ok {
			t.Errorf("ParseSINPO(%q) = %+v, true; want false", bad, got)
		}
		if code := SINPOForText(bad); code != "" {
			t.Errorf("SINPOForText(%q) = %q, want empty", bad, code)
		}
	}
	if code := SINPOForText(" 45444 "); code != "45444" {
		t.Errorf("SINPOForText trimmed = %q, want 45444", code)
	}
}

func TestSignalForText(t *testing.T) {
	cases := map[string]int{
		"":                 0,
		"33333":            3,
		"44444":            4,
		"55555":            5,
		"45444":            4,
		"25232":            2,
		"00444":            0,
		"excellent":        5,
		"very strong":      5,
		"good":             4,
		"fair":             3,
		"weak":             2,
		"weak but clear":   2,
		"very weak":        1,
		"poor":             1,
		"very poor":        1,
		"good/RTTY QRM":    4,
		"fair/loud static": 3,
		"weak/static":      2,
		"S/9":              5,
		"S/5":              3,
		"343":              3,
		"3333":             3,
	}
	for in, want := range cases {
		if got := SignalForText(in); got != want {
			t.Errorf("SignalForText(%q) = %d, want %d", in, got, want)
		}
	}
}

// writeSWLogFixture creates a small SWLog CSV export folder.
func writeSWLogFixture(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"Logging.csv": `Counter,Station,Date,Frequency,Mode,Language,Clubs,DateSent,DateRcvd,Enclosures,VeriType,Receiver,Antenna,Location,Postage,VeriSigner,Notes,Followup,QSL,QSL Description,StartTime,QSLID,Comments,EndTime,Signal
5369,1,10/03/92 00:00:00,6.07000000e+03,AM,English,,,,,,Kenwood R5000  ,T2FD           ,Truesdale       ,,,,,,,0000,,"40s music, // 2325  ",,33333
5370,2,11/02/00 00:00:00,9.84000000e+03,USB,Spanish,FFFFFFFF,08/27/91 00:00:00,11/15/91 00:00:00,postcard,Full Data,Ten-Tec RX-320,20 m T2FD,Spruce View,,Gerri Powell,program schedule,,FFFFFFFF,Arbat Square Card,0402,A-185,"country music, talk by man",0500,good
5371,1,12/31/99 00:00:00,1.17800000e+04,AM,??             ,,,,,,,,,,,,,,,1111,,news by woman,,very weak
`,
		"Station.csv": `Country,Name,Counter,StationTime,StationReligious
10,"Northlight Shortwave, Reykjavik",1,0,0
20,"Tropic Signal Radio",2,0,0
`,
		"Country.csv": `Counter,Name,Continent,Arabic,Tropical
10,"Iceland","EU",0,0
20,"Brazil","SA",1,0
`,
		"Continent.csv": `Abbrev,Name
"EU","Europe"
"SA","South America"
`,
		"Clubs.csv": `Counter,Number,Name,Order
1,1,"finetuning",3
2,2,"NASWA",1
`,
		"Choices.csv": `Field,Choice
"VeriType","Full"
"Mode","LSB"
"Mode","USB"
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
}

func TestResolveImportSource(t *testing.T) {
	dir := t.TempDir()
	writeSWLogFixture(t, dir)

	folder, logFile, err := ResolveImportSource(dir)
	if err != nil {
		t.Fatalf("resolve folder: %v", err)
	}
	if folder != dir || logFile != filepath.Join(dir, "Logging.csv") {
		t.Fatalf("resolve folder = %q, %q", folder, logFile)
	}

	folder2, logFile2, err := ResolveImportSource(filepath.Join(dir, "Logging.csv"))
	if err != nil {
		t.Fatalf("resolve file: %v", err)
	}
	if folder2 != dir || logFile2 != filepath.Join(dir, "Logging.csv") {
		t.Fatalf("resolve file = %q, %q", folder2, logFile2)
	}

	if _, _, err := ResolveImportSource(""); err == nil {
		t.Fatal("empty path should fail")
	}
	if _, _, err := ResolveImportSource(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing path should fail")
	}
	empty := t.TempDir()
	if _, _, err := ResolveImportSource(empty); err == nil {
		t.Fatal("folder without Logging.csv should fail")
	}
}

func TestImportCSVResolvesLookups(t *testing.T) {
	dir := t.TempDir()
	writeSWLogFixture(t, dir)
	svc, _ := newTestService(t)

	res, err := svc.ImportCSV(dir)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Total != 3 || res.Imported != 3 || res.Skipped != 0 || res.Failed != 0 {
		t.Fatalf("unexpected import result: %+v", res)
	}
	if res.Stations != 2 || res.Countries != 2 || res.Continents != 2 || res.Clubs != 2 || res.Choices != 3 {
		t.Fatalf("unexpected lookup counts: %+v", res)
	}
	if res.TotalEntries != 3 {
		t.Fatalf("TotalEntries = %d, want 3", res.TotalEntries)
	}

	list, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(list))
	}
	// Newest first: 2000-11-02, 1999-12-31, 1992-10-03
	first := list[0]
	if first.Station != "Tropic Signal Radio" || first.Country != "Brazil" || first.Date != "2000-11-02" ||
		first.TimeUTC != "04:02" || first.Frequency != 9840 || first.Mode != "USB" || first.Signal != "good" {
		t.Fatalf("unexpected first entry: %+v", first)
	}
	if first.Notes != "program schedule\ncountry music, talk by man" {
		t.Fatalf("unexpected notes: %q", first.Notes)
	}
	if first.Receiver != "Ten-Tec RX-320" ||
		first.Antenna != "20 m T2FD" || first.ListeningFrom != "Spruce View" ||
		first.QSLDescription != "Arbat Square Card" || first.EndTime != "05:00" ||
		first.DateSent != "1991-08-27" || first.DateRcvd != "1991-11-15" || first.VeriSigner != "Gerri Powell" ||
		first.Enclosures != "postcard" || first.VeriType != "Full Data" ||
		first.Postage != "" || first.Followup != "" {
		t.Fatalf("unexpected imported details: %+v", first)
	}

	second := list[1]
	if second.Station != "Northlight Shortwave, Reykjavik" || second.Country != "Iceland" ||
		second.Date != "1999-12-31" || second.Language != "??" || second.Signal != "very weak" {
		t.Fatalf("unexpected second entry: %+v", second)
	}

	third := list[2]
	if third.Station != "Northlight Shortwave, Reykjavik" || third.Country != "Iceland" ||
		third.Date != "1992-10-03" || third.TimeUTC != "00:00" || third.Frequency != 6070 ||
		third.Signal != "Fair" {
		t.Fatalf("unexpected third entry: %+v", third)
	}

	// Lookup tables were stored too, linked station -> country -> continent.
	var stationName, countryName, continentName string
	if err := svc.db.QueryRow(`SELECT st.name, COALESCE(co.name, ''), COALESCE(co.continent, '')
		FROM stations st
		LEFT JOIN countries co ON co.id = st.country_id
		WHERE st.name = 'Tropic Signal Radio'`).Scan(&stationName, &countryName, &continentName); err != nil {
		t.Fatalf("read station lookup: %v", err)
	}
	if stationName != "Tropic Signal Radio" || countryName != "Brazil" || continentName != "South America" {
		t.Fatalf("unexpected station lookup: %q / %q / %q", stationName, countryName, continentName)
	}

	info, err := svc.GetAppInfo()
	if err != nil {
		t.Fatalf("app info: %v", err)
	}
	if info.EntryCount != 3 || info.ImportPath != dir || info.ImportAt == "" {
		t.Fatalf("unexpected app info: %+v", info)
	}

	// Imported entries can be searched by the details that came from the CSV.
	found, err := svc.ListEntries(LogFilter{Search: "Arbat", Sort: "newest"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("unexpected search result: %+v", found)
	}
}

func TestImportCSVReportsBadRows(t *testing.T) {
	dir := t.TempDir()
	writeSWLogFixture(t, dir)
	content := `Counter,Station,Date,Frequency,Mode,Language,Notes,StartTime,Comments,Signal
1,1,"10/03/92 00:00:00",6.07000000e+03,"AM","English","ok","0402","fine","44444"
2,1,"not a date",6.07000000e+03,"AM","English","","0402","","good"
3,1,"10/03/92 00:00:00",not-a-number,"AM","English","","0402","","good"
4,999,"10/03/92 00:00:00",9.50000000e+03,"AM","English","","bad-time","","fair"
`
	if err := os.WriteFile(filepath.Join(dir, "Logging.csv"), []byte(content), 0o644); err != nil {
		t.Fatalf("write logging: %v", err)
	}
	svc, _ := newTestService(t)
	res, err := svc.ImportCSV(dir)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Total != 4 || res.Imported != 2 || res.Failed != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(res.Warnings) < 3 {
		t.Fatalf("expected warnings for the bad rows and the bad time, got %v", res.Warnings)
	}
	list, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 imported entries, got %d", len(list))
	}
	// Unknown station counter gets a readable placeholder.
	unknown := false
	for _, e := range list {
		if e.Station == "Station 999" && e.TimeUTC == "00:00" {
			unknown = true
		}
	}
	if !unknown {
		t.Fatalf("expected a placeholder station for counter 999, got %+v", list)
	}
}

func TestImportMissingFileFails(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.ImportCSV(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("importing a missing folder should fail")
	}
}

func TestImportFromLoggingFileAndSecondImport(t *testing.T) {
	dir := t.TempDir()
	writeSWLogFixture(t, dir)
	svc, _ := newTestService(t)

	res, err := svc.ImportCSV(filepath.Join(dir, "Logging.csv"))
	if err != nil {
		t.Fatalf("import Logging.csv: %v", err)
	}
	if res.Imported != 3 || res.TotalEntries != 3 {
		t.Fatalf("unexpected result: %+v", res)
	}

	// Editing an imported entry keeps its SWLog details and counter.
	list, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	entry := list[0]
	entry.Notes = "edited by hand"
	if _, err := svc.SaveEntry(entry); err != nil {
		t.Fatalf("save edited entry: %v", err)
	}
	got, err := svc.GetEntry(entry.ID)
	if err != nil {
		t.Fatalf("get edited entry: %v", err)
	}
	if got.Notes != "edited by hand" || got.QSLDescription != "Arbat Square Card" {
		t.Fatalf("edit lost imported details: %+v", got)
	}
}

func TestUpgradeOldDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = raw.Exec(`
CREATE TABLE loggings (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	date          TEXT    NOT NULL,
	start_time     TEXT    NOT NULL,
	frequency REAL    NOT NULL,
	station       TEXT    NOT NULL,
	mode          TEXT    NOT NULL DEFAULT 'AM',
	signal        INTEGER NOT NULL DEFAULT 0,
	location      TEXT    NOT NULL DEFAULT '',
	country       TEXT    NOT NULL DEFAULT '',
	language      TEXT    NOT NULL DEFAULT '',
	notes         TEXT    NOT NULL DEFAULT '',
	created_at    TEXT    NOT NULL,
	updated_at    TEXT    NOT NULL
);
INSERT INTO loggings(date, start_time, frequency, station, mode, signal, location, country, language, notes, created_at, updated_at)
VALUES('2026-01-02', '10:00', 6070, 'Old Station', 'AM', 6, '', 'Iceland', 'English', 'old note', '2026-01-02T10:00:00Z', '2026-01-02T10:00:00Z');
`)
	if err != nil {
		raw.Close()
		t.Fatalf("create old schema: %v", err)
	}
	raw.Close()

	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("upgrade old database: %v", err)
	}
	defer svc.Close()

	list, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list after upgrade: %v", err)
	}
	if len(list) != 1 || list[0].Station != "Old Station" || list[0].Receiver != "" {
		t.Fatalf("unexpected entry after upgrade: %+v", list)
	}

	// Importing works on the upgraded database and keeps the old entry.
	fixture := t.TempDir()
	writeSWLogFixture(t, fixture)
	res, err := svc.ImportCSV(fixture)
	if err != nil {
		t.Fatalf("import after upgrade: %v", err)
	}
	if res.Imported != 3 || res.TotalEntries != 4 {
		t.Fatalf("unexpected import after upgrade: %+v", res)
	}
}

func TestCLIImportOption(t *testing.T) {
	o := parseCLI([]string{"--import", "/home/ken/data", "--db", "/tmp/a.db", "--screenshot", "shots/now.png", "--view", "import", "--replace"})
	if o.importPath != "/home/ken/data" || o.dbPath != "/tmp/a.db" || o.screenshotPath != "shots/now.png" || o.view != "import" || !o.replace {
		t.Fatalf("unexpected parse: %+v", o)
	}
	o = parseCLI([]string{"--import=/data/SWLog_copy.csv", "--view=statistics"})
	if o.importPath != "/data/SWLog_copy.csv" || o.view != "statistics" || o.replace {
		t.Fatalf("unexpected parse: %+v", o)
	}
}

// The Signal column is the last column of the row, even when its header is
// named differently.
func TestImportReadsLastColumnAsSignal(t *testing.T) {
	dir := t.TempDir()
	content := `Counter,Station,Date,Frequency,Mode,Notes,StartTime,Comments,Report
1,1,"10/03/92 00:00:00",6.07000000e+03,"AM","","0402","","45444"
2,1,"10/04/92 00:00:00",7.20000000e+03,"AM","","0500","","00444"
`
	if err := os.WriteFile(filepath.Join(dir, "Logging.csv"), []byte(content), 0o644); err != nil {
		t.Fatalf("write logging: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Station.csv"), []byte("Country,Name,Counter\n1,Test Station,1\n"), 0o644); err != nil {
		t.Fatalf("write stations: %v", err)
	}
	svc, _ := newTestService(t)
	res, err := svc.ImportCSV(dir)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Imported != 2 || res.Failed != 0 || res.SignalCount != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	list, err := svc.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list[0].Signal != "45444" {
		t.Fatalf("first row should read signal 45444: %+v", list[0])
	}
	if list[1].Signal != "00444" {
		t.Fatalf("second row should read signal 00444: %+v", list[1])
	}
}

// Every column of the Logging.csv sample is imported into the normalised
// database columns, and no legacy csv_* columns are kept.
func TestImportStoresEveryLoggingCSVColumn(t *testing.T) {
	dir := t.TempDir()
	const header = "Counter,Station,Date,Frequency,Mode,Language,Clubs,DateSent,DateRcvd,Enclosures,VeriType,Receiver,Antenna,Location,Postage,VeriSigner,Notes,Followup,QSL,QSL Description,StartTime,QSLID,Comments,EndTime,Signal"
	const sampleRow = `5369,2475,"10/03/92 00:00:00",2.31000000e+03,"AM","English",,,,"                              ",,"Kenwood R5000  ","T2FD           ","               ","               ",,,,,,"0000",,"40s music, // 2325                                                                                                                                                                                                                                        ",,"25232"`
	if err := os.WriteFile(filepath.Join(dir, "Logging.csv"), []byte(header+"\n"+sampleRow+"\n"), 0o644); err != nil {
		t.Fatalf("write Logging.csv: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Station.csv"), []byte("Country,Name,Counter\n10,Test Broadcaster,2475\n"), 0o644); err != nil {
		t.Fatalf("write Station.csv: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Country.csv"), []byte("Counter,Name,Continent\n10,FINLAND,EU\n"), 0o644); err != nil {
		t.Fatalf("write Country.csv: %v", err)
	}
	svc, _ := newTestService(t)
	res, err := svc.ImportCSV(dir)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Total != 1 || res.Imported != 1 || res.Failed != 0 {
		t.Fatalf("unexpected import result: %+v", res)
	}
	if res.CSVColumns != 25 || len(res.CSVHeaders) != 25 {
		t.Fatalf("expected 25.csv columns read, got %+v", res)
	}
	if res.SignalCount != 1 {
		t.Fatalf("expected 1 signal value, got %+v", res)
	}
	entries, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil || len(entries) != 1 {
		t.Fatalf("list: %v, %d entries", err, len(entries))
	}
	e := entries[0]
	if e.Signal != "25232" {
		t.Fatalf("Signal 25232 should be stored as text: %+v", e)
	}
	if e.Station != "Test Broadcaster" || e.Country != "Finland" || e.Frequency != 2310 || e.Date != "1992-10-03" || e.TimeUTC != "00:00" {
		t.Fatalf("unexpected mapped values: %+v", e)
	}
	if e.StationID == 0 || e.Notes != "40s music, // 2325" || e.Receiver != "Kenwood R5000" || e.Antenna != "T2FD" {
		t.Fatalf("unexpected detail values: %+v", e)
	}
	rows, err := svc.db.Query(`PRAGMA table_info(loggings)`)
	if err != nil {
		t.Fatalf("table info: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan table info: %v", err)
		}
		if strings.HasPrefix(name, "csv_") {
			t.Fatalf("legacy column %s should not exist", name)
		}
	}
}

// A database made by the previous version keeps its data while the legacy
// csv_* columns are removed on upgrade.
func TestUpgradeDropsRawCSVColumns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = raw.Exec(`
CREATE TABLE loggings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	date TEXT NOT NULL, start_time TEXT NOT NULL, frequency REAL NOT NULL,
	station TEXT NOT NULL, mode TEXT NOT NULL DEFAULT 'AM', signal INTEGER NOT NULL DEFAULT 0,
	location TEXT NOT NULL DEFAULT '', country TEXT NOT NULL DEFAULT '',
	language TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	source_counter TEXT NOT NULL DEFAULT '', signal_raw TEXT NOT NULL DEFAULT '',
	sinpo TEXT NOT NULL DEFAULT '', end_time TEXT NOT NULL DEFAULT '',
	receiver TEXT NOT NULL DEFAULT '', antenna TEXT NOT NULL DEFAULT '',
	listening_location TEXT NOT NULL DEFAULT '', clubs TEXT NOT NULL DEFAULT '',
	date_sent TEXT NOT NULL DEFAULT '', date_rcvd TEXT NOT NULL DEFAULT '',
	enclosures TEXT NOT NULL DEFAULT '', veri_type TEXT NOT NULL DEFAULT '',
	postage TEXT NOT NULL DEFAULT '', veri_signer TEXT NOT NULL DEFAULT '',
	qsl TEXT NOT NULL DEFAULT '', qsl_description TEXT NOT NULL DEFAULT '',
	qsl_id TEXT NOT NULL DEFAULT '', followup TEXT NOT NULL DEFAULT '',
	csv_counter TEXT NOT NULL DEFAULT '', csv_station TEXT NOT NULL DEFAULT '',
	csv_signal TEXT NOT NULL DEFAULT ''
);
CREATE TABLE app_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO app_meta(key, value) VALUES('schema_version', '3');
INSERT INTO loggings(date, start_time, frequency, station, mode, signal, country, language, notes, created_at, updated_at,
	source_counter, signal_raw, sinpo, receiver, csv_counter, csv_station, csv_signal)
VALUES('1992-10-03', '00:00', 2310, 'Old Station', 'AM', 2, 'Testland', 'English', 'old notes', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z',
	'5369', '25232', '25232', 'Kenwood R5000', '5369', '2475', '25232');
`)
	if err != nil {
		raw.Close()
		t.Fatalf("create old db: %v", err)
	}
	raw.Close()
	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("open old db: %v", err)
	}
	defer svc.Close()
	rows, err := svc.db.Query(`PRAGMA table_info(loggings)`)
	if err != nil {
		t.Fatalf("table info: %v", err)
	}
	cols := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan: %v", err)
		}
		cols[name] = true
	}
	rows.Close()
	for name := range cols {
		if strings.HasPrefix(name, "csv_") {
			t.Fatalf("legacy column %s still exists", name)
		}
	}
	entries, err := svc.ListEntries(LogFilter{})
	if err != nil || len(entries) != 1 {
		t.Fatalf("list: %v, %d", err, len(entries))
	}
	e := entries[0]
	if e.Station != "Old Station" || e.Signal != "25232" || e.StationID == 0 {
		t.Fatalf("unexpected migrated entry: %+v", e)
	}
}

func TestStartURLForView(t *testing.T) {
	cases := map[string]string{
		"": "/", "logbook": "/", "addlogging": "/#addlogging", "Map": "/#map",
		"reports": "/#reports", "settings": "/#settings", "about": "/#about",
	}
	for input, want := range cases {
		if got := startURLForView(input); got != want {
			t.Errorf("startURLForView(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestImportRealDataWhenPresent(t *testing.T) {
	path := SuggestedImportPath()
	if path == "" {
		t.Skip("no SWLog data folder on this computer")
	}
	if !strings.HasSuffix(path, "SWLog_copy.csv") {
		t.Skip("not the SWLog_copy.csv data")
	}
	svc, _ := newTestService(t)
	res, err := svc.ImportCSV(path)
	if err != nil {
		t.Fatalf("import real data: %v", err)
	}
	if res.Total == 0 || res.Failed != 0 || res.Imported == 0 {
		t.Fatalf("unexpected result importing %s: %+v", path, res)
	}
	if res.TotalEntries != res.Imported {
		t.Fatalf("entry count %d != imported %d", res.TotalEntries, res.Imported)
	}
	if res.Stations == 0 || res.Countries == 0 {
		t.Fatalf("lookups were not read: %+v", res)
	}
	found, err := svc.ListEntries(LogFilter{Search: "ABC, Alice Springs", Sort: "oldest"})
	if err != nil {
		t.Fatalf("list real data: %v", err)
	}
	if len(found) == 0 {
		t.Fatal("expected to find an imported entry")
	}
	if found[0].Signal != "25232" {
		t.Fatalf("row 5369 should have signal 25232: %+v", found[0])
	}
	var signalRows int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM loggings WHERE signal <> ''`).Scan(&signalRows); err != nil {
		t.Fatalf("count signal rows: %v", err)
	}
	if signalRows == 0 {
		t.Fatal("no signal values were stored")
	}
}
