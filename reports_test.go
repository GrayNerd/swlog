package main

import (
	"strings"
	"testing"
)

func setTestReportSettings(svc *LogService, mutate func(*Settings)) {
	s := defaultSettings()
	s.Formats = []ReportFormat{}
	mutate(&s)
	s = s.normalized()
	svc.settingsMu.Lock()
	svc.settings = s
	svc.settingsMu.Unlock()
}

func TestGenerateReportFieldsCreditAndFlags(t *testing.T) {
	svc, _ := newTestService(t)
	setTestReportSettings(svc, func(s *Settings) {
		s.Report1 = "Org One"
		s.Credit1 = "CREDIT-1"
		s.Format1 = "Fmt"
		s.Report2 = "Org Two"
		s.Credit2 = "CREDIT-2"
		s.Format2 = "Fmt"
		s.Formats = []ReportFormat{
			{Name: "Fmt", Format: "{frequency}|{station}|{credit}"},
		}
	})
	first, err := svc.SaveEntry(LogEntry{Date: "2026-01-02", TimeUTC: "10:00", Frequency: 6070, Station: "Alpha", Mode: "AM", Report1: 1})
	if err != nil {
		t.Fatalf("save first: %v", err)
	}
	second, err := svc.SaveEntry(LogEntry{Date: "2026-01-03", TimeUTC: "11:00", Frequency: 9840, Station: "Beta", Mode: "AM", Report2: 1})
	if err != nil {
		t.Fatalf("save second: %v", err)
	}
	r1, err := svc.GenerateReport(1, "", "")
	if err != nil {
		t.Fatalf("GenerateReport(1): %v", err)
	}
	if len(r1.Items) != 1 || strings.Join(r1.Items[0].Columns, "|") != "6070|Alpha|CREDIT-1" {
		t.Fatalf("unexpected org1 report: %+v", r1.Items)
	}
	r2, err := svc.GenerateReport(2, "", "")
	if err != nil {
		t.Fatalf("GenerateReport(2): %v", err)
	}
	if len(r2.Items) != 1 || strings.Join(r2.Items[0].Columns, "|") != "9840|Beta|CREDIT-2" {
		t.Fatalf("unexpected org2 report: %+v", r2.Items)
	}
	_ = first
	_ = second

	setTestReportSettings(svc, func(s *Settings) {
		s.Report1 = "Org One"
		s.Credit1 = "C"
		s.Format1 = "NoSep"
		s.Formats = []ReportFormat{{Name: "NoSep", Format: "{credit}: {station}"}}
	})
	noSep, err := svc.GenerateReport(1, "", "")
	if err != nil {
		t.Fatalf("GenerateReport no separator: %v", err)
	}
	if len(noSep.Items) != 1 || len(noSep.Items[0].Columns) != 2 ||
		noSep.Items[0].Columns[0] != "C" || noSep.Items[0].Columns[1] != ": Alpha" {
		t.Fatalf("unexpected no-separator columns: %+v", noSep.Items)
	}
}

func TestGenerateReportDatePatternsSortChronologically(t *testing.T) {
	svc, _ := newTestService(t)
	setTestReportSettings(svc, func(s *Settings) {
		s.Report1 = "Dates"
		s.Format1 = "DateFmt"
		s.Formats = []ReportFormat{{Name: "DateFmt", Format: "{DD/MM/YYYY}|{station}"}}
	})
	if _, err := svc.SaveEntry(LogEntry{Date: "2026-01-02", TimeUTC: "10:00", Frequency: 6070, Station: "Later", Mode: "AM", Report1: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveEntry(LogEntry{Date: "2025-12-31", TimeUTC: "10:00", Frequency: 6070, Station: "Earlier", Mode: "AM", Report1: 1}); err != nil {
		t.Fatal(err)
	}
	report, err := svc.GenerateReport(1, "", "")
	if err != nil {
		t.Fatalf("GenerateReport: %v", err)
	}
	if len(report.Items) != 2 {
		t.Fatalf("expected 2 rows: %+v", report.Items)
	}
	if report.Items[0].Columns[0] != "31/12/2025" || report.Items[1].Columns[0] != "02/01/2026" {
		t.Fatalf("date-pattern report not sorted chronologically: %+v", report.Items)
	}
}

func TestGenerateReportConvertsToOrganizationTimeZone(t *testing.T) {
	svc, _ := newTestService(t)
	setTestReportSettings(svc, func(s *Settings) {
		s.TimeZone = "UTC"
		s.Report1 = "East Coast"
		s.TimeZone1 = "America/New_York"
		s.Format1 = "TimeFmt"
		s.Formats = []ReportFormat{{Name: "TimeFmt", Format: "{Date}|{StartTime}|{station}"}}
	})
	if _, err := svc.SaveEntry(LogEntry{Date: "2026-01-01", TimeUTC: "02:30", Frequency: 6070, Station: "Midnight", Mode: "AM", Report1: 1}); err != nil {
		t.Fatal(err)
	}
	report, err := svc.GenerateReport(1, "2025-12-31", "2025-12-31")
	if err != nil {
		t.Fatalf("GenerateReport: %v", err)
	}
	if len(report.Items) != 1 || strings.Join(report.Items[0].Columns, "|") != "2025-12-31|2130|Midnight" {
		t.Fatalf("unexpected converted row: %+v", report.Items)
	}
	excluded, err := svc.GenerateReport(1, "2026-01-01", "2026-01-01")
	if err != nil {
		t.Fatalf("GenerateReport excluded: %v", err)
	}
	if len(excluded.Items) != 0 {
		t.Fatalf("UTC date filter should exclude converted local date: %+v", excluded.Items)
	}
}

func TestReportDateRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	svc, _ := newTestService(t)
	if err := svc.MarkReportRun(2, "2026-12-22"); err != nil {
		t.Fatalf("MarkReportRun: %v", err)
	}
	got, err := svc.GetLastReportDate(2)
	if err != nil || got != "2026-12-22" {
		t.Fatalf("GetLastReportDate = %q, %v", got, err)
	}
	if _, err := svc.GetLastReportDate(7); err == nil {
		t.Fatal("expected invalid organization error")
	}
	if err := svc.MarkReportRun(1, "not-a-date"); err == nil {
		t.Fatal("expected invalid date error")
	}
}
