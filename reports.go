package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const reportDatesFile = "ReportDates.json"

var reportPlaceholderRE = regexp.MustCompile(`\{([^{}]+)\}`)

// reportFields lists the loggings columns a report format may reference.
var reportFields = map[string]bool{
	"id": true, "date": true, "start_time": true, "end_time": true, "frequency": true,
	"station": true, "country": true, "continent": true, "mode": true, "signal": true,
	"language": true, "notes": true,
	"receiver": true, "antenna": true, "listening_location": true,
	"date_sent": true, "date_rcvd": true, "enclosures": true,
	"veri_type": true, "postage": true, "veri_signer": true,
	"qsl_description": true, "followup": true,
	"qsl_sent": true, "qsl_rcvd": true,
	"qsl_attach": true, "qsl_audio_attach": true, "qsl_req_type": true,
	"extra1": true, "extra2": true, "extra3": true, "extra4": true,
	"report1": true, "report2": true, "report3": true, "report4": true,
	"report5": true, "report6": true, "qsl_response_type": true,
	"map_country": true,
	"credit":      true,
}

var reportFieldLabels = map[string]string{
	"date": "date", "dateheard": "date", "time": "start_time", "starttime": "start_time",
	"timeheard": "start_time", "endtime": "end_time", "frequency": "frequency",
	"freq": "frequency", "station": "station", "callsign": "station",
	"call_sign": "station", "country": "country", "continent": "continent",
	"mode": "mode", "signal": "signal", "signal_raw": "signal", "signalraw": "signal", "sinpo": "signal",
	"language": "language", "notes": "notes",
	"receiver": "receiver", "antenna": "antenna", "heardfrom": "listening_location",
	"listeningfrom": "listening_location", "location": "listening_location",
	"datesent":    "date_sent",
	"qslsentdate": "date_sent", "qsl_sent_date": "date_sent",
	"datercvd": "date_rcvd", "datereceived": "date_rcvd", "date_rcvd": "date_rcvd",
	"enclosures": "enclosures", "veritype": "veri_type", "postage": "postage",
	"verisigner": "veri_signer",
	"qslinfo":    "qsl_description", "qsl_info": "qsl_description", "qsldescription": "qsl_description",
	"qsldesc":    "qsl_description",
	"followup":   "followup",
	"qslsent":    "qsl_sent",
	"qslreqtype": "qsl_req_type", "requesttype": "qsl_req_type",
	"qslrcvd": "qsl_rcvd", "qslreceived": "qsl_rcvd",
	"qslattach": "qsl_attach", "qslattachment": "qsl_attach", "hasqslattach": "qsl_attach",
	"audioattach": "qsl_audio_attach", "audioattachment": "qsl_audio_attach",
	"hasaudioattach": "qsl_audio_attach", "qsl_audio_attach": "qsl_audio_attach",
	"qslresponsetype": "qsl_response_type", "responsetype": "qsl_response_type",
	"mapcountry": "map_country", "map_country": "map_country",
	"extra 1": "extra1", "extra 2": "extra2", "extra 3": "extra3", "extra 4": "extra4",
	"extra1": "extra1", "extra2": "extra2", "extra3": "extra3", "extra4": "extra4",
	"report 1": "report1", "report 2": "report2", "report 3": "report3",
	"report 4": "report4", "report 5": "report5", "report 6": "report6",
}

func canonicalReportField(name string, extraLabels map[string]string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	if reportFields[trimmed] {
		return trimmed, true
	}
	lower := strings.ToLower(trimmed)
	if reportFields[lower] {
		return lower, true
	}
	if column, ok := reportFieldLabels[lower]; ok {
		return column, true
	}
	if column, ok := reportFieldLabels[strings.ReplaceAll(lower, "_", "")]; ok {
		return column, true
	}
	if column, ok := extraLabels[lower]; ok {
		return column, true
	}
	return "", false
}

var reportDateTokens = []string{"YYYY", "MMMM", "DDDD", "MMM", "DDD", "YY", "MM", "DD", "M", "D"}

type dateFormatPart struct{ literal, token string }

