# SWLog

A shortwave radio listening logbook desktop app built with **Wails 3**, **Svelte 5** and **SQLite**.

## Features

- Keep a logbook of shortwave catches: station, frequency (kHz), band (worked out automatically from the frequency), mode, signal strength, date and time in UTC, location, country, language and notes.
- Add, edit and delete entries. Every change is saved immediately to a local SQLite database.
- Search across stations, locations, countries, languages, notes, dates, frequencies and imported details (receiver, antenna, QSL card, QSL ID, verified by, signal as recorded, SWLog number).
- Filter by band, mode or country, and sort by date, frequency, station or signal strength.
- Statistics page: totals, stations, countries, average signal, catches per band, modes used, most heard stations and recent catches.
- Friendly empty state with a one-click "Load sample entries" option.
- **Reference lists** page to view, search, add, edit and delete the country list, the station list and the fixed choices (Mode, Language, Receiver, Antenna, Location, Verification type, Postage). Countries link to continents and stations link to countries, like the old “Edit Country List”, “Edit Station List” and “Setup Choices” windows.
- **Import SWLog data** (see below): load an SWLog data folder (`Logging.csv`, `Station.csv`, `Country.csv`, `Continent.csv`, `Clubs.csv`, `Choices.csv`) or the original **`SWLog.mdb`** Access database into the SQLite database. **Every column of `Logging.csv` is stored in its own database column** (`csv_*` columns on `loggings`), including the last header column, `Signal`, which holds the **SINPO** signal quality (S I N P O); the first digit (S) is the signal strength. Station, country and continent records are looked up and linked automatically, and entries that are already in the logbook are skipped, so importing the same folder twice is safe.
- **Linked records (no repeated names):** each log entry's `station_id` links to its country record (`countries.id`); its station record is reached through the station counter kept in `csv_station`; each station record points to its country record, and each country record points to its continent record (see *How the records are linked* below).
- **Every logging keeps its station name:** stations are matched by their SWLog counter, never by name, so the 16 station names that appear twice in the original list (such as AWR in two countries) stay separate records. If an older import merged them, opening the logbook restores the missing station records from the last import source. An entry that really has no station (the original data has one) is shown as “Unknown station” instead of an empty cell; an entry whose station record is missing from this logbook is shown as “Station <counter> (record missing)” with a tooltip saying it is restored from the import source.
- **SINPO signal reports and `signal_raw`**: the `Signal` column of `Logging.csv` (last in the sample header) is kept verbatim in `signal_raw`. When it is a three- to five-digit SINPO code (S I N P O, each 0–5) it is also stored in `sinpo`, and its S digit is the 0–5 signal strength. The original raw text can be edited in the entry editor under “Signal as recorded (signal_raw)”. Free-text remarks such as `good`, `fair` or `weak/static` are never lost. For example the sample row's `25232` is stored as `sinpo = '25232'`, `csv_signal = '25232'` and `signal = 2` (S2 I5 N2 P3 O2).
- **Full entry editor**: besides the main logbook fields, all the fields of the old Logging window are editable: QSL Info (QSL sent, QSL ID, QSL description, report sent, reply received, follow-up, verification type, verified by, enclosures) and Technical (end time, receiver, antenna, heard from, clubs code, postage). Fixed lists from `Choices` appear as suggestions.
- **Redo an import**: tick "Redo the import" in the import window (or pass `--replace` on the command line) to replace previously imported entries with fresh values from the CSV while keeping entries you typed in yourself.
- `--screenshot <file.png>` starts the app without taking focus, lets it draw about 120 frames, saves a PNG picture of the window and exits.

The ILGuide menu item from the old app is intentionally left out.

## Importing SWLog data

The app imports an SWLog CSV export (the folder itself or its `Logging.csv` file) or the original Access database (`SWLog.mdb`).

In the app: click **Import** at the top (or **About & Data → Import SWLog data…**), pick the folder, the `Logging.csv` file or `SWLog.mdb` with **Choose folder…** (or type its path) and press **Import**. A summary shows how many entries were added, how many were already there and how many rows could not be read. Reading an Access database uses mdbtools' `mdb-export` command; CSV folders need no extra tools.

From the command line (no window is opened):

```sh
./bin/swlog --import "/path/to/SWLog_copy.csv"
./bin/swlog --import "/path/to/SWLog.mdb"
./bin/swlog --import "/path/to/SWLog.mdb" --db /path/to/other.db
./bin/swlog --import "/path/to/SWLog_copy.csv" --replace   # redo an earlier import
```

What is read from each file:

| File | Used for |
| --- | --- |
| `Logging.csv` | One row per logged catch: every column is stored raw in its own `csv_*` column (see the table below), and the main logbook fields are filled from them |
| `Station.csv` | Station `Counter` → name, and its `Country` counter (link to the country record) |
| `Country.csv` | Country `Counter` → name and continent code (link to the continent record) |
| `Continent.csv` | Continent abbreviation → name |
| `Clubs.csv` | Clubs / listening groups |
| `Choices.csv` | Fixed lists used by the old program |

