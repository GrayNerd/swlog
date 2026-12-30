<script>
  import { onMount, onDestroy, tick } from "svelte";
  import { Events, Window } from "@wailsio/runtime";
  import * as LogService from "../../bindings/swlog/logservice.js";
  import { applyTheme } from "./theme.js";
  import { dateFormat, formatDate, todayUTC, nowUTCHHMM, parseDateInput, setDateFormat } from "./dateformat.js";
  import { bandForFrequency, normalize, formatShortFrequency } from "./format.js";
  import DateField from "./DateField.svelte";
  import SpecialComboBox from "./SpecialComboBox.svelte";
  import languages from "./languages.json";

  const KNOWN_MODES = ["AM", "USB", "LSB", "CW", "FM", "DRM", "RTTY", "ISB"];

  function blankEntry() {
    return {
      id: 0, date: todayUTC(), timeUtc: nowUTCHHMM(), endTime: "", frequency: 0,
      station: "", stationId: 0, country: "", countryId: 0,
      continent: "", mode: "AM", signal: "",
      language: "", notes: "", band: "Unknown", createdAt: "", updatedAt: "",
      receiver: "Kenwood R5000", antenna: "20 m T2FD", listeningFrom: "Truesdale",
      dateSent: "", dateRcvd: "", enclosures: "", veriType: "", postage: "",
      veriSigner: "", qslDescription: "", followup: "",
      extra1: "", extra2: "", extra3: "", extra4: "",
      report1: 0, report2: 0, report3: 0, report4: 0, report5: 0, report6: 0,
      qslSent: 0, qslRcvd: 0, qslPaper: 0, qslEmail: 0,
      hasQslAttach: 0, hasAudioAttach: 0,
    };
  }

  function compactTime(value) {
    return String(value ?? "").replace(/[^0-9]/g, "").slice(0, 4);
  }

  let draft = $state(blankEntry());
  let settings = $state({ showQslInfo: false, extra1: "", extra2: "", extra3: "", extra4: "", report1: "", report2: "", report3: "", report4: "", report5: "", report6: "", location: { description: "", latitude: "", longitude: "" }, equipment: { receiver: "", antenna: "" } });
  let lookups = $state({ stations: [], countries: [], choices: [], continents: [] });
  let error = $state("");
  let saving = $state(false);
  let autoUpdate = $state(true);
  let stoppedByUser = false;
  let clockTimer = null;
  let radioConnected = $state(false);
  let radioFrequency = $state(null);
  let frequencyManual = $state(false);
  let isEdit = $state(false);
  let unsubs = [];

  // station combobox
  let stationText = $state("");
  let stationOpen = $state(false);
  let stationFocused = $state(false);
  let stationActive = $state(-1);
  let stationMatches = $derived(matchStations(stationText));
  // country combobox
  let countryText = $state("");
  let countryOpen = $state(false);
  let countryFocused = $state(false);
  let countryActive = $state(-1);
  let countryInvalid = $state(false);
  let lastValidCountry = "";
  let countryMatches = $derived(matchCountries(countryText));
  // add station modal
  let stationDialog = $state(null);
  let stationCountryCombo = $state();
  let countryDialog = $state(null);
  let mapCountryOptions = $state([]);

  function matchStations(text) {
    const q = normalize(text);
    const list = (lookups.stations || []).slice().sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }));
    if (!q) return list;
    return list.filter((s) => normalize(s.name).includes(q) || normalize(s.country || "").includes(q));
  }
  function countryMatchesQuery(c, q) {
    if (!q) return true;
    if (normalize(c.name).includes(q)) return true;
    if ((c.aliases || []).some((a) => normalize(a).includes(q))) return true;
    return normalize(c.continent || "").includes(q);
  }
  function matchCountries(text) {
    const q = normalize(text);
    const list = (lookups.countries || []).slice().sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }));
    if (!q) return list;
    return list.filter((c) => countryMatchesQuery(c, q));
  }
  function findNASWACountry(text) {
    const q = normalize(text);
    if (!q) return null;
    const list = lookups.countries || [];
    const exact = list.find((c) => normalize(c.name) === q);
    if (exact) return exact;
    return list.find((c) => (c.aliases || []).some((a) => normalize(a) === q)) || null;
  }
  function scrollStationIntoView() {
    tick().then(() => document.getElementById(`station-opt-${stationActive}`)?.scrollIntoView({ block: "nearest" }));
  }
  function scrollCountryIntoView() {
    tick().then(() => document.getElementById(`country-opt-${countryActive}`)?.scrollIntoView({ block: "nearest" }));
  }

  const choicesFor = (field) => (lookups.choices || []).filter((c) => String(c.field || "").toLowerCase() === field.toLowerCase()).map((c) => c.choice);
  const modeChoices = $derived.by(() => {
    const list = [...KNOWN_MODES];
    for (const m of choicesFor("Mode")) { const u = String(m).toUpperCase(); if (!list.includes(u)) list.push(u); }
    if (draft.mode && !list.includes(draft.mode)) list.push(draft.mode);
    return list;
  });
  const liveBand = $derived(bandForFrequency(Number(draft.frequency)));
  const dateValid = $derived(Boolean(parseDateInput(formatDate(draft.date, $dateFormat), $dateFormat) || /^\d{4}-\d{2}-\d{2}$/.test(draft.date)));
  const timeValid = $derived(/^([01][0-9]|2[0-3]):?[0-5][0-9]$/.test(String(draft.timeUtc || "").trim()));
  const endTimeValid = $derived(!String(draft.endTime || "").trim() || /^([01][0-9]|2[0-3]):?[0-5][0-9]$/.test(String(draft.endTime).trim()));
  const freqValid = $derived(Number.isFinite(Number(draft.frequency)) && Number(draft.frequency) > 0 && Number(draft.frequency) < 100000000);
  const stationValid = $derived(String(draft.station || "").trim().length > 0);
  const canSubmit = $derived(dateValid && timeValid && endTimeValid && freqValid && stationValid && !countryInvalid && !saving);

  function updateDateTimeFields() {
    const now = new Date();
    const date = now.toISOString().slice(0, 10);
    const time = `${String(now.getUTCHours()).padStart(2, "0")}${String(now.getUTCMinutes()).padStart(2, "0")}`;
    draft.date = date;
    draft.timeUtc = time;
  }
  function stopClock() { if (clockTimer) { clearInterval(clockTimer); clockTimer = null; } }
  function startClock(immediate = true) {
    stopClock();
    if (immediate) updateDateTimeFields();
    clockTimer = setInterval(() => { if (autoUpdate) updateDateTimeFields(); }, 60000);
  }
  function markEdited() {
    if (!autoUpdate) return;
    autoUpdate = false;
    stopClock();
  }
  function toggleClock() {
    if (autoUpdate) {
      autoUpdate = false;
      stoppedByUser = true;
      stopClock();
    } else {
      if (!stoppedByUser) {
        // edit/clear stopped it automatically, so restarting is allowed
      }
      autoUpdate = true;
      stoppedByUser = false;
      startClock(true);
    }
  }

  // ---- Country ----
  function setCountryRecord(c) {
    draft.country = c.name;
    draft.countryId = c.id;
    draft.continent = c.continent || "";
  }
  function commitCountry(c, rawText = countryText) {
    setCountryRecord(c);
    countryText = c.name;
    lastValidCountry = c.name;
    countryInvalid = false;
    countryOpen = false;
    countryActive = -1;
  }
  function clearCountrySelection() {
    draft.country = "";
    draft.countryId = 0;
    draft.continent = "";
    countryText = "";
    lastValidCountry = "";
    countryInvalid = false;
  }
  function handleCountryFocus() { countryFocused = true; countryOpen = true; countryActive = -1; }
  function handleCountryInput(e) {
    countryText = e.currentTarget.value;
    countryOpen = true;
    countryActive = -1;
    countryInvalid = false;
    const exact = findNASWACountry(countryText);
    if (exact) { setCountryRecord(exact); countryText = exact.name; }
    else { draft.country = countryText.trim(); draft.countryId = 0; }
  }
  function handleCountryBlur() {
    countryFocused = false;
    countryOpen = false;
    const q = normalize(countryText);
    const exact = findNASWACountry(countryText);
    const matches = matchCountries(countryText);
    if (exact) {
      commitCountry(exact, countryText);
    } else if (matches.length === 1 && q) {
      commitCountry(matches[0], countryText);
    } else if (!countryText.trim()) {
      draft.country = ""; draft.countryId = 0; draft.continent = ""; countryInvalid = false;
    } else {
      countryInvalid = true;
    }
  }
  function handleCountryKeydown(e) {
    const count = countryMatches.length;
    if (e.key === "ArrowDown") { e.preventDefault(); countryOpen = true; if (count) { countryActive = countryActive < 0 ? 0 : (countryActive + 1) % count; scrollCountryIntoView(); } }
    else if (e.key === "ArrowUp") { e.preventDefault(); countryOpen = true; if (count) { countryActive = countryActive <= 0 ? count - 1 : countryActive - 1; scrollCountryIntoView(); } }
    else if (e.key === "Enter" && countryOpen && countryActive >= 0 && count) { e.preventDefault(); commitCountry(countryMatches[countryActive], countryText); }
    else if (e.key === "Escape") { countryOpen = false; countryActive = -1; if (lastValidCountry) { countryText = lastValidCountry; draft.country = lastValidCountry; } }
    else if (e.key === "Tab" && countryOpen && countryActive >= 0 && count) { commitCountry(countryMatches[countryActive], countryText); }
  }

  // ---- Station ----
  function setStationRecord(s) {
    draft.station = s.name;
    draft.stationId = s.id;
    const c = (lookups.countries || []).find((co) => co.id === s.countryId) || (lookups.countries || []).find((co) => normalize(co.name) === normalize(s.country || ""));
    if (c) {
      setCountryRecord(c);
      countryText = c.name;
      lastValidCountry = c.name;
      countryInvalid = false;
    } else if (s.country) {
      draft.country = s.country;
    }
  }
  function commitStation(s) {
    setStationRecord(s);
    stationText = s.name;
    stationOpen = false;
    stationActive = -1;
  }
  function handleStationFocus() { stationFocused = true; stationOpen = true; stationActive = -1; }
  function handleStationInput(e) {
    stationText = e.currentTarget.value;
    stationOpen = true;
    stationActive = -1;
    draft.station = stationText;
    draft.stationId = 0;
    clearCountrySelection();
  }
  function handleStationBlur() {
    stationFocused = false;
    stationOpen = false;
    const q = normalize(stationText);
    const exact = (lookups.stations || []).find((s) => normalize(s.name) === q);
    if (exact) {
      commitStation(exact);
    } else {
      const matches = matchStations(stationText);
      if (matches.length === 1 && q) commitStation(matches[0]);
      else { draft.station = stationText.trim(); draft.stationId = 0; clearCountrySelection(); }
    }
  }
  function handleStationKeydown(e) {
    const count = stationMatches.length;
    if (e.key === "ArrowDown") { e.preventDefault(); stationOpen = true; if (count) { stationActive = stationActive < 0 ? 0 : (stationActive + 1) % count; scrollStationIntoView(); } }
    else if (e.key === "ArrowUp") { e.preventDefault(); stationOpen = true; if (count) { stationActive = stationActive <= 0 ? count - 1 : stationActive - 1; scrollStationIntoView(); } }
    else if (e.key === "Enter" && stationOpen && stationActive >= 0 && count) { e.preventDefault(); commitStation(stationMatches[stationActive]); }
    else if (e.key === "Escape") { stationOpen = false; stationActive = -1; stationText = draft.station || ""; }
    else if (e.key === "Tab" && stationOpen && stationActive >= 0 && count) { commitStation(stationMatches[stationActive]); }
  }

  // ---- Add station dialog ----
  let stationCountryOptions = $derived.by(() => {
    const all = lookups.countries || [];
    const allowed = stationDialog?.utility ? all : all.filter((c) => !c.utility);
    return allowed.slice().sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }));
  });
  function findStationCountry(text, options = stationCountryOptions) {
    const q = normalize(text);
    if (!q) return null;
    const exact = options.find((c) => normalize(c.name) === q);
    if (exact) return exact;
    return options.find((c) => (c.aliases || []).some((a) => normalize(a) === q)) || null;
  }
  function findCountryByAlias(text, options = stationCountryOptions) {
    const q = normalize(text);
    if (!q) return null;
    return options.find((c) => (c.aliases || []).some((a) => normalize(a) === q)) || null;
  }
  let stationDialogMatch = $derived.by(() => {
    if (!stationDialog) return null;
    if (stationDialog.countryId) {
      const selected = (lookups.countries || []).find((c) => c.id === Number(stationDialog.countryId));
      if (selected) return selected;
    }
    return findStationCountry(stationDialog.countryText);
  });
  let sortedCountries = $derived((lookups.countries || []).filter((c) => !c.utility).slice().sort((a, b) => a.name.localeCompare(b.name)));
  let continentOptions = $derived.by(() => {
    const seen = new Set();
    for (const c of lookups.continents || []) {
      const name = String(c?.name ?? "").trim();
      if (name) seen.add(name);
    }
    return [...seen].sort((a, b) => a.localeCompare(b));
  });
  function rawStationCountryInvalid(text) {
    const raw = String(text || "").trim();
    return raw !== "" && !findStationCountry(raw);
  }
  function openStationDialog() {
    const draftCountry = (lookups.countries || []).find((c) => c.id === Number(draft.countryId))
      || (lookups.countries || []).find((c) => normalize(c.name) === normalize(draft.country || ""));
    const initialCountry = draftCountry && !draftCountry.utility ? draftCountry : null;
    stationDialog = {
      name: "", countryText: draft.country || "", countryId: draft.countryId || 0,
      utility: false, mapCountryText: initialCountry ? initialCountry.name : "",
      mapCountryId: initialCountry ? initialCountry.id : 0,
      stationTime: false, stationReligious: false, error: "", saving: false,
    };
    countryDialog = null;
  }
  function findMapCountry(text) {
    const q = normalize(text);
    if (!q) return null;
    const exact = sortedCountries.find((c) => normalize(c.name) === q);
    if (exact) return exact;
    return sortedCountries.find((c) => (c.aliases || []).some((a) => normalize(a) === q)) || null;
  }
  function applyStationCountry(country) {
    if (!stationDialog || !country) return;
    stationDialog.countryText = country.name;
    stationDialog.countryId = country.id;
    if (!stationDialog.utility && !country.utility) {
      stationDialog.mapCountryText = country.name;
      stationDialog.mapCountryId = country.id;
    } else {
      stationDialog.mapCountryText = "";
      stationDialog.mapCountryId = 0;
    }
  }
  function selectStationCountry(country) {
    applyStationCountry(country);
  }
  function handleStationCountryInput(text) {
    if (!stationDialog) return;
    const raw = String(text ?? stationDialog.countryText ?? "").trim();
    const aliasCountry = findCountryByAlias(raw);
    if (aliasCountry) {
      applyStationCountry(aliasCountry);
      return;
    }
    const exact = findStationCountry(raw);
    if (exact) {
      applyStationCountry(exact);
      return;
    }
    stationDialog.countryId = 0;
  }
  function selectMapCountry(country) {
    if (!stationDialog || !country) return;
    stationDialog.mapCountryText = country.name;
    stationDialog.mapCountryId = country.id;
    stationDialog.countryText = country.name;
    stationDialog.countryId = country.id;
  }
  function handleMapCountryInput() {
    if (!stationDialog) return;
    stationDialog.mapCountryId = 0;
  }
  function setUtilityStation(checked) {
    if (!stationDialog) return;
    stationDialog.utility = checked;
    if (!checked) {
      if (stationDialogMatch?.utility) {
        stationDialog.countryText = "";
        stationDialog.countryId = 0;
        stationDialog.mapCountryText = "";
        stationDialog.mapCountryId = 0;
      } else if (stationDialogMatch) {
        stationDialog.mapCountryText = stationDialogMatch.name;
        stationDialog.mapCountryId = stationDialogMatch.id;
      }
    } else {
      stationDialog.mapCountryText = "";
      stationDialog.mapCountryId = 0;
    }
    stationCountryCombo?.close?.();
  }
  function titleMapCountryName(name) {
    return String(name || "").toLowerCase().replace(/\b\w/g, (ch) => ch.toUpperCase());
  }
  async function loadMapCountries() {
    try {
      const [countriesResp, regionsResp] = await Promise.all([
        fetch("/countries.geo.json"),
        fetch("/map_regions.geo.json"),
      ]);
      const countriesGeo = await countriesResp.json();
      const regionsGeo = await regionsResp.json();
      const seen = new Set();
      const names = [];
      const add = (raw) => {
        let name = String(raw ?? "").trim();
        if (!name) return;
        if (name.toLowerCase() === "russia") return;
        if (name === name.toUpperCase()) name = titleMapCountryName(name);
        const key = normalize(name);
        if (!key || seen.has(key)) return;
        seen.add(key);
        names.push(name);
      };
      for (const feature of countriesGeo?.features || []) add(feature?.properties?.name);
      for (const feature of regionsGeo?.features || []) add(feature?.properties?.name);
      names.sort((a, b) => a.localeCompare(b, undefined, { sensitivity: "base" }));
      mapCountryOptions = names;
    } catch (err) {
      console.warn("Could not load map countries:", err);
    }
  }

  function openCountryDialog() {
    if (!stationDialog) return;
    const raw = String(stationDialog.countryText || "").trim();
    const existing = findStationCountry(raw);
    countryDialog = { name: existing ? "" : raw, continent: "", mapCountry: "", error: "", saving: false };
    if (!mapCountryOptions.length) loadMapCountries();
  }
  async function saveCountryDialog() {
    if (!countryDialog || countryDialog.saving) return;
    const name = String(countryDialog.name || "").trim();
    if (!name) { countryDialog.error = "Enter a country name."; return; }
    const mapCountry = String(countryDialog.mapCountry || "").trim();
    if (!mapCountry) { countryDialog.error = "Choose the map country."; return; }
    countryDialog.saving = true;
    countryDialog.error = "";
    try {
      const saved = await LogService.SaveUtilityCountry({
        id: 0, name, aliases: [], continent: String(countryDialog.continent || "").trim(),
        status: "", active: true, inactive: false, listedInBoth: false, gazetteerNotes: "",
        arabic: false, tropical: false, utility: true, mapCountry, stationCount: 0,
      });
      lookups = await LogService.GetLookups();
      const added = (lookups.countries || []).find((c) => c.id === saved.id) || saved;
      if (stationDialog) {
        stationDialog.utility = true;
        stationDialog.countryText = added.name;
        stationDialog.countryId = added.id;
        stationDialog.mapCountryText = "";
        stationDialog.mapCountryId = 0;
      }
      countryDialog = null;
      stationCountryCombo?.close?.();
    } catch (err) {
      countryDialog.error = (err && err.message) || String(err);
      countryDialog.saving = false;
    }
  }
  async function saveStationDialog() {
    if (!stationDialog || stationDialog.saving) return;
    const name = String(stationDialog.name || "").trim();
    if (!name) { stationDialog.error = "Enter a name."; return; }
    const rawCountry = String(stationDialog.countryText || "").trim();
    let target = null;
    if (stationDialog.utility) {
      target = stationDialogMatch;
      if (!target && rawCountry) {
        stationDialog.error = `“${rawCountry}” is not in the country list. Use + to add it as a utility country.`;
        return;
      }
    } else {
      target = stationDialog.mapCountryId
        ? (sortedCountries.find((co) => co.id === Number(stationDialog.mapCountryId)) || null)
        : findMapCountry(stationDialog.mapCountryText);
      if (!target) {
        stationDialog.error = "Choose the country to map to.";
        return;
      }
    }
    const countryId = target ? target.id : 0;
    const countryName = target ? target.name : "";
    stationDialog.saving = true;
    stationDialog.error = "";
    try {
      const saved = await LogService.SaveStation({
        id: 0, name, countryId, country: countryName,
        stationTime: stationDialog.stationTime, stationReligious: stationDialog.stationReligious,
        utility: stationDialog.utility, entryCount: 0,
      });
      lookups = await LogService.GetLookups();
      const newStation = (lookups.stations || []).find((s) => s.id === saved.id) || saved;
      commitStation(newStation);
      stationDialog = null;
    } catch (err) {
      stationDialog.error = (err && err.message) || String(err);
      stationDialog.saving = false;
    }
  }

  function markFrequencyManual() {
    frequencyManual = true;
  }
  function applyRadioFrequency() {
    if (frequencyManual) return;
    if (radioConnected && Number(radioFrequency) > 0) {
      draft.frequency = Math.round(Number(radioFrequency) * 1000) / 1000;
    }
  }

  function resetForm() {
    const stopped = stoppedByUser;
    const prevDate = draft.date, prevTime = draft.timeUtc;
    draft = blankEntry();
    draft.receiver = settings.equipment?.receiver || "Kenwood R5000";
    draft.antenna = settings.equipment?.antenna || "20 m T2FD";
    draft.listeningFrom = settings.location?.description || "Truesdale";
    stationText = ""; countryText = ""; stationOpen = false; countryOpen = false;
    error = "";
    frequencyManual = false;
    isEdit = false;
    if (!stopped) {
      autoUpdate = true;
      startClock(true);
    } else {
      draft.date = prevDate; draft.timeUtc = prevTime;
    }
    applyRadioFrequency();
  }

  async function submit() {
    error = "";
    if (!canSubmit) return;
    saving = true;
    try {
      const payload = {
        ...draft,
        date: draft.date,
        timeUtc: String(draft.timeUtc).replace(":", ""),
        endTime: String(draft.endTime || "").replace(":", ""),
        frequency: Number(draft.frequency),
        band: liveBand,
        qslPaper: draft.dateRcvd ? 1 : 0,
        qslEmail: draft.qslEmail ? 1 : 0,
        report1: draft.report1 ? 1 : 0, report2: draft.report2 ? 1 : 0, report3: draft.report3 ? 1 : 0,
        report4: draft.report4 ? 1 : 0, report5: draft.report5 ? 1 : 0, report6: draft.report6 ? 1 : 0,
      };
      await LogService.SaveEntry(payload);
      Window.Close();
    } catch (err) {
      error = "Error saving logging: " + ((err && err.message) || String(err));
    } finally {
      saving = false;
    }
  }

  function closeWindow() { Window.Close(); }
  function onKey(e) {
    if (e.key === "Escape") {
      if (countryDialog) { countryDialog = null; return; }
      if (stationDialog) { stationDialog = null; return; }
      if (countryOpen) { countryOpen = false; return; }
      if (stationOpen) { stationOpen = false; return; }
      if (!saving) closeWindow();
    }
  }

  onMount(async () => {
    loadMapCountries();
    unsubs.push(Events.On("themeChanged", (e) => applyTheme(e.data)));
    unsubs.push(Events.On("dateFormatChanged", (e) => setDateFormat(e.data)));
    unsubs.push(Events.On("frequencyUpdate", (e) => { radioFrequency = e.data; applyRadioFrequency(); }));
    unsubs.push(Events.On("connectionStatus", (e) => { radioConnected = Boolean(e.data); applyRadioFrequency(); }));
    unsubs.push(Events.On("editLogging", async () => { const pending = await LogService.TakePendingEdit(); if (pending) loadEntry(pending); }));
    try {
      const s = await LogService.GetSettings();
      settings = { ...settings, ...s };
      setDateFormat(s?.dateFormat);
      const l = await LogService.GetLookups();
      lookups = { stations: l.stations || [], countries: l.countries || [], choices: l.choices || [], continents: l.continents || [] };
    } catch (err) { console.error(err); }
    try {
      const status = await LogService.GetRadioStatus();
      radioConnected = Boolean(status?.connected);
      if (status?.frequency) radioFrequency = Number(status.frequency);
    } catch (err) { /* no radio */ }
    try {
      const pending = await LogService.TakePendingEdit();
      if (pending) {
        loadEntry(pending);
      } else {
        startClock(true);
        applyRadioFrequency();
      }
    } catch (err) {
      console.error(err);
      startClock(true);
    }
  });

  function loadEntry(entry) {
    isEdit = true;
    draft = { ...blankEntry(), ...entry };
    draft.timeUtc = compactTime(entry.timeUtc);
    draft.endTime = compactTime(entry.endTime);
    draft.frequency = Number(entry.frequency) || 0;
    draft.qslPaper = String(entry.dateRcvd || "").trim() !== "" ? 1 : 0;
    draft.qslEmail = Number(entry.qslEmail) > 0 ? 1 : 0;
    for (const key of ["report1","report2","report3","report4","report5","report6"]) draft[key] = Number(entry[key]) > 0 ? 1 : 0;
    stationText = draft.station || "";
    countryText = draft.country || "";
    lastValidCountry = draft.country || "";
    frequencyManual = true;
    autoUpdate = false;
    stopClock();
  }

  onDestroy(() => {
    stopClock();
    for (const u of unsubs) { try { u && u(); } catch (err) {} }
  });