func parseDateFormatPattern(pattern string) ([]dateFormatPart, bool) {
	if strings.TrimSpace(pattern) == "" {
		return nil, false
	}
	runes := []rune(pattern)
	var parts []dateFormatPart
	var literal strings.Builder
	tokenCount := 0
	flushLiteral := func() {
		if literal.Len() > 0 {
			parts = append(parts, dateFormatPart{literal: literal.String()})
			literal.Reset()
		}
	}
	for i := 0; i < len(runes); {
		if !unicode.IsLetter(runes[i]) {
			literal.WriteRune(runes[i])
			i++
			continue
		}
		j := i
		for j < len(runes) && unicode.IsLetter(runes[j]) {
			j++
		}
		word := strings.ToUpper(string(runes[i:j]))
		for k := 0; k < len(word); {
			matched := ""
			for _, token := range reportDateTokens {
				if strings.HasPrefix(word[k:], token) {
					matched = token
					break
				}
			}
			if matched == "" {
				return nil, false
			}
			flushLiteral()
			parts = append(parts, dateFormatPart{token: matched})
			tokenCount++
			k += len(matched)
		}
		i = j
	}
	flushLiteral()
	if tokenCount == 0 {
		return nil, false
	}
	return parts, true
}

func formatReportDate(value, pattern string) string {
	parts, ok := parseDateFormatPattern(pattern)
	if !ok {
		return value
	}
	t, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return value
	}
	var b strings.Builder
	for _, part := range parts {
		if part.token == "" {
			b.WriteString(part.literal)
			continue
		}
		switch part.token {
		case "YYYY":
			b.WriteString(fmt.Sprintf("%04d", t.Year()))
		case "YY":
			b.WriteString(fmt.Sprintf("%02d", t.Year()%100))
		case "MMMM":
			b.WriteString(strings.ToUpper(t.Month().String()))
		case "MMM":
			b.WriteString(strings.ToUpper(t.Month().String()[:3]))
		case "MM":
			b.WriteString(fmt.Sprintf("%02d", int(t.Month())))
		case "M":
			b.WriteString(strconv.Itoa(int(t.Month())))
		case "DDDD":
			b.WriteString(strings.ToUpper(t.Weekday().String()))
		case "DDD":
			b.WriteString(strings.ToUpper(t.Weekday().String()[:3]))
		case "DD":
			b.WriteString(fmt.Sprintf("%02d", t.Day()))
		case "D":
			b.WriteString(strconv.Itoa(t.Day()))
		}
	}
	return b.String()
}

type ReportRow struct {
	Columns []string `json:"columns"`
}

type Report struct {
	Organization string      `json:"organization"`
	Credit       string      `json:"credit"`
	FormatName   string      `json:"formatName"`
	Format       string      `json:"format"`
	Items        []ReportRow `json:"items"`
}

func reportOrganizationLabel(s Settings, n int) string {
	switch n {
	case 1:
		return s.Report1
	case 2:
		return s.Report2
	case 3:
		return s.Report3
	case 4:
		return s.Report4
	case 5:
		return s.Report5
	case 6:
		return s.Report6
	}
	return ""
}
func reportOrganizationCredit(s Settings, n int) string {
	switch n {
	case 1:
		return s.Credit1
	case 2:
		return s.Credit2
	case 3:
		return s.Credit3
	case 4:
		return s.Credit4
	case 5:
		return s.Credit5
	case 6:
		return s.Credit6
	}
	return ""
}
func reportOrganizationFormat(s Settings, n int) string {
	switch n {
	case 1:
		return s.Format1
	case 2:
		return s.Format2
	case 3:
		return s.Format3
	case 4:
		return s.Format4
	case 5:
		return s.Format5
	case 6:
		return s.Format6
	}
	return ""
}

func reportOrganizationTimeZone(s Settings, n int) string {
	switch n {
	case 1:
		return s.TimeZone1
	case 2:
		return s.TimeZone2
	case 3:
		return s.TimeZone3
	case 4:
		return s.TimeZone4
	case 5:
		return s.TimeZone5
	case 6:
		return s.TimeZone6
	}
	return ""
}