### Every Logging.csv column

The `loggings` table has one column for each column of the `Logging.csv` header, holding its value exactly as recorded (surrounding padding trimmed):

| Logging.csv header | Database column | Also used for |
| --- | --- | --- |
| `Counter` | `csv_counter` | `source_counter` |
| `Station` | `csv_station` | station number → station record (`csv_station` = `stations.counter`); `loggings.station_id` → `countries.id` |
| `Date` | `csv_date` | `date` (`YYYY-MM-DD`) |
| `Frequency` | `csv_frequency` | `frequency_khz` |
| `Mode` | `csv_mode` | `mode` |
| `Language` | `csv_language` | `language` |
| `Clubs` | `csv_clubs` | `clubs` |
| `DateSent` | `csv_date_sent` | `date_sent` |
| `DateRcvd` | `csv_date_rcvd` | `date_rcvd` |
| `Enclosures` | `csv_enclosures` | `enclosures` |
| `VeriType` | `csv_veri_type` | `veri_type` |
| `Receiver` | `csv_receiver` | `receiver` |
| `Antenna` | `csv_antenna` | `antenna` |
| `Location` | `csv_location` | `listening_from` ("Heard from") |
| `Postage` | `csv_postage` | `postage` |
| `VeriSigner` | `csv_veri_signer` | `veri_signer` |
| `Notes` | `csv_notes` | `notes` (joined with Comments) |
| `Followup` | `csv_followup` | `followup` |
| `QSL` | `csv_qsl` | `qsl` |
| `QSL Description` | `csv_qsl_description` | `qsl_description` |
| `StartTime` | `csv_start_time` | `time_utc` (`HH:MM`) |
| `QSLID` | `csv_qsl_id` | `qsl_id` |
| `Comments` | `csv_comments` | `notes` (joined with Notes) |
| `EndTime` | `csv_end_time` | `end_time` |
| `Signal` | `csv_signal` | `sinpo` (full code) and `signal` (S digit) |

Older databases are upgraded automatically: the missing columns are added with `ALTER TABLE`, the saved entries are refreshed from the CSV so every column is filled, and the stored station/country names are turned into linked records. The entry editor shows all 25 columns of an imported record under **Every Logging.csv column**.

### How the records are linked

The logbook does not repeat the station, country or continent names in each table. It keeps separate records linked by numbers (SQLite foreign keys):

```
loggings.station_id   ──▶  countries.id          (the country record of the entry)
loggings.csv_station  ──▶  stations.counter       (the station record: station number kept from Logging.csv)
stations.country_id ──▶  countries.id
countries.continent_id ──▶  continents.id
```

| Table | Columns | What it holds |
| --- | --- | --- |
| `loggings` | `station_id` → `countries(id)` | One row per logged catch. It has **no station name** and **no country name** column: `station_id` is the link to the country record, and the station record is found by matching `csv_station` to `stations.counter`. |
| `stations` | `id`, `counter`, `name`, `country_id` → `countries(id)` | One row per station. It has **no country name** column: it only stores the link to the country record. A station and its entries point at the same country record. |
| `countries` | `id`, `counter`, `name`, `continent_id` → `continents(id)` | One row per country. It has **no continent name** column: it only stores the link to the continent record. |
| `continents` | `id`, `abbrev`, `name` | One row per continent. |

The interface still shows the station, country and continent names (and the record numbers) by following these links, and `PRAGMA foreign_key_check` reports no broken links. A logbook made by an older version is upgraded in one step when it is opened: databases that stored station/country names as text get their records created and the name columns dropped, and databases from version 1.6 (where `station_id` pointed at the station record) are relinked to the country record while keeping the station counter. Every entry and every `Logging.csv` column is kept. Stations typed in by hand get a local counter starting with `L` (countries `LC`) so they never clash with the numeric counters of an SWLog export.

Mapping notes:

- Dates such as `10/03/92 00:00:00` become `1992-10-03`.
- Start time `0402` becomes `04:02` UTC.
- The **last column** of each `Logging.csv` row is the signal report in **SINPO** — five digits for S (signal strength), I (interference), N (noise), P (propagation disturbance) and O (overall merit), each 1–5, with 0 where a part was not recorded. The first digit (S) is the signal strength, so `33333` is S3, `45444` is S4, `25232` is S2 and `00444` is S0 (not recorded). The complete code is stored as `sinpo`, shown in its own **SINPO** column in the logbook (the five-digit code, or the original remark when there is no code) and is editable in the entry editor's **SINPO code** field, which also shows the S/I/N/P/O parts. Changing the SINPO code sets the signal strength to its S (first) digit, and changing the signal strength updates that first digit.
- Some older rows have a three- or four-digit code (`343`, `3333`) or a free-text remark (`good`, `fair/loud static`, `weak`, `excellent`, …). Short codes use their first digit as S. Free-text remarks are mapped onto the same 1–5 scale: `excellent`/`strong` 5, `good` 4, `fair` 3, `weak` 2, `poor` 1 (`S/9` 5, `S/5` 3). The original text is always kept as `signalRaw` ("Signal as recorded").
- `Notes` and `Comments` are joined into the entry's notes.
- The CSV `Location` column (where you were listening from) is kept as "Heard from"; the entry's Country comes from the station's country.
- One original logging has an empty `Station` (Counter 8403, 06 Jun 1999, 21450 kHz); it is shown as “Unknown station”. The program's station check only complains about a typed station that is not in the list, so an empty station is not refused. Whether that row was saved empty or its station was removed later cannot be told from the files.
- Station, country and continent records are kept in `stations`, `countries` and `continents` (linked as described above); community / listening-group data is kept in `clubs` and `choices`.
- Rows with an unreadable date or frequency are skipped and reported in the import summary.

