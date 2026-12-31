package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestService(t *testing.T) (*LogService, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("NewLogService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc, path
}

func TestBandForFrequency(t *testing.T) {
	cases := map[float64]string{
		20:     "VLF",
		200:    "LF",
		1200:   "MF / MW",
		6070:   "49m",
		9840:   "31m",
		15330:  "19m",
		17850:  "16m",
		13740:  "22m",
		7220:   "41m",
		100000: "VHF",
		500000: "UHF",
		0:      "Unknown",
	}
	for khz, want := range cases {
		if got := BandForFrequency(khz); got != want {
			t.Errorf("BandForFrequency(%v) = %q, want %q", khz, got, want)
		}
	}
}

func TestCreateUpdateDeleteEntry(t *testing.T) {
	svc, path := newTestService(t)

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file was not created: %v", err)
	}

	created, err := svc.SaveEntry(LogEntry{
		Date:      "2026-12-26",
		TimeUTC:   "21:40",
		Frequency: 6070,
		Station:   "Northlight Shortwave",
		Mode:      "AM",
		Signal:    "Good",
		Country:   "Iceland",
		Language:  "English",
		Notes:     "Clear music hour.",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("created entry has no id")
	}
	if created.Band != "49m" {
		t.Fatalf("band = %q, want 49m", created.Band)
	}

	got, err := svc.GetEntry(created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Station != "Northlight Shortwave" || got.Signal != "Good" {
		t.Fatalf("unexpected entry: %+v", got)
	}

	created.Station = "Northlight Radio"
	created.Frequency = 9840
	created.Signal = "Excellent"
	updated, err := svc.SaveEntry(created)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Station != "Northlight Radio" || updated.Band != "31m" || updated.Signal != "Excellent" {
		t.Fatalf("unexpected updated entry: %+v", updated)
	}

	if err := svc.DeleteEntry(created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.GetEntry(created.ID); err == nil {
		t.Fatal("deleted entry still found")
	}
	if err := svc.DeleteEntry(created.ID); err == nil {
		t.Fatal("deleting a missing entry should fail")
	}
}

func TestValidation(t *testing.T) {
	svc, _ := newTestService(t)

	bad := []LogEntry{
		{Station: "", Frequency: 6000, Date: "2026-12-26", TimeUTC: "10:00"},
		{Station: "Test", Frequency: 0, Date: "2026-12-26", TimeUTC: "10:00"},
		{Station: "Test", Frequency: -5, Date: "2026-12-26", TimeUTC: "10:00"},
		{Station: "Test", Frequency: 6000, Date: "26/12/2026", TimeUTC: "10:00"},
		{Station: "Test", Frequency: 6000, Date: "2026-12-26", TimeUTC: "not-a-time"},
	}
	for i, e := range bad {
		if _, err := svc.SaveEntry(e); err == nil {
			t.Errorf("case %d: expected validation error for %+v", i, e)
		}
	}

	// Defaults: empty date/time/mode are filled in; signal is free text.
	saved, err := svc.SaveEntry(LogEntry{Station: "Test Station", Frequency: 6000, Signal: "Good"})
	if err != nil {
		t.Fatalf("save with defaults: %v", err)
	}
	if saved.Mode != "AM" || saved.Signal != "Good" || saved.Date == "" || saved.TimeUTC == "" {
		t.Fatalf("defaults not applied: %+v", saved)
	}
}

func TestFieldLimitsFollowTheOriginalAccessColumns(t *testing.T) {
	svc, _ := newTestService(t)

	base := LogEntry{Date: "2026-12-26", TimeUTC: "12:00", Frequency: 6070, Mode: "AM"}

	// Values exactly as long as the original columns are accepted...
	ok := base
	ok.Station = strings.Repeat("S", 40)        // Station.Name Text(40)
	ok.Language = strings.Repeat("L", 80)       // Logging.Language (language list can be up to 80 chars)
	ok.Receiver = strings.Repeat("R", 15)       // Logging.Receiver Text(15)
	ok.Antenna = strings.Repeat("A", 15)        // Logging.Antenna Text(15)
	ok.Signal = strings.Repeat("G", 60)         // Logging.Signal Text(60)
	ok.Postage = strings.Repeat("P", 15)        // Logging.Postage Text(15)
	ok.VeriSigner = strings.Repeat("V", 20)     // Logging.VeriSigner Text(20)
	ok.Enclosures = strings.Repeat("E", 60)     // Logging.Enclosures Text(60)
	ok.QSLDescription = strings.Repeat("D", 40) // Logging.[QSL Description] Text(40)
	ok.Notes = strings.Repeat("N", 511)         // Notes 255 + Comments 255
	if _, err := svc.SaveEntry(ok); err != nil {
		t.Fatalf("values that fit the original columns should be accepted: %v", err)
	}

	// ...and one character more is refused.
	tooLong := []func(e *LogEntry){
		func(e *LogEntry) { e.Station = strings.Repeat("S", 41) },
		func(e *LogEntry) { e.Language = strings.Repeat("L", 81) },
		func(e *LogEntry) { e.Receiver = strings.Repeat("R", 16) },
		func(e *LogEntry) { e.Antenna = strings.Repeat("A", 16) },
		func(e *LogEntry) { e.Signal = strings.Repeat("G", 61) },
		func(e *LogEntry) { e.Postage = strings.Repeat("P", 16) },
		func(e *LogEntry) { e.VeriSigner = strings.Repeat("V", 21) },
		func(e *LogEntry) { e.Enclosures = strings.Repeat("E", 61) },
		func(e *LogEntry) { e.QSLDescription = strings.Repeat("D", 41) },
		func(e *LogEntry) { e.Notes = strings.Repeat("N", 512) },
	}
	for i, change := range tooLong {
		e := base
		e.Station = "Limit Station"
		change(&e)
		if _, err := svc.SaveEntry(e); err == nil {
			t.Errorf("case %d: expected a length error", i)
		}
	}

	// The reference lists use the same original sizes.
	if _, err := svc.SaveCountry(CountryRecord{Name: strings.Repeat("C", 41)}); err == nil {
		t.Error("expected a country name length error")
	}
	if _, err := svc.SaveStation(StationRecord{Name: strings.Repeat("S", 41)}); err == nil {
		t.Error("expected a station name length error")
	}
	if _, err := svc.SaveChoice(ChoiceRecord{Field: "Language", Choice: strings.Repeat("X", 16)}); err == nil {
		t.Error("expected a choice length error")
	}
	if _, err := svc.SaveChoice(ChoiceRecord{Field: strings.Repeat("F", 11), Choice: "ok"}); err == nil {
		t.Error("expected a choice field length error")
	}
}

func TestSignalIsTextAndDrivesStatistics(t *testing.T) {
	svc, _ := newTestService(t)

	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-26", TimeUTC: "12:00", Frequency: 6070,
		Station: "Signal Station", Mode: "AM", Signal: "45444",
	})
	if err != nil {
		t.Fatalf("save signal text: %v", err)
	}
	if saved.Signal != "45444" {
		t.Fatalf("signal text was not stored: %+v", saved)
	}

	word, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-26", TimeUTC: "12:05", Frequency: 6070,
		Station: "Word Signal Station", Mode: "AM", Signal: "Excellent",
	})
	if err != nil {
		t.Fatalf("save signal word: %v", err)
	}
	if word.Signal != "Excellent" {
		t.Fatalf("signal word was not stored: %+v", word)
	}

	stats, err := svc.GetStats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.SignalCount != 2 {
		t.Fatalf("stats should count 2 signal values, got %d", stats.SignalCount)
	}
	if stats.AverageSignal != 4.5 {
		t.Fatalf("average signal = %v, want 4.5", stats.AverageSignal)
	}

	found, err := svc.ListEntries(LogFilter{Search: "45444", Sort: "newest"})
	if err != nil {
		t.Fatalf("search by signal: %v", err)
	}
	if len(found) != 1 || found[0].Station != "Signal Station" {
		t.Fatalf("search by signal returned %+v", found)
	}

	saved.Signal = ""
	cleared, err := svc.SaveEntry(saved)
	if err != nil {
		t.Fatalf("clear signal: %v", err)
	}
	if cleared.Signal != "" {
		t.Fatalf("clearing signal failed: %+v", cleared)
	}
}

