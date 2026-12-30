export function normalize(text) {
  return String(text ?? "").normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().replace(/[^a-z0-9]+/g, " ").trim();
}
export function bandForFrequency(khz) {
  if (!Number.isFinite(khz) || khz <= 0) return "Unknown";
  if (khz < 30) return "VLF";
  if (khz < 300) return "LF";
  if (khz < 3000) return "MF / MW";
  if (khz < 30000) {
    if (khz >= 1750 && khz <= 2000) return "160m";
    if (khz >= 3500 && khz <= 4000) return "80m";
    if (khz >= 4750 && khz <= 5060) return "60m";
    if (khz >= 5900 && khz <= 6200) return "49m";
    if (khz >= 7200 && khz <= 7450) return "41m";
    if (khz >= 9400 && khz <= 9900) return "31m";
    if (khz >= 11600 && khz <= 12100) return "25m";
    if (khz >= 13570 && khz <= 13870) return "22m";
    if (khz >= 15100 && khz <= 15800) return "19m";
    if (khz >= 17480 && khz <= 17900) return "16m";
    if (khz >= 18900 && khz <= 19020) return "15m";
    if (khz >= 21450 && khz <= 21850) return "13m";
    if (khz >= 25670 && khz <= 26100) return "11m";
    return "HF";
  }
  if (khz < 300000) return "VHF";
  return "UHF";
}
export function formatShortFrequency(khz) {
  if (!Number.isFinite(khz)) return "";
  const rounded = Math.round(khz * 1000) / 1000;
  return rounded.toLocaleString("en-US", { maximumFractionDigits: 3 });
}
export function timeHHMM(value) {
  const t = String(value ?? "").trim();
  if (/^\d{2}:\d{2}/.test(t)) return `${t.slice(0, 2)}${t.slice(3, 5)}`;
  if (/^\d{4}$/.test(t)) return t;
  return t.replace(/:/g, "");
}
export function formatTimeCell(value) {
  return timeHHMM(value);
}
