import { normalize } from "./format.js";

export const CATEGORY_COLORS = {
  heard: { fill: "rgba(34, 139, 34, 0.6)", stroke: "rgba(0, 100, 0, 0.8)" },
  audio: { fill: "rgba(30, 90, 255, 0.6)", stroke: "rgba(0, 30, 135, 0.85)" },
  eqsl: { fill: "rgba(255, 235, 59, 0.7)", stroke: "rgba(163, 130, 0, 0.95)" },
  paper: { fill: "rgba(255, 0, 0, 0.6)", stroke: "rgba(139, 0, 0, 0.8)" },
};
export const CATEGORY_MARKER_FILLS = {
  heard: "rgba(34, 139, 34, 0.95)",
  audio: "rgba(30, 90, 255, 0.95)",
  eqsl: "rgba(255, 235, 59, 0.95)",
  paper: "rgba(255, 0, 0, 0.95)",
};
export const FILTER_OPTIONS = [
  { key: "heard", label: "Heard Only" },
  { key: "audio", label: "Audio Recording" },
  { key: "eqsl", label: "eQSL" },
  { key: "paper", label: "Paper QSL" },
];
export const CATEGORY_BITS = { heard: 1, audio: 2, eqsl: 4, paper: 8 };
export const CATEGORY_ORDER = ["paper", "eqsl", "audio", "heard"];

const ALIASES = {
  "united states": "united states of america",
  "united states of america": "united states of america",
  "usa": "united states of america",
  "us": "united states of america",
  "u s": "united states of america",
  "u s a": "united states of america",
  "uk": "united kingdom",
  "great britain": "united kingdom",
  "england": "united kingdom",
  "scotland": "united kingdom",
  "united kingdom": "united kingdom",
  "russian federation": "russia",
  "ussr": "russia",
  "soviet union": "russia",
  "german federal republic": "germany",
  "german democratic republic": "germany",
  "west germany": "germany",
  "east germany": "germany",
  "czechoslovakia": "czech republic",
  "czech republic": "czech republic",
  "czechia": "czech republic",
  "china peoples republic of": "china",
  "peoples republic of china": "china",
  "china": "china",
  "republic of korea": "south korea",
  "korea republic of": "south korea",
  "korea south": "south korea",
  "south korea": "south korea",
  "democratic peoples republic of korea": "north korea",
  "korea democratic peoples republic of": "north korea",
  "north korea": "north korea",
  "united mexican states": "mexico",
  "mexico": "mexico",
  "iran islamic republic of": "iran",
  "syrian arab republic": "syria",
  "lao peoples democratic republic": "laos",
  "laos": "laos",
  "viet nam": "vietnam",
  "vietnam": "vietnam",
  "tanzania united republic of": "tanzania",
  "bolivia plurinational state of": "bolivia",
  "venezuela bolivarian republic of": "venezuela",
  "moldova republic of": "moldova",
  "taiwan": "taiwan",
  "republic of china": "taiwan",
  "hong kong": "hong kong",
  "macau": "macao",
  "myanmar": "myanmar",
  "burma": "myanmar",
  "swaziland": "swaziland",
  "cape verde": "cape verde",
  "ivory coast": "ivory coast",
  "cote d ivoire": "ivory coast",
  "congo democratic republic of the": "democratic republic of the congo",
  "democratic republic of the congo": "democratic republic of the congo",
  "congo republic of the": "republic of the congo",
  "congo": "republic of the congo",
  "zimbabwe": "zimbabwe",
  "macedonia": "north macedonia",
  "palestine": "palestine",
  "bosnia hercegovina": "bosnia and herzegovina",
  "bosnia and herzegovina": "bosnia and herzegovina",
  "dominican republic": "dominican republic",
  "united arab emirates": "united arab emirates",
  "trucial coast": "united arab emirates",
  "papua new guinea": "papua new guinea",
  "solomon islands": "solomon islands",
  "western samoa": "samoa",
  "samoa": "samoa",
  "east timor": "east timor",
  "timor leste": "east timor",
  "serbia and montenegro": "serbia",
  "yugoslavia": "serbia",
  "kosovo": "kosovo",
  "canary islands": "spain",
  "ascension island": "united kingdom",
  "admiralty islands": "papua new guinea",
  "bougainville island": "papua new guinea",
  "celebes indonesia": "indonesia",
  "dodecanese islands": "greece",
  "unid": "",
  "clandestine": "",
};

export function canonicalCountry(name) {
  const n = normalize(name);
  if (!n) return "";
  return n in ALIASES ? ALIASES[n] : n;
}

export function loggingFlags(logging) {
  let flags = CATEGORY_BITS.heard;
  if (logging?.hasAudioAttach) flags |= CATEGORY_BITS.audio;
  const responseType = String(logging?.qslResponseType ?? "").trim().toLowerCase();
  if (responseType === "email qsl") flags |= CATEGORY_BITS.eqsl;
  if (responseType === "paper qsl" || String(logging?.dateRcvd ?? "").trim() !== "") flags |= CATEGORY_BITS.paper;
  return flags;
}

export function buildLogged(loggings) {
  const countries = new Map();
  for (const l of loggings || []) {
    let names = [];
    if (typeof l.country === "string") names = [l.country];
    else if (l.country) names = [l.country];
    // reports / map can pass {country} only; use country names
    const mapped = typeof l.mapCountry === "string" ? l.mapCountry.trim() : "";
    const country = canonicalCountry(mapped || names[0]);
    if (!country) continue;
    countries.set(country, (countries.get(country) || 0) | loggingFlags(l));
  }
  return { countries };
}

