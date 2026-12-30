# SWLog rebuild — mechanics sheet

This sheet records every constant, formula and rule the rebuilt SWLog app implements, where it came from in the original program (function address or data file), and how the rebuild expresses it.

## Target and evidence

- **Target:** `/home/ken/Documents/SWL/SWLog/swlog.exe` — PE32 x86 Windows GUI program, 292,352 bytes, SHA-256 `30f70bc2dae15ab0aae02e128f57bfa511fb947905069b8c2c61ed83c7f56359`, entry point `0x4019e4`, linked against `MSVBVM50.DLL` (Visual Basic 5). Internal names are stripped; Ghidra reports 421 functions, 497 strings, 91 imports and 5 sections. Evidence: `core_target_triage` `ev_59991bff542fd763b8198efc0bd5e8e5166578feac788c519936455be1a08c19`; `core_overview_show` `ev_cea4d99bae06fe17abd34ac055ba1e7dddceabb909922d7cc63a359e67f9cbe0`; `native_functions_list` `ev_45ebc25df27e3494023821402a3385961de22aca0bc1513659a0bcb43ed1ec0f`; `native_strings_browse` `ev_a94a24ce1c6fc9487fc50c732e0187dc7b2b2f4f68646c93f12791f934518699`.
- **Original data:** `SWLog.mdb` (Access/Jet), `ilguide.mdb` (empty ILGuide table according to the supplied `README-Linux.txt`), and the `SWLog_copy.csv` export folder (`Logging.csv`, `Station.csv`, `Country.csv`, `Continent.csv`, `Clubs.csv`, `Choices.csv`).
- **Rebuild:** `/home/ken/Documents/Craft Anything/swlog-3/app` (copied identically to `/home/ken/src/swlog`) — Wails 3 (Go) + Svelte 5 (TypeScript) + SQLite through `github.com/mattn/go-sqlite3`. The person asked for “a wails3 and svelte5 version using sqlite as the backend” and to leave out the ILGuide menu items, so the default Rust/egui stack was not used.
- **Method:** Deep mode. The original main program was opened with `core_target_open` (`/home/ken/Documents/SWL/SWLog/swlog.exe`, SHA-256 `30f70bc2dae15ab0aae02e128f57bfa511fb947905069b8c2c61ed83c7f56359`). `native_strings_find` was run for the names and messages (`Kenwood R5000`, `20 m T2FD`, `Truesdale`, `Loggings exist`, `Please select a station`, `SWLog.mdb`) and returned 0 matches each because the VB5 strings are UTF-16 in `.text`, not in the data sections the string tool searches (its `data_sections_only` limitation: absence there is not proof). The same strings were then found with `native_bytes_find` (UTF-16LE, in `.text`), their referencing functions with `native_xrefs_list`, and each function was read with `native_function_pseudocode` (awaiting every result); UTF-16 message text was read with `native_data_show` and cross-checked in `native_function_disassemble`. The Access tables were read with `mdb-tables`/`mdb-export`, and the CSV export with the Python `csv` module. No original file was changed.

## How the original program works

### Main window and menus

The original main window is a VB5 MDI form (`MDIForm1`) with a grey background and this menu (taken from the compiled menu/control names and captions in `swlog.exe`):

- **File → Exit** (`mnuFile`, `mnuExit`)
- **Add → Logging** (`mnuAddLogging`), **Country** (`mnuAddCountry`), **Station** (`mnuAddStation`)
- **Browse → by Country** (`mnuCountry`), **by Date** (`mnuDate`), **by Time** (`mnuTime`), **by Frequency** (`mnuFrequency`)
- **ILGuide → Browse** (`mnuILGuide`, `mnuBrowseILGuide`) — the person asked to ignore this menu item and everything behind it.
- **Setup → Update** (`mnuUpdate`), **Choices** (`mnuChoices`)

The forms present in the executable are `frmMain` (MDI), `frmLogging` (“Logging”), `frmCountry` (“Edit Country List”), `frmStation` (“Edit Station List”), `frmChoices` (“Setup Choices”), `frmUpdate` (“Update” import), `frmDate` (“Browse by Date”), `frmFrequency` (“Browse by Frequency”), `frmBrowseCountry` (“Country”), `frmILGuideBrowse` (“ILGuide Browser”) and an unused `Form1` carrying an MCI `MMControl` (`WaveAudio`, `C:\record.WAV`).

### Original database

`SWLog.mdb` has six tables (read with `mdb-tables`/`mdb-schema`):

- **Choices**: `Field` Text(10), `Choice` Text(15) — 45 rows for 7 fields (`VeriType`, `Mode`, `Language`, `Receiver`, `Antenna`, `Location`, `Postage`).
- **Clubs**: `Counter` Long, `Number` Byte, `Name` Text(10), `Order` Integer — 8 rows.
- **Continent**: `Abbrev` Text(2), `Name` Text(15) — 7 rows (`AF`, `AN`, `AS`, `EU`, `NA`, `OC`, `SA`).
- **Country**: `Counter` Long, `Name` Text(40), `Continent` Text(2), `Arabic` Boolean, `Tropical` Boolean — 174 rows.
- **Station**: `Country` Long, `Name` Text(40), `Counter` Long, `StationTime` Boolean, `StationReligious` Boolean — 539 rows.
- **Logging**: 25 columns — `Counter` Long, `Station` Long, `Date` DateTime, `Frequency` Single, `Mode` Text(10), `Language` Text(15), `Clubs` Text(8), `DateSent` DateTime, `DateRcvd` DateTime, `Enclosures` Text(60), `VeriType` Text(20), `Receiver` Text(15), `Antenna` Text(15), `Location` Text(15), `Postage` Text(15), `VeriSigner` Text(20), `Notes` Text(255), `Followup` DateTime, `QSL` Text(8), `QSL Description` Text(40), `StartTime` Text(4), `QSLID` Text(10), `Comments` Text(255), `EndTime` Text(4), `Signal` Text(60) — 2,910 rows (the CSV export and the MDB hold the same 2,910 rows; the file looks longer only because some Notes contain line breaks).

The Station table has 539 records but only 523 distinct names: 16 names appear twice (`AWR`, `Radio Prague`, `Swiss Radio Intl`, `Radio Television Malaysia`, `Radio Kiev`, `Radio Beijing`, `Voice of Greece`, `Radio Continental`, `Radio Yugoslavia`, `Voice of Vietnam`, `Radio Moscow, Khabarovsk`, `Radio Yerevan`, `Radio Japan`, `Radio Moscow, Kenga`, `Voice of America`, `China Radio International`), each record with its own `Counter`. `Logging.station` is normally one of those counters; exactly one logging has an empty `Station`: `Counter` 8403, 06 Jun 1999, 21450 kHz, English, Comments `editorial on riot by skinheads`.

`FUN_004358a0 @ 0x4358a0` is the database connection/layout routine: it opens the Jet provider with user `admin` and sets `DatabaseName` to `App.Path + "\\SWLog.mdb"` and `App.Path + "\\ILGuide.mdb"` (`ev_6670253f141dfbee3d1178eb26575f852af8db332c35b334c9a77ca118205885`). `FUN_004382f0 @ 0x4382f0` also walks the data controls and sets their `DatabaseName` to `App.Path + "\\SWLog.mdb"` / `App.Path + "\\ILGuide.mdb"`.

### Logging form (`frmLogging`)

The form has three pages selected by `tabs` (`ComctlLib.TabStrip`):

