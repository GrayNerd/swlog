<script>
  import { onMount, onDestroy, tick } from "svelte";
  import { Events, Window } from "@wailsio/runtime";
  import * as LogService from "../../bindings/swlog/logservice.js";
  import { TabulatorFull as Tabulator } from "tabulator-tables";
  import { applyTheme } from "./theme.js";
  import { dateFormat, formatDate, setDateFormat, todayUTC } from "./dateformat.js";
  import { formatShortFrequency, formatTimeCell } from "./format.js";
  import DateField from "./DateField.svelte";

  const DEFAULT_VISIBLE = new Set(["date", "timeUtc", "endTime", "frequency", "station", "country"]);
  const MONTH_NAMES = ["January","February","March","April","May","June","July","August","September","October","November","December"];

  let entries = $state([]);
  let loading = $state(true);
  let settings = $state({ logbookMode: "dynamic", logbookFormats: [], extra1: "", extra2: "", extra3: "", extra4: "", report1: "", report2: "", report3: "", report4: "", report5: "", report6: "" });
  let layout = $state({ columns: [], sorters: [] });
  let visibleFields = $state(new Set(DEFAULT_VISIBLE));
  let startDate = $state("");
  let endDate = $state("");
  let columnsMenu = $state(null);
  let columnsMenuEl;
  let tableEl;
  let table = null;
  let building = false;
  let restoreGuard = false;
  let mode = $state("dynamic");
  let startTimer, endTimer;
  let printFormat = $state("");
  let printError = $state("");
  let printing = $state(false);
  let printLines = $state([]);
  let printCols = $derived(printLines.length ? Math.max(1, printLines[0].columns.length) : 1);
  let printGrid = $derived(printCols > 1 ? `repeat(${printCols - 1}, max-content) minmax(0, 1fr)` : "minmax(0, 1fr)");
  let contextMenu = $state(null);
  let confirmDelete = $state(null);
  let deleting = $state(false);
  let isDev = $state(false);
  let unsubs = [];
  let firstLoadDone = false;

  function extraLabels() {
    return [settings.extra1, settings.extra2, settings.extra3, settings.extra4].map((s) => String(s || "").trim());
  }
  function reportLabels() {
    return [settings.report1, settings.report2, settings.report3, settings.report4, settings.report5, settings.report6].map((s) => String(s || "").trim());
  }

  function catalog() {
    const cols = [
      { title: "Date", field: "date", width: 100, minWidth: 90, maxWidth: 120, hozAlign: "center", formatter: (c) => formatDate(c.getValue(), $dateFormat) },
      { title: "Start Time", field: "timeUtc", width: 110, minWidth: 90, maxWidth: 130, hozAlign: "center", formatter: (c) => formatTimeCell(c.getValue()) },
      { title: "End Time", field: "endTime", width: 110, minWidth: 90, maxWidth: 130, hozAlign: "center", formatter: (c) => formatTimeCell(c.getValue()) },
      { title: "Freq", field: "frequency", width: 80, minWidth: 70, maxWidth: 110, hozAlign: "right", sorter: "number", formatter: (c) => formatShortFrequency(Number(c.getValue())) },
      { title: "Station", field: "station", widthGrow: 2, minWidth: 150, hozAlign: "left" },
      { title: "Country", field: "country", widthGrow: 2, minWidth: 140, hozAlign: "left" },
      { title: "Continent", field: "continent", widthGrow: 1, minWidth: 100, maxWidth: 150, hozAlign: "left" },
      { title: "Mode", field: "mode", width: 80, minWidth: 70, hozAlign: "center" },
      { title: "Signal", field: "signal", width: 90, minWidth: 75, hozAlign: "center" },
      { title: "Language", field: "language", width: 100, minWidth: 85, hozAlign: "left" },
      { title: "Receiver", field: "receiver", widthGrow: 1, minWidth: 100, hozAlign: "left" },
      { title: "Antenna", field: "antenna", widthGrow: 1, minWidth: 100, hozAlign: "left" },
      { title: "Heard From", field: "listeningFrom", widthGrow: 1, minWidth: 100, hozAlign: "left" },
      { title: "QSL Description", field: "qslDescription", widthGrow: 1, minWidth: 130, hozAlign: "left" },
      { title: "QSL Sent", field: "qslSent", width: 90, minWidth: 75, hozAlign: "center", tickBox: true },
      { title: "Request Type", field: "qslReqType", width: 110, minWidth: 90, hozAlign: "left" },
      { title: "Date Sent", field: "dateSent", width: 100, minWidth: 90, hozAlign: "center", formatter: (c) => c.getValue() ? formatDate(c.getValue(), $dateFormat) : "" },
      { title: "QSL Rcvd", field: "qslRcvd", width: 90, minWidth: 75, hozAlign: "center", tickBox: true },
      { title: "Response Type", field: "qslResponseType", width: 115, minWidth: 95, hozAlign: "left" },
      { title: "Date Rcvd", field: "dateRcvd", width: 100, minWidth: 90, hozAlign: "center", formatter: (c) => c.getValue() ? formatDate(c.getValue(), $dateFormat) : "" },
      { title: "QSL Attachment", field: "hasQslAttach", width: 110, minWidth: 90, hozAlign: "center", tickBox: true },
      { title: "Audio Attachment", field: "hasAudioAttach", width: 115, minWidth: 95, hozAlign: "center", tickBox: true },
      { title: "Verification Type", field: "veriType", widthGrow: 1, minWidth: 110, hozAlign: "left" },
      { title: "Veri Signer", field: "veriSigner", widthGrow: 1, minWidth: 110, hozAlign: "left" },
      { title: "Postage", field: "postage", width: 85, minWidth: 70, hozAlign: "left" },
      { title: "Enclosures", field: "enclosures", widthGrow: 1, minWidth: 110, hozAlign: "left" },
      { title: "Follow-up", field: "followup", width: 95, minWidth: 80, hozAlign: "center" },
      { title: "Notes", field: "notes", widthGrow: 2, minWidth: 130, hozAlign: "left" },
      { title: "Created At", field: "createdAt", widthGrow: 1, minWidth: 140, hozAlign: "left" },
      { title: "Updated At", field: "updatedAt", widthGrow: 1, minWidth: 140, hozAlign: "left" },
    ];
    const ex = extraLabels();
    ex.forEach((label, i) => {
      if (label) cols.push({ title: label, field: `extra${i + 1}`, widthGrow: 1, minWidth: 95, hozAlign: "left" });
    });
    const rp = reportLabels();
    rp.forEach((label, i) => {
      if (label) cols.push({ title: label, field: `report${i + 1}`, width: 95, minWidth: 80, hozAlign: "center", tickBox: true });
    });
    return cols;
  }

  function boolFormatter(cell) {
    const checked = Number(cell.getValue()) ? " checked" : "";
    return `<input type="checkbox" class="logbook-boolean" disabled${checked} />`;
  }

  function textHeaderFilter(el, onRendered, success, cancel) {
    const input = document.createElement("input");
    input.type = "text";
    input.placeholder = "Filter";
    input.autocomplete = "off";
    input.spellcheck = false;
    let timer = null;
    const apply = (delay) => {
      clearTimeout(timer);
      timer = setTimeout(() => success(input.value), delay);
    };
    input.addEventListener("input", () => apply(input.value === "" ? 0 : 250));
    input.addEventListener("search", () => apply(0));
    input.addEventListener("change", () => apply(0));
    input.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && input.value !== "") {
        e.preventDefault();
        e.stopPropagation();
        input.value = "";
        apply(0);
      }
    });
    // Tabulator reads the initial type to choose partial ("like") matching.
    // Switch to a search input afterward so the native clear button works.
    setTimeout(() => { input.type = "search"; }, 0);
    return input;
  }

  function boolHeaderFilter(el, onRendered, success, cancel) {
    const wrap = document.createElement("span");
    wrap.className = "logbook-bool-filter";
    const input = document.createElement("input");
    input.type = "checkbox";
    input.title = "Show only rows with this column ticked";
    input.setAttribute("aria-label", "Show only rows with this column ticked");
    input.addEventListener("click", (e) => e.stopPropagation());
    input.addEventListener("mousedown", (e) => e.stopPropagation());
    input.addEventListener("change", () => {
      success(input.checked ? "checked" : "");
    });
    wrap.appendChild(input);
    return wrap;
  }

  function boolFilter(filterVal, rowVal) {
    const search = String(filterVal ?? "").trim().toLowerCase();
    if (!search) return true;
    const checked = Boolean(Number(rowVal));
    if (search === "checked") return checked;
    const value = checked ? "checked yes true 1" : "unchecked no false 0";
    return value.split(" ").includes(search);
  }

  function buildColumns() {
    const cat = catalog();
    const saved = new Map((layout.columns || []).map((c) => [c.field, c]));
    const fields = new Set(cat.map((c) => c.field));
    const order = [];
    for (const c of layout.columns || []) if (fields.has(c.field)) order.push(c.field);
    for (const c of cat) if (!order.includes(c.field)) order.push(c.field);
    const byField = new Map(cat.map((c) => [c.field, c]));
    const persistent = mode === "persistent";
    return order.map((field) => {
      const base = { ...byField.get(field) };
      const savedCol = saved.get(field);
      const isBool = Boolean(base.tickBox);
      delete base.tickBox;
      const col = {
        ...base,
        headerHozAlign: "center",
        headerFilter: isBool ? boolHeaderFilter : textHeaderFilter,
        ...(isBool ? { headerFilterLiveFilter: false, headerFilterFunc: boolFilter } : {}),
        visible: visibleFields.has(field),
        ...(isBool ? { formatter: boolFormatter, sorter: "number" } : {}),
      };
      if (persistent) {
        delete col.widthGrow;
        delete col.maxWidth;
        col.resizable = true;
        col.width = savedCol?.width || base.width || base.minWidth || 80;
        col.minWidth = base.minWidth || 40;
      } else {
        col.resizable = false;
        col.width = base.width;
        col.minWidth = base.minWidth;
        col.maxWidth = base.maxWidth;
        if (base.widthGrow) col.widthGrow = base.widthGrow;
      }
      return col;
    });
  }

  function activeTableRows() {
    if (!table) return [];
    try {
      return table.getRows().map((r) => r.getData()).filter((row) => {
        if (startDate && row.date < startDate) return false;
        if (endDate && row.date > endDate) return false;
        return true;
      });
    } catch (err) { return []; }
  }

  function applyDateFilter() {
    if (!table) return;
    const s = startDate, e = endDate;
    table.setFilter((data) => (!s || data.date >= s) && (!e || data.date <= e));
  }

  function persistLayout() {
    if (!table || building) return;
    const captured = [];
    try {
      for (const col of table.getColumns()) {
        const field = col.getField();
        if (!field) continue;
        captured.push({ field, width: Math.round(col.getWidth() || 0), hidden: !visibleFields.has(field) });
      }
    } catch (err) { /* ignore */ }
    let sorters = [];
    try {
      sorters = table.getSorters().map((s) => ({ field: typeof s.field === "string" ? s.field : s.column?.getField?.() || "", dir: s.dir })).filter((s) => s.field && (s.dir === "asc" || s.dir === "desc"));
    } catch (err) { /* ignore */ }
    const keep = new Map(captured.map((c) => [c.field, c]));
    const ordered = [];
    for (const c of captured) ordered.push(c);
    // include hidden columns not currently rendered? Tabulator includes hidden columns by default
    const next = { columns: ordered, sorters };
    layout = next;
    LogService.SaveLogbookLayout(next).catch(() => {});
  }

  async function buildTable() {
    if (!tableEl) return;
    building = true;
    if (table) { try { table.destroy(); } catch (err) {} table = null; }
    await tick();
    const persistent = mode === "persistent";
    const columns = buildColumns();
    table = new Tabulator(tableEl, {
      data: entries,
      layout: "fitColumns",
      responsiveLayout: persistent ? false : "hide",
      movableColumns: persistent,
      columnDefaults: { resizable: persistent },
      placeholder: "No loggings match the current filters.",
      height: "100%",
      columns,
      initialSort: layout.sorters?.length ? layout.sorters.map((s) => ({ column: s.field, dir: s.dir })) : [{ column: "date", dir: "desc" }, { column: "timeUtc", dir: "desc" }],
    });
    table.on("rowDblClick", (e, row) => { const data = row.getData(); if (data?.id) LogService.ShowAddLoggingWindow(data.id); });
    table.on("rowContext", (e, row) => {
      e.preventDefault();
      const data = row.getData();
      columnsMenu = null;
      contextMenu = { x: e.clientX, y: e.clientY, entry: data };
      row.getElement()?.classList.add("context-row");
    });
    table.on("rowMouseEnter", () => {});
    table.on("tableBuilt", () => { building = false; applyDateFilter(); });
    table.on("columnMoved", () => { if (!building) persistLayout(); });
    table.on("columnResized", () => { if (!building) persistLayout(); });
    table.on("dataSorted", () => { if (!building) persistLayout(); });
    setTimeout(() => { building = false; applyDateFilter(); }, 50);
  }

  async function loadEntries() {
    try {
      const list = await LogService.ListEntries({ search: "", band: "all", mode: "all", country: "all", sort: "newest" });
      entries = list || [];
      if (table) { building = true; table.replaceData(entries).then(() => { building = false; applyDateFilter(); }).catch(() => { building = false; }); }
      if (!firstLoadDone && entries.length) {
        const dates = entries.map((e) => e.date).filter(Boolean).sort();
        if (dates.length) {
          if (!startDate) startDate = dates[0];
          if (!endDate) endDate = dates[dates.length - 1];
        }
      }
      firstLoadDone = true;
    } catch (err) {
      console.error(err);
    } finally {
      loading = false;
    }
  }

  function openColumnsMenu(x, y) {
    const menuWidth = 210;
    const menuHeight = Math.min(340, catalog().length * 24 + 32);
    const left = Math.min(x, Math.max(4, window.innerWidth - menuWidth - 8));
    const top = Math.min(y, Math.max(4, window.innerHeight - menuHeight - 8));
    contextMenu = null;
    columnsMenu = { x: Math.max(4, left), y: Math.max(4, top) };
  }

  function handleTableContextMenu(e) {
    const target = e.target instanceof Element ? e.target : null;
    if (!target?.closest(".tabulator-header")) return;
    e.preventDefault();
    e.stopPropagation();
    openColumnsMenu(e.clientX, e.clientY);
  }

  function toggleColumn(field) {
    const next = new Set(visibleFields);
    if (next.has(field)) next.delete(field); else next.add(field);
    visibleFields = next;
    persistLayout();
    buildTable();
  }

  function onStartDate(iso) {
    startDate = iso || "";
    clearTimeout(startTimer);
    startTimer = setTimeout(applyDateFilter, 300);
  }
  function onEndDate(iso) {
    endDate = iso || "";
    clearTimeout(endTimer);
    endTimer = setTimeout(applyDateFilter, 300);
  }

  async function doPrint() {
    printError = "";
    if (!printFormat) { printError = "Choose a logbook format first."; return; }
    if (printing) return;
    printing = true;
    try {
      const rows = activeTableRows();
      const ids = rows.map((r) => r.id);
      if (!ids.length) throw new Error("No loggings match the current filters.");
      const report = await LogService.GenerateLogbookReport(printFormat, ids);
      printLines = report?.items || [];
      await tick();
      await LogService.PrintLogbook();
    } catch (err) {
      printError = (err && err.message) || String(err);
    } finally {
      printing = false;
    }
  }

  async function confirmDeleteEntry() {
    if (!confirmDelete || deleting) return;
    deleting = true;
    try {
      await LogService.DeleteEntry(confirmDelete.id);
      confirmDelete = null;
      await loadEntries();
    } catch (err) {
      printError = (err && err.message) || String(err);
    } finally {
      deleting = false;
    }
  }

  function handleWindowClick(e) {
    if (contextMenu) contextMenu = null;
    if (columnsMenu && columnsMenuEl && !columnsMenuEl.contains(e.target)) columnsMenu = null;
  }
  function handleKey(e) {
    if (e.key !== "Escape") return;
    if (confirmDelete) { confirmDelete = null; return; }
    if (contextMenu) { contextMenu = null; return; }
    if (columnsMenu) { columnsMenu = null; }
  }

  onMount(async () => {
    LogService.IsDevelopment().then((v) => { isDev = Boolean(v); }).catch(() => {});
    unsubs.push(Events.On("themeChanged", (e) => applyTheme(e.data)));
    unsubs.push(Events.On("dateFormatChanged", (e) => { setDateFormat(e.data); if (table) { try { table.redraw(); } catch (err) {} } }));
    unsubs.push(Events.On("logbookModeChanged", (e) => { mode = e.data === "persistent" ? "persistent" : "dynamic"; if (table) buildTable(); }));
    unsubs.push(Events.On("loggingsChanged", () => loadEntries()));
    try {
      const [s, l] = await Promise.all([LogService.GetSettings(), LogService.GetLogbookLayout()]);
      settings = { ...settings, ...(s || {}) };
      setDateFormat(settings.dateFormat);
      mode = settings.logbookMode === "persistent" ? "persistent" : "dynamic";
      const formats = (settings.logbookFormats || []).filter((f) => String(f?.name || "").trim());
      printFormat = formats.length ? formats[0].name : "";
      const savedCols = l?.columns || [];
      layout = { columns: savedCols, sorters: l?.sorters || [] };
      if (savedCols.length) {
        const hidden = new Map(savedCols.map((c) => [c.field, c.hidden]));
        const next = new Set();
        for (const c of catalog()) {
          if (hidden.has(c.field)) { if (!hidden.get(c.field)) next.add(c.field); }
          else if (DEFAULT_VISIBLE.has(c.field)) next.add(c.field);
        }
        visibleFields = next.size ? next : new Set(DEFAULT_VISIBLE);
      }
    } catch (err) { console.error(err); }
    await loadEntries();
    await buildTable();
    if (startDate) startDate = startDate;
  });

  onDestroy(() => {
    clearTimeout(startTimer); clearTimeout(endTimer);
    for (const u of unsubs) { try { u && u(); } catch (err) {} }
    if (table) { try { table.destroy(); } catch (err) {} }
  });

  $effect(() => {
    // re-apply date filter when bounds change
    startDate; endDate;
    applyDateFilter();
  });
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleKey} />

