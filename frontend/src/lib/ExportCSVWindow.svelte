<script>
  import { onMount, onDestroy } from "svelte";
  import { Events } from "@wailsio/runtime";
  import { ChooseCSVExportFile, ExportCSV } from "../../bindings/swlog/logservice.js";
  import { applyTheme } from "./theme.js";

  let path = $state("");
  let exporting = $state(false);
  let message = $state("");
  let messageIsError = $state(false);
  let unsubTheme = null;

  function show(text, isError = false) {
    message = text;
    messageIsError = isError;
  }

  async function browseFile() {
    if (exporting) return;
    try {
      const picked = await ChooseCSVExportFile();
      if (picked) {
        path = picked;
        show("");
      }
    } catch (err) {
      show((err && err.message) || String(err), true);
    }
  }

  async function exportFile() {
    const file = String(path || "").trim();
    if (!file) {
      show("Choose a file to export to.", true);
      return;
    }
    if (exporting) return;
    exporting = true;
    show("");
    try {
      const res = await ExportCSV(file);
      show(`Exported ${res?.rows ?? 0} loggings to ${res?.path || file}.`);
    } catch (err) {
      show((err && err.message) || String(err), true);
    } finally {
      exporting = false;
    }
  }

  onMount(() => {
    unsubTheme = Events.On("themeChanged", (event) => applyTheme(event.data));
  });

  onDestroy(() => {
    if (unsubTheme) unsubTheme();
  });
</script>

<div class="csv-window">
  <h1>Export CSV</h1>
  <div class="field-row">
    <label for="export-csv-path">CSV File:</label>
    <input id="export-csv-path" type="text" bind:value={path}
      oninput={() => show("")} placeholder="" spellcheck="false" disabled={exporting} />
    <button type="button" onclick={browseFile} disabled={exporting}>Browse…</button>
  </div>
  <div class="action-row">
    <button type="button" class="primary" onclick={exportFile} disabled={exporting || !String(path || "").trim()}>
      {exporting ? "Exporting…" : "Export"}
    </button>
  </div>
  {#if message}
    <p class="message" class:error={messageIsError} role="status">{message}</p>
  {/if}
</div>

<style>
  :global(html), :global(body), :global(#app) { height: 100%; margin: 0; }
  .csv-window {
    height: 100%; box-sizing: border-box; padding: 14px 18px;
    display: flex; flex-direction: column; gap: 10px;
    background: var(--bg); color: var(--fg);
  }
  h1 { margin: 0; font-size: 15pt; font-weight: 600; }
  .field-row { display: flex; align-items: center; gap: 8px; }
  .field-row label { font-size: 0.8rem; color: var(--accent); white-space: nowrap; }
  input {
    flex: 1; box-sizing: border-box; height: 1.4rem; padding: 2px 7px;
    font-size: 11pt; font-weight: 400; color: var(--fg);
    background: var(--bg-header); border: 1px solid var(--border); border-radius: 4px; min-width: 0;
  }
  input:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 2px var(--focus-ring); }
  .action-row { display: flex; justify-content: flex-start; }
  .primary { font-weight: 600; }
  .message { margin: 0; font-size: 0.85rem; overflow-wrap: anywhere; }
  .message.error { color: var(--danger); }
</style>