1. **Logging** — `Station` (`cmbStation`), `Country` (`cmbCountry`), `Date` (`calDate`), `Frequency` (`txtFrequency`, `GTMaskNum`), `Time` (`txtTime`, `GTMaskText` mask `0000`), `Mode` (`cmbMode`, `TrueDBList60`), `Language` (`cmbLanguage`), `Signal` (`txtSignal`), `Comments` (`txtComments`).
2. **QSL Info** — `QSL ID` (`txtQSLID`), `QSL Desc` (`txtQSLDesc`), `Veri-Type` (`cmbVeriType`), `Veri-Signer` (`txtVeriSigner`), `Date Sent` (`calDateSent`), `Date Rcvd` (`calDateRcvd`), `Follow-up` (`CalFollowUp`), `Postage` (`cmbPostage`), plus `Notes` (`txtNotes`).
3. **Technical** — `Receiver` (`cmbReceiver`), `Antenna` (`cmbAntenna`), `Location` (`cmbLocation`).

Default values for a new entry, set in `FUN_00434120 @ 0x434120` (`ev_476af5c2c219f2b41ccff35fdf7a0473f96e7a0078594a82df13850123a6b2c7`): **Receiver = `Kenwood R5000`, Antenna = `20 m T2FD`, Location = `Truesdale`**. The three UTF-16 literals sit at `0x40b374`, `0x40b1ac` and `0x40afc4` and are referenced from `0x4342aa`, `0x4342e8` and `0x434326` inside `FUN_00434120` (`native_bytes_find` `ev_715350576d9e85232e01b472ea59ef1b2515530e55f17dcbf5867606581ac388`, `ev_bac43b7e210b863a2c0f3aa782cc5e545f493473ebfa96be630abf767d27c6a1`, `ev_1a63b40c23eeb206a1aa9f0e9bfcb021fbab1892e9c1aeb4458ba77126c79d3c`; `native_xrefs_list` `ev_ec9dde1b5f330ffee3ae92acfa802dcce96390e8b28d316465d28b0a3e5a3ca9`, `ev_87729b52f6225100ce780c2168d5963cc4ed9071c65051a261de647dfc15c894`, `ev_db2384d699ddad96794de80b4ce2660d24bc95bcc6c42356d46eb5256ecc1737`). The new-entry branch also fills the Date field from `FUN_00438c10 @ 0x438c10` (`ev_df0e5f9327e1daaa91b2f34c8853b553f30c5c06880cbb919d22420eb507804f`) and the time field with `HHMM` from `FUN_00438a70 @ 0x438a70` (`ev_be2fb0838197a752eb50dbe5cd0139a97bbe5e55e50adc3ceb8bf005bc12a3a5`), both reading the system clock; it also clears three combo boxes with the empty string at `0x40afdc`. The rebuild applies the three defaults to new entries in `blankEntry()` (`app/frontend/src/lib/EntryEditor.svelte`) and in `SaveEntry` (`app/logservice.go` constants `defaultReceiver`, `defaultAntenna`, `defaultLocation`); editing an existing entry can still clear them. The same routine opens an existing row with `Select * from logging where counter = <counter>` and queries the station/country records with `Select c.counter as count, c.name as country, s.name as station, s.counter as scount from country c, station s where c.counter = s.country and s.counter = <counter>`. `FUN_00433790 @ 0x433790` (`ev_675accbea86c01c422fc82b030af0b19cecbce76190bb5b61531ba05b27339ad`) binds the `Counter`, `station`, `date`, `Location`, `Receiver` and `Antenna` fields when the form opens.

Choosing a country filters the station list with `Select * from Station where Country = <country> order by name` (`FUN_0043b600 @ 0x43b600`, `ev_3bf3377ccbf6c0b5e8c6ac88c83748edd64a9e123ac3f365a733df99999241f1`); an empty country clears the station list.

The original restricts the combo boxes to the reference lists. The `*_NotInList` handlers show these exact messages and return to the control:

- Station → `Please select a station from the list`
- Country → `Please select a country from the list.`; while typing a country → `Please type in a country or select a country from the list.`
- Mode → `Please select a Mode from the list`
- Language → `Please select a language from the list`
- Location → `Please select a location from the list.`
- Antenna → `Please select an antenna from the list.`
- Receiver → `Please select a receiver from the list.`
- Postage → `Please select post from the list or leave blank.`
- Choices grid → `Please select a Choice from the list`

The station check is a `NotInList` message only: it complains about a station typed in that is not in the list, but nothing in the program refuses to save a logging whose station box is empty (the empty `Station` row in the data above is the proof that such a row exists). Why that one row is empty cannot be told from the files: it may have been saved with an empty station, or its station record may have been removed another way. It is recorded as an unknown.

The full addresses and evidence ids are in the function index below.

### Reference-list windows

- **Edit Country List** (`frmCountry`): grid columns `Name`, `Continent`, `Arabic`, `Tropical`, `Counter`, bound to the `Country` table.
- **Edit Station List** (`frmStation`): grid columns `Country`, `Name`, `Counter`, `Time Station` (`StationTime`), `StationReligious`. Deleting a station first runs `Select count(*) as count from logging where station = <counter>`; when the count is above zero it shows title **`Error Deleting Station`** and message **`Loggings exist, can not delete station!`** and sets the cancel flag (`FUN_0043bfb0 @ 0x43bfb0`, `ev_071c467eed952a8b77d60399f445af251d80abbac979c1a3c3d6af89e5ab3392`; the message literal is at `0x40ccd0`, referenced from `0x43c338`). This rule is kept in the rebuild: `DeleteStation` in `app/lookups.go` counts entries by `log_entries.csv_station = swlog_stations.counter` (the station counter, not the country id in `log_entries.station_id`). The same counter join is used for the per-station entry count in `GetLookups`/`getStationRecord` and for the top-stations statistics in `GetStats` (`app/logservice.go`), because the original joins `logging.station = station.counter` (`FUN_004379d0 @ 0x4379d0`, `ev_85aba2a670c307151596ae63852ad33de01ed3a043f0c067f00790400d7023f6`).
- **Setup Choices** (`frmChoices`): grid columns `field`, `choice`; the choice combo for a field runs `Select field, choice from choices where field = '<field>' and choice <> '' order by choice` (`FUN_00442f00 @ 0x442f00`, `ev_313c7e8b8c138b089a7163309cddbd6c48ed092e8660b00318d992b143d242b0`). The list of fields is `distinct field from choices where field <> "" order by field` (literal at `0x410af2`); the rebuild builds `ChoiceFields` from the same rule (non-empty field, sorted, `app/lookups.go` `GetLookups`).
- **Update** (`frmUpdate`): text box for a file path, an **Import** button and an **Exit** button (the old import form).

### Limits and defaults found in the code

- **Field lengths.** Every text control is bounded by the Access column size, and the rebuild uses the same values: station name 40, country name 40, mode 10, language 15, clubs 8, enclosures 60, verification type 20, receiver 15, antenna 15, location/heard-from 15, postage 15, verified by 20, QSL 8, QSL description 40, QSL ID 10, start/end time 4, signal 60, notes and comments 255, choice field 10 and choice 15 (the `Choices` table), continent abbreviation 2 and name 15, club name 10. Notes and Comments are stored in 255-character columns.
- **Hidden length check.** `frmLogging` also carries the hidden `frmLogging` text control; `FUN_0043df90 @ 0x43df90` (`ev_8b1a451452f46fa24f448204555f0c7410c9cf633962939133715937732fd1ac`) compares its text with the empty string and, when it is longer, opens a message box. Nothing in the file sets that control, so the rebuild does not reproduce it.
- **Date and time helpers.** Both read the system clock through `FUN_0040b510 @ 0x40b510` (a kernel32 clock call): `FUN_00438c10 @ 0x438c10` (`ev_df0e5f9327e1daaa91b2f34c8853b553f30c5c06880cbb919d22420eb507804f`) builds the **date** as three zero-padded numbers joined by the `/` separator at `0x40c614`, and `FUN_00438a70 @ 0x438a70` (`ev_be2fb0838197a752eb50dbe5cd0139a97bbe5e55e50adc3ceb8bf005bc12a3a5`) builds the **`HHMM` time** as two zero-padded numbers concatenated with no separator (the zero-pad literal `00` is at `0x40c608`). The new-entry branch of `FUN_00434120 @ 0x434120` puts the first into the Date field and the second into the time field. That is why the stored `StartTime`/`EndTime` are `HHMM` text and why the rebuild converts them to `HH:MM`. (An earlier version of this sheet had the two functions swapped; re-reading both in Deep mode on 2026-12-27 corrected it.)
- **Database location.** `FUN_004358a0 @ 0x4358a0` uses `App.Path + "\\SWLog.mdb"`; the rebuild uses the per-user SQLite file `~/.config/swlog/swlog.db` instead, as the person asked for SQLite.

