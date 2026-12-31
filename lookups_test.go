package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLookupListsCanBeManaged(t *testing.T) {
	svc, _ := newTestService(t)

	country, err := svc.SaveCountry(CountryRecord{
		Name: "Portugal", Continent: "Europe", Arabic: false, Tropical: true,
	})
	if err != nil {
		t.Fatalf("SaveCountry: %v", err)
	}
	if country.ID == 0 || country.Continent != "Europe" || !country.Tropical || country.Arabic {
		t.Fatalf("unexpected saved country: %+v", country)
	}

	station, err := svc.SaveStation(StationRecord{
		Name: "Radio Portugal", CountryID: country.ID, StationTime: true, StationReligious: true,
	})
	if err != nil {
		t.Fatalf("SaveStation: %v", err)
	}
	if station.ID == 0 || station.Country != "Portugal" || !station.StationTime || !station.StationReligious {
		t.Fatalf("unexpected saved station: %+v", station)
	}

	if _, err := svc.SaveChoice(ChoiceRecord{Field: "Language", Choice: "Portuguese"}); err != nil {
		t.Fatalf("SaveChoice: %v", err)
	}
	// Duplicate choices are accepted without creating a second row.
	if _, err := svc.SaveChoice(ChoiceRecord{Field: "Language", Choice: "Portuguese"}); err != nil {
		t.Fatalf("SaveChoice duplicate: %v", err)
	}

	lookups, err := svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups: %v", err)
	}
	if len(lookups.Continents) != 7 || len(lookups.Countries) != 267 || len(lookups.Stations) != 1 || len(lookups.Choices) != 1 {
		t.Fatalf("unexpected lookup counts: %+v", lookups)
	}
	if lookups.Stations[0].Country != "Portugal" || country.Continent != "Europe" {
		t.Fatalf("lookup links are missing: %+v", lookups)
	}

	// Editing a station keeps its id and changes its values.
	station.Name = "Radio Portugal International"
	station.StationTime = false
	updated, err := svc.SaveStation(station)
	if err != nil {
		t.Fatalf("update station: %v", err)
	}
	if updated.ID != station.ID || updated.Name != "Radio Portugal International" || updated.StationTime {
		t.Fatalf("unexpected updated station: %+v", updated)
	}

	// A station with a log entry cannot be deleted (the old program's rule).
	entry, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-27", TimeUTC: "10:30", Frequency: 6070,
		Station: "Radio Portugal International", Country: "Portugal", Mode: "AM",
		Signal: "Good", Language: "Portuguese",
	})
	if err != nil {
		t.Fatalf("SaveEntry: %v", err)
	}
	if entry.StationID != station.ID {
		t.Fatalf("entry linked to station %d, want %d", entry.StationID, station.ID)
	}
	if err := svc.DeleteStation(station.ID); err == nil || err.Error() != "Loggings exist, can not delete station!" {
		t.Fatalf("deleting a station that still has log entries should fail with the old message, got %v", err)
	}
	if err := svc.DeleteCountry(country.ID); err == nil {
		t.Fatal("deleting a country that still has stations should fail")
	}

	if err := svc.DeleteEntry(entry.ID); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	if err := svc.DeleteStation(station.ID); err != nil {
		t.Fatalf("DeleteStation after removing the entry: %v", err)
	}
	if err := svc.DeleteCountry(country.ID); err != nil {
		t.Fatalf("DeleteCountry after removing the station: %v", err)
	}
	if err := svc.DeleteChoice("Language", "Portuguese"); err != nil {
		t.Fatalf("DeleteChoice: %v", err)
	}
}

func TestListEntriesFiltersByCountry(t *testing.T) {
	svc, _ := newTestService(t)
	for _, e := range []LogEntry{
		{Date: "2026-12-27", TimeUTC: "10:00", Frequency: 6070, Station: "Northlight", Country: "Iceland", Mode: "AM"},
		{Date: "2026-12-27", TimeUTC: "11:00", Frequency: 9840, Station: "Tropic Signal", Country: "Brazil", Mode: "AM"},
	} {
		if _, err := svc.SaveEntry(e); err != nil {
			t.Fatalf("SaveEntry: %v", err)
		}
	}
	list, err := svc.ListEntries(LogFilter{Country: "Brazil", Sort: "newest"})
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(list) != 1 || list[0].Station != "Tropic Signal" {
		t.Fatalf("country filter returned %+v", list)
	}
}

