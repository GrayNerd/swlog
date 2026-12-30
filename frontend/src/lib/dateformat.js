import { writable } from "svelte/store";
import { GetSettings } from "../../bindings/swlog/logservice.js";

export const DATE_FORMAT_ISO = "YYYY-MM-DD";
export const DATE_FORMAT_US = "MM-DD-YYYY";
export const DATE_FORMAT_EU = "DD-MM-YYYY";
export const DEFAULT_DATE_FORMAT = DATE_FORMAT_ISO;
export const DATE_FORMAT_OPTIONS = [
  { value: DATE_FORMAT_ISO, label: DATE_FORMAT_ISO },
  { value: DATE_FORMAT_US, label: DATE_FORMAT_US },
  { value: DATE_FORMAT_EU, label: DATE_FORMAT_EU },
];
const validFormats = new Set(DATE_FORMAT_OPTIONS.map((o) => o.value));
export function normalizeDateFormat(value) {
  return validFormats.has(value) ? value : DEFAULT_DATE_FORMAT;
}
export const dateFormat = writable(DEFAULT_DATE_FORMAT);
export function setDateFormat(value) { dateFormat.set(normalizeDateFormat(value)); }
export async function loadDateFormat() {
  try {
    const settings = await GetSettings();
    setDateFormat(settings?.dateFormat);
  } catch (err) {
    setDateFormat(DEFAULT_DATE_FORMAT);
  }
}
const pad2 = (v) => String(v).padStart(2, "0");
function isValidDate(y, m, d) {
  if (m < 1 || m > 12 || d < 1 || d > 31) return false;
  const date = new Date(Date.UTC(y, m - 1, d));
  return date.getUTCFullYear() === y && date.getUTCMonth() === m - 1 && date.getUTCDate() === d;
}
function isoParts(value) {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(value ?? "").trim());
  if (!match) return null;
  const year = Number(match[1]), month = Number(match[2]), day = Number(match[3]);
  if (!isValidDate(year, month, day)) return null;
  return { year, month, day };
}
export function datePlaceholder(format) {
  const n = normalizeDateFormat(format);
  if (n === DATE_FORMAT_US) return "MM-DD-YYYY";
  if (n === DATE_FORMAT_EU) return "DD-MM-YYYY";
  return DATE_FORMAT_ISO;
}
export function formatDate(value, format = DEFAULT_DATE_FORMAT) {
  const parts = isoParts(value);
  if (!parts) return value ?? "";
  const { year, month, day } = parts;
  const n = normalizeDateFormat(format);
  if (n === DATE_FORMAT_US) return `${pad2(month)}-${pad2(day)}-${year}`;
  if (n === DATE_FORMAT_EU) return `${pad2(day)}-${pad2(month)}-${year}`;
  return `${year}-${pad2(month)}-${pad2(day)}`;
}
export function parseDateInput(value, format = DEFAULT_DATE_FORMAT) {
  const text = String(value ?? "").trim();
  const n = normalizeDateFormat(format);
  let match, year, month, day;
  if (n === DATE_FORMAT_US) {
    match = /^(\d{1,2})-(\d{1,2})-(\d{4})$/.exec(text);
    if (match) { month = Number(match[1]); day = Number(match[2]); year = Number(match[3]); }
  } else if (n === DATE_FORMAT_EU) {
    match = /^(\d{1,2})-(\d{1,2})-(\d{4})$/.exec(text);
    if (match) { day = Number(match[1]); month = Number(match[2]); year = Number(match[3]); }
  } else {
    match = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(text);
    if (match) { year = Number(match[1]); month = Number(match[2]); day = Number(match[3]); }
  }
  if (!match || !isValidDate(year, month, day)) return null;
  return `${year}-${pad2(month)}-${pad2(day)}`;
}
export function todayUTC() {
  return new Date().toISOString().slice(0, 10);
}
export function nowUTCHHMM() {
  const d = new Date();
  return `${pad2(d.getUTCHours())}${pad2(d.getUTCMinutes())}`;
}