### Browsing

- **Browse by Date** (`frmDate`): a grid of distinct dates (`Select distinct date from logging order by date desc`) over a grid of entries. `FUN_004379d0 @ 0x4379d0` (`ev_85aba2a670c307151596ae63852ad33de01ed3a043f0c067f00790400d7023f6`) runs `Select s.name + ', ' + c.name as stat, l.* from country c , station s, logging l where l.date = #<date># and s.counter = l.station and c.counter = s.country`; the `stat` column shows `Station, Country`. The entry grid shows `Counter`, `stat`, `StartTime`, `EndTime`, `Frequency`, `Mode`, `Language`, `Signal`, with `&Edit` and OK buttons.
- **Browse by Frequency** (`frmFrequency`): distinct frequencies (`distinct frequency from Logging order by frequency`, literal at `0x40ecd2`; form name at `0x40ea10`) over entries; the entry grid shows `Counter`, `stat` (`Country,Station`), `Date`, `StartTime`, `EndTime`, `Mode`, `Signal`, `Language`, with `&Edit` and OK buttons. Its logging-list query is stored as `select s.name + ', ' + c.name as stat, l.* from country c, station s, logging l where frequency = 2310 and s.counter = l.station and c.counter = s.country` (`0x40eb31`). `2310` is the sample value saved in the executable; that the chosen frequency replaces it at run time is an inference, not something the code read here shows.
- **Browse by Country** (`frmBrowseCountry`): a tree. Level 1 lists the stations of a country with `select counter, name from station WHERE country = <country> order by name`; level 2 lists that station's log entries with `select counter, frequency, starttime, endtime, language, signal, comments, date, datesent, veritype from logging where station = <station> order by frequency, starttime` (`FUN_00442aa0 @ 0x442aa0`, `ev_2ad406fc57045cda7e1a3be0bb955bdfc1ab1654a843eb17679084f2cce62d13`).

### ILGuide (deliberately not rebuilt)

The ILGuide menus query `ilguide.mdb` (`Guide`, `Guide` columns `Frequency, Station, Country, BeginTime, EndTime, Days, Language, Target, Power, Program, Comments, Location, Location2`). The relevant code is `FUN_00438fa0 @ 0x438fa0` (`ev_5a896a23a41c9dbab9d4c312b05abdd8a587cbd90b06051c964f00847bd4cf4b`, query builder), `FUN_0043c800 @ 0x43c800` (`ev_c717b862bd74926153a0c1777fafb81846335f9ca95d74f59d4c2d385144f5ae`, imports a fixed-width text file into `Guide`), and `FUN_0043e1d0 @ 0x43e1d0` (`ev_32e6136f9f63feecc171e4c204bc09f6dcfa501e9e01610193f4d3b4af691b85`, the 18 KB `frmILGuideBrowse` handler). The person said “ignore the ilguide menu item stuff”, so the rebuild has no ILGuide page or menu item.

## Rebuild structure and behavior

### Database (SQLite)

The backend is SQLite in Go (`app/logservice.go`, `app/links.go`, `app/lookups.go`, `app/csvimport.go`). The default file is `~/.config/swlog/swlog.db` (from `os.UserConfigDir()/swlog/swlog.db`; `SWLOG_DB` overrides it). The DSN sets `_busy_timeout=5000`, `_journal_mode=WAL`, `_foreign_keys=on`, and the pool is limited to one connection. Schema version is 6.

- **`log_entries`** keeps one row per log entry. Its `station_id INTEGER REFERENCES swlog_countries(id) ON DELETE SET NULL` links to the **country record** (the person asked: “the station_id column in log_entries should link to the id column in swlog_countries”). It does **not** store station or country names. The station record is reached through the station counter kept in `csv_station` (`log_entries.csv_station = swlog_stations.counter`, exactly as the original joins `logging.station = station.counter` in `FUN_004379d0 @ 0x4379d0` and `FUN_00434120 @ 0x434120`). It keeps the 25 raw `csv_*` columns and the normalised fields (`date`, `time_utc`, `frequency_khz`, `mode`, `signal`, `location`, `language`, `notes`, `source_counter`, `signal_raw`, `sinpo`, `end_time`, `receiver`, `antenna`, `listening_from`, `clubs`, `date_sent`, `date_rcvd`, `enclosures`, `veri_type`, `postage`, `veri_signer`, `qsl`, `qsl_description`, `qsl_id`, `followup`, `created_at`, `updated_at`).
- **`swlog_stations`** (`id`, `counter`, `name`, `country_id`, `station_time`, `station_religious`) links to a country with `country_id INTEGER REFERENCES swlog_countries(id) ON DELETE SET NULL`; it stores no country name. Stations created by hand get a `L<n>` counter (countries `LC<n>`) so they cannot collide with an SWLog numeric counter. `findOrCreateStation` (`app/links.go`) matches by **counter**, never by name, so the 16 repeated station names stay 16 separate records.
- **Restoring station names (`repairStationLinks`, `app/links.go`):** an earlier build matched stations by name on import, so 16 duplicate-named station records were merged and 29 loggings lost their station name (16 counters × their entries + the one station-less row). Every time the database is opened, counters found in `log_entries.csv_station` without a station record get one back: the name and country are read from the last import source (`app_meta.last_import_source`, `Station.csv`/`Country.csv`), or the record is named `Unknown station` with the country the entry already links to when that source is gone. A fresh import of the supplied data creates 540 station records (539 original + one for the empty station) and no logging without a station name. The logbook shows `Unknown station` (muted) instead of an empty cell when an entry really has no station, and `Station <counter> (record missing)` when the entry keeps a counter but this logbook has no record for it (`app/frontend/src/lib/LogbookView.svelte`). For example, the 1991-03-19 11:55 logging (Counter 7383, 7295 kHz) points at station 2910 = Radio Television Malaysia (country 1512 Malaysia) in the original data; an older import dropped that station record, so the row showed no station until the database was opened by this build (524 station records before, 540 after; the repair reads them back from the last import source).
- **`swlog_countries`** (`id`, `counter`, `name`, `continent_id`, `arabic`, `tropical`) links to a continent with `continent_id INTEGER REFERENCES swlog_continents(id) ON DELETE SET NULL`; it stores no continent name.
- **Schema upgrades (`app/logservice.go` `migrate`, `normalizeLinks`, `relinkStationIDToCountries`):** schema 4 and older (names stored as text) are rebuilt into the linked tables; schema 5 (1.6.0, where `log_entries.station_id` referenced `swlog_stations(id)`) is relinked so `station_id` references `swlog_countries(id)` and `csv_station` carries the station counter; the schema version is set to 6.
- **`swlog_continents`** (`id`, `abbrev`, `name`), **`swlog_clubs`** (`counter`, `number`, `name`, `sort_order`), **`swlog_choices`** (`field`, `choice`), and **`app_meta`** (`key`, `value`).
- **Signal naming:** the original `Logging.Signal` text column (60 characters, holding a SINPO code such as `25232` or a remark such as `good`, `weak/static`) is stored in **`signal_raw`**. The rebuild additionally derives `sinpo` (the 3–5 digit code when the value is one) and the numeric `signal` (S-meter 0–5) used for the bars, sort and statistics. The person's note “signal can be replaced with signal_raw” is therefore implemented: nothing named `signal` holds the raw original text; it is in `signal_raw`, and the entry editor has a `Signal as recorded (signal_raw)` field.