func TestSaveEntryAcceptsCompactTime(t *testing.T) {
	svc, _ := newTestService(t)
	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-27", TimeUTC: "2140", EndTime: "2305", Frequency: 6070,
		Station: "Time Test Station", Mode: "AM",
	})
	if err != nil {
		t.Fatalf("save compact time: %v", err)
	}
	if saved.TimeUTC != "21:40" || saved.EndTime != "23:05" {
		t.Fatalf("stored times = %q / %q, want 21:40 / 23:05", saved.TimeUTC, saved.EndTime)
	}
	// Colon input and seconds are still accepted for compatibility.
	for _, tc := range []struct{ in, want string }{{"07:05", "07:05"}, {"0705", "07:05"}, {"07:05:30", "07:05"}} {
		got, err := normalizeClockTime(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("normalizeClockTime(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestNormalizeSignalText(t *testing.T) {
	cases := map[string]string{
		"":      "",
		"000":   "",
		"00000": "",
		"11111": "Very poor",
		"222":   "Poor",
		"33333": "Fair",
		"44444": "Good",
		"5":     "Excellent",
		"45444": "45444",
		"00444": "00444",
		"good":  "good",
		"Poor":  "Poor",
	}
	for in, want := range cases {
		if got := NormalizeSignalText(in); got != want {
			t.Errorf("NormalizeSignalText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFilterSearchSortAndStats(t *testing.T) {
	svc, _ := newTestService(t)

	entries := []LogEntry{
		{Date: "2026-12-26", TimeUTC: "21:40", Frequency: 6070, Station: "Northlight Shortwave", Mode: "AM", Signal: "Good", Country: "Iceland", Notes: "music hour"},
		{Date: "2026-12-25", TimeUTC: "19:15", Frequency: 11780, Station: "Tropic Signal Radio", Mode: "AM", Signal: "Fair", Country: "Brazil", Notes: "football commentary"},
		{Date: "2026-12-25", TimeUTC: "22:05", Frequency: 9840, Station: "Meridian World Service", Mode: "USB", Signal: "Excellent", Country: "Portugal", Notes: "evening magazine"},
		{Date: "2026-12-24", TimeUTC: "16:30", Frequency: 15330, Station: "Aurora International", Mode: "AM", Signal: "Poor", Country: "Japan", Notes: "winter wildlife"},
	}
	for _, e := range entries {
		if _, err := svc.SaveEntry(e); err != nil {
			t.Fatalf("seed entry: %v", err)
		}
	}

	newest, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list newest: %v", err)
	}
	if len(newest) != 4 || newest[0].Station != "Northlight Shortwave" || newest[2].Station != "Tropic Signal Radio" || newest[3].Station != "Aurora International" {
		t.Fatalf("unexpected newest order: %+v", newest)
	}

	oldest, err := svc.ListEntries(LogFilter{Sort: "oldest"})
	if err != nil {
		t.Fatalf("list oldest: %v", err)
	}
	if oldest[0].Station != "Aurora International" {
		t.Fatalf("unexpected oldest order: %+v", oldest)
	}

	byFreq, err := svc.ListEntries(LogFilter{Sort: "frequency_asc"})
	if err != nil {
		t.Fatalf("list by frequency: %v", err)
	}
	if byFreq[0].Frequency != 6070 || byFreq[3].Frequency != 15330 {
		t.Fatalf("unexpected frequency order: %+v", byFreq)
	}

	found, err := svc.ListEntries(LogFilter{Search: "football", Sort: "newest"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(found) != 1 || found[0].Station != "Tropic Signal Radio" {
		t.Fatalf("unexpected search result: %+v", found)
	}

	band, err := svc.ListEntries(LogFilter{Band: "31m", Sort: "newest"})
	if err != nil {
		t.Fatalf("band filter: %v", err)
	}
	if len(band) != 1 || band[0].Station != "Meridian World Service" {
		t.Fatalf("unexpected band filter result: %+v", band)
	}

	usb, err := svc.ListEntries(LogFilter{Mode: "usb", Sort: "newest"})
	if err != nil {
		t.Fatalf("mode filter: %v", err)
	}
	if len(usb) != 1 || usb[0].Mode != "USB" {
		t.Fatalf("unexpected mode filter result: %+v", usb)
	}

	// Wildcards in the search text are treated literally.
	wild, err := svc.ListEntries(LogFilter{Search: "%", Sort: "newest"})
	if err != nil {
		t.Fatalf("wildcard search: %v", err)
	}
	if len(wild) != 0 {
		t.Fatalf("wildcard should not match everything: %+v", wild)
	}

	stats, err := svc.GetStats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Total != 4 || stats.Stations != 4 || stats.Countries != 4 || stats.Bands != 4 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if stats.TopBand == "" {
		t.Fatal("expected a top band")
	}
	if len(stats.ModeCounts) != 2 {
		t.Fatalf("expected two modes, got %+v", stats.ModeCounts)
	}
	if stats.AverageSignal < 3.4 || stats.AverageSignal > 3.6 {
		t.Fatalf("average signal = %v, want 3.5", stats.AverageSignal)
	}
	if stats.SignalCount != 4 {
		t.Fatalf("signal count = %d, want 4", stats.SignalCount)
	}

	opts, err := svc.GetFilterOptions()
	if err != nil {
		t.Fatalf("filter options: %v", err)
	}
	if len(opts.Bands) != 4 || len(opts.Modes) != 2 || len(opts.Countries) != 4 {
		t.Fatalf("unexpected filter options: %+v", opts)
	}

	info, err := svc.GetAppInfo()
	if err != nil {
		t.Fatalf("app info: %v", err)
	}
	if info.EntryCount != 4 || info.Version == "" || info.Database == "" {
		t.Fatalf("unexpected app info: %+v", info)
	}
}

func TestSeedSampleDataOnlyWhenEmpty(t *testing.T) {
	svc, _ := newTestService(t)

	if err := svc.SeedSampleData(); err != nil {
		t.Fatalf("seed: %v", err)
	}
	first, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list after seed: %v", err)
	}
	if len(first) != 8 {
		t.Fatalf("expected 8 sample entries, got %d", len(first))
	}

	if err := svc.SeedSampleData(); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	second, err := svc.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list after second seed: %v", err)
	}
	if len(second) != 8 {
		t.Fatalf("second seed should not add entries, got %d", len(second))
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reopen.db")

	svc, err := NewLogService(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := svc.SaveEntry(LogEntry{Date: "2026-12-26", TimeUTC: "12:00", Frequency: 9840, Station: "Persisted Station", Mode: "AM"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	svc2, err := NewLogService(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer svc2.Close()
	list, err := svc2.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Station != "Persisted Station" {
		t.Fatalf("entry did not persist: %+v", list)
	}
}

func TestParseCLI(t *testing.T) {
	o := parseCLI([]string{"--screenshot", "shots/now.png", "--db", "/tmp/a.db"})
	if o.screenshotPath != "shots/now.png" || o.dbPath != "/tmp/a.db" {
		t.Fatalf("unexpected parse: %+v", o)
	}
	o = parseCLI([]string{"--screenshot=out.png", "--db=/tmp/b.db"})
	if o.screenshotPath != "out.png" || o.dbPath != "/tmp/b.db" {
		t.Fatalf("unexpected parse: %+v", o)
	}
	o = parseCLI([]string{})
	if o.screenshotPath != "" || o.dbPath != "" {
		t.Fatalf("unexpected parse: %+v", o)
	}
}

func TestQSLAttachmentsDraftSaveAndDelete(t *testing.T) {
	svc, _ := newTestService(t)
	if err := svc.ResetQSLAttachmentDraft(); err != nil {
		t.Fatalf("ResetQSLAttachmentDraft: %v", err)
	}
	addPending := func(name string, data []byte) {
		svc.attachMu.Lock()
		tempID := svc.nextAttachTempID
		svc.nextAttachTempID--
		svc.attachAdds = append(svc.attachAdds, pendingQSLAttachment{TempID: tempID, Name: name, Data: data})
		svc.attachMu.Unlock()
	}
	addPending("first.png", append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("one")...))
	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-30", TimeUTC: "12:00", Frequency: 6070,
		Station: "Attachment Test Station", Mode: "AM",
	})
	if err != nil {
		t.Fatalf("SaveEntry with attachment: %v", err)
	}
	list, err := svc.ListQSLAttachments(saved.ID)
	if err != nil || len(list) != 1 || list[0].Name != "first.png" || saved.HasQSLAttach == 0 {
		t.Fatalf("first attachment was not saved: list=%+v entry=%+v err=%v", list, saved, err)
	}

	addPending("second.txt", []byte("second attachment"))
	addPending("third.bin", []byte{0x01, 0x02, 0x03})
	saved, err = svc.SaveEntry(saved)
	if err != nil {
		t.Fatalf("SaveEntry with two more attachments: %v", err)
	}
	list, err = svc.ListQSLAttachments(saved.ID)
	if err != nil || len(list) != 3 {
		t.Fatalf("expected 3 attachments, got %+v err=%v", list, err)
	}

	list, err = svc.DeleteQSLAttach(saved.ID, list[0].ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("staged delete should leave 2 attachments: %+v err=%v", list, err)
	}
	saved, err = svc.SaveEntry(saved)
	if err != nil {
		t.Fatalf("SaveEntry after attachment delete: %v", err)
	}
	list, err = svc.ListQSLAttachments(saved.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 attachments after delete, got %+v err=%v", list, err)
	}
}

func TestQSLAAudioDraftSavePlaybackDelete(t *testing.T) {
	svc, _ := newTestService(t)
	if err := svc.ResetQSLAAudioDraft(); err != nil {
		t.Fatalf("ResetQSLAAudioDraft: %v", err)
	}
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 24)...)
	svc.audioMu.Lock()
	svc.audioPending = wav
	svc.audioPendingSet = true
	svc.audioName = "test.wav"
	svc.audioMu.Unlock()
	saved, err := svc.SaveEntry(LogEntry{
		Date: "2026-12-30", TimeUTC: "12:00", Frequency: 6070,
		Station: "Audio Test Station", Mode: "AM",
	})
	if err != nil {
		t.Fatalf("SaveEntry with audio: %v", err)
	}
	if saved.HasAudioAttach == 0 {
		t.Fatalf("audio attachment was not saved: %+v", saved)
	}
	playback, err := svc.GetQSLAAudioPlayback(saved.ID)
	if err != nil || playback.DataURL == "" || playback.DataURL[:15] != "data:audio/wav;" {
		t.Fatalf("unexpected audio playback: %+v err=%v", playback, err)
	}
	if _, err := svc.DeleteQSLAAudio(saved.ID); err != nil {
		t.Fatalf("DeleteQSLAAudio: %v", err)
	}
	deleted, err := svc.SaveEntry(saved)
	if err != nil {
		t.Fatalf("SaveEntry after audio delete: %v", err)
	}
	if deleted.HasAudioAttach != 0 {
		t.Fatalf("audio attachment was not deleted: %+v", deleted)
	}
}