export function visibleCategory(flags, enabled) {
  for (const category of CATEGORY_ORDER) {
    if (enabled.has(category) && (flags & CATEGORY_BITS[category]) !== 0) return category;
  }
  return null;
}

export function shapeCategory(logged, name, enabled) {
  const country = canonicalCountry(name);
  const flags = logged.countries.get(country) || 0;
  return visibleCategory(flags, enabled);
}

// NASWA Radio Country List names mapped to the world GeoJSON names used by
// the map (historical/sub-entities shade their modern parent country).
Object.assign(ALIASES, {
  "abkhazia": "georgia",
  "alaska": "united states of america",
  "anguilla": "united kingdom",
  "ascension island": "united kingdom",
  "azad kashmir": "india",
  "azores": "portugal",
  "bahamas": "the bahamas",
  "bosnia herzegovina": "bosnia and herzegovina",
  "british indian ocean terr": "united kingdom",
  "canada newfoundland": "canada",
  "canary islands": "spain",
  "central african rep": "central african republic",
  "channel islands": "united kingdom",
  "china people s rep": "china",
  "china people s rep hong kong": "china",
  "china people s rep manchuria": "china",
  "china people s rep tibet": "china",
  "congo dem rep": "democratic republic of the congo",
  "congo dem rep katanga": "democratic republic of the congo",
  "congo people s rep": "republic of the congo",
  "cote d ivoire": "ivory coast",
  "czech rep": "czech republic",
  "dominican rep": "dominican republic",
  "ecuador galapagos": "ecuador",
  "england": "united kingdom",
  "equatorial guinea fernando poo": "equatorial guinea",
  "equatorial guinea rio muni": "equatorial guinea",
  "eswatini": "swaziland",
  "fiji islands": "fiji",
  "germany fed rep": "germany",
  "germany fed rep berlin": "germany",
  "germany fed rep d d r": "germany",
  "greece rhodes": "greece",
  "guadeloupe": "france",
  "hawaii": "united states of america",
  "india andaman and nicobar islands": "india",
  "india goa": "india",
  "india kashmir": "india",
  "india sikkim": "india",
  "indonesia bali": "indonesia",
  "indonesia irian jaya": "indonesia",
  "indonesia jawa": "indonesia",
  "indonesia kalimantan": "indonesia",
  "indonesia maluku": "indonesia",
  "indonesia nusa tenggara": "indonesia",
  "indonesia sulawesi": "indonesia",
  "indonesia sumatera": "indonesia",
  "indonesia timor timur": "east timor",
  "italy sicily": "italy",
  "japan ryukyu islands": "japan",
  "korea dem people s rep": "north korea",
  "korea rep": "south korea",
  "malaysia sabah": "malaysia",
  "malaysia sarawak": "malaysia",
  "martinique": "france",
  "morocco french": "morocco",
  "morocco sahara": "western sahara",
  "morocco spanish": "morocco",
  "morocco tangier": "morocco",
  "nagorno karabakh": "azerbaijan",
  "netherlands antilles bonaire": "netherlands",
  "netherlands antilles curacao": "netherlands",
  "nigeria biafra": "nigeria",
  "northern cyprus turkish rep": "cyprus",
  "northern ireland": "united kingdom",
  "panama canal zone": "panama",
  "papua new guinea admiralty is": "papua new guinea",
  "papua new guinea bougainville": "papua new guinea",
  "papua new guinea new britain": "papua new guinea",
  "papua new guinea new guinea terr": "papua new guinea",
  "papua new guinea new ireland": "papua new guinea",
  "papua new guinea papua terr": "papua new guinea",
  "pridnestrovie": "moldova",
  "reunion": "france",
  "russian fed asian": "russia",
  "russian fed european": "russia",
  "russian fed kaliningrad": "russia",
  "russian fed karelia": "russia",
  "scotland": "united kingdom",
  "somalia fed rep of british": "somalia",
  "somalia fed rep of italian": "somalia",
  "spain balearic islands": "spain",
  "st helena": "united kingdom",
  "surinam": "suriname",
  "swan island": "honduras",
  "tanzania": "united republic of tanzania",
  "tanzania zanzibar": "united republic of tanzania",
  "trinidad": "trinidad and tobago",
  "tristan da cunha": "united kingdom",
  "turks and caicos islands": "united kingdom",
  "united arab emirates abu dhabi": "united arab emirates",
  "united arab emirates dubai": "united arab emirates",
  "united arab emirates sharjah": "united arab emirates",
  "vatican city": "italy",
  "vietnam north": "vietnam",
  "vietnam south": "vietnam",
  "wales": "united kingdom",
  "yemen rep north": "yemen",
  "yemen rep south": "yemen",
  "yugoslavia fed rep": "republic of serbia",
});

// NASWA separates Russia into European and Asiatic radio countries; the map
// renders two Russia polygons with these distinct names so each region can be
// coloured independently.
Object.assign(ALIASES, {
  "russian fed european": "russian fed european",
  "russian fed asian": "russian fed asian",
  "russian fed karelia": "russian fed european",
  "russian fed kaliningrad": "russian fed kaliningrad",
  "alaska": "alaska",
  "hawaii": "hawaii",
});