### Data conversion rules

- **Dates:** `ParseSWLogDate` accepts `mm/dd/yy HH:MM:SS` (the format in `Logging.Date`, e.g. `10/03/92 00:00:00` → `1992-10-03`), single-digit month/day, `mm/dd/yyyy`, `yyyy-mm-dd`, `yyyy/mm/dd` and `dd-mm-yyyy`. Optional dates (`DateSent`, `DateRcvd`, `Followup`) use the same parser and keep the original text when it is not a date. Entries with an unreadable main date are skipped and counted.
- **Times:** `ParseSWLogTime` turns the 4-digit `HHMM` text of the old program (`0402`) into `HH:MM` (`04:02`), also accepting `HH:MM` and `HH:MM:SS`. Invalid values fall back to `00:00` with a warning; empty `EndTime` stays empty.
- **Frequency:** stored in kHz as a real number, rounded to 3 decimals (1 Hz) with `roundFrequency`. `Logging.Frequency` must be above 0 and below 100,000,000 kHz.
- **Notes:** `Notes` and `Comments` are joined with a newline when both exist.
- **SINPO/signal:** the last (or `Signal`) column is stored verbatim in `signal_raw`. A value of 3–5 digits, each 0–5, is also stored in `sinpo`; its first digit becomes `signal` (0–5). Free text is mapped onto 0–5 by `SignalForText`: `excellent`/`strong`/`very strong`/`very good` → 5, `good` → 4, `fair` → 3, `weak`/`weak but clear` → 2, `very weak`/`poor`/`very poor` → 1; `S/n` values map to 5 for S-meter ≥8, 4 for ≥6, 3 for ≥4, 2 for ≥2, otherwise 1; anything else is 0. The original text is never lost.
- **Lookups:** each log row's station counter is resolved to `swlog_stations`; the station's country counter to `swlog_countries`; the country's continent code to `swlog_continents`. Flags carried from `Country.csv` (`Arabic`, `Tropical`) and `Station.csv` (`StationTime`, `StationReligious`) are stored too.
- **Duplicates:** rows whose SWLog `Counter` is already stored in `source_counter` are skipped; importing the same folder or database twice is safe. “Redo the import” (`--replace` on the command line or the checkbox in the import window) deletes previously imported rows (`source_counter <> ''`) and imports them again, keeping hand-typed entries.
- **Access database import:** choosing a folder containing `SWLog.mdb`, or the `.mdb`/`.accdb` file itself, runs mdbtools' `mdb-export` for the six tables into a temporary CSV folder and imports through the same pipeline. If `mdb-export` is missing, the app reports that reading an Access database needs the `mdb-export` program (mdbtools). CSV folders and `Logging.csv` files work without mdbtools.
- **Reference-list rules:** station and country counters are chosen as `max(numeric counter) + 1` when left empty; counters must be unique; a station needs a name and may link to a country; a country needs a name and may link to a continent; choices need a field and a choice. `DeleteStation` refuses while `log_entries` still point at the station (exact old message `Loggings exist, can not delete station!`); `DeleteCountry` refuses while stations point at it.

### Interface

- **Logbook** page: summary cards (entries, stations, countries, bands), search over the 18 fields listed below, filters by band, mode and country, sort by newest, oldest, frequency low/high, station A–Z or signal, and a table showing station/country/location, frequency, band, date and UTC time, mode, signal bars and SINPO/`signal_raw`. Clicking a row edits it; delete asks for a second click.
- **Entry editor**: station, frequency, mode, date, time, SINPO code, signal strength, `signal_raw`, location, country, language, notes, plus editable **QSL info** (QSL sent, QSL ID, QSL description, report sent, reply received, follow-up, verification type, verified by, enclosures) and **Technical** (receiver, antenna, heard from, clubs code, postage, end time) sections. Lists from `Choices` appear as suggestions. All 25 original `Logging.csv` values are also shown read-only under “Every Logging.csv column”.
- **Statistics** page: totals, distinct stations and countries, average signal over entries with signal > 0, SINPO count, signals by band, modes used, five most heard stations and recent catches.
- **Reference lists** page: the rebuild of “Edit Country List”, “Edit Station List” and “Setup Choices”, with add/edit/delete for countries (name, counter, continent, Arabic, Tropical), stations (name, counter, country, time station, religious station) and choices (field, choice), plus search and delete guards.
- **Import window**: path box, folder chooser, “Redo the import” toggle, summary of rows read/added/replaced/skipped/SINPO codes/columns stored and warnings.
- **About & Data** page: app details, database path, import path, linked-record explanation, stack badges.
- **ILGuide** is intentionally absent.

### Screenshot mode

`--screenshot <file.png>` (also `--screenshot=<file.png>`) starts the app, opens the window without taking focus, waits until the page has shown (up to 10 s), waits 2.2 s (about 120 frames at 60 fps), saves a PNG of the window and exits. With no `--db` it uses a temporary database, populated from the suggested SWLog data folder (or sample entries if that fails) so the picture shows real content. Window width/height are 1280×820 (minimum 980×640) with background `rgb(17, 22, 31)`. On Linux it clears the window's focus/input hint (`XWMHints InputHint = False`) before showing, and captures with ImageMagick `import -window <xid>` (falling back to a root capture cropped to the window), with up to 5 attempts 500 ms apart. On Windows it uses a PowerShell `CopyFromScreen` capture of the window rectangle; on macOS `screencapture -x -R`. The PNG is checked to be non-empty and decodable before exiting.

### Other command-line options

- `--import <folder|Logging.csv|SWLog.mdb>` imports data and exits without opening a window.
- `--replace` with `--import` redoes an import.
- `--db <path>` chooses a database file.
- `--view <logbook|statistics|lists|about|import|new|edit>` opens a particular page or dialog.

## Function address index

