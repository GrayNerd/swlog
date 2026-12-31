<script>
  import { onMount, onDestroy } from "svelte";
  import { Events } from "@wailsio/runtime";
  import {
    ChooseCSVImportFile,
    CheckCSVImportCountries,
    ImportCSVFile,
    GetLookups,
    SaveCountryMapping,
  } from "../../bindings/swlog/logservice.js";
  import { applyTheme } from "./theme.js";

  let path = $state("");
  let countries = $state([]);
  let unresolved = $state([]);
  let mappingChoices = $state({});
  let importing = $state(false);
  let message = $state("");
  let messageIsError = $state(false);
  let result = $state(null);
  let unsubTheme = null;

  function show(text, isError = false) {
    message = text;
    messageIsError = isError;
  }

  function resetOutcome() {
    unresolved = [];
    mappingChoices = {};
    result = null;
    show("");
  }

  async function browseFile() {
    if (importing) return;
    try {
      const picked = await ChooseCSVImportFile();
      if (picked) {
        path = picked;
        resetOutcome();
      }
    } catch (err) {
      show((err && err.message) || String(err), true);
    }
  }

  async function performImport() {
    const file = String(path || "").trim();
    const res = await ImportCSVFile(file);
    result = res;
    unresolved = [];
    mappingChoices = {};
    const created = Number(res?.stationsCreated || 0);
    const reused = Number(res?.stationsReused || 0);
    show(
      `Imported ${res?.imported ?? 0} of ${res?.total ?? 0} rows. ` +
      `Stations: ${created} new, ${reused} linked.`
    );
  }

  async function runImport() {
    const file = String(path || "").trim();
    if (!file) {
      show("Choose a CSV file to import.", true);
      return;
    }
    if (importing) return;
    importing = true;
    resetOutcome();
    try {
      const missing = await CheckCSVImportCountries(file);
      unresolved = missing || [];
      mappingChoices = Object.fromEntries(unresolved.map((raw) => [raw, 0]));
      if (unresolved.length > 0) {
        show("Map these country names to NASWA countries before importing.");
        return;
      }
      await performImport();
    } catch (err) {
      show((err && err.message) || String(err), true);
    } finally {
      importing = false;
    }
  }

  async function mapCountry(raw) {
    if (importing) return;
    const countryID = Number(mappingChoices[raw] || 0);
    if (!countryID) {
      show(`Choose a NASWA country for “${raw}”.`, true);
      return;
    }
    importing = true;
    try {
      await SaveCountryMapping(raw, countryID);
      const nextChoices = { ...mappingChoices };
      delete nextChoices[raw];
      mappingChoices = nextChoices;
      const remaining = await CheckCSVImportCountries(String(path || "").trim());
      unresolved = remaining || [];
      for (const raw of unresolved) {
        if (nextChoices[raw] === undefined) nextChoices[raw] = 0;
      }
      mappingChoices = { ...nextChoices };
      if (unresolved.length === 0) {
        await performImport();
      } else {
        show("Country mapped. Map the remaining countries to continue.");
      }
    } catch (err) {
      show((err && err.message) || String(err), true);
    } finally {
      importing = false;
    }
  }

  onMount(async () => {
    unsubTheme = Events.On("themeChanged", (event) => applyTheme(event.data));
    try {
      const lookups = await GetLookups();
      countries = (lookups?.countries || [])
        .slice()
        .sort((a, b) => String(a.name || "").localeCompare(String(b.name || ""), undefined, { sensitivity: "base" }));
    } catch (err) {
      show("Could not load countries: " + ((err && err.message) || String(err)), true);
    }
  });

  onDestroy(() => {
    if (unsubTheme) unsubTheme();
  });
</script>

<div class="csv-window">
  <h1>Import CSV</h1>

  <div class="field-row">
    <label for="import-csv-path">CSV File:</label>
    <input id="import-csv-path" type="text" bind:value={path}
      oninput={() => { resetOutcome(); }} placeholder="" spellcheck="false" disabled={importing} />
    <button type="button" onclick={browseFile} disabled={importing}>Browse…</button>
  </div>

  <div class="action-row">
    <button type="button" class="primary" onclick={runImport} disabled={importing || !String(path || "").trim()}>
      {importing ? "Importing…" : "Import"}
    </button>
  </div>

  {#if message}
    <p class="message" class:error={messageIsError} role="status">{message}</p>
  {/if}

  {#if unresolved.length > 0}
    <section class="mapping-box">
      <h2>Map Countries</h2>
      {#each unresolved as raw (raw)}
        <div class="mapping-row">
          <span class="raw-country" title={raw}>{raw}</span>
          <select bind:value={mappingChoices[raw]} disabled={importing} aria-label={`NASWA country for ${raw}`}>
            <option value={0}>Choose country…</option>
            {#each countries as country (country.id)}
              <option value={country.id}>{country.name}</option>
            {/each}
          </select>
          <button type="button" onclick={() => mapCountry(raw)} disabled={importing}>Map</button>
        </div>
      {/each}
    </section>
  {/if}

  {#if result}
    <section class="result-box" role="status">
      <p>Source: <span class="path">{result.source}</span></p>
      <p>Rows: {result.total} · Imported: {result.imported} · Failed: {result.failed}</p>
      <p>Stations created: {result.stationsCreated} · Stations linked: {result.stationsReused}</p>
      {#if result.warnings?.length}
        <ul class="warnings">
          {#each result.warnings as warning (warning)}<li>{warning}</li>{/each}
        </ul>
      {/if}
    </section>
  {/if}
</div>

<style>
  :global(html), :global(body), :global(#app) { height: 100%; margin: 0; }
  .csv-window {
    height: 100%; box-sizing: border-box; padding: 14px 18px;
    display: flex; flex-direction: column; gap: 10px; overflow-y: auto;
    background: var(--bg); color: var(--fg);
  }
  h1 { margin: 0; font-size: 15pt; font-weight: 600; }
  h2 { margin: 0; font-size: 10pt; font-weight: 600; color: var(--accent); }
  .field-row { display: flex; align-items: center; gap: 8px; }
  .field-row label { font-size: 0.8rem; color: var(--accent); white-space: nowrap; }
  input, select {
    box-sizing: border-box; height: 1.4rem; padding: 2px 7px;
    font-size: 11pt; font-weight: 400; color: var(--fg);
    background: var(--bg-header); border: 1px solid var(--border); border-radius: 4px; min-width: 0;
  }
  select { padding-right: 26px; appearance: none; background-image: var(--select-arrow); background-repeat: no-repeat; background-position: right 8px center; }
  input { flex: 1; }
  input:focus, select:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 2px var(--focus-ring); }
  .action-row { display: flex; justify-content: flex-start; }
  .primary { font-weight: 600; }
  .message { margin: 0; font-size: 0.85rem; }
  .message.error { color: var(--danger); }
  .mapping-box, .result-box {
    border: 1px solid var(--border-strong); border-radius: 6px;
    padding: 8px 10px; display: flex; flex-direction: column; gap: 6px;
    background: var(--bg-panel);
  }
  .mapping-row { display: grid; grid-template-columns: minmax(100px, 0.8fr) minmax(140px, 1.2fr) auto; gap: 8px; align-items: center; }
  .raw-country { font-size: 0.85rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .result-box p { margin: 0; font-size: 0.85rem; }
  .path { overflow-wrap: anywhere; }
  .warnings { margin: 0; padding-left: 18px; font-size: 0.8rem; color: var(--danger); overflow-wrap: anywhere; }
</style>