func reportLocation(s Settings, organization int) *time.Location {
	zone := strings.TrimSpace(reportOrganizationTimeZone(s, organization))
	if zone == "" {
		zone = strings.TrimSpace(s.TimeZone)
	}
	if zone == "" {
		zone = TimeZoneUTC
	}
	if loc, err := time.LoadLocation(zone); err == nil {
		return loc
	}
	return time.UTC
}

func convertReportEntryTimes(l LogEntry, loc *time.Location) LogEntry {
	date := strings.TrimSpace(l.Date)
	if date == "" {
		return l
	}
	clock := strings.TrimSpace(l.TimeUTC)
	compact := strings.ReplaceAll(clock, ":", "")
	if len(compact) == 4 {
		clock = compact[:2] + ":" + compact[2:]
	}
	var utc time.Time
	var err error
	if clock != "" {
		utc, err = time.ParseInLocation("2006-01-02 15:04", date+" "+clock, time.UTC)
	}
	if err != nil || clock == "" {
		utc, err = time.ParseInLocation("2006-01-02", date, time.UTC)
	}
	if err != nil {
		return l
	}
	local := utc.In(loc)
	l.Date = local.Format("2006-01-02")
	l.TimeUTC = local.Format("15:04")
	return l
}

func loggingReportFlag(l LogEntry, n int) int {
	switch n {
	case 1:
		return l.Report1
	case 2:
		return l.Report2
	case 3:
		return l.Report3
	case 4:
		return l.Report4
	case 5:
		return l.Report5
	case 6:
		return l.Report6
	}
	return 0
}

func extraFieldLabels(s Settings) map[string]string {
	labels := map[string]string{}
	pairs := [][2]string{{s.Extra1, "extra1"}, {s.Extra2, "extra2"}, {s.Extra3, "extra3"}, {s.Extra4, "extra4"}}
	for _, pair := range pairs {
		label := strings.ToLower(strings.TrimSpace(pair[0]))
		if label == "" {
			continue
		}
		if _, exists := labels[label]; !exists {
			labels[label] = pair[1]
		}
	}
	return labels
}

func loggingReportValue(l LogEntry, field, credit string, extraLabels map[string]string) (string, bool) {
	trimmed := strings.TrimSpace(field)
	if strings.EqualFold(trimmed, "credit") {
		return credit, true
	}
	canonical, ok := canonicalReportField(trimmed, extraLabels)
	if !ok {
		if _, isDate := parseDateFormatPattern(trimmed); isDate {
			return formatReportDate(l.Date, trimmed), true
		}
		return "", false
	}
	switch canonical {
	case "id":
		return strconv.FormatInt(l.ID, 10), true
	case "date":
		return l.Date, true
	case "start_time":
		return strings.ReplaceAll(l.TimeUTC, ":", ""), true
	case "end_time":
		return strings.ReplaceAll(l.EndTime, ":", ""), true
	case "frequency":
		return strconv.FormatFloat(l.Frequency, 'f', -1, 64), true
	case "station":
		return l.Station, true
	case "country":
		return l.Country, true
	case "continent":
		return l.Continent, true
	case "mode":
		return l.Mode, true
	case "signal":
		return l.Signal, true
	case "language":
		return l.Language, true
	case "notes":
		return l.Notes, true
	case "receiver":
		return l.Receiver, true
	case "antenna":
		return l.Antenna, true
	case "listening_location":
		return l.ListeningFrom, true
	case "date_sent":
		return l.DateSent, true
	case "date_rcvd":
		return l.DateRcvd, true
	case "enclosures":
		return l.Enclosures, true
	case "veri_type":
		return l.VeriType, true
	case "postage":
		return l.Postage, true
	case "veri_signer":
		return l.VeriSigner, true
	case "qsl_description":
		return l.QSLDescription, true
	case "qsl_req_type":
		return l.QSLReqType, true
	case "followup":
		return l.Followup, true
	case "qsl_sent":
		return strconv.Itoa(boolInt(l.QSLSent > 0)), true
	case "qsl_rcvd":
		return strconv.Itoa(boolInt(l.QSLRcvd > 0)), true
	case "qsl_attach":
		if l.HasQSLAttach > 0 {
			return "1", true
		}
		return "", true
	case "qsl_audio_attach":
		if l.HasAudioAttach > 0 {
			return "1", true
		}
		return "", true
	case "map_country":
		return l.MapCountry, true
	case "extra1":
		return l.Extra1, true
	case "extra2":
		return l.Extra2, true
	case "extra3":
		return l.Extra3, true
	case "extra4":
		return l.Extra4, true
	case "report1":
		return strconv.Itoa(l.Report1), true
	case "report2":
		return strconv.Itoa(l.Report2), true
	case "report3":
		return strconv.Itoa(l.Report3), true
	case "report4":
		return strconv.Itoa(l.Report4), true
	case "report5":
		return strconv.Itoa(l.Report5), true
	case "report6":
		return strconv.Itoa(l.Report6), true
	case "qsl_response_type":
		return l.QSLResponseType, true
	}
	return "", false
}

