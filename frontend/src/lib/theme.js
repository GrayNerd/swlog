import { GetSettings } from "../../bindings/swlog/logservice.js";

export const THEME_LIGHT = "light";
export const THEME_DARK = "dark";
export const THEME_DESERT = "desert";
export const DEFAULT_THEME = THEME_DESERT;

export const THEME_OPTIONS = [
  { value: THEME_LIGHT, label: "Light Mode" },
  { value: THEME_DARK, label: "Dark Mode" },
  { value: THEME_DESERT, label: "Desert Mode" },
];

export function normalizeTheme(theme) {
  if (theme === THEME_LIGHT || theme === THEME_DARK || theme === THEME_DESERT) return theme;
  if (theme === "blue") return THEME_DESERT;
  if (theme === "neutral") return THEME_DARK;
  return DEFAULT_THEME;
}

export function applyTheme(theme) {
  const normalized = normalizeTheme(theme);
  const root = document.documentElement;
  root.classList.toggle("theme-light", normalized === THEME_LIGHT);
  root.classList.toggle("theme-dark", normalized === THEME_DARK);
  root.style.colorScheme = normalized === THEME_DARK ? "dark" : "light";
}

export async function loadTheme() {
  try {
    const settings = await GetSettings();
    applyTheme(settings?.theme || DEFAULT_THEME);
  } catch (err) {
    applyTheme(DEFAULT_THEME);
  }
}
