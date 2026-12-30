<script>
  import { onMount, onDestroy } from "svelte";
  import { Events } from "@wailsio/runtime";
  import * as LogService from "../../bindings/swlog/logservice.js";
  import { applyTheme } from "./theme.js";
  import { normalize } from "./format.js";
  import Map from "ol/Map.js";
  import View from "ol/View.js";
  import TileLayer from "ol/layer/Tile.js";
  import VectorLayer from "ol/layer/Vector.js";
  import VectorSource from "ol/source/Vector.js";
  import OSM from "ol/source/OSM.js";
  import GeoJSON from "ol/format/GeoJSON.js";
  import { Fill, Stroke, Style } from "ol/style.js";
  import { transform } from "ol/proj.js";
  import "ol/ol.css";
  import {
    CATEGORY_COLORS,
    CATEGORY_MARKER_FILLS,
    FILTER_OPTIONS,
    buildLogged,
    canonicalCountry,
    shapeCategory,
    visibleCategory,
    loggingFlags,
  } from "./mapfilter.js";

  let loggings = $state([]);
  let map = null;
  let countriesLayer = null;
  let russiaLayer = null;
  let logged = buildLogged([]);
  let enabledCategories = $state(new Set(FILTER_OPTIONS.map((o) => o.key)));
  let filterOpen = $state(false);
  let legendOpen = $state(false);
  let refreshInterval = null;
  let closing = false;
  let unsubs = [];

  const CENTER = transform([-100, 40], "EPSG:4326", "EPSG:3857");
  const CATEGORY_STYLES = Object.fromEntries(
    Object.entries(CATEGORY_COLORS).map(([cat, colors]) => [cat, new Style({ fill: new Fill({ color: colors.fill }), stroke: new Stroke({ color: colors.stroke, width: 1 }) })])
  );
  const UNLOGGED_STYLE = new Style({ fill: new Fill({ color: "rgba(200,200,200,0.15)" }), stroke: new Stroke({ color: "rgba(120,120,120,0.4)", width: 0.5 }) });

  function getFeatureName(f) {
    return f.get("name") ?? f.get("NAME") ?? f.get("name_en") ?? "";
  }
  function styleFor(feature) {
    const name = getFeatureName(feature);
    // The base Russia/USA polygons are hidden; the overlay features paint
    // European/Asiatic Russia, Kaliningrad, Alaska, Hawaii and the contiguous
    // United States as separate NASWA radio countries.
    if (feature.get("layer") === "countries") {
      const n = normalize(name);
      if (n === "russia" || n === "united states of america") return null;
    }
    const category = shapeCategory(logged, name, enabledCategories);
    return category ? CATEGORY_STYLES[category] : UNLOGGED_STYLE;
  }
  function repaint() {
    if (!countriesLayer) return;
    countriesLayer.setStyle(styleFor);
    countriesLayer.getSource().changed();
    if (russiaLayer) {
      russiaLayer.setStyle(styleFor);
      russiaLayer.getSource().changed();
    }
  }
  function updateLogged(list) {
    logged = buildLogged(list);
    repaint();
  }
  function stopRefresh() {
    closing = true;
    if (refreshInterval) { clearInterval(refreshInterval); refreshInterval = null; }
  }
  function toggleCategory(key, on) {
    const next = new Set(enabledCategories);
    if (on) next.add(key); else next.delete(key);
    enabledCategories = next;
    repaint();
  }
  function handleKey(e) {
    if (e.key === "Escape" && (filterOpen || legendOpen)) { e.preventDefault(); filterOpen = false; legendOpen = false; }
  }
  function resize() { if (map) map.updateSize(); }

  onMount(async () => {
    window.addEventListener("beforeunload", stopRefresh);
    window.addEventListener("pagehide", stopRefresh);
    unsubs.push(Events.On("themeChanged", (e) => applyTheme(e.data)));
    unsubs.push(Events.On("loggingsChanged", async () => {
      try { const list = await LogService.ListEntries({ search: "", band: "all", mode: "all", country: "all", sort: "newest" }); loggings = list || []; updateLogged(loggings); } catch (err) {}
    }));
    try {
      loggings = (await LogService.ListEntries({ search: "", band: "all", mode: "all", country: "all", sort: "newest" })) || [];
      logged = buildLogged(loggings);
    } catch (err) { console.warn("Map: failed to load loggings:", err); }

    refreshInterval = setInterval(async () => {
      if (closing) return;
      try {
        loggings = (await LogService.ListEntries({ search: "", band: "all", mode: "all", country: "all", sort: "newest" })) || [];
        updateLogged(loggings);
      } catch (err) {}
    }, 5000);

    countriesLayer = new VectorLayer({ source: new VectorSource({ wrapX: true }), style: styleFor });
    russiaLayer = new VectorLayer({ source: new VectorSource({ wrapX: true }), style: styleFor });
    map = new Map({
      target: "map",
      layers: [new TileLayer({ source: new OSM() }), countriesLayer, russiaLayer],
      view: new View({ center: CENTER, zoom: 3, minZoom: 2, maxZoom: 6 }),
    });

    try {
      const resp = await fetch("/countries.geo.json");
      const geo = await resp.json();
      const features = new GeoJSON().readFeatures(geo, { featureProjection: "EPSG:3857" });
      features.forEach((f) => f.set("layer", "countries"));
      countriesLayer.getSource().addFeatures(features);
      repaint();
    } catch (err) { console.warn("Map: failed to load world countries GeoJSON:", err); }

    try {
      const resp = await fetch("/map_regions.geo.json");
      const geo = await resp.json();
      const features = new GeoJSON().readFeatures(geo, { featureProjection: "EPSG:3857" });
      features.forEach((f) => f.set("layer", "russia-regions"));
      russiaLayer.getSource().addFeatures(features);
      repaint();
    } catch (err) { console.warn("Map: failed to load map region GeoJSON:", err); }
  });

  onDestroy(() => {
    window.removeEventListener("beforeunload", stopRefresh);
    window.removeEventListener("pagehide", stopRefresh);
    for (const u of unsubs) { try { u && u(); } catch (err) {} }
    stopRefresh();
    if (map) { try { map.setTarget(null); } catch (err) {} map = null; }
  });