func reportPlaceholders(format string) []string {
	matches := reportPlaceholderRE.FindAllStringSubmatch(format, -1)
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		names = append(names, strings.TrimSpace(match[1]))
	}
	return names
}

func compareReportValues(a, b string) int {
	an, aErr := strconv.ParseFloat(strings.TrimSpace(a), 64)
	bn, bErr := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if aErr == nil && bErr == nil {
		switch {
		case an < bn:
			return -1
		case an > bn:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(a, b)
}

func normalizeFormatSeparators(format string) string {
	format = strings.ReplaceAll(format, `\c`, "|")
	format = strings.ReplaceAll(format, "\t", "|")
	return format
}

func splitReportColumns(format string) []string {
	parts := strings.Split(normalizeFormatSeparators(format), "|")
	for len(parts) > 1 && strings.TrimSpace(parts[len(parts)-1]) == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func expandReportFormat(template string, l LogEntry, credit string, extraLabels map[string]string) string {
	return reportPlaceholderRE.ReplaceAllStringFunc(template, func(token string) string {
		name := strings.TrimSpace(token[1 : len(token)-1])
		value, ok := loggingReportValue(l, name, credit, extraLabels)
		if !ok {
			return token
		}
		return value
	})
}

func validateReportPlaceholders(format string, labels map[string]string, allowCredit, allowID bool) error {
	for _, name := range reportPlaceholders(format) {
		trimmed := strings.TrimSpace(name)
		if strings.EqualFold(trimmed, "credit") {
			if allowCredit {
				continue
			}
			return fmt.Errorf("unknown field {%s} in the format", name)
		}
		canonical, ok := canonicalReportField(trimmed, labels)
		if ok {
			if canonical == "id" && !allowID {
				return fmt.Errorf("unknown field {%s} in the format", name)
			}
			continue
		}
		if _, ok := parseDateFormatPattern(trimmed); ok {
			continue
		}
		return fmt.Errorf("unknown field {%s} in the format", name)
	}
	return nil
}

func renderReportRows(format string, selected []LogEntry, credit string, labels map[string]string) []ReportRow {
	tabColumns := splitReportColumns(format)
	useTabColumns := len(tabColumns) > 1
	var firstField, restTemplate string
	if !useTabColumns {
		if loc := reportPlaceholderRE.FindStringSubmatchIndex(format); loc != nil {
			firstField = strings.TrimSpace(format[loc[2]:loc[3]])
			restTemplate = format[:loc[0]] + format[loc[1]:]
		} else {
			restTemplate = format
		}
	}
	items := make([]ReportRow, 0, len(selected))
	for _, l := range selected {
		var columns []string
		if useTabColumns {
			columns = make([]string, len(tabColumns))
			for i, segment := range tabColumns {
				columns[i] = strings.TrimSpace(expandReportFormat(segment, l, credit, labels))
			}
		} else if firstField != "" {
			first, _ := loggingReportValue(l, firstField, credit, labels)
			columns = []string{first, strings.TrimSpace(expandReportFormat(restTemplate, l, credit, labels))}
		} else {
			columns = []string{strings.TrimSpace(expandReportFormat(restTemplate, l, credit, labels))}
		}
		items = append(items, ReportRow{Columns: columns})
	}
	return items
}

func parseReportDate(name, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", value); err != nil {
		return "", fmt.Errorf("the %s date is not valid", name)
	}
	return value, nil
}

// GenerateReport renders the report for organization (1–6). Stored dates and
// times are UTC and are converted to the organization's time zone before date
// filtering, sorting and rendering.
func (a *LogService) GenerateReport(organization int, fromDate, toDate string) (*Report, error) {
	if organization < 1 || organization > 6 {
		return nil, fmt.Errorf("invalid organization %d", organization)
	}
	s := a.currentSettings()
	label := strings.TrimSpace(reportOrganizationLabel(s, organization))
	if label == "" {
		return nil, fmt.Errorf("organization %d has no label in Settings", organization)
	}
	credit := reportOrganizationCredit(s, organization)
	formatName := strings.TrimSpace(reportOrganizationFormat(s, organization))
	if formatName == "" {
		return nil, fmt.Errorf("no format is selected for %s", label)
	}
	var format string
	found := false
	for _, f := range s.Formats {
		if strings.TrimSpace(f.Name) == formatName {
			format = f.Format
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("format %q was not found in Settings", formatName)
	}
	if strings.TrimSpace(format) == "" {
		return nil, fmt.Errorf("format %q is empty", formatName)
	}
	extraLabels := extraFieldLabels(s)
	if err := validateReportPlaceholders(format, extraLabels, true, true); err != nil {
		return nil, err
	}
	placeholders := reportPlaceholders(format)
	from, err := parseReportDate("start", fromDate)
	if err != nil {
		return nil, err
	}
	to, err := parseReportDate("end", toDate)
	if err != nil {
		return nil, err
	}
	if from != "" && to != "" && from > to {
		return nil, fmt.Errorf("the start date is after the end date")
	}
	entries, err := a.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		return nil, err
	}
	loc := reportLocation(s, organization)
	selected := make([]LogEntry, 0, len(entries))
	for _, l := range entries {
		l = convertReportEntryTimes(l, loc)
		if loggingReportFlag(l, organization) == 0 {
			continue
		}
		if from != "" && l.Date < from {
			continue
		}
		if to != "" && l.Date > to {
			continue
		}
		selected = append(selected, l)
	}
	if len(placeholders) > 0 {
		first := placeholders[0]
		firstIsDatePattern := false
		if !strings.EqualFold(strings.TrimSpace(first), "credit") {
			if _, known := canonicalReportField(first, extraLabels); !known {
				if _, isDate := parseDateFormatPattern(first); isDate {
					firstIsDatePattern = true
				}
			}
		}
		sort.SliceStable(selected, func(i, j int) bool {
			var ai, aj string
			if firstIsDatePattern {
				ai = selected[i].Date
				aj = selected[j].Date
			} else {
				ai, _ = loggingReportValue(selected[i], first, credit, extraLabels)
				aj, _ = loggingReportValue(selected[j], first, credit, extraLabels)
			}
			if cmp := compareReportValues(ai, aj); cmp != 0 {
				return cmp < 0
			}
			if selected[i].Date != selected[j].Date {
				return selected[i].Date < selected[j].Date
			}
			if selected[i].TimeUTC != selected[j].TimeUTC {
				return selected[i].TimeUTC < selected[j].TimeUTC
			}
			return strings.Compare(selected[i].Station, selected[j].Station) < 0
		})
	}
	items := renderReportRows(format, selected, credit, extraLabels)
	return &Report{Organization: label, Credit: credit, FormatName: formatName, Format: format, Items: items}, nil
}

var reportDatesMu sync.Mutex

func reportDatesPath() (string, error) { return appDataPath(reportDatesFile) }

func readReportDates() (map[string]string, error) {
	path, err := reportDatesPath()
	if err != nil {
		return map[string]string{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return map[string]string{}, err
	}
	dates := map[string]string{}
	if err := json.Unmarshal(data, &dates); err != nil {
		return map[string]string{}, nil
	}
	return dates, nil
}

func writeReportDates(dates map[string]string) error {
	path, err := reportDatesPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(dates, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (a *LogService) GetLastReportDate(organization int) (string, error) {
	if organization < 1 || organization > 6 {
		return "", fmt.Errorf("invalid organization %d", organization)
	}
	reportDatesMu.Lock()
	defer reportDatesMu.Unlock()
	dates, err := readReportDates()
	if err != nil {
		return "", err
	}
	return dates[strconv.Itoa(organization)], nil
}

func (a *LogService) MarkReportRun(organization int, date string) error {
	if organization < 1 || organization > 6 {
		return fmt.Errorf("invalid organization %d", organization)
	}
	iso, err := parseReportDate("report", date)
	if err != nil || iso == "" {
		return fmt.Errorf("the report date is not valid")
	}
	reportDatesMu.Lock()
	defer reportDatesMu.Unlock()
	dates, err := readReportDates()
	if err != nil {
		return err
	}
	dates[strconv.Itoa(organization)] = iso
	return writeReportDates(dates)
}

func (a *LogService) PrintReports() error {
	app := application.Get()
	if app == nil {
		return fmt.Errorf("printing is not available")
	}
	w, exists := app.Window.GetByName("reports")
	if !exists {
		return fmt.Errorf("the Reports window is not open")
	}
	return w.Print()
}

func (a *LogService) ChooseReportFile() (string, error) {
	return chooseSaveFile("Save Report", "report.txt", a.currentSettings().ReportsLocation, true, []fileDialogFilter{
		{name: "Text files", patterns: []string{"*.txt"}},
		{name: "All files", patterns: []string{"*"}},
	}, "reports")
}

func (a *LogService) SaveReportFile(path, text string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("choose a file to save the report to")
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return fmt.Errorf("could not write the report file: %w", err)
	}
	return nil
}

// GenerateLogbookReport formats the selected entry IDs using the named
// Logbook format from Settings → Logbook, in the supplied order (UTC times).
func (a *LogService) GenerateLogbookReport(formatName string, rowIDs []int) (*Report, error) {
	s := a.currentSettings()
	formatName = strings.TrimSpace(formatName)
	if formatName == "" {
		return nil, fmt.Errorf("no Logbook format is selected")
	}
	var format string
	found := false
	for _, f := range s.LogbookFormats {
		if strings.TrimSpace(f.Name) == formatName {
			format = f.Format
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("Logbook format %q was not found in Settings", formatName)
	}
	if strings.TrimSpace(format) == "" {
		return nil, fmt.Errorf("Logbook format %q is empty", formatName)
	}
	labels := extraFieldLabels(s)
	reportLabels := []string{s.Report1, s.Report2, s.Report3, s.Report4, s.Report5, s.Report6}
	for i, label := range reportLabels {
		key := strings.ToLower(strings.TrimSpace(label))
		if key == "" {
			continue
		}
		if _, exists := labels[key]; !exists {
			labels[key] = fmt.Sprintf("report%d", i+1)
		}
	}
	if err := validateReportPlaceholders(format, labels, false, false); err != nil {
		return nil, err
	}
	all, err := a.ListEntries(LogFilter{Sort: "newest"})
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]LogEntry, len(all))
	for _, l := range all {
		byID[l.ID] = l
	}
	selected := make([]LogEntry, 0, len(rowIDs))
	for _, id := range rowIDs {
		if l, ok := byID[int64(id)]; ok {
			selected = append(selected, l)
		}
	}
	items := renderReportRows(format, selected, "", labels)
	return &Report{FormatName: formatName, Format: format, Items: items}, nil
}

func (a *LogService) PrintLogbook() error {
	app := application.Get()
	if app == nil {
		return fmt.Errorf("printing is not available")
	}
	w, exists := app.Window.GetByName("main")
	if !exists {
		return fmt.Errorf("the main window is not open")
	}
	return w.Print()
}
