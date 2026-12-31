import { mount } from "svelte";
import "tabulator-tables/dist/css/tabulator_simple.min.css";
import "./theme.css";
import MainLogbook from "./lib/MainLogbook.svelte";
import AddLogging from "./lib/AddLogging.svelte";
import MapWindow from "./lib/MapWindow.svelte";
import ReportsWindow from "./lib/ReportsWindow.svelte";
import SettingsWindow from "./lib/SettingsWindow.svelte";
import AboutWindow from "./lib/AboutWindow.svelte";
import ImportCSVWindow from "./lib/ImportCSVWindow.svelte";
import ExportCSVWindow from "./lib/ExportCSVWindow.svelte";
import { loadTheme } from "./lib/theme.js";
import { loadPrefs } from "./lib/units.js";
import { loadTimeZone } from "./lib/timezone.js";
import { loadDateFormat } from "./lib/dateformat.js";
import { loadLoggingListMode } from "./lib/logginglist.js";
import { loadReferenceListMode } from "./lib/referencelist.js";
import { loadLogbookMode } from "./lib/logbook.js";

const hash = window.location.hash.replace(/^#/, "").split("?")[0].toLowerCase();
const roots = {
  addlogging: AddLogging,
  map: MapWindow,
  reports: ReportsWindow,
  settings: SettingsWindow,
  about: AboutWindow,
  csvimport: ImportCSVWindow,
  csvexport: ExportCSVWindow,
};
const Root = roots[hash] || MainLogbook;
const target = document.getElementById("app");
if (!target) throw new Error("App target element #app not found");

async function start() {
  // Load the saved display preferences (including date format) before the
  // first render so every date field opens in the configured format.
  await Promise.all([
    loadTheme(),
    loadPrefs(),
    loadTimeZone(),
    loadDateFormat(),
    loadLoggingListMode(),
    loadReferenceListMode(),
    loadLogbookMode(),
  ]);
  mount(Root, { target });
}

start();