</script>

<svelte:window onresize={resize} onkeydown={handleKey} />

<div class="map-shell">
  <div id="map" class="map"></div>
  <div class="map-controls">
    <div class="map-control">
      <button type="button" class="control-toggle" aria-haspopup="true" aria-expanded={filterOpen} title="Show or hide logged categories" onclick={() => (filterOpen = !filterOpen)}>Filter</button>
      {#each FILTER_OPTIONS as option (option.key)}
        <label class="control-option" class:revealed={filterOpen}>
          <input type="checkbox" tabindex="-1" checked={enabledCategories.has(option.key)} onchange={(e) => toggleCategory(option.key, e.currentTarget.checked)} />
          <span>{option.label}</span>
        </label>
      {/each}
    </div>
    <div class="map-control">
      <button type="button" class="control-toggle" aria-haspopup="true" aria-expanded={legendOpen} title="Show the colour key" onclick={() => (legendOpen = !legendOpen)}>Legend</button>
      {#each FILTER_OPTIONS as option (option.key)}
        <span class="legend-entry" class:revealed={legendOpen}>
          <span class="legend-swatch" style={`background: ${CATEGORY_COLORS[option.key].fill}; border-color: ${CATEGORY_COLORS[option.key].stroke};`}></span>
          <span>{option.label}</span>
        </span>
      {/each}
    </div>
  </div>
</div>

<style>
  .map-shell { position: relative; display: flex; width: 100%; height: 100%; min-height: 400px; box-sizing: border-box; background: var(--bg); }
  #map { width: 100%; height: 100%; flex: 1; min-height: 400px; border: 1px solid var(--fg-muted); border-radius: 4px; overflow: hidden; background: var(--bg); }
  .map-controls { position: absolute; top: 10px; right: 10px; z-index: 20; display: flex; flex-direction: column; align-items: stretch; gap: 6px; width: 170px; }
  .map-control { position: relative; display: flex; flex-direction: column; box-sizing: border-box; padding: 3px; background: var(--bg-panel); color: var(--fg); border: 1px solid var(--border-strong); border-radius: 6px; box-shadow: 0 8px 18px rgba(0,0,0,0.45); }
  .control-toggle { box-sizing: border-box; width: 100%; height: 1.6rem; padding: 2px 28px 2px 8px; font-size: 0.85rem; font-weight: 400; text-align: left; color: var(--fg); background-color: var(--bg-header); border: 1px solid var(--border); border-radius: 4px; background-image: var(--select-arrow); background-repeat: no-repeat; background-position: right 9px center; white-space: nowrap; }
  .control-toggle:hover:not(:disabled) { background-color: var(--bg-hover); }
  .control-option, .legend-entry { display: none; }
  .control-option.revealed, .legend-entry.revealed { display: flex; }
  .control-option { align-items: center; gap: 6px; margin-top: 4px; padding: 0 5px; font-size: 0.8rem; font-weight: 400; white-space: nowrap; cursor: pointer; }
  .legend-entry { align-items: center; gap: 7px; margin-top: 4px; padding: 0 5px; font-size: 0.8rem; font-weight: 400; white-space: nowrap; }
  .control-option input[type="checkbox"] { width: 15px; height: 15px; min-width: 0; padding: 0; margin: 0; accent-color: var(--accent); }
  .legend-swatch { width: 16px; height: 12px; flex: 0 0 auto; border: 1px solid; border-radius: 2px; }
  :global(.ol-zoom) { background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 4px; overflow: hidden; }
  :global(.ol-zoom .ol-zoom-in), :global(.ol-zoom .ol-zoom-out) { color: var(--fg); background-color: var(--bg-panel); border: none; }
  :global(.ol-zoom .ol-zoom-in:hover), :global(.ol-zoom .ol-zoom-out:hover) { background-color: var(--bg-hover); }
</style>