| Address | Function | Role in the original | Evidence |
| --- | --- | --- | --- |
| `0x4326f0` | `FUN_004326f0` | Antenna combo validation: `Please select an antenna from the list.` | `ev_d6cdfda08a2559d3c79f857fbc89451ae838d98700ae1046e629474799b97eb9` |
| `0x432830` | `FUN_00432830` | Country typing/selection: message `Please type in a country or select a country from the list.`, station lookup `Select Counter, Name from Station where Country = ... order by name` | `ev_dce9b080c277b64beb23fcf8127d6d5813d3a09556d9df3628b261c154fdd1a7` |
| `0x432b30` | `FUN_00432b30` | Country combo validation: `Please select a country from the list.` | `ev_d206bc3c64e1f66eb1ed58cc9501b0790fd1d54e0b30438a4deff06e152df348` |
| `0x432c70` | `FUN_00432c70` | Language combo validation: `Please select a language from the list` | `ev_b214c6175a6c6ad5172746e746bd21be5ce95b264a45846d6fea2a27fa82e540` |
| `0x432db0` | `FUN_00432db0` | Location combo validation: `Please select a location from the list.` | `ev_458e9c2d78c091e125de9f1bc7ff26f506c76c01b810c4e97150aa68ac41dc1e` |
| `0x432ef0` | `FUN_00432ef0` | Mode combo validation: `Please select a Mode from the list` | `ev_05dd16b4a3e2ca442749d0191be9536e1bac35814e3be12605e9e360393f4f42` |
| `0x4330b0` | `FUN_004330b0` | Postage combo validation: `Please select post from the list or leave blank.` | `ev_e5f7991fff6fabb6696d8c9036bc3fd609425aff96e521be7d34cdce3c319453` |
| `0x433270` | `FUN_00433270` | Receiver combo validation: `Please select a receiver from the list.` | `ev_b220be18644b7f3047201766de7726ea66ff9f511ca77970d8f9b575115868ff` |
| `0x4333b0` | `FUN_004333b0` | Station combo validation: `Please select a station from the list` | `ev_1678c92accab9fbfd68a154678cd096aa9e136de999557b41918134ae753d132` |
| `0x4334f0` | `FUN_004334f0` | Second postage validation handler | `ev_9d7981088b94849c641b4c1763e4b27f06507ce051bfd02bdc4bd4daa0782243` |
| `0x433790` | `FUN_00433790` | Logging form binding of `Counter`, `station`, `date`, `Location`, `Receiver`, `Antenna` | `ev_675accbea86c01c422fc82b030af0b19cecbce76190bb5b61531ba05b27339ad` |
| `0x434120` | `FUN_00434120` | Logging form setup: existing row query `Select * from logging where counter = ...`; defaults `Kenwood R5000`, `20 m T2FD`, `Truesdale`; station/country record lookup | `ev_476af5c2c219f2b41ccff35fdf7a0473f96e7a0078594a82df13850123a6b2c7` |
| `0x435340` | `sub_435340` | Database setup helper: also sets `DatabaseName` to `App.Path + \\SWLog.mdb` / `App.Path + \\ILGuide.mdb` | `ev_32eb19781b569f2615f13fcd1a413143dcd10365d5ab2951b07bc1cfb1dfc062` |
| `0x4358a0` | `FUN_004358a0` | Form layout and database connection: `admin`, `App.Path + \\SWLog.mdb`, `App.Path + \\ILGuide.mdb` | `ev_6670253f141dfbee3d1178eb26575f852af8db332c35b334c9a77ca118205885` |
| `0x4379d0` | `FUN_004379d0` | Browse by Date query and `Station, Country` display column | `ev_85aba2a670c307151596ae63852ad33de01ed3a043f0c067f00790400d7023f6` |
| `0x4382f0` | `FUN_004382f0` | Sets data controls' `DatabaseName` and centres the form | `ev_87c739d9557b532cc81a561b93b99bf577a8e41b904a22dc05c1cef85f33faa8` |
| `0x438c10` | `FUN_00438c10` | Builds the date from the system clock: three zero-padded parts joined by `/` (`0x40c614`) | `ev_df0e5f9327e1daaa91b2f34c8853b553f30c5c06880cbb919d22420eb507804f` |
| `0x438a70` | `FUN_00438a70` | Builds the `HHMM` time from the system clock: two zero-padded parts concatenated (zero-pad `00` at `0x40c608`) | `ev_be2fb0838197a752eb50dbe5cd0139a97bbe5e55e50adc3ceb8bf005bc12a3a5` |
| `0x438fa0` | `FUN_00438fa0` | ILGuide query builder (excluded) | `ev_5a896a23a41c9dbab9d4c312b05abdd8a587cbd90b06051c964f00847bd4cf4b` |
| `0x43b600` | `FUN_0043b600` | Country change: `ClearFields` or `Select * from Station where Country = ... order by name` | `ev_3bf3377ccbf6c0b5e8c6ac88c83748edd64a9e123ac3f365a733df99999241f1` |
| `0x43b8b0` | `FUN_0043b8b0` | Country list validation: `Please select a country from the list` | `ev_4e869cf6429a89048e4b867051c8222fd76922c4486ad19e02ac3fea7c46578a` |
| `0x43ba80` | `FUN_0043ba80` | Unconditional country warning handler | `ev_abfaf2827f5efd2f0f9fb6389d79a8141bff4db9770e9110eed2e9dd3cde5d8c` |
| `0x43bfb0` | `FUN_0043bfb0` | Station deletion guard: counts loggings and shows `Error Deleting Station` / `Loggings exist, can not delete station!` | `ev_071c467eed952a8b77d60399f445af251d80abbac979c1a3c3d6af89e5ab3392` |
| `0x43c420` | `FUN_0043c420` | Country grid: follows a country's link to its station records | `ev_1d1937c6de54f88c01d9f7a6b3b566b497020e7e9806235c59e2c9c85d654efe` |
| `0x43c800` | `FUN_0043c800` | ILGuide text-file import into `Guide` (excluded) | `ev_c717b862bd74926153a0c1777fafb81846335f9ca95d74f59d4c2d385144f5ae` |
| `0x43d8e0` | `FUN_0043d8e0` | Update/import form helper | `ev_f2efe53770964069327c17e0185ceb98f3731cdc8ae98d06bb9552ac65e8a82a` |
| `0x43dbd0` | `FUN_0043dbd0` | Update/import form helper | `ev_734fc9f920251d32b08502545597aa72a3d794e05fca23c71f07177ded16310c` |
| `0x43df90` | `FUN_0043df90` | Hidden text control length check: when its text is longer than empty, opens a message box | `ev_8b1a451452f46fa24f448204555f0c7410c9cf633962939133715937732fd1ac` |
| `0x43e1d0` | `FUN_0043e1d0` | `frmILGuideBrowse` event handler (excluded) | `ev_32e6136f9f63feecc171e4c204bc09f6dcfa501e9e01610193f4d3b4af691b85` |
| `0x442aa0` | `FUN_00442aa0` | Browse-by-Country tree: station query and logging query, plus country list query | `ev_2ad406fc57045cda7e1a3be0bb955bdfc1ab1654a843eb17679084f2cce62d13` |
| `0x442f00` | `FUN_00442f00` | Choices lookup query for a field | `ev_313c7e8b8c138b089a7163309cddbd6c48ed092e8660b00318d992b143d242b0` |
| `0x4431b0` | `FUN_004431b0` | Choices entry validation: `Please select a choice from the list` | `ev_cf93f343394db8692ec669d406e6b1473aec867dbe05e1170f360337b3475f74` |
| `0x443380` | `FUN_00443380` | Choices grid validation: `Please select a Choice from the list` | `ev_f3681b08adf936f35cc9c8772f1dcf7a58d122ac0cdeb4ab2a1c34a413319bf5` |
| `0x443690` | `FUN_00443690` | Choices form helper | `ev_a105c96a4e235577b7a570577281f01188bed9c3f37f1448650d6ba07e553e33` |
| `0x443a30` | `FUN_00443a30` | MCI `WaveAudio` recording to `C:\record.WAV` in leftover `Form1` | string scan of `swlog.exe` |

## Complete value sheet (matches `app/mechanics.json`)