</script>

<svelte:window onkeydown={onKey} />

<div class="add-logging-window">
  {#if error}
    <button type="button" class="error-banner" onclick={() => (error = "")}>{error} <span>×</span></button>
  {/if}

  <div class="form-card">
    <div class="form-row compact-line">
      <div class="clock-container">
        <button type="button" class="clock-button" class:stopped={!autoUpdate}
          title={autoUpdate ? "Auto-update enabled - Click to stop" : "Auto-update stopped - Click to enable"}
          aria-label={autoUpdate ? "Auto-update enabled" : "Auto-update stopped"}
          onclick={toggleClock}>
          {#if autoUpdate}
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" />
            </svg>
          {:else}
            <svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor">
              <rect x="6" y="6" width="12" height="12" rx="1.5" />
            </svg>
          {/if}
        </button>
      </div>

      <div class="input-group compact date-group">
        <label for="log-date">Date</label>
        <div class="date-field"><DateField id="log-date" value={draft.date}
          onChange={(iso) => { draft.date = iso; markEdited(); }}
          onInput={() => markEdited()} ariaLabel="Choose logging date" /></div>
      </div>

      <div class="input-group compact">
        <label for="log-start">Start Time</label>
        <input id="log-start" type="text" inputmode="numeric" maxlength="4" placeholder="HHMM"
          title="Enter time as HHMM (00-23 hours, 00-59 minutes)"
          value={draft.timeUtc}
          oninput={(e) => {
            const v = compactTime(e.currentTarget.value);
            if (e.currentTarget.value !== v) e.currentTarget.value = v;
            draft.timeUtc = v;
            markEdited();
          }} />
      </div>

      <div class="input-group compact">
        <label for="log-end">End Time</label>
        <input id="log-end" type="text" inputmode="numeric" maxlength="4" placeholder="HHMM"
          title="Enter end time as HHMM (optional)"
          value={draft.endTime}
          oninput={(e) => {
            const v = compactTime(e.currentTarget.value);
            if (e.currentTarget.value !== v) e.currentTarget.value = v;
            draft.endTime = v;
          }} />
      </div>

      <div class="input-group compact freq-group">
        <label for="log-freq">Freq (kHz)</label>
        <input id="log-freq" type="number" min="0" step="0.001" placeholder="e.g. 6070"
          value={draft.frequency || ""}
          oninput={(e) => { frequencyManual = true; draft.frequency = Number(e.currentTarget.value); }}
          onwheel={(e) => e.currentTarget.blur()} />
      </div>

      <div class="input-group compact station-group">
        <label for="log-station">Station <span class="req">*</span></label>
        <div class="combobox-row">
          <div class="combobox station-combo">
            <span class="field-icon" aria-hidden="true">📡</span>
            <input id="log-station" type="text" role="combobox" aria-autocomplete="list" aria-expanded={stationOpen}
              autocomplete="off" spellcheck="false" placeholder="Type to search..." maxlength="40"
              value={stationText}
              onfocus={handleStationFocus}
              oninput={handleStationInput}
              onblur={handleStationBlur}
              onkeydown={handleStationKeydown} />
            {#if stationOpen}
              <ul class="combobox-list" role="listbox">
                {#if stationMatches.length === 0}
                  <li class="no-match">No matching stations</li>
                {:else}
                  {#each stationMatches as s, i (s.id)}
                    <li id={`station-opt-${i}`} role="option" aria-selected={i === stationActive}
                      class:active={i === stationActive}
                      onmousedown={(e) => e.preventDefault()}
                      onclick={() => commitStation(s)}>
                      <span>{s.name}</span>{#if s.country}<span class="opt-meta">{s.country}</span>{/if}
                    </li>
                  {/each}
                {/if}
              </ul>
            {/if}
          </div>
          <button type="button" class="plus-button" title="Add station" aria-label="Add station" onclick={openStationDialog}>+</button>
        </div>
      </div>

      <div class="input-group compact country-group">
        <label for="log-country">Country</label>
        <input id="log-country" class="country-readonly" type="text" readonly tabindex="-1"
          aria-readonly="true" autocomplete="off" value={countryText} />
      </div>

      <div class="input-group compact mode-group">
        <label for="log-mode">Mode</label>
        <select id="log-mode" bind:value={draft.mode}>
          {#each modeChoices as m (m)}<option value={m}>{m}</option>{/each}
        </select>
      </div>
    </div>

    <div class="form-row second-row">
      <div class="input-group notes-group">
        <label for="log-notes">Notes</label>
        <textarea id="log-notes" rows="3" maxlength="511" placeholder="What you heard, programme details, interference…"
          bind:value={draft.notes}></textarea>
        <span class="char-count">{draft.notes.length}/511</span>
      </div>

      <div class="side-fields">
        <div class="side-row single">
          <div class="input-group compact signal-group">
            <label for="log-signal">Signal</label>
            <input id="log-signal" type="text" maxlength="60" placeholder="e.g. 45444 or Good" bind:value={draft.signal} />
          </div>
        </div>
        <div class="input-group compact">
          <label for="log-language">Language</label>
          <SpecialComboBox
            id="log-language"
            bind:value={draft.language}
            items={languages}
            getLabel={(name) => name}
            getKey={(name) => name}
            getFilterText={(name) => name}
            placeholder="Type or choose a language..."
            ariaLabel="Language"
            maxlength="80"
            emptyText="No matching languages"
          />
        </div>
        <div class="band-note">
          {#if Number(draft.frequency) > 0}{liveBand} · {formatShortFrequency(Number(draft.frequency))} kHz{:else}Enter a frequency to see its band{/if}
        </div>
      </div>
    </div>

    {#if settings.extra1 || settings.extra2 || settings.extra3 || settings.extra4}
      <div class="divider"></div>
      <div class="extra-grid">
        {#if settings.extra1}<div class="input-group compact"><label for="extra1">{settings.extra1}</label><input id="extra1" maxlength="60" bind:value={draft.extra1} /></div>{/if}
        {#if settings.extra2}<div class="input-group compact"><label for="extra2">{settings.extra2}</label><input id="extra2" maxlength="60" bind:value={draft.extra2} /></div>{/if}
        {#if settings.extra3}<div class="input-group compact"><label for="extra3">{settings.extra3}</label><input id="extra3" maxlength="60" bind:value={draft.extra3} /></div>{/if}
        {#if settings.extra4}<div class="input-group compact"><label for="extra4">{settings.extra4}</label><input id="extra4" maxlength="60" bind:value={draft.extra4} /></div>{/if}
      </div>
    {/if}

    {#if settings.report1 || settings.report2 || settings.report3 || settings.report4 || settings.report5 || settings.report6}
      <div class="divider"></div>
      <fieldset class="report-box">
        <legend>Reports</legend>
        <div class="report-columns">
          <div>
            {#if settings.report1}<label><input type="checkbox" bind:checked={draft.report1} /><span>{settings.report1}</span></label>{/if}
            {#if settings.report2}<label><input type="checkbox" bind:checked={draft.report2} /><span>{settings.report2}</span></label>{/if}
            {#if settings.report3}<label><input type="checkbox" bind:checked={draft.report3} /><span>{settings.report3}</span></label>{/if}
          </div>
          <div>
            {#if settings.report4}<label><input type="checkbox" bind:checked={draft.report4} /><span>{settings.report4}</span></label>{/if}
            {#if settings.report5}<label><input type="checkbox" bind:checked={draft.report5} /><span>{settings.report5}</span></label>{/if}
            {#if settings.report6}<label><input type="checkbox" bind:checked={draft.report6} /><span>{settings.report6}</span></label>{/if}
          </div>
        </div>
      </fieldset>
    {/if}

    {#if settings.showQslInfo}
      <div class="divider"></div>
      <fieldset class="qsl-box">
        <legend>QSL</legend>
        <div class="qsl-grid">
          <div class="input-group compact"><label for="qsl-description">QSL Info</label><input id="qsl-description" maxlength="500" bind:value={draft.qslDescription} /></div>
          <label class="check-line"><input type="checkbox" checked={Boolean(draft.dateRcvd)} onchange={(e) => {
            const checked = e.currentTarget.checked;
            if (checked) {
              if (!draft.dateRcvd) draft.dateRcvd = todayUTC();
            } else {
              draft.dateRcvd = "";
            }
            draft.qslPaper = checked ? 1 : 0;
          }} /><span>Paper QSL</span></label>
          <label class="check-line"><input type="checkbox" bind:checked={draft.qslEmail} /><span>Electronic QSL</span></label>
          <div class="input-group compact"><label for="qsl-date-sent">Date Sent</label><div class="date-field"><DateField id="qsl-date-sent" value={draft.dateSent} onChange={(iso) => (draft.dateSent = iso)} ariaLabel="Choose QSL sent date" /></div></div>
          <div class="input-group compact"><label for="qsl-date-rcvd">Date Received</label><div class="date-field"><DateField id="qsl-date-rcvd" value={draft.dateRcvd} onChange={(iso) => { draft.dateRcvd = iso; draft.qslPaper = iso ? 1 : 0; }} ariaLabel="Choose QSL received date" /></div></div>
        </div>
      </fieldset>
    {/if}

    <details class="technical-box">
      <summary>Technical &amp; verification details</summary>
      <div class="technical-grid">
        <div class="input-group compact"><label for="log-receiver">Receiver</label><input id="log-receiver" maxlength="15" bind:value={draft.receiver} list="choices-receiver" /></div>
        <div class="input-group compact"><label for="log-antenna">Antenna</label><input id="log-antenna" maxlength="15" bind:value={draft.antenna} list="choices-antenna" /></div>
        <div class="input-group compact"><label for="log-heardfrom">Heard From</label><input id="log-heardfrom" maxlength="15" bind:value={draft.listeningFrom} list="choices-location" /></div>
        <div class="input-group compact"><label for="log-postage">Postage</label><input id="log-postage" maxlength="15" bind:value={draft.postage} list="choices-postage" /></div>
        <div class="input-group compact"><label for="log-veritype">Verification Type</label><input id="log-veritype" maxlength="15" bind:value={draft.veriType} list="choices-veritype" /></div>
        <div class="input-group compact"><label for="log-verisigner">Veri Signer</label><input id="log-verisigner" maxlength="20" bind:value={draft.veriSigner} /></div>
        <div class="input-group compact"><label for="log-enclosures">Enclosures</label><input id="log-enclosures" maxlength="60" bind:value={draft.enclosures} /></div>
        <div class="input-group compact"><label for="log-followup">Follow-up</label><input id="log-followup" maxlength="20" bind:value={draft.followup} /></div>
      </div>
    </details>

    <datalist id="choices-receiver">{#each choicesFor("Receiver") as item}<option value={item}></option>{/each}</datalist>
    <datalist id="choices-antenna">{#each choicesFor("Antenna") as item}<option value={item}></option>{/each}</datalist>
    <datalist id="choices-location">{#each choicesFor("Location") as item}<option value={item}></option>{/each}</datalist>
    <datalist id="choices-veritype">{#each choicesFor("VeriType") as item}<option value={item}></option>{/each}</datalist>
    <datalist id="choices-postage">{#each choicesFor("Postage") as item}<option value={item}></option>{/each}</datalist>

    <div class="button-group">
      <button type="button" onclick={resetForm} disabled={saving}>Clear</button>
      <div class="right-buttons">
        <button type="button" onclick={closeWindow} disabled={saving}>Close</button>
        <button type="button" class="primary-submit" onclick={submit} disabled={!canSubmit}>
          {saving ? (isEdit ? "Updating..." : "Adding...") : (isEdit ? "Update Logging" : "Add Logging")}
        </button>
      </div>
    </div>
  </div>

  {#if stationDialog}
    <div class="dialog-backdrop">
      <div class="dialog station-dialog" role="dialog" aria-modal="true" aria-labelledby="station-dialog-title">
        <h2 id="station-dialog-title">Add Station</h2>
        <div class="dialog-form">
          <div class="input-group">
            <label for="new-station-name">Name:</label>
            <input id="new-station-name" type="text" maxlength="40" bind:value={stationDialog.name} />
          </div>
          <div class="input-group">
            <label for="new-station-country">Country:</label>
            <div class="station-country-row">
              <SpecialComboBox
                id="new-station-country"
                bind:this={stationCountryCombo}
                bind:value={stationDialog.countryText}
                items={stationCountryOptions}
                getKey={(c) => c.id}
                getLabel={(c) => c.name}
                getMeta={(c) => c.utility ? "Utility" : (c.continent || "")}
                getFilterText={(c) => [c.name, ...(c.aliases || []), c.continent || ""].join(" ")}
                placeholder={stationDialog.utility ? "" : "Type a NASWA country or alias..."}
                ariaLabel="Station country"
                ariaInvalid={rawStationCountryInvalid(stationDialog.countryText)}
                maxlength="80"
                emptyText="No matching countries"
                onSelect={selectStationCountry}
                onInput={handleStationCountryInput}
              />
              {#if stationDialog.utility}
                <button type="button" class="plus-button country-add-button" title="Add utility country" aria-label="Add utility country" onclick={openCountryDialog}>+</button>
              {/if}
            </div>
          </div>
          {#if !stationDialog.utility}
            <div class="input-group">
              <label for="new-station-map-country">Map to:</label>
              <SpecialComboBox
                id="new-station-map-country"
                bind:value={stationDialog.mapCountryText}
                items={sortedCountries}
                getKey={(c) => c.id}
                getLabel={(c) => c.name}
                getMeta={(c) => c.continent || ""}
                getFilterText={(c) => [c.name, ...(c.aliases || []), c.continent || ""].join(" ")}
                placeholder="Type or choose a country..."
                ariaLabel="Map country to"
                maxlength="80"
                emptyText="No matching countries"
                onSelect={selectMapCountry}
                onInput={handleMapCountryInput}
              />
            </div>
          {/if}
          {#if rawStationCountryInvalid(stationDialog.countryText)}
            {#if stationDialog.utility}
              <p class="dialog-hint warn">“{stationDialog.countryText}” is not in the country list. Use + to add it as a utility country.</p>
            {:else}
              <p class="dialog-hint warn">“{stationDialog.countryText}” does not match a country. Choose the country it maps to; this match is saved for future use.</p>
            {/if}
          {:else if stationDialogMatch}
            <p class="dialog-hint ok">{stationDialogMatch.utility ? "Utility country" : "NASWA country"}: {stationDialogMatch.name}</p>
          {/if}
          <label class="check-line"><input type="checkbox" checked={stationDialog.utility} onchange={(e) => setUtilityStation(e.currentTarget.checked)} /><span>Utility Station</span></label>
          <label class="check-line"><input type="checkbox" bind:checked={stationDialog.stationTime} /><span>Station time broadcast</span></label>
          <label class="check-line"><input type="checkbox" bind:checked={stationDialog.stationReligious} /><span>Religious station</span></label>
          {#if stationDialog.error}<p class="dialog-error">{stationDialog.error}</p>{/if}
        </div>
        <div class="dialog-buttons">
          <button type="button" onclick={() => (stationDialog = null)} disabled={stationDialog.saving}>Cancel</button>
          <button type="button" onclick={saveStationDialog} disabled={stationDialog.saving}>{stationDialog.saving ? "Adding…" : "Add"}</button>
        </div>
      </div>
    </div>
  {/if}

  {#if countryDialog}
    <div class="dialog-backdrop country-dialog-backdrop">
      <div class="dialog country-dialog" role="dialog" aria-modal="true" aria-labelledby="country-dialog-title">
        <h2 id="country-dialog-title">Add Utility Country</h2>
        <div class="dialog-form">
          <div class="input-group">
            <label for="new-utility-country-name">Name:</label>
            <input id="new-utility-country-name" type="text" maxlength="80" bind:value={countryDialog.name} />
          </div>
          <div class="input-group">
            <label for="new-utility-country-continent">Continent:</label>
            <SpecialComboBox
              id="new-utility-country-continent"
              bind:value={countryDialog.continent}
              items={continentOptions}
              getLabel={(name) => name}
              getKey={(name) => name}
              getFilterText={(name) => name}
              placeholder="Type or choose a continent..."
              ariaLabel="Continent"
              maxlength="40"
              emptyText="No matching continents"
            />
          </div>
          <div class="input-group">
            <label for="new-utility-country-map">Map Country:</label>
            <SpecialComboBox
              id="new-utility-country-map"
              bind:value={countryDialog.mapCountry}
              items={mapCountryOptions}
              getLabel={(name) => name}
              getKey={(name) => name}
              getFilterText={(name) => name}
              placeholder="Type or choose a map country..."
              ariaLabel="Map country"
              maxlength="80"
              emptyText="No matching map countries"
            />
          </div>
          {#if countryDialog.error}<p class="dialog-error">{countryDialog.error}</p>{/if}
        </div>
        <div class="dialog-buttons">
          <button type="button" onclick={() => (countryDialog = null)} disabled={countryDialog.saving}>Cancel</button>
          <button type="button" onclick={saveCountryDialog} disabled={countryDialog.saving}>{countryDialog.saving ? "Adding…" : "Add"}</button>
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .add-logging-window { height: 100%; overflow-y: auto; padding: 10px 14px; box-sizing: border-box; background: var(--bg); color: var(--fg); display: flex; flex-direction: column; gap: 8px; }
  .error-banner { align-self: flex-start; display: inline-flex; gap: 10px; align-items: center; background: var(--danger); color: #fff; border: none; padding: 5px 10px; border-radius: 4px; font-weight: 600; }
  .form-card { background: var(--bg-alt); border: 2px solid var(--accent); border-radius: 10px; box-shadow: 0 6px 12px rgba(0,0,0,0.3); padding: 8px 8px 0; display: flex; flex-direction: column; gap: 6px; }
  .form-row.compact-line { display: grid; grid-template-columns: 110px 72px 72px 105px minmax(170px,1.35fr) minmax(150px,1.1fr) 95px; gap: 10px; align-items: end; padding: 4px 6px 4px 42px; position: relative; margin-bottom: 4px; }
  .clock-container { position: absolute; left: 0; top: 8px; }
  .clock-button { width: 34px; height: 34px; padding: 0; border-radius: 50%; border: 2px solid var(--accent); background: var(--bg-header); color: var(--accent); display: grid; place-items: center; transition: transform 0.15s; }
  .clock-button:hover { transform: scale(1.1); }
  .clock-button.stopped { border-color: var(--danger); color: var(--danger); }
  .input-group { display: flex; flex-direction: column; gap: 3px; min-width: 0; position: relative; }
  .input-group > label { font-size: 0.8rem; font-weight: 400; color: var(--accent); margin-bottom: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .req { color: var(--danger); }
  .input-group input, .input-group select, .input-group textarea {
    box-sizing: border-box; height: 1.4rem; padding: 2px 7px; font-size: 11pt; font-weight: 400;
    color: var(--fg); background: var(--bg-header); border: 1px solid var(--border); border-radius: 4px; min-width: 0; transition: all 0.3s;
  }
  .input-group textarea { height: auto; min-height: 50px; max-height: 90px; resize: vertical; line-height: 1.35; }
  .input-group input:focus, .input-group select:focus, .input-group textarea:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 2px var(--focus-ring); }
  .input-group select { padding-right: 28px; appearance: none; background-image: var(--select-arrow); background-repeat: no-repeat; background-position: right 10px center; }
  .date-group :global(.date-wrap input) { font-size: 0.8rem; }
  .combobox-row { display: flex; gap: 4px; align-items: center; }
  .combobox { position: relative; flex: 1; min-width: 0; display: flex; align-items: center; }
  .station-combo input { padding-left: 25px; width: 100%; }
  .country-readonly { cursor: default; background: var(--bg-panel) !important; color: var(--fg) !important; }
  .field-icon { position: absolute; left: 6px; font-size: 0.8rem; pointer-events: none; opacity: 0.85; }
  .combobox-list { position: absolute; left: 0; right: 0; top: calc(100% + 3px); z-index: 1000; max-height: 220px; overflow-y: auto; margin: 0; padding: 2px 0; list-style: none; background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 4px; box-shadow: 0 8px 20px rgba(0,0,0,0.45); }
  .combobox-list li { display: flex; justify-content: space-between; gap: 8px; padding: 4px 8px; font-size: 0.8rem; color: var(--fg); cursor: pointer; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .combobox-list li.active, .combobox-list li:hover { background: var(--bg-header); }
  .combobox-list li.no-match { font-style: italic; color: var(--fg-dim); cursor: default; }
  .opt-meta { color: var(--fg-dim); font-size: 0.72rem; }
  .plus-button { width: 1.4rem; height: 1.4rem; padding: 0; line-height: 1; font-size: 1rem; font-weight: 700; flex: 0 0 auto; }
  .radio-note { position: absolute; right: 2px; top: 0; font-size: 0.6rem; color: var(--success-fg); opacity: 0.85; pointer-events: none; }
  .second-row { display: grid; grid-template-columns: minmax(0,1fr) 330px; gap: 12px; padding: 0 6px; }
  .notes-group .char-count { align-self: flex-end; font-size: 0.7rem; font-weight: 500; color: var(--fg-dim); }
  .side-fields { display: flex; flex-direction: column; gap: 4px; }
  .side-row { display: grid; grid-template-columns: 1fr 100px; gap: 8px; }
  .side-row.single { grid-template-columns: 1fr; }
  .side-row.two { grid-template-columns: 1fr 1fr; }
  .band-note { font-size: 0.75rem; color: var(--fg-dim); }
  .divider { height: 1px; background: var(--border-strong); margin: 2px 6px; }
  .extra-grid { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 6px 20px; padding: 0 6px 4px; }
  .report-box, .qsl-box { border: 1px solid var(--accent); border-radius: 4px; background: var(--bg-header); padding: 6px 8px; margin: 0 6px; font-size: 0.8rem; }
  .report-box legend, .qsl-box legend { font-size: 0.8rem; color: var(--accent); padding: 0 4px; }
  .report-columns { display: grid; grid-template-columns: 1fr 1fr; gap: 4px 14px; }
  .report-columns label, .check-line { display: flex; align-items: flex-start; gap: 6px; font-size: 0.8rem; color: var(--accent); line-height: 1.15; cursor: pointer; }
  .report-columns input, .check-line input { width: 15px; height: 15px; margin: 0; accent-color: var(--accent); padding: 0; }
  .qsl-grid { display: grid; grid-template-columns: repeat(3, minmax(0,1fr)); gap: 6px 12px; align-items: end; }
  .qsl-grid .check-line { height: 1.4rem; align-items: center; }
  .technical-box { margin: 2px 6px 0; border: 1px solid var(--border-strong); border-radius: 4px; padding: 4px 8px; }
  .technical-box summary { font-size: 0.8rem; color: var(--accent); cursor: pointer; }
  .technical-grid { display: grid; grid-template-columns: repeat(4, minmax(0,1fr)); gap: 6px 12px; padding-top: 6px; }
  .button-group { display: flex; justify-content: space-between; align-items: center; gap: 8px; border-top: 1px solid var(--border-strong); margin: 6px 4px 0; padding: 6px 0 8px; }
  .right-buttons { display: flex; gap: 8px; }
  .dialog-backdrop { position: fixed; inset: 0; z-index: 300; background: rgba(0,0,0,0.55); display: grid; place-items: center; }
  .dialog { width: 340px; max-width: 90vw; background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 8px; padding: 16px; box-shadow: 0 8px 24px rgba(0,0,0,0.45); display: flex; flex-direction: column; gap: 10px; color: var(--fg); }
  .dialog h2 { margin: 0; font-size: 13pt; color: var(--accent); }
  .dialog-form { display: flex; flex-direction: column; gap: 8px; }
  .dialog-form .input-group label { min-width: 110px; }
  .dialog-form .input-group { display: grid; grid-template-columns: 110px 1fr; align-items: center; gap: 8px; }
  .station-country-row { display: flex; align-items: center; gap: 4px; min-width: 0; }
  .country-add-button { flex: 0 0 auto; }
  .country-dialog-backdrop { z-index: 340; }
  .dialog-buttons { display: flex; justify-content: flex-end; gap: 8px; margin-top: 4px; }
  .dialog-error { color: var(--danger); font-size: 0.8rem; margin: 0; }
  .dialog-hint { margin: 0; font-size: 0.75rem; line-height: 1.3; }
  .dialog-hint.ok { color: var(--success-fg); }
  .dialog-hint.warn { color: var(--danger); }
  .dialog-message { margin: 0; font-size: 10pt; }
  .dialog-detail { margin: 0; font-size: 9pt; color: var(--fg-dim); }
  :global(html.theme-light) .form-card, :global(html.theme-light) .form-card label, :global(html.theme-light) .form-card span,
  :global(html.theme-light) .form-card input, :global(html.theme-light) .form-card select, :global(html.theme-light) .form-card textarea { color: #000 !important; }
  :global(html.theme-light) .form-card .input-group > label,
  :global(html.theme-light) .form-card .report-box legend, :global(html.theme-light) .form-card .qsl-box legend { color: var(--accent) !important; }
</style>