## Requirements

- Go 1.26 or newer with CGO and GCC
- Node.js and npm
- Wails 3 CLI (`wails3` in `PATH`, or `~/go/bin/wails3`)
- Linux: GTK 4 and WebKitGTK 6.0 development packages (used by Wails 3), and ImageMagick `import` for `--screenshot`
- Optional: mdbtools (`mdb-export`) if you want to import the Access `SWLog.mdb` directly

## Build and run

```sh
# from the project folder
cd frontend && npm install && npm run build && cd ..
wails3 build
./bin/swlog
```

`wails3 build` builds the Svelte frontend, regenerates the Go-to-TypeScript bindings, builds the app and writes the executable to `bin/swlog` (`.exe` on Windows).

For a quick build without the Wails CLI (after the frontend is built at least once):

```sh
go build -tags production -o bin/swlog .
```

## Command-line options

| Option | What it does |
| --- | --- |
| `--screenshot <file.png>` | Start without taking focus, draw about 120 frames, save the window picture and exit |
| `--import <folder-or-Logging.csv-or-SWLog.mdb>` | Import SWLog data into the database and exit |
| `--replace` | With `--import`: remove previously imported entries and import them again (keeps hand-entered entries) |
| `--db <path>` | Use a specific SQLite database file instead of the default one |
| `--view <logbook\|statistics\|lists\|about\|import\|new\|edit>` | Start on a particular page or dialog (`edit` opens the newest entry in the editor) |

## Data location

The application keeps production and development data in separate folders inside the user's configuration directory:

- Linux: `~/.config/swlog/prod/` (production builds) and `~/.config/swlog/dev/` (development builds)
- Each folder holds `swlog.db` (SQLite), `settings.json`, and the window/layout state files.

The legacy `~/.config/swlog/swlog.db` was moved into `prod/` and copied into `dev/`. Use `--db <path>` or `SWLOG_DB` to open a specific database. The raw `csv_*` columns have been removed from the database; imported values live in the normalised logbook columns and the station link is kept in `station_counter`.

## Tests

```sh
go test ./...
```

## Project layout

- `main.go` — app setup, window options, command-line options (`--screenshot`, `--import`, `--db`, `--view`) and the import command
- `logservice.go` — SQLite schema, database upgrades, CRUD, search/filter/sort, statistics and sample data
- `links.go` — station/country/continent record helpers (find or create a record and link it to the record above it)
- `lookups.go` — reference-list types and `GetLookups`, `SaveCountry`, `DeleteCountry`, `SaveStation`, `DeleteStation`, `SaveChoice`, `DeleteChoice`
- `csvimport.go` — reading SWLog CSV exports and Access databases, lookups, date/time conversion, SINPO parsing (`ParseSINPO`, `SignalForText`), normal import and re-import
- `screenshot.go` — `--screenshot` window capture support
- `gtk_linux.go` / `gtk_other.go` — Linux GTK helpers for focus-free display and window capture
- `csvimport_test.go`, `logservice_test.go`, `links_test.go`, `lookups_test.go` — Go tests
- `MECHANICS.md` and `mechanics.json` — the mechanics sheet and its machine-readable values
- `frontend/` — Svelte 5 + TypeScript interface (Vite), including `src/lib/ImportDialog.svelte` and `src/lib/ListsView.svelte`
- `frontend/bindings/` — generated Wails bindings for the Go `LogService`

## Countries (NASWA Radio Country List 2026)

The country reference table is replaced by the embedded NASWA Radio Country List 2026 (267 radio countries, including aliases and historical names). Existing loggings and stations were remapped to NASWA countries, and every legacy name match is stored in the `country_mappings` table.

- CSV imports resolve country names via saved mappings, NASWA names/aliases and legacy SWLog names; unknown names can be mapped interactively by the CLI import (`swlog --import ...`) with `SaveCountryMapping`.
- Adding a new station also resolves NASWA names/aliases; if the typed country does not match NASWA, the Add Station dialog asks which NASWA country it maps to and saves that match for future use.
- Saved mappings are reused automatically for later imports and station entries.