| Name | Group | Value | Unit | Source |
| --- | --- | --- | --- | --- |
| original program | original | SWLog 0.00.0021 (VB5, PE32 x86, MSVBVM50.DLL) |  | core_target_triage ev_59991bff542fd763b8198efc0bd5e8e5166578feac788c519936455be1a08c19; core_overview_show ev_cea4d99bae06fe17abd34ac055ba1e7dddceabb909922d7cc63a359e67f9cbe0 |
| original database engine | original | Microsoft Access (Jet) |  | FUN_004358a0 @ 0x4358a0; SWLog.mdb schema |
| original database file | original | SWLog.mdb |  | FUN_004358a0 @ 0x4358a0 (DatabaseName = App.Path + \SWLog.mdb) |
| original database user | original | admin |  | FUN_004358a0 @ 0x4358a0 |
| original database tables | original | Choices, Clubs, Continent, Country, Logging, Station |  | mdb-tables SWLog.mdb |
| original logging columns | original | 25 | columns | SWLog.mdb Logging table schema |
| original signal column | original | Signal TEXT (60) stored in SQLite as signal_raw |  | SWLog.mdb Logging.Signal; person's note: signal can be replaced with signal_raw |
| original default receiver | original | Kenwood R5000 |  | FUN_00434120 @ 0x434120; app/logservice.go defaultReceiver; app/frontend/src/lib/EntryEditor.svelte blankEntry |
| original default antenna | original | 20 m T2FD |  | FUN_00434120 @ 0x434120; app/logservice.go defaultAntenna; app/frontend/src/lib/EntryEditor.svelte blankEntry |
| original default location | original | Truesdale |  | FUN_00434120 @ 0x434120; app/logservice.go defaultLocation; app/frontend/src/lib/EntryEditor.svelte blankEntry |
| original station delete guard query | original | Select count(*) as count from logging where station = <Station.Counter>; count > 0 blocks the delete |  | FUN_0043bfb0 @ 0x43bfb0; app/lookups.go DeleteStation |
| original station delete title | original | Error Deleting Station |  | FUN_0043bfb0 @ 0x43bfb0 |
| original station delete message | original | Loggings exist, can not delete station! |  | FUN_0043bfb0 @ 0x43bfb0 |
| original date format | import | mm/dd/yy HH:MM:SS |  | Logging.csv Date values; SWLog.mdb Logging.Date DateTime; ParseSWLogDate |
| original time format | import | HHMM |  | SWLog.mdb Logging.StartTime Text (4); FUN_00438a70 @ 0x438a70 (two zero-padded parts, no separator) |
| original frequency unit | import | kHz |  | SWLog.mdb Logging.Frequency Single; Logging.csv values 1420-25950 |
| original logging rows | data | 2910 | rows | mdb-export SWLog.mdb Logging; Logging.csv |
| original choices rows | data | 45 | rows | Choices.csv / SWLog.mdb Choices |
| original choice fields | data | 7 | fields | Choices.csv: VeriType, Mode, Language, Receiver, Antenna, Location, Postage |
| original countries | data | 174 | rows | Country.csv / SWLog.mdb Country |
| original stations | data | 539 | rows | Station.csv / SWLog.mdb Station |
| original distinct station names | data | 523 | names | Station.csv / SWLog.mdb Station (16 names repeated) |
| original loggings without a station | data | 1 | rows | SWLog.mdb Logging: Counter 8403, Station empty; Logging.csv |
| original continents | data | 7 | rows | Continent.csv / SWLog.mdb Continent |
| original clubs | data | 8 | rows | Clubs.csv / SWLog.mdb Clubs |
| original validation station | validation | Please select a station from the list |  | FUN_004333b0 @ 0x4333b0 |
| original validation country | validation | Please select a country from the list. |  | FUN_00432b30 @ 0x432b30 |
| original validation country typing | validation | Please type in a country or select a country from the list. |  | FUN_00432830 @ 0x432830 |
| original validation mode | validation | Please select a Mode from the list |  | FUN_00432ef0 @ 0x432ef0 |
| original validation language | validation | Please select a language from the list |  | FUN_00432c70 @ 0x432c70 |
| original validation location | validation | Please select a location from the list. |  | FUN_00432db0 @ 0x432db0 |
| original validation antenna | validation | Please select an antenna from the list. |  | FUN_004326f0 @ 0x4326f0 |
| original validation receiver | validation | Please select a receiver from the list. |  | FUN_00433270 @ 0x433270 |
| original validation postage | validation | Please select post from the list or leave blank. |  | FUN_004330b0 @ 0x4330b0; FUN_004334f0 @ 0x4334f0 |
| original validation choice | validation | Please select a Choice from the list |  | FUN_00443380 @ 0x443380 |
| original country to station query | original | Select * from Station where Country = <country> order by name |  | FUN_0043b600 @ 0x43b600 |
| original country list query | original | Select counter, name from country order by name |  | FUN_00442aa0 @ 0x442aa0 |
| original browse by date query | original | Select s.name + ', ' + c.name as stat, l.* from country c , station s, logging l where l.date = #<date># and s.counter = l.station and c.counter = s.country |  | FUN_004379d0 @ 0x4379d0 |
| original browse by country station query | original | select counter, name from station WHERE country = <country> order by name |  | FUN_00442aa0 @ 0x442aa0 |
| original browse by country logging query | original | select counter, frequency, starttime, endtime, language, signal, comments, date, datesent, veritype from logging where station = <station> order by frequency, starttime |  | FUN_00442aa0 @ 0x442aa0 |
| original choices query | original | Select field, choice from choices where field = '<field>' and choice <> '' order by choice |  | FUN_00442f00 @ 0x442f00 |
| original menu items | original | File > Exit; Add > Logging, Country, Station; Browse > by Country, Date, Time, Frequency; ILGuide > Browse (ignored); Setup > Update, Choices |  | ASCII form/menu strings; person asked to ignore ILGuide |
| stack | rebuild | Wails 3 (Go) + Svelte 5 (TypeScript) + SQLite (go-sqlite3) |  | app/go.mod; app/frontend/package.json |
| app name | ui | SWLog |  | app/main.go application.Options.Name |
| app version | ui | 1.7.0 |  | app/logservice.go appVersion; app/frontend/src/App.svelte |
| window width | ui | 1280 | px | app/main.go WebviewWindowOptions.Width |
| window height | ui | 820 | px | app/main.go WebviewWindowOptions.Height |
| window minimum width | ui | 980 | px | app/main.go WebviewWindowOptions.MinWidth |
| window minimum height | ui | 640 | px | app/main.go WebviewWindowOptions.MinHeight |
| window background | ui | rgb(17, 22, 31) |  | app/main.go application.NewRGB(17, 22, 31) |
| default database path | data | ~/.config/swlog/swlog.db |  | app/logservice.go DefaultDatabasePath (os.UserConfigDir + swlog/swlog.db on Linux) |
| database environment override | data | SWLOG_DB |  | app/logservice.go DefaultDatabasePath |
| sqlite schema version | data | 6 |  | app/logservice.go migrate |
| sqlite busy timeout | data | 5000 | ms | app/logservice.go NewLogService (_busy_timeout=5000) |
| sqlite journal mode | data | WAL |  | app/logservice.go NewLogService (_journal_mode=WAL) |
| sqlite foreign keys | data | true |  | app/logservice.go NewLogService (_foreign_keys=on) |
| sqlite max open connections | data | 1 |  | app/logservice.go NewLogService |
| sqlite log entries table | data | log_entries |  | app/logservice.go logEntriesDDL |
| sqlite linked tables | data | swlog_continents, swlog_countries, swlog_stations |  | app/logservice.go lookupTablesDDL |
| sqlite reference tables | data | swlog_clubs, swlog_choices |  | app/logservice.go lookupTablesDDL |
| csv columns stored | import | 25 | columns | app/csvimport.go csvColumnDefs |
| import default path | import | /home/ken/Documents/SWL/SWLog/SWLog_copy.csv |  | app/csvimport.go defaultImportPath |
| import environment override | import | SWLOG_IMPORT_PATH |  | app/csvimport.go SuggestedImportPath |
| import max warnings | import | 20 | warnings | app/csvimport.go maxImportWarnings |
| import csv files | import | Logging.csv, Station.csv, Country.csv, Continent.csv, Clubs.csv, Choices.csv |  | app/csvimport.go import*Name constants |
| import access tables | import | Logging, Station, Country, Continent, Clubs, Choices |  | app/csvimport.go mdbTables; exportAccessDatabase |
| import access tool | import | mdb-export (mdbtools) |  | app/csvimport.go exportAccessDatabase |
| max station name length | logbook | 40 | characters | SWLog.mdb Station.Name Text(40); app/logservice.go maxStationNameLength; app/lookups.go SaveStation |
| max mode length | logbook | 10 | characters | SWLog.mdb Logging.Mode Text(10); app/logservice.go maxModeLength |
| max notes length | logbook | 511 | characters | SWLog.mdb Logging.Notes Text(255) + Comments Text(255); app/logservice.go maxNotesLength |
| max signal_raw length | logbook | 60 | characters | SWLog.mdb Logging.Signal Text(60); app/logservice.go maxSignalRawLength |
| max language length | logbook | 15 | characters | SWLog.mdb Logging.Language Text(15); app/logservice.go maxLanguageLength |
| max receiver length | logbook | 15 | characters | SWLog.mdb Logging.Receiver Text(15); app/logservice.go maxReceiverLength |
| max antenna length | logbook | 15 | characters | SWLog.mdb Logging.Antenna Text(15); app/logservice.go maxAntennaLength |
| max location length | logbook | 15 | characters | SWLog.mdb Logging.Location Text(15); app/logservice.go maxLocationLength |
| max postage length | logbook | 15 | characters | SWLog.mdb Logging.Postage Text(15); app/logservice.go maxPostageLength |
| max veri signer length | logbook | 20 | characters | SWLog.mdb Logging.VeriSigner Text(20); app/logservice.go maxVeriSignerLength |
| max enclosures length | logbook | 60 | characters | SWLog.mdb Logging.Enclosures Text(60); app/logservice.go maxEnclosuresLength |
| max QSL length | logbook | 8 | characters | SWLog.mdb Logging.QSL Text(8); app/logservice.go maxQSLLength |
| max QSL description length | logbook | 40 | characters | SWLog.mdb Logging.[QSL Description] Text(40); app/logservice.go maxQSLDescLength |
| max QSL ID length | logbook | 10 | characters | SWLog.mdb Logging.QSLID Text(10); app/logservice.go maxQSLIDLength |
| max country name length | reference-lists | 40 | characters | SWLog.mdb Country.Name Text(40); app/logservice.go maxCountryNameLength; app/lookups.go SaveCountry |
| max choice field length | reference-lists | 10 | characters | SWLog.mdb Choices.Field Text(10); app/lookups.go SaveChoice |
| max choice length | reference-lists | 15 | characters | SWLog.mdb Choices.Choice Text(15); app/lookups.go SaveChoice |
| min frequency | logbook | 0 | kHz (exclusive) | app/logservice.go validateEntry; app/csvimport.go importCSV |
| max frequency | logbook | 100000000 | kHz (exclusive) | app/logservice.go validateEntry; app/csvimport.go importCSV |
| frequency decimal places | logbook | 3 | decimal places (1 Hz) | app/logservice.go roundFrequency |
| signal min | signal | 0 | S units | app/logservice.go validateEntry; app/csvimport.go clampSignal |
| signal max | signal | 5 | S units | app/logservice.go validateEntry; app/csvimport.go clampSignal |
| default mode | logbook | AM |  | app/logservice.go validateEntry; app/csvimport.go importCSV |
| default time | logbook | 00:00 |  | app/logservice.go validateEntry |
| default date | logbook | today |  | app/logservice.go validateEntry time.Now().Format(2006-01-02) |
| SINPO min digits | signal | 3 | digits | app/csvimport.go ParseSINPO; app/frontend/src/lib/format.ts isValidSinpo |
| SINPO max digits | signal | 5 | digits | app/csvimport.go ParseSINPO; app/frontend/src/lib/format.ts isValidSinpo |
| SINPO max digit | signal | 5 |  | app/csvimport.go ParseSINPO |
| signal text map: excellent/strong | signal | 5 | S units | app/csvimport.go SignalForText |
| signal text map: good | signal | 4 | S units | app/csvimport.go SignalForText |
| signal text map: fair | signal | 3 | S units | app/csvimport.go SignalForText |
| signal text map: weak | signal | 2 | S units | app/csvimport.go SignalForText |
| signal text map: poor | signal | 1 | S units | app/csvimport.go SignalForText |
| signal S/9 | signal | 5 | S units | app/csvimport.go SignalForText (S-meter >= 8) |
| signal S/5 | signal | 3 | S units | app/csvimport.go SignalForText (S-meter >= 4) |
| signal S-meter mapping | signal | S-meter >=8 -> 5; >=6 -> 4; >=4 -> 3; >=2 -> 2; else 1 |  | app/csvimport.go SignalForText |
| signal text unknown | signal | 0 | S units | app/csvimport.go SignalForText |
| band Unknown | bands | frequency <= 0 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band VLF | bands | 0 < frequency < 30 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band LF | bands | 30 <= frequency < 300 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band MF / MW | bands | 300 <= frequency < 3000 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 160m | bands | 1750 <= frequency <= 2000 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 80m | bands | 3500 <= frequency <= 4000 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 60m | bands | 4750 <= frequency <= 5060 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 49m | bands | 5900 <= frequency <= 6200 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 41m | bands | 7200 <= frequency <= 7450 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 31m | bands | 9400 <= frequency <= 9900 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 25m | bands | 11600 <= frequency <= 12100 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 22m | bands | 13570 <= frequency <= 13870 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 19m | bands | 15100 <= frequency <= 15800 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 16m | bands | 17480 <= frequency <= 17900 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 15m | bands | 18900 <= frequency <= 19020 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 13m | bands | 21450 <= frequency <= 21850 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band 11m | bands | 25670 <= frequency <= 26100 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band HF | bands | 3000 <= frequency < 30000 kHz outside named bands |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band VHF | bands | 30000 <= frequency < 300000 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| band UHF | bands | frequency >= 300000 kHz |  | app/logservice.go BandForFrequency; app/frontend/src/lib/format.ts bandForFrequency |
| search fields count | logbook | 18 | fields | app/logservice.go ListEntries (station, location, country, continent, language, notes, mode, frequency, date, receiver, antenna, listening_from, qsl_description, qsl_id, veri_signer, signal_raw, sinpo, source_counter) |
| top stations limit | stats | 5 | stations | app/logservice.go GetStats |
| average signal filter | stats | signal > 0 |  | app/logservice.go GetStats |
| logbook sort options | logbook | newest, oldest, frequency_asc, frequency_desc, station, signal |  | app/logservice.go sortEntries; app/frontend/src/lib/LogbookView.svelte |
| rebuild validation station | validation | please enter a station name |  | app/logservice.go validateEntry; app/frontend/src/lib/EntryEditor.svelte |
| rebuild validation date | validation | please enter the date as YYYY-MM-DD |  | app/logservice.go validateEntry |
| rebuild validation time | validation | please enter the time (UTC) as HH:MM |  | app/logservice.go validateEntry |
| rebuild validation frequency | validation | please enter a frequency greater than 0 kHz |  | app/logservice.go validateEntry |
| rebuild validation frequency too large | validation | frequency is too large; enter it in kHz |  | app/logservice.go validateEntry |
| rebuild validation SINPO | validation | please enter the SINPO code as digits from 0 to 5 (for example 45444) or leave it empty |  | app/logservice.go validateEntry |
| rebuild validation signal_raw | validation | the signal as recorded can be at most 60 characters |  | app/logservice.go validateEntry |
| rebuild validation country | validation | please enter a country name |  | app/lookups.go SaveCountry |
| rebuild validation choice | validation | please enter the field name (for example Mode or Language); please enter a choice; Please enter both the field name and the choice. |  | app/lookups.go SaveChoice; app/frontend/src/lib/ListsView.svelte |
| screenshot option | screenshot | --screenshot <file.png> |  | app/main.go parseCLI; app/screenshot.go |
| screenshot show delay | screenshot | 250 | ms | app/screenshot.go startScreenshotRoutine |
| screenshot load timeout | screenshot | 10000 | ms | app/screenshot.go startScreenshotRoutine |
| screenshot draw wait | screenshot | 2200 | ms | app/screenshot.go startScreenshotRoutine (about 120 frames at 60 fps) |
| screenshot frames | screenshot | 120 | frames | app/screenshot.go comment and 2200 ms wait |
| screenshot capture attempts | screenshot | 5 | attempts | app/screenshot.go startScreenshotRoutine |
| screenshot retry delay | screenshot | 500 | ms | app/screenshot.go startScreenshotRoutine |
| browse by frequency query | original | distinct frequency from Logging order by frequency |  | string literal at 0x40ecd2; frmFrequency at 0x40ea10 |
| browse by frequency logging template | original | select s.name + ', ' + c.name as stat, l.* from country c, station s, logging l where frequency = 2310 and s.counter = l.station and c.counter = s.country |  | string literal at 0x40eb31 (2310 is the stored sample value) |
| choices field list query | original | distinct field from choices where field <> "" order by field |  | string literal at 0x410af2; app/lookups.go GetLookups |
| form names in the original | original | frmMain, frmLogging, frmFrequency, frmDate, frmILGuideBrowse, frmCountry, frmStation, frmUpdate, frmBrowseCountry, frmChoices (no frmTime) |  | ASCII object-name strings in swlog.exe |
| frequency sort tie-break | logbook | TimeUTC ascending |  | app/logservice.go sortEntries; original order by frequency, starttime (FUN_00442aa0 @ 0x442aa0) |