func TestImportKeepsCountryAndStationFlags(t *testing.T) {
	svc, _ := newTestService(t)
	dir := t.TempDir()
	writeSWLogFixture(t, dir)
	if _, err := svc.ImportCSV(dir); err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	lookups, err := svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups: %v", err)
	}
	var brazil *CountryRecord
	for i := range lookups.Countries {
		if lookups.Countries[i].Name == "Brazil" {
			brazil = &lookups.Countries[i]
		}
	}
	if brazil == nil || !brazil.Arabic || brazil.Tropical {
		t.Fatalf("Brazil flags were not imported: %+v", brazil)
	}
}

func TestImportAccessDatabase(t *testing.T) {
	if _, err := exec.LookPath("mdb-export"); err != nil {
		t.Skip("mdb-export (mdbtools) is not installed")
	}
	mdb := "/home/ken/Documents/SWL/SWLog/SWLog.mdb"
	if _, err := os.Stat(mdb); err != nil {
		t.Skip("the SWLog.mdb sample database is not present")
	}
	svc, _ := newTestService(t)
	res, err := svc.ImportCSV(mdb)
	if err != nil {
		t.Fatalf("ImportCSV(%s): %v", mdb, err)
	}
	if res.Total != 2910 || res.Imported != 2910 || res.Failed != 0 {
		t.Fatalf("unexpected import result: %+v", res)
	}
	if res.SignalCount != 2907 || res.CSVColumnsStored != 25 {
		t.Fatalf("unexpected signal/column counts: %+v", res)
	}
	var raw, station string
	if err := svc.db.QueryRow(`SELECT le.signal, st.name FROM loggings le
		JOIN stations st ON st.id = le.station_id WHERE le.signal = '25232' AND st.name = 'ABC, Alice Springs' LIMIT 1`).Scan(&raw, &station); err != nil {
		t.Fatalf("read first imported row: %v", err)
	}
	if raw != "25232" || station != "ABC, Alice Springs" {
		t.Fatalf("row 5369 = %q / %q", station, raw)
	}
	// Re-importing is not deduplicated; every row is imported again.
	again, err := svc.ImportCSV(mdb)
	if err != nil {
		t.Fatalf("second ImportCSV: %v", err)
	}
	if again.Imported != 2910 || again.TotalEntries != 5820 {
		t.Fatalf("second import should add rows again: %+v", again)
	}
}

func TestSaveEntryKeepsOriginalDetails(t *testing.T) {
	svc, _ := newTestService(t)
	in := LogEntry{
		Date: "2026-12-27", TimeUTC: "22:15", Frequency: 15575,
		Station: "BBC, Nakhon Sawan", Country: "Thailand", Mode: "AM",
		Language: "English",
		Signal:   "Fair",
		EndTime:  "22:45", Receiver: "Ten-Tec RX-320", Antenna: "20 m T2FD",
		ListeningFrom: "Spruce View", DateSent: "1992-10-03",
		DateRcvd: "1992-11-15", Enclosures: "letter, schedule", VeriType: "Full",
		Postage: "1 IRC", VeriSigner: "John Smith",
		QSLDescription: "Arbat Square Card", QSLReqType: "eMail", QSLResponseType: "eMail QSL", Followup: "1993-01-01",
		Notes: "Clear signal.",
	}
	saved, err := svc.SaveEntry(in)
	if err != nil {
		t.Fatalf("SaveEntry: %v", err)
	}
	got, err := svc.GetEntry(saved.ID)
	if err != nil {
		t.Fatalf("GetEntry: %v", err)
	}
	if got.EndTime != "22:45" || got.Receiver != "Ten-Tec RX-320" ||
		got.Antenna != "20 m T2FD" || got.ListeningFrom != "Spruce View" ||
		got.DateSent != "1992-10-03" || got.DateRcvd != "1992-11-15" || got.Enclosures != "letter, schedule" ||
		got.VeriType != "Full" || got.Postage != "1 IRC" || got.VeriSigner != "John Smith" ||
		got.QSLDescription != "Arbat Square Card" || got.QSLReqType != "eMail" ||
		got.QSLResponseType != "eMail QSL" || got.Followup != "1993-01-01" {
		t.Fatalf("details were not saved: %+v", got)
	}
	got.Receiver = "Drake SPR-4"
	updated, err := svc.SaveEntry(got)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Receiver != "Drake SPR-4" {
		t.Fatalf("receiver was not updated: %+v", updated)
	}
	if updated.StationID != saved.StationID || updated.Country != "Thailand" {
		t.Fatalf("links changed unexpectedly: %+v", updated)
	}
}

