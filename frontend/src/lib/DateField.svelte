<script>
  import { dateFormat, datePlaceholder, formatDate, parseDateInput } from "./dateformat.js";

  let {
    value = $bindable(""),
    placeholderFormat = "",
    id = undefined,
    disabled = false,
    onPick = null,
    onChange = null,
    onInput = null,
    ariaLabel = "Choose date",
  } = $props();

  const MONTH_NAMES = ["January","February","March","April","May","June","July","August","September","October","November","December"];
  const WEEKDAY_NAMES = ["Su","Mo","Tu","We","Th","Fr","Sa"];

  let open = $state(false);
  let focused = $state(false);
  let text = $state("");
  let year = $state(new Date().getUTCFullYear());
  let month = $state(new Date().getUTCMonth());

  const fmt = $derived(placeholderFormat || $dateFormat || "YYYY-MM-DD");
  const todayISO = $derived(new Date().toISOString().slice(0, 10));
  const label = $derived(`${MONTH_NAMES[month]} ${year}`);
  const days = $derived.by(() => {
    const firstWeekday = new Date(Date.UTC(year, month, 1)).getUTCDay();
    const totalDays = new Date(Date.UTC(year, month + 1, 0)).getUTCDate();
    const cells = [];
    for (let i = 0; i < firstWeekday; i++) cells.push({ key: `b${i}`, day: null, iso: "" });
    for (let d = 1; d <= totalDays; d++) {
      const mm = String(month + 1).padStart(2, "0");
      const dd = String(d).padStart(2, "0");
      cells.push({ key: `d${d}`, day: d, iso: `${year}-${mm}-${dd}` });
    }
    return cells;
  });

  $effect(() => {
    const v = value;
    const f = $dateFormat || fmt;
    if (!focused) text = v ? formatDate(v, f) : "";
  });

  function toggle() {
    if (disabled) return;
    if (open) { open = false; return; }
    const base = value ? new Date(`${value}T00:00:00Z`) : new Date();
    year = base.getUTCFullYear();
    month = base.getUTCMonth();
    open = true;
  }
  function step(delta) {
    let m = month + delta, y = year;
    if (m < 0) { m = 11; y -= 1; } else if (m > 11) { m = 0; y += 1; }
    month = m; year = y;
  }
  function pick(iso) {
    value = iso;
    text = formatDate(iso, $dateFormat);
    open = false;
    focused = false;
    onChange?.(iso);
    onPick?.(iso);
  }
  function handleInput(e) {
    text = e.currentTarget.value;
    onInput?.(text);
    const iso = parseDateInput(text, $dateFormat);
    if (iso) {
      value = iso;
      onChange?.(iso);
    }
  }
  function onBlur() {
    focused = false;
    if (value) text = formatDate(value, $dateFormat);
    else text = "";
  }
  function handleKey(e) {
    if (e.key === "Escape" && open) {
      e.preventDefault();
      e.stopPropagation();
      open = false;
    }
  }
</script>

<div class="date-wrap">
  <input
    {id}
    type="text"
    inputmode="numeric"
    autocomplete="off"
    spellcheck="false"
    maxlength="10"
    placeholder={datePlaceholder(fmt)}
    value={text}
    {disabled}
    onfocus={() => { focused = true; }}
    oninput={handleInput}
    onblur={onBlur}
    onkeydown={handleKey}
  />
  <button type="button" class="calendar-toggle" aria-label={ariaLabel} title="Choose date" {disabled} onclick={toggle}></button>
  {#if open}
    <div class="date-calendar" role="dialog" tabindex="-1" onmousedown={(e) => e.preventDefault()}>
      <div class="calendar-header">
        <button type="button" class="calendar-nav" aria-label="Previous month" onclick={() => step(-1)}>‹</button>
        <span class="calendar-month">{label}</span>
        <button type="button" class="calendar-nav" aria-label="Next month" onclick={() => step(1)}>›</button>
      </div>
      <div class="calendar-grid">
        {#each WEEKDAY_NAMES as w}<span class="calendar-weekday">{w}</span>{/each}
        {#each days as cell (cell.key)}
          {#if cell.day}
            <button type="button" class="calendar-day" class:today={cell.iso === todayISO} class:selected={value === cell.iso} onclick={() => pick(cell.iso)}>{cell.day}</button>
          {:else}
            <span></span>
          {/if}
        {/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .date-wrap { position: relative; display: flex; min-width: 0; flex: 1; }
  .date-wrap input {
    box-sizing: border-box; width: 100%; height: 1.4rem; padding: 2px 20px 2px 7px;
    font-size: 11pt; font-weight: 400; color: var(--fg); background: var(--bg-header);
    border: 1px solid var(--border); border-radius: 4px; min-width: 0;
  }
  .date-wrap input:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 2px var(--focus-ring); }
  .calendar-toggle {
    position: absolute; right: 1px; top: 1px; bottom: 1px; width: 19px; padding: 0;
    border: none; background-color: transparent; background-image: var(--select-arrow);
    background-repeat: no-repeat; background-position: center;
    cursor: pointer; border-radius: 3px;
  }
  .calendar-toggle:hover:not(:disabled) { background-color: var(--bg-hover); }
  .date-calendar {
    position: absolute; top: calc(100% + 4px); right: 0; width: 196px; padding: 6px; z-index: 160;
    background: var(--bg-panel); color: var(--fg); border: 1px solid var(--border-strong);
    border-radius: 6px; box-shadow: 0 8px 18px rgba(0,0,0,0.35);
  }
  .calendar-header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; }
  .calendar-nav { width: 22px; height: 20px; padding: 0; border: none; background: transparent; color: var(--fg); font-size: 0.9rem; }
  .calendar-nav:hover { background: var(--bg-hover); }
  .calendar-month { font-size: 0.8rem; font-weight: 600; }
  .calendar-grid { display: grid; grid-template-columns: repeat(7, 1fr); gap: 2px; }
  .calendar-weekday { font-size: 0.65rem; font-weight: 600; color: var(--fg-dim); text-align: center; }
  .calendar-day {
    height: 22px; padding: 0; border: none; background: transparent; color: var(--fg);
    font-size: 0.72rem; font-weight: 400; border-radius: 3px; cursor: pointer;
  }
  .calendar-day:hover { background: var(--bg-hover); }
  .calendar-day.today { box-shadow: inset 0 0 0 1px var(--accent); font-weight: 700; }
  .calendar-day.selected { background: var(--accent); color: var(--bg); font-weight: 700; }
</style>