## Deep verification pass (2026-12-27)

`swlog.exe` (SHA-256 `30f70bc2dae15ab0aae02e128f57bfa511fb947905069b8c2c61ed83c7f56359`) was re-opened with `core_target_open` and the functions behind the rebuild were re-read with `native_function_pseudocode` in Deep mode. `native_strings_find` returned 0 matches for `Kenwood`, `Please select` and `SWLog.mdb` (its `data_sections_only` limit); the UTF-16LE literals in `.text` were located with `native_bytes_find` and their users with `native_xrefs_list`. No original file was changed.

| Function | Address | What the re-read code says |
| --- | --- | --- |
| `FUN_00434120` | `0x434120` | New entry: Receiver `Kenwood R5000` (`0x40b374`, used at `0x4342aa`), Antenna `20 m T2FD` (`0x40b1ac`, `0x4342e8`), Location `Truesdale` (`0x40afc4`, `0x434326`), date from `FUN_00438c10`, time `HHMM` from `FUN_00438a70`, and three combos cleared with the empty string at `0x40afdc`. Existing row: `Select * from logging where counter = <n>` then `Select c.counter as count, c.name as country, s.name as station, s.counter as scount from country c, station s where c.counter = s.country and s.counter = <n>`. |
| `FUN_0043bfb0` | `0x43bfb0` | `Select count(*) as count from logging where station = <Counter>`; when the count is above zero it shows title `Error Deleting Station` (`0x40cd24`, used at `0x43c320`) and message `Loggings exist, can not delete station!` (`0x40ccd0`, used at `0x43c338`) and sets the cancel flag. |
| `FUN_004333b0` | `0x4333b0` | Station `NotInList` handler: shows `Please select a station from the list` (`0x40b3a8`, used at `0x433429`). It only complains; it does not refuse to save an entry whose station is empty (the one empty-station row in the data is the proof). |
| `FUN_0043b600` | `0x43b600` | Empty country box → `ClearFields`; otherwise runs `Select * from Station where Country = <value> order by name` on the station data control and refreshes it. |
| `FUN_00438c10` | `0x438c10` | Date builder: three zero-padded clock parts joined by `/` (`0x40c614`). |
| `FUN_00438a70` | `0x438a70` | Time builder: two zero-padded clock parts concatenated with no separator (`00` zero-pad at `0x40c608`) → `HHMM`. |

