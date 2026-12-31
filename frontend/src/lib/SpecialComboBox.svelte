<script>
  import { tick } from "svelte";
  import { normalize } from "./format.js";

  let {
    id = undefined,
    items = [],
    value = $bindable(""),
    placeholder = "",
    disabled = false,
    maxlength = undefined,
    ariaLabel = undefined,
    ariaInvalid = false,
    emptyText = "No matches",
    getLabel = (item) => String(item?.name ?? item ?? ""),
    getMeta = () => "",
    getKey = (item, index) => item?.id ?? index,
    getFilterText = null,
    allowCustom = false,
    onSelect = null,
    onInput = null,
  } = $props();

  const generatedId = `special-combo-${Math.random().toString(36).slice(2, 9)}`;
  let baseId = $derived(id || generatedId);
  let listId = $derived(`${baseId}-list`);
  const optionId = (index) => `${baseId}-opt-${index}`;

  let focused = $state(false);
  let open = $state(false);
  let active = $state(-1);

  function filterItems(text) {
    const source = items || [];
    const q = normalize(text);
    if (!q) return source.slice();
    return source.filter((item) => {
      const haystack = getFilterText ? getFilterText(item) : getLabel(item);
      return normalize(haystack).includes(q);
    });
  }

  let filtered = $derived(filterItems(value));

  $effect(() => {
    if (!open) return;
    if (filtered.length === 0) active = -1;
    else if (active < 0 || active >= filtered.length) active = 0;
  });

  function scrollActiveIntoView() {
    tick().then(() => {
      if (active >= 0) document.getElementById(optionId(active))?.scrollIntoView({ block: "nearest" });
    });
  }

  function handleFocus() {
    if (disabled) return;
    focused = true;
    open = true;
    active = filtered.length ? 0 : -1;
  }

  function handleInput(event) {
    const next = event.currentTarget.value;
    value = next;
    onInput?.(next);
    open = true;
    const nextItems = filterItems(next);
    active = nextItems.length ? 0 : -1;
  }

  function handleInputMouseDown(event) {
    if (disabled || !focused) return;
    if (open) {
      open = false;
      active = -1;
    } else {
      open = true;
      active = filtered.length ? 0 : -1;
    }
  }

  function commit(item) {
    if (!item) return;
    value = getLabel(item);
    open = false;
    active = -1;
    onSelect?.(item);
  }

  function handleBlur() {
    focused = false;
    if (allowCustom) {
      const typed = normalize(value);
      const exact = typed
        ? (items || []).find((item) => normalize(getLabel(item)) === typed)
        : null;
      if (exact) {
        commit(exact);
      } else {
        open = false;
        active = -1;
      }
      return;
    }
    if (open && active >= 0 && filtered[active]) {
      commit(filtered[active]);
    } else {
      open = false;
      active = -1;
    }
  }

  function handleKeydown(event) {
    const count = filtered.length;
    if (event.key === "ArrowDown") {
      event.preventDefault();
      if (!open) {
        open = true;
        active = count ? 0 : -1;
      } else if (count) {
        active = active < 0 ? 0 : (active + 1) % count;
      }
      scrollActiveIntoView();
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) {
        open = true;
        active = count ? count - 1 : -1;
      } else if (count) {
        active = active <= 0 ? count - 1 : active - 1;
      }
      scrollActiveIntoView();
    } else if (event.key === "Enter" && open && active >= 0 && count) {
      event.preventDefault();
      commit(filtered[active]);
    } else if (event.key === "Escape" && open) {
      event.preventDefault();
      event.stopPropagation();
      open = false;
      active = -1;
    }
  }

  export function close() {
    open = false;
    active = -1;
    focused = false;
  }
</script>

<div class="special-combo">
  <input
    {id}
    type="text"
    role="combobox"
    aria-autocomplete="list"
    aria-expanded={open}
    aria-controls={listId}
    aria-label={ariaLabel}
    aria-invalid={ariaInvalid}
    autocomplete="off"
    spellcheck="false"
    {placeholder}
    {disabled}
    {maxlength}
    value={value}
    onmousedown={handleInputMouseDown}
    onfocus={handleFocus}
    oninput={handleInput}
    onblur={handleBlur}
    onkeydown={handleKeydown}
  />
  {#if open && focused}
    <ul id={listId} class="special-combo-list" role="listbox">
      {#if filtered.length === 0}
        <li class="no-match">{emptyText}</li>
      {:else}
        {#each filtered as item, i (getKey(item, i))}
          <li
            id={optionId(i)}
            role="option"
            aria-selected={i === active}
            class={i === active ? "active" : ""}
            onmousedown={(event) => event.preventDefault()}
            onmouseenter={() => (active = i)}
            onclick={() => commit(item)}
          >
            <span>{getLabel(item)}</span>
            {#if getMeta(item)}<span class="special-combo-meta">{getMeta(item)}</span>{/if}
          </li>
        {/each}
      {/if}
    </ul>
  {/if}
</div>

<style>
  .special-combo { position: relative; flex: 1; min-width: 0; width: 100%; }
  .special-combo input {
    box-sizing: border-box; width: 100%; height: 1.4rem; padding: 2px 26px 2px 7px;
    font-size: 11pt; font-weight: 400; color: var(--fg); background-color: var(--bg-header);
    background-image: var(--select-arrow); background-repeat: no-repeat;
    background-position: right 8px center;
    border: 1px solid var(--border); border-radius: 4px; min-width: 0;
  }
  .special-combo input:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 2px var(--focus-ring); }
  .special-combo input[aria-invalid="true"] { border-color: var(--danger); }
  .special-combo-list {
    position: absolute; left: 0; right: 0; top: calc(100% + 3px); z-index: 1200;
    max-height: 220px; overflow-y: auto; margin: 0; padding: 2px 0; list-style: none;
    background: var(--bg-panel); border: 1px solid var(--border-strong); border-radius: 4px;
    box-shadow: 0 8px 20px rgba(0,0,0,0.45);
  }
  .special-combo-list li {
    display: flex; justify-content: space-between; align-items: baseline; gap: 8px; padding: 4px 8px;
    font-size: 0.8rem; color: var(--fg); cursor: pointer;
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .special-combo-list li.active, .special-combo-list li:hover { background: var(--bg-header); }
  .special-combo-list li.no-match { font-style: italic; color: var(--fg-dim); cursor: default; }
  .special-combo-meta { color: var(--fg-dim); font-size: 0.72rem; }
</style>