<div class="logbook-window">
  <div class="logbook-controls">
    <fieldset class="control-fieldset">
      <legend>Filter</legend>
      <div class="control-row">
        <div class="field-stack">
          <label for="filter-start">Start Date</label>
          <div class="date-field"><DateField id="filter-start" value={startDate} onChange={onStartDate} ariaLabel="Choose start date" /></div>
        </div>
        <div class="field-stack">
          <label for="filter-end">End Date</label>
          <div class="date-field"><DateField id="filter-end" value={endDate} onChange={onEndDate} ariaLabel="Choose end date" /></div>
        </div>
      </div>
    </fieldset>

    <fieldset class="control-fieldset print-fieldset">
      <legend>Print</legend>
      <div class="field-stack">
        <label for="logbook-format">Logbook Format</label>
        <select id="logbook-format" bind:value={printFormat} disabled={!settings.logbookFormats?.length}>
          {#if !(settings.logbookFormats || []).some((f) => String(f?.name || "").trim())}
            <option value="">No formats defined</option>
          {:else}
            {#each (settings.logbookFormats || []).filter((f) => String(f?.name || "").trim()) as fmt (fmt.name)}
              <option value={fmt.name}>{fmt.name}</option>
            {/each}
          {/if}
        </select>
        <button type="button" class="compact-button" onclick={doPrint} disabled={printing || !printFormat}>{printing ? "Printing…" : "Print"}</button>
      </div>
      {#if printError}<p class="print-error">{printError}</p>{/if}
    </fieldset>
    {#if isDev}<div class="dev-watermark" aria-label="Development build watermark">DEV BUILD</div>{/if}
  </div>

  <div class="card table-card">
    {#if loading}
      <div class="loading">Loading logbook…</div>
    {:else}
      <div class="logbook-table" bind:this={tableEl} oncontextmenu={handleTableContextMenu}></div>
    {/if}
  </div>

  {#if columnsMenu}
    <div class="columns-menu column-picker" bind:this={columnsMenuEl} style={`left:${columnsMenu.x}px; top:${columnsMenu.y}px;`} role="menu" aria-label="Visible columns">
      <div class="columns-menu-title">Columns</div>
      {#each catalog() as c (c.field)}
        <label class="column-option">
          <input type="checkbox" checked={visibleFields.has(c.field)} onchange={() => toggleColumn(c.field)} />
          <span>{c.title}</span>
        </label>
      {/each}
    </div>
  {/if}

  {#if contextMenu}
    <div class="context-menu" style={`left:${contextMenu.x}px; top:${contextMenu.y}px;`} role="menu">
      <button type="button" onclick={() => { const id = contextMenu.entry.id; contextMenu = null; LogService.ShowAddLoggingWindow(id); }}>Edit</button>
      <button type="button" onclick={() => { const e = contextMenu.entry; contextMenu = null; confirmDelete = e; }}>Delete</button>
    </div>
  {/if}

  {#if confirmDelete}
    <div class="dialog-backdrop">
      <div class="dialog" role="dialog" aria-modal="true" aria-labelledby="del-title">
        <h2 id="del-title">Warning</h2>
        <p class="dialog-message">This action is not reversible. The logging will be permanently deleted from the database.</p>
        <p class="dialog-message">Do you want to continue?</p>
        <p class="dialog-detail">{confirmDelete.station || "Unknown station"} · {formatShortFrequency(Number(confirmDelete.frequency))} kHz · {confirmDelete.date} · {formatTimeCell(confirmDelete.timeUtc)}</p>
        <div class="dialog-buttons">
          <button type="button" onclick={() => (confirmDelete = null)} disabled={deleting}>No</button>
          <button type="button" onclick={confirmDeleteEntry} disabled={deleting}>{deleting ? "Deleting…" : "Yes"}</button>
        </div>
      </div>
    </div>
  {/if}

  <div class="print-lines" style={`grid-template-columns: ${printGrid};`}>
    {#each printLines as row, i (i)}
      {#each row.columns as cell, j (j)}
        <div class="print-cell">{cell}</div>
      {/each}
    {/each}
  </div>
</div>

<style>
  .logbook-window { position: relative; display: flex; flex-direction: column; gap: 8px; height: 100%; padding: 10px 14px; box-sizing: border-box; overflow: hidden; background: var(--bg); color: var(--fg); }
  .dev-watermark {
    margin-left: auto; align-self: flex-start; pointer-events: none;
    padding: 2px 7px; border: 1px solid #a93226; border-radius: 4px;
    background: #c53030; color: #ffffff;
    font-size: 0.66rem; font-weight: 700; letter-spacing: 0.12em;
  }
  .logbook-controls { display: flex; gap: 10px; flex-wrap: wrap; align-items: flex-start; flex-shrink: 0; }
  .control-fieldset { border: 1px solid var(--border-strong); border-radius: 6px; padding: 6px 12px 8px; margin: 0; width: fit-content; min-width: 0; }
  .control-fieldset legend { font-size: 10pt; font-weight: bold; color: var(--accent); padding: 0 4px; }
  .control-row { display: flex; gap: 14px; align-items: flex-end; flex-wrap: wrap; }
  .field-stack { display: flex; flex-direction: column; gap: 3px; min-width: 0; }
  .field-stack label { font-size: 0.8rem; color: var(--accent); white-space: nowrap; }
  .field-stack :global(input), .field-stack select { box-sizing: border-box; height: 1.4rem; padding: 2px 7px; font-size: 11pt; font-weight: 400; color: var(--fg); background: var(--bg-header); border: 1px solid var(--border); border-radius: 4px; min-width: 0; }
  .field-stack select { padding: 0 28px 0 7px; min-width: 150px; appearance: none; background-image: var(--select-arrow); background-repeat: no-repeat; background-position: right 10px center; }
  .date-field { width: 160px; }
  .columns-menu { position: fixed; z-index: 220; min-width: 190px; max-height: 320px; overflow-y: auto; padding: 7px 9px; background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 6px; box-shadow: 0 8px 18px rgba(0,0,0,0.35); display: flex; flex-direction: column; gap: 4px; }
  .columns-menu-title { font-size: 0.78rem; font-weight: 700; color: var(--accent); padding: 1px 2px 3px; border-bottom: 1px solid var(--border); margin-bottom: 2px; }
  .column-option { display: flex; align-items: center; gap: 6px; font-size: 0.8rem; color: var(--fg); white-space: nowrap; cursor: pointer; }
  .column-option input { width: 15px; height: 15px; accent-color: var(--accent); margin: 0; }
  .print-fieldset { display: block; }
  .print-fieldset .field-stack { align-items: flex-start; }
  .compact-button { height: 1.4rem; padding: 0 10px; font-size: 0.8rem; }
  .print-error { color: var(--danger); font-size: 0.8rem; margin: 2px 0 0; }
  .card { background: var(--bg-alt); border: 2px solid var(--accent); border-radius: 10px; box-shadow: 0 6px 12px rgba(0,0,0,0.3); overflow: hidden; }
  .table-card { flex: 1; min-height: 120px; display: flex; flex-direction: column; }
  .logbook-table { flex: 1; min-height: 0; height: 100%; }
  .loading { flex: 1; display: grid; place-items: center; color: var(--fg-dim); }
  :global(.logbook-bool-filter) { display: inline-flex; align-items: center; justify-content: center; min-height: 1.4rem; width: 100%; }
  :global(.logbook-bool-filter input[type="checkbox"]) { width: 15px; height: 15px; accent-color: var(--accent); margin: 0; }
  :global(.logbook-table .tabulator-row) { height: 25px !important; }
  :global(.logbook-table .tabulator-cell) { padding: 2px 8px !important; line-height: 1.2; }
  :global(.logbook-table .logbook-boolean) { width: 15px; height: 15px; accent-color: var(--accent); opacity: 1; margin: 0; }
  :global(.logbook-table .tabulator-header-filter input) { height: 1.25rem; padding: 1px 5px; font-size: 0.75rem; background: var(--bg-panel); border: 1px solid var(--border); border-radius: 3px; color: var(--fg); width: 100%; }
  :global(.logbook-table .context-row) { outline: 1px solid var(--accent); }
  .context-menu { position: fixed; z-index: 200; display: flex; flex-direction: column; min-width: 110px; padding: 3px; background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 6px; box-shadow: 0 8px 18px rgba(0,0,0,0.4); }
  .context-menu button { border: none; background: transparent; color: var(--fg); text-align: left; padding: 5px 10px; font-weight: 400; font-size: 0.85rem; border-radius: 4px; }
  .context-menu button:hover { background: var(--bg-hover); }
  .dialog-backdrop { position: fixed; inset: 0; z-index: 300; background: rgba(0,0,0,0.55); display: grid; place-items: center; }
  .dialog { width: 360px; max-width: 90vw; background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 8px; padding: 16px; box-shadow: 0 8px 24px rgba(0,0,0,0.45); display: flex; flex-direction: column; gap: 8px; color: var(--fg); }
  .dialog h2 { margin: 0; font-size: 13pt; color: var(--accent); }
  .dialog-message { margin: 0; font-size: 10pt; line-height: 1.35; }
  .dialog-detail { margin: 0; font-size: 9pt; color: var(--fg-dim); }
  .dialog-buttons { display: flex; justify-content: flex-end; gap: 8px; margin-top: 4px; }
  .print-lines { display: none; }
  @media print {
    .logbook-controls, .card, .context-menu, .columns-menu, .dialog-backdrop { display: none !important; }
    .logbook-window { padding: 0; height: auto; overflow: visible; background: #fff !important; color: #000 !important; }
    .print-lines { display: grid; column-gap: 2ch; row-gap: 1.2em; width: 100%; color: #000 !important; font-size: 10pt; line-height: 1.4; }
    .print-cell { white-space: pre-wrap; overflow-wrap: anywhere; color: #000 !important; }
  }
</style>