Two open questions were checked again:

- **Browse → by Time.** The by-Date SQL is present as `distinct date from logging order by date desc` (`0x40e245`, also at `0x40e257` and `0x40e27b`). Searches for `time from logging`, `order by time` and `distinct time` find nothing, and the executable's form-name strings list ten forms (`frmMain`, `frmLogging`, `frmFrequency`, `frmDate`, `frmILGuideBrowse`, `frmCountry`, `frmStation`, `frmUpdate`, `frmBrowseCountry`, `frmChoices`) with no `frmTime`, so Browse → by Time has no window of its own. The by-Time query remains unknown (recorded as an unknown, not as proof that the menu does nothing).
- **Unreferenced station query.** `Select distinct Name, Counter from Station where Counter = -1 order by Name` sits at `0x4313d8` with no reference and outside every recognised function; it is an unreferenced leftover and is not treated as a rule.

A second pass re-read five functions with `native_function_pseudocode` and got the same values: `FUN_00434120 @ 0x434120` (new-entry defaults and existing-row queries), `FUN_0043bfb0 @ 0x43bfb0` (`Select count(*) as count from logging where station = <Counter>`, title `Error Deleting Station`, message `Loggings exist, can not delete station!`), `FUN_0043b600 @ 0x43b600` (`Select * from Station where Country = <value> order by name`), `FUN_00442f00 @ 0x442f00` (`Select field, choice from choices where field = '<field>' and choice <> '' order by choice`) and `FUN_00442aa0 @ 0x442aa0` (the station and logging tree queries).

## Differences, limits and unknowns

- The original is a VB5/Access MDI program; the rebuild deliberately keeps the modern Wails 3 + Svelte 5 + SQLite interface that the person asked for. It uses the same record structure and rules, not the grey VB5 look.
- The original refused values not in its combo lists (`*_NotInList`). The rebuild uses the `Choices` lists as suggestions (`datalist`) and also lets a typed station/country create a record automatically; the **Reference lists** page lets the person edit the same lists. This is more permissive than the original.
- The original `Signal` text was stored as-is; the rebuild stores it in `signal_raw` and also parses it into `sinpo` and the numeric `signal` for the bars, sorting and statistics. 2,139 of the 2,910 sample rows have a SINPO code; the other 771 keep their free-text remark in `signal_raw`.
- The original had separate Browse by Date, Frequency and Country windows (the by-Time menu item has no form of its own among the executable's form names) and a station/choice grid editor. The rebuild covers browsing with the logbook search, band/mode/country filters, sort options and statistics; the reference lists page covers the country/station/choice editors. It does not reproduce the ILGuide browser or its menus, as asked.
- The original `frmUpdate` imported data into the Access tables; the rebuild imports an SWLog CSV folder, a `Logging.csv` file, or `SWLog.mdb` through `mdb-export` into SQLite, skipping duplicates and keeping all 25 raw columns. Access import needs mdbtools installed.
- The original's leftover MCI audio recorder (`Form1`, `C:\record.WAV`) is not exposed in the original main menu and is not included.
- The original program was run under Wine on the supplied machine, but its main window did not respond to synthetic menu clicks during this investigation; its screens, controls, messages, queries, constants and database structure therefore come from the compiled executable's strings/code and the Access/CSV data rather than from clicking every window. This is recorded as a limit, not as evidence that a screen is absent.
- No value above is estimated from guesswork; every entry in `mechanics.json` names its function/data source. The rebuild's own added rules are marked with their Go/TypeScript file and function in the Source column.