func TestImportKeepsSameNamedStationsInDifferentCountries(t *testing.T) {
	svc, _ := newTestService(t)
	dir := t.TempDir()
	files := map[string]string{
		"Logging.csv": `Counter,Station,Date,Frequency,Mode,Language,StartTime,Signal
1,10,10/03/92 00:00:00,2310,AM,English,0000,33333
2,20,10/03/92 00:00:00,2325,AM,English,0100,44444
`,
		"Station.csv": `Country,Name,Counter,StationTime,StationReligious
10,"AWR",10,0,0
20,"AWR",20,0,0
`,
		"Country.csv": `Counter,Name,Continent,Arabic,Tropical
10,"Guatemala","NA",0,0
20,"Slovakia","EU",0,0
`,
		"Continent.csv": `Abbrev,Name
"NA","North America"
"EU","Europe"
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if _, err := svc.ImportCSV(dir); err != nil {
		t.Fatalf("ImportCSV: %v", err)
	}
	lookups, err := svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups: %v", err)
	}
	awr := 0
	for _, st := range lookups.Stations {
		if st.Name == "AWR" {
			awr++
		}
	}
	if awr != 2 {
		t.Fatalf("expected 2 AWR station records, got %d", awr)
	}
	entries, err := svc.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(entries) != 2 || entries[0].Country != "Guatemala" || entries[1].Country != "Slovakia" {
		t.Fatalf("entries linked to wrong countries: %+v", entries)
	}
}

func TestUtilityCountriesAndStations(t *testing.T) {
	svc, _ := newTestService(t)

	country, err := svc.SaveUtilityCountry(CountryRecord{Name: "Utility Testland", Continent: "International", MapCountry: "United States of America"})
	if err != nil {
		t.Fatalf("SaveUtilityCountry: %v", err)
	}
	if country.ID == 0 || !country.Utility || country.Name != "Utility Testland" || country.MapCountry != "United States of America" {
		t.Fatalf("unexpected utility country: %+v", country)
	}
	if _, err := svc.SaveUtilityCountry(CountryRecord{Name: "utility testland", MapCountry: "United States of America"}); err == nil {
		t.Fatal("duplicate utility country name should fail")
	}
	if _, err := svc.SaveUtilityCountry(CountryRecord{Name: "No Map Testland"}); err == nil {
		t.Fatal("utility country without map country should fail")
	}
	lookups, err := svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups: %v", err)
	}
	var found *CountryRecord
	for i := range lookups.Countries {
		if lookups.Countries[i].ID == country.ID {
			found = &lookups.Countries[i]
		}
	}
	if found == nil || !found.Utility {
		t.Fatalf("utility country missing from lookups: %+v", found)
	}

	station, err := svc.SaveStation(StationRecord{
		Name: "Utility Station Test", CountryID: country.ID, Utility: true, Pirate: true,
	})
	if err != nil {
		t.Fatalf("SaveStation: %v", err)
	}
	if !station.Utility || !station.Pirate || station.Country != "Utility Testland" {
		t.Fatalf("unexpected utility station: %+v", station)
	}
	lookups, err = svc.GetLookups()
	if err != nil {
		t.Fatalf("GetLookups after station: %v", err)
	}
	var gotStation *StationRecord
	for i := range lookups.Stations {
		if lookups.Stations[i].ID == station.ID {
			gotStation = &lookups.Stations[i]
		}
	}
	if gotStation == nil || !gotStation.Utility || !gotStation.Pirate {
		t.Fatalf("station flags not persisted: %+v", gotStation)
	}
	entry, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-27", TimeUTC: "12:00", Frequency: 6070,
		Station: station.Name, Country: country.Name, Mode: "AM",
	})
	if err != nil {
		t.Fatalf("SaveEntry utility: %v", err)
	}
	if entry.Country != country.Name || entry.MapCountry != "United States of America" {
		t.Fatalf("utility entry map country = %q / %q", entry.Country, entry.MapCountry)
	}
}
