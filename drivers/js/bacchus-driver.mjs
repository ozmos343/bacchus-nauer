// bacchus-nauer javascript driver runtime (spec §5/§6.7).
// small generic runtime implementing the editor-services algorithms
// against generated declaration tables; no language-specific
// vocabulary. fixture-verified against the go reference (§8).
// cli: node bacchus-driver.mjs <tables.mjs>  (query json stdin)
// library: import { query } and pass generated TABLES.
//
// gap-4 editor-services swap (2026-12-15): the services the ides
// actually consume — composite continuations with example values,
// structured docs (arg/enum lists), written-form stepping with a
// host policy, number spans, name-position definition graph, and
// did-you-mean correction — live here once, mirrored in the go
// reference and the python driver. host policy (decimal step rule,
// fraction reduction, percent ladder, range) is passed in by the
// ide; defaults preserve the fixture-pinned behavior.

const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;
const NUMBER = /^([+-]?(?:\d+\.?\d*|\.\d+))(%|px|deg|ms|s)?$/;
const FRACTION = /^([+-]?\d+)\/(\d+)$/;
const IDENT = /^[A-Za-z_][A-Za-z0-9_-]*$/;
const DELIMS = new Set("(),:!{}");

export function scan(tables, text) {
  const comment = tables.language?.comment ?? "#";
  const toks = [];
  let offset = 0;
  const lines = text.split("\n");
  for (let li = 0; li < lines.length; li++) {
    const line = lines[li];
    let i = 0;
    while (i < line.length) {
      const c = line[i];
      if (c === " " || c === "\t" || c === "\r") { i++; continue; }
      if (comment === "#" && c === "#") {
        const word = line.slice(i).split(/\s+/)[0];
        if (!HEX_COLOR.test(word)) break;
      }
      const start = i;
      if (DELIMS.has(c)) i++;
      else if (c === '"' || c === "'") {
        i++;
        while (i < line.length && line[i] !== c) i++;
        if (i < line.length) i++;
      } else {
        while (i < line.length && !" \t\r".includes(line[i]) && !DELIMS.has(line[i])) i++;
      }
      toks.push({ text: line.slice(start, i), line: li + 1, col: start + 1,
                  start: offset + start, end: offset + i });
    }
    offset += line.length + 1;
  }
  return toks;
}

const unquote = (s) => s.replace(/^["']|["']$/g, "");
export const primByName = (tables, name) =>
  tables.prims.find((p) => p.name === name || (p.aliases || []).includes(name)) || null;
const keywordByName = (tables, name) =>
  (tables.keywords || []).find((k) => k.name === name) || null;
const slotValues = (tables, slot) =>
  slot.values || (slot.valuesRef
    ? (tables.enums?.[slot.valuesRef] || []).map((e) => e.name) : []);

export function rangeString(rng) {
  if (!rng) return "";
  const fmt = (f) => (Number.isInteger(f) ? String(f) : String(f));
  if (rng.min != null && rng.max != null) return `${fmt(rng.min)} to ${fmt(rng.max)}`;
  if (rng.min != null) return `${fmt(rng.min)} and up`;
  if (rng.max != null) return `up to ${fmt(rng.max)}`;
  return "";
}

function slotDoc(tables, prim, slot) {
  const bits = [];
  if (rangeString(slot.range)) bits.push("range " + rangeString(slot.range));
  if (slot.unit) bits.push("unit " + slot.unit);
  if (slot.percent) bits.push("accepts %");
  if ("default" in slot && slot.default !== null && slot.default !== undefined)
    bits.push("default " + slot.default);
  const desc = slot.description || "";
  return desc + (bits.length ? (desc ? " — " : "") + bits.join(", ") : "");
}

/* docs for one slot by prim/slot name (the ide's paramDesc). */
export function slotDocs(tables, primName, slotName) {
  const prim = primByName(tables, primName);
  const slot = prim && (prim.slots || []).find((s) => s.name === slotName);
  return slot ? slotDoc(tables, prim, slot) : "";
}

/* the argument reference list for a prim: name + type/values/
   default/range + description, from the declaration. */
export function primArgs(tables, primName) {
  const prim = primByName(tables, primName);
  if (!prim) return [];
  if (prim.value && clausesOf(tables).length) {
    /* clause-shaped prim: list value + clauses, the surface
       vocabulary, not internal slot names (§16). */
    let desc = renderValueSpec(tables, prim.value);
    if (prim.value.example) desc += " — e.g. " + prim.value.example;
    const out = [{ name: "value", desc }];
    for (const c of [...prefixClauses(tables, prim),
                     ...trailingClauses(tables, prim)])
      out.push({ name: c.id,
                 desc: clausePosition(c) + " clause: " + clauseDoc(tables, c) });
    return out;
  }
  return (prim.slots || []).map((slot) => {
    const bits = [slot.type];
    const vals = slotValues(tables, slot);
    if (vals.length) bits.push("one of " + vals.join(", "));
    if ("default" in slot && slot.default !== null && slot.default !== undefined)
      bits.push("default " + slot.default);
    if (rangeString(slot.range)) bits.push("range " + rangeString(slot.range));
    let desc = bits.join(", ");
    if (slot.description) desc += (desc ? " — " : "") + slot.description;
    return { name: slot.name, desc };
  });
}

/* an enum's entries as a docs list, with the caret's entry
   selected (the blend list shape). */
export function enumList(tables, kind, sel) {
  return (tables.enums?.[kind] || []).map((e) => ({
    name: e.name, desc: e.description || "", sel: e.name === sel,
  }));
}

/* the example value a composite insert carries: a numeric default,
   else a type example, else nothing (the value slot stays open). */
export function exampleValue(slot) {
  if (slot && typeof slot.default === "number") return String(slot.default);
  if (slot && slot.type === "int") return "10";
  if (slot && slot.type === "float") return "0.35";
  return "";
}

export function numericHint(tables, slot) {
  let h = "a number — 50% is a percent, 1/2 a fraction";
  if (slot && slot.unit === "px") h += ", 10px is pixels";
  if (slot && rangeString(slot.range)) h += " — range " + rangeString(slot.range);
  return h + ".";
}

export function definitions(tables, text) {
  const toks = scan(tables, text);
  const defs = [];
  const byLine = new Map();
  for (const t of toks) {
    if (!byLine.has(t.line)) byLine.set(t.line, []);
    byLine.get(t.line).push(t);
  }
  for (const lt of byLine.values()) {
    /* name-first layer: `layer <name> as <effect> ...` and the bare
       `<name> as <effect>(...)` — the name before `as` is the
       definition, the effect after it is not. */
    if (lt.length >= 4 && lt[0].text === "layer" && lt[2].text === "as" &&
        IDENT.test(lt[1].text) && !primByName(tables, lt[1].text) &&
        primByName(tables, lt[3].text)) {
      defs.push({ name: lt[1].text, kind: "as", line: lt[1].line, col: lt[1].col });
      continue;
    }
    if (lt.length >= 3 && lt[1].text === "as" && IDENT.test(lt[0].text) &&
        primByName(tables, lt[2].text)) {
      defs.push({ name: lt[0].text, kind: "as", line: lt[0].line, col: lt[0].col });
      continue;
    }
    for (let i = 0; i + 1 < lt.length; i++) {
      const t = lt[i], n = lt[i + 1];
      if (["as", "alias", "sub", "group"].includes(t.text)) {
        if (IDENT.test(unquote(n.text)))
          defs.push({ name: unquote(n.text), kind: t.text, line: n.line, col: n.col });
      } else if (["prim", "strategy", "playbook"].includes(t.text)) {
        if (n.text[0] === '"' || n.text[0] === "'")
          defs.push({ name: unquote(n.text), kind: t.text, line: n.line, col: n.col });
      }
    }
  }
  defs.sort((a, b) => a.line - b.line || a.col - b.col);
  return defs;
}

export function references(tables, text) {
  const toks = scan(tables, text);
  const defNames = new Set(definitions(tables, text).map((d) => d.name));
  const refs = [];
  for (let i = 0; i < toks.length; i++) {
    const t = toks[i];
    if (t.text === "use" && i + 1 < toks.length) {
      let n = toks[i + 1];
      if (n.text === "preset" && i + 2 < toks.length) n = toks[i + 2];
      refs.push({ name: unquote(n.text), line: n.line, col: n.col });
    } else if (defNames.has(t.text) &&
               toks.filter((x) => x.line === t.line).length === 1) {
      refs.push({ name: t.text, line: t.line, col: t.col });
    }
  }
  return refs;
}

/* is the token at index i of its line a name position — a
   definition or a use of a defined name — rather than a prim, a
   slot, or a value? name positions: the first token of a line,
   after use/sub/alias/preset, after layer (unless it is a prim),
   and after `as` (unless the `as` pins a prim in a name-first
   line). a first token that is a prim with a trailing `as` is the
   prim, not a use of a definition shadowing it. */
function isNameUse(tables, lt, i) {
  if (i === 0)
    return !(primByName(tables, lt[0].text) &&
             lt.findIndex((t) => t.text === "as") > 1);
  const prev = lt[i - 1].text;
  if (["use", "sub", "alias", "preset"].includes(prev)) return true;
  if (prev === "layer") return !primByName(tables, lt[i].text);
  if (prev === "as") {
    if (i - 1 <= 2 && primByName(tables, lt[i].text)) return false;
    return true;
  }
  return false;
}

/* every name-position occurrence of a defined name: definition,
   bare and parenthesised references, use lines, as names. the
   find-uses / rename / go-to-definition graph (§6.5). */
export function nameUses(tables, text, name) {
  const toks = scan(tables, text);
  const byLine = new Map();
  for (const t of toks) {
    if (!byLine.has(t.line)) byLine.set(t.line, []);
    byLine.get(t.line).push(t);
  }
  const uses = [];
  for (const lt of byLine.values())
    for (let i = 0; i < lt.length; i++)
      if (lt[i].text === name && isNameUse(tables, lt, i))
        uses.push({ line: lt[i].line, col: lt[i].col,
                    start: lt[i].start, end: lt[i].end });
  uses.sort((a, b) => a.start - b.start);
  return uses;
}

function levenshtein(a, b) {
  let prev = Array.from({ length: b.length + 1 }, (_, j) => j);
  for (let i = 1; i <= a.length; i++) {
    const cur = [i];
    for (let j = 1; j <= b.length; j++) {
      cur.push(Math.min(prev[j] + 1, cur[j - 1] + 1,
                        prev[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1)));
    }
    prev = cur;
  }
  return prev[b.length];
}

export function suggest(name, candidates) {
  if (!candidates.length) return "";
  let best = candidates[0], bestDist = Infinity;
  for (const c of candidates) {
    const dist = levenshtein(name.toLowerCase(), c.toLowerCase());
    if (dist < bestDist) { best = c; bestDist = dist; }
  }
  return bestDist <= Math.max(1, Math.floor(name.length / 3)) ? best : "";
}

/* damerau–levenshtein (transposition counts once), for the
   correction popup: the token at the caret is invalid here but
   close to exactly one valid token. returns that token, or "". */
function damerau(a, b) {
  const m = a.length, n = b.length;
  const d = Array.from({ length: m + 1 }, (_, i) =>
    Array.from({ length: n + 1 }, (_, j) => (i === 0 ? j : j === 0 ? i : 0)));
  for (let i = 1; i <= m; i++)
    for (let j = 1; j <= n; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1,
                         d[i - 1][j - 1] + cost);
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1])
        d[i][j] = Math.min(d[i][j], d[i - 2][j - 2] + 1);
    }
  return d[m][n];
}

export function correction(name, candidates) {
  if (name.length < 2) return "";
  const maxDist = name.length >= 5 ? 2 : 1;
  let best = "", bestDist = Infinity, ties = 0;
  for (const c of candidates) {
    const dist = damerau(name.toLowerCase(), c.toLowerCase());
    if (dist < bestDist) { bestDist = dist; best = c; ties = 1; }
    else if (dist === bestDist) ties++;
  }
  return best && bestDist >= 1 && bestDist <= maxDist && ties === 1 ? best : "";
}

/* clause editor services (spec §16): continuations, docs-at-caret,
   correction, and diagnostics for declared clauses and prim
   values. mirrored in the go reference and the python driver;
   fixtures (§8) keep all three honest. old tables without clauses
   never reach this code — slice-1 slot behavior is untouched, and
   nothing here touches host globals, so the module evaluates in a
   browser host with no `process` (§15.3). */

const clausesOf = (tables) => tables.clauses || [];
const clauseById = (tables, id) =>
  clausesOf(tables).find((c) => c.id === id) || null;
const clausePosition = (c) => c.position || "trailing";
const clauseCardinality = (c) => c.cardinality || "optional";
const specValues = (tables, spec) =>
  !spec ? [] : spec.values || (spec.valuesRef
    ? (tables.enums?.[spec.valuesRef] || []).map((e) => e.name) : []);

export function renderValueSpec(tables, spec) {
  if (!spec) return "";
  switch (spec.kind) {
    case "scalar": {
      const bits = [spec.type];
      if (spec.unit) bits.push("unit " + spec.unit);
      if (spec.units?.length) bits.push("unit " + spec.units.join("|"));
      if (rangeString(spec.range)) bits.push("range " + rangeString(spec.range));
      if (spec.percent) bits.push("accepts %");
      if ("default" in spec && spec.default !== null && spec.default !== undefined)
        bits.push("default " + spec.default);
      return bits.join(", ");
    }
    case "enum": {
      let out = "one of " + specValues(tables, spec).join(", ");
      if (spec.bare) out += " (bare, or after the lead)";
      if ("default" in spec && spec.default != null) out += ", default " + spec.default;
      return out;
    }
    case "duration-mode": {
      let out = "duration-mode: <d> [fixed|stretch], stretch [fraction], " +
                "over <d>|fixed|stretch [fraction]";
      if ("default" in spec && spec.default != null) out += ", default " + spec.default;
      return out;
    }
    case "coord-pair":
      return "coord-pair (" + (spec.components || [])
        .map((c) => renderValueSpec(tables, c)).join("; ") + ")";
    case "range":
      return "range: " + renderValueSpec(tables, spec.scalar) + " -> same";
    case "tuple-range":
      return "tuple-range: (" + renderValueSpec(tables, spec.scalar) +
             ", same) -> (same, same)";
    case "axis-ranges":
      return "axis-ranges " + (spec.axes || []).join("|") + ": " +
             renderValueSpec(tables, spec.scalar) + " -> same, per axis";
    case "sequence": {
      const parts = (spec.parts || []).map((part) => {
        let text;
        if (part.literal) {
          text = part.literal;
          if (part.choices?.length) text += " [" + part.choices.join("|") + "]";
        } else text = "<" + renderValueSpec(tables, part.value) + ">";
        return part.optional ? "[" + text + "]" : text;
      });
      return "sequence: " + parts.join(" ");
    }
    case "alternatives":
      return "alternatives: " + (spec.alternatives || []).map((alt) => {
        const text = renderValueSpec(tables, alt);
        return alt.name ? `${alt.name} (${text})` : text;
      }).join(" | ");
    case "string":
      return spec.bare ? "bare name" : "quoted string";
    case "regex-or-string":
      return "quoted string or /regex/";
    case "target":
      return "target address (host addressing grammar)";
    default:
      return spec.kind;
  }
}

export function clauseDoc(tables, clause) {
  let doc = clause.description + " — e.g. " + clause.example;
  if (clause.value) doc += " (" + renderValueSpec(tables, clause.value) + ")";
  return doc;
}

function trailingClauses(tables, prim) {
  const out = [], seen = new Set();
  const add = (c) => {
    if (!c || seen.has(c.id) || clausePosition(c) !== "trailing") return;
    if (c.prims?.length && !c.prims.includes(prim.name)) return;
    seen.add(c.id);
    out.push(c);
  };
  for (const shape of tables.statementShapes || [])
    for (const ref of shape.clauses || []) add(clauseById(tables, ref));
  for (const ref of prim.clauses || []) add(clauseById(tables, ref));
  return out;
}

function prefixClauses(tables, prim) {
  return (prim.clauses || []).map((ref) => clauseById(tables, ref))
    .filter((c) => c && clausePosition(c) === "prefix");
}

const bareEnumClause = (tables, prim) =>
  trailingClauses(tables, prim).find(
    (c) => c.value?.kind === "enum" && c.value.bare) || null;
const durationClauseOf = (tables, prim) =>
  trailingClauses(tables, prim).find(
    (c) => c.value?.kind === "duration-mode") || null;

function valueAxes(spec) {
  if (!spec) return [];
  let out = [...(spec.axes || [])];
  for (const alt of spec.alternatives || []) out = out.concat(valueAxes(alt));
  return out;
}

function valueLeads(spec) {
  if (!spec) return [];
  let out = [...(spec.lead || [])];
  for (const alt of spec.alternatives || []) out = out.concat(valueLeads(alt));
  for (const part of spec.parts || []) out = out.concat(valueLeads(part.value));
  return out;
}

const normalizeEnum = (s) => s.toLowerCase().replace(/_/g, "-");
const enumMatch = (values, tok) =>
  values.some((v) => normalizeEnum(v) === normalizeEnum(tok));
const isNumberToken = (s) => NUMBER.test(s) || FRACTION.test(s);

/* split a prim line into prefix/value/clause segments. null when
   the line is not a clause-shaped prim line (no clauses declared,
   prim has no value, or what follows the prim name cannot start a
   value, prefix clause, or target). */
function analyzePrimLine(tables, lt) {
  if (!clausesOf(tables).length) return null;
  let prim = null, primIdx = -1;
  for (let i = 0; i < lt.length; i++) {
    const p = primByName(tables, lt[i].text);
    if (p) { prim = p; primIdx = i; break; }
  }
  if (!prim || !prim.value || primIdx + 1 >= lt.length) return null;
  let rest = lt.slice(primIdx + 1);
  const pl = { prim, primIdx, segs: [], valueStarted: false };
  if (rest[0].text === ":") {
    rest = rest.slice(1);
    if (!rest.length) return pl;
  } else {
    const first = rest[0].text;
    let valueStart = first === "(" || first[0] === '"' || first[0] === "'" ||
      first[0] === "#" || valueAxes(prim.value).includes(first) ||
      valueLeads(prim.value).includes(first) || isNumberToken(first) ||
      prefixClauses(tables, prim).some((c) => (c.lead || []).includes(first));
    if (!valueStart) {
      let comma = -1, depth = 0;
      for (let i = 0; i < rest.length; i++) {
        if (rest[i].text === "(") depth++;
        else if (rest[i].text === ")") depth--;
        else if (rest[i].text === "," && depth === 0) { comma = i; break; }
      }
      if (comma < 0) return null;
      pl.segs.push({ kind: "target", toks: rest.slice(0, comma) });
      rest = rest.slice(comma + 1);
      if (!rest.length) return pl;
    }
  }
  classifyPrimLine(tables, pl, rest);
  return pl;
}

function classifyPrimLine(tables, pl, rest) {
  const rawSegs = [];
  let cur = [], depth = 0;
  for (const t of rest) {
    if (t.text === "(") depth++;
    else if (t.text === ")" && depth > 0) depth--;
    if (t.text === "," && depth === 0) { rawSegs.push(cur); cur = []; continue; }
    cur.push(t);
  }
  rawSegs.push(cur);
  const axes = valueAxes(pl.prim.value);
  let axisRun = false;
  for (const seg of rawSegs) {
    if (!seg.length) continue;
    const first = seg[0].text;
    if (!pl.valueStarted) {
      const prefix = prefixClauses(tables, pl.prim)
        .find((c) => (c.lead || []).includes(first));
      if (prefix) {
        pl.segs.push({ kind: "prefix", clause: prefix, toks: seg });
        axisRun = false;
        continue;
      }
    }
    if (axes.includes(first) && (!pl.valueStarted || axisRun)) {
      pl.segs.push({ kind: "value", toks: seg, axis: true });
      pl.valueStarted = true;
      axisRun = true;
      continue;
    }
    if (!pl.valueStarted) {
      pl.segs.push({ kind: "value", toks: seg });
      pl.valueStarted = true;
      axisRun = false;
      continue;
    }
    axisRun = false;
    pl.segs.push(identifyClause(tables, pl, seg));
  }
}

function identifyClause(tables, pl, seg) {
  const first = seg[0].text;
  for (const c of trailingClauses(tables, pl.prim))
    if ((c.lead || []).includes(first))
      return { kind: "clause", clause: c, toks: seg };
  const bare = bareEnumClause(tables, pl.prim);
  if (bare && enumMatch(specValues(tables, bare.value), first))
    return { kind: "clause", clause: bare, toks: seg };
  const duration = durationClauseOf(tables, pl.prim);
  if (duration) {
    if (isNumberToken(first))
      return { kind: "clause", clause: duration, toks: seg };
    if (first === "fixed")
      return { kind: "clause", clause: duration, toks: seg, fixed: true };
  }
  return { kind: "unknown", toks: seg };
}

const presentClauses = (pl) =>
  new Set(pl.segs.filter((s) => s.clause).map((s) => s.clause.id));
const presentAxes = (pl) =>
  new Set(pl.segs.filter((s) => s.axis && s.toks.length)
    .map((s) => s.toks[0].text));

function clauseExampleValue(clause) {
  let ex = clause.example.replace(/,$/, "");
  for (const lead of clause.lead || [])
    if (ex.startsWith(lead + " ")) return ex.slice(lead.length + 1);
  return ex;
}

function clauseContinuation(tables, clause, insertPrefix) {
  const insert = insertPrefix + clause.example;
  const cont = { kind: "clause", name: clause.name, insertText: insert,
                 docs: clauseDoc(tables, clause) };
  for (const lead of clause.lead || []) {
    if (clause.example.startsWith(lead + " ")) {
      const start = insertPrefix.length + lead.length + 1;
      let end = insert.length;
      if (clause.example.endsWith(",")) end--;
      if (start < end) cont.selectSpan = [start, end];
      break;
    }
  }
  return cont;
}

function enumValueContinuations(tables, clause, insertPrefix) {
  return specValues(tables, clause.value).map((v) => {
    const entry = (tables.enums?.[clause.value.valuesRef] || [])
      .find((e) => e.name === v);
    return { kind: "enum", name: v, insertText: insertPrefix + v + " ",
             docs: entry?.description || "" };
  });
}

function trailingContinuations(tables, pl, insertPrefix) {
  const present = presentClauses(pl);
  const out = [];
  for (const c of trailingClauses(tables, pl.prim)) {
    if (present.has(c.id) &&
        !["repeatable", "one-or-more"].includes(clauseCardinality(c)))
      continue;
    out.push(clauseContinuation(tables, c, insertPrefix));
    if (c.value?.kind === "duration-mode")
      out.push({ kind: "clause", name: "stretch",
                 insertText: insertPrefix + "stretch ",
                 docs: clauseDoc(tables, c) });
    if (c.value?.kind === "enum" && c.value.bare)
      out.push(...enumValueContinuations(tables, c, insertPrefix));
  }
  return out;
}

function prefixContinuations(tables, pl) {
  const present = presentClauses(pl);
  const out = [];
  for (const c of prefixClauses(tables, pl.prim)) {
    if (present.has(c.id) &&
        !["repeatable", "one-or-more"].includes(clauseCardinality(c)))
      continue;
    const cont = clauseContinuation(tables, c, "");
    cont.insertText += " ";
    out.push(cont);
  }
  return out;
}

function valueContinuations(tables, prim, insertPrefix) {
  const out = [], seen = new Set();
  const add = (c) => {
    if (!c.name || seen.has(c.name)) return;
    seen.add(c.name);
    out.push(c);
  };
  const walk = (spec) => {
    if (!spec) return;
    if (spec.kind === "alternatives") {
      for (const alt of spec.alternatives || []) walk(alt);
      return;
    }
    for (const lead of spec.lead || [])
      add({ kind: "value", name: lead, insertText: insertPrefix + lead + " ",
            docs: spec.description || renderValueSpec(tables, spec),
            reopen: true });
    if (spec.kind === "axis-ranges") {
      for (const axis of spec.axes || [])
        add({ kind: "value", name: axis,
              insertText: insertPrefix + axis + " ",
              docs: renderValueSpec(tables, spec), reopen: true });
      return;
    }
    if (!(spec.lead || []).length && spec.example)
      add({ kind: "value", name: spec.example,
            insertText: insertPrefix + spec.example,
            docs: renderValueSpec(tables, spec) });
  };
  walk(prim.value);
  if (!out.length && prim.value?.example)
    add({ kind: "value", name: prim.value.example,
          insertText: insertPrefix + prim.value.example,
          docs: renderValueSpec(tables, prim.value) });
  return out;
}

function clauseValueContinuations(tables, clause) {
  if (!clause.value) return [];
  if (clause.value.kind === "enum")
    return enumValueContinuations(tables, clause, "");
  if (clause.value.kind === "duration-mode")
    return ["0.35s fixed", "stretch", "stretch 1/2"].map((name) => ({
      kind: "value", name, insertText: name + " ",
      docs: clauseDoc(tables, clause) }));
  const ex = clauseExampleValue(clause);
  return [{ kind: "value", name: "e.g. " + ex, matchText: ex,
            insertText: ex + (clausePosition(clause) === "prefix" ? ", " : " "),
            docs: clauseDoc(tables, clause) }];
}

function remainingAxisContinuations(tables, pl, insertPrefix) {
  const present = presentAxes(pl);
  return valueAxes(pl.prim.value).filter((axis) => !present.has(axis))
    .map((axis) => ({ kind: "value", name: axis,
                      insertText: insertPrefix + axis + " ",
                      docs: renderValueSpec(tables, pl.prim.value),
                      reopen: true }));
}

function clauseContinuations(tables, before, prim) {
  const pl = analyzePrimLine(tables, before) ||
    { prim, primIdx: -1, segs: [], valueStarted: false };
  if (!pl.segs.length && !pl.valueStarted &&
      before[before.length - 1].text !== ",")
    return [...prefixContinuations(tables, pl),
            ...valueContinuations(tables, prim, "")];
  const last = before[before.length - 1].text;
  const seg = pl.segs[pl.segs.length - 1];
  if (seg?.clause && seg.toks.length === 1 &&
      (seg.clause.lead || []).includes(last) &&
      seg.clause.value && seg.clause.value.kind !== "duration-mode")
    return clauseValueContinuations(tables, seg.clause);
  if (seg?.axis && seg.toks.length === 1 && prim.value?.example)
    return [{ kind: "value", name: "e.g. " + prim.value.example,
              matchText: prim.value.example,
              insertText: prim.value.example + " ",
              docs: renderValueSpec(tables, prim.value) }];
  if (last === ",") {
    if (!pl.valueStarted)
      return [...prefixContinuations(tables, pl),
              ...valueContinuations(tables, prim, "")];
    const out = trailingContinuations(tables, pl, "");
    if (seg?.axis) out.unshift(...remainingAxisContinuations(tables, pl, ""));
    return out;
  }
  if (last === prim.name || (prim.aliases || []).includes(last) || last === ":")
    return [...prefixContinuations(tables, pl),
            ...valueContinuations(tables, prim, "")];
  if (!pl.valueStarted) return valueContinuations(tables, prim, ", ");
  if (last === "->") {
    if (!prim.value?.example) return [];
    return [{ kind: "value", name: "e.g. " + prim.value.example,
              matchText: prim.value.example,
              insertText: prim.value.example + " ",
              docs: renderValueSpec(tables, prim.value) }];
  }
  const out = trailingContinuations(tables, pl, ", ");
  if (seg?.axis) out.unshift(...remainingAxisContinuations(tables, pl, ", "));
  return out;
}

function clauseDocsAtCaret(tables, lt, tok) {
  const pl = analyzePrimLine(tables, lt);
  if (!pl) return null;
  for (const seg of pl.segs) {
    if (!seg.toks.some((t) => t.start === tok.start)) continue;
    if (seg.kind === "prefix" || seg.kind === "clause") {
      const c = seg.clause;
      if (c.value?.kind === "enum" &&
          enumMatch(specValues(tables, c.value), unquote(tok.text)))
        return null;
      const out = { found: true, kind: "clause", name: c.id, label: c.name,
                    docs: clauseDoc(tables, c) };
      if (c.value?.kind === "enum" && c.value.valuesRef) {
        out.listKind = "enum";
        out.list = enumList(tables, c.value.valuesRef, null);
      }
      return out;
    }
    if (seg.kind === "value") {
      let docs = renderValueSpec(tables, pl.prim.value);
      if (pl.prim.value.example) docs += " — e.g. " + pl.prim.value.example;
      return { found: true, kind: "value", name: pl.prim.name,
               label: pl.prim.name + " value", docs };
    }
    if (seg.kind === "unknown") {
      const cands = clauseCandidates(tables, pl.prim);
      const sug = correction(tok.text, cands) || suggest(tok.text, cands);
      let docs = `unknown clause '${tok.text}' on a ${pl.prim.name} line`;
      if (sug) docs += " — did you mean " + sug + "?";
      return { found: false, name: unquote(tok.text), docs, suggestion: sug };
    }
    return null;
  }
  return null;
}

function clauseCandidates(tables, prim) {
  const seen = new Set(), out = [];
  const add = (s) => { if (s && !seen.has(s)) { seen.add(s); out.push(s); } };
  for (const c of trailingClauses(tables, prim)) {
    for (const lead of c.lead || []) add(lead);
    if (c.value?.kind === "duration-mode") add("fixed");
    if (c.value?.kind === "enum" && c.value.bare)
      for (const v of specValues(tables, c.value)) add(v);
  }
  return out;
}

function correctionCandidates(tables) {
  const seen = new Set(), out = [];
  const add = (s) => { if (s && !seen.has(s)) { seen.add(s); out.push(s); } };
  for (const c of clausesOf(tables)) {
    for (const lead of c.lead || []) add(lead);
    if (c.value?.kind === "enum" && c.value.bare)
      for (const v of specValues(tables, c.value)) add(v);
  }
  for (const p of tables.prims) add(p.name);
  for (const k of tables.keywords || []) add(k.name);
  return out;
}

function rangedScalar(spec) {
  if (!spec) return null;
  if (spec.kind === "scalar" && spec.range) return spec;
  const fromScalar = rangedScalar(spec.scalar);
  if (fromScalar) return fromScalar;
  for (const alt of spec.alternatives || []) {
    const got = rangedScalar(alt);
    if (got) return got;
  }
  return null;
}

function clauseDiagnostics(tables, lt) {
  const pl = analyzePrimLine(tables, lt);
  if (!pl) return [];
  const diags = [];
  const counts = {};
  for (const seg of pl.segs) {
    if (!seg.clause) continue;
    counts[seg.clause.id] = (counts[seg.clause.id] || 0) + 1;
    const card = clauseCardinality(seg.clause);
    if (counts[seg.clause.id] > 1 &&
        !["repeatable", "one-or-more"].includes(card)) {
      const tok = seg.toks[0];
      diags.push({ severity: "error", code: "duplicate-clause",
        message: `duplicate ${seg.clause.id} clause on a ${pl.prim.name} line; ` +
                 `the clause is ${card}, e.g. '${seg.clause.example}'`,
        line: tok.line, col: tok.col });
    }
  }
  const outOfRange = (tok, clause, range) => ({
    severity: "error", code: "clause-out-of-range",
    message: `${clause.id} clause: ${tok.text} is outside range ` +
             `${rangeString(range)}, e.g. '${clause.example}'`,
    line: tok.line, col: tok.col });
  for (const seg of pl.segs) {
    if (seg.kind === "unknown") {
      const tok = seg.toks[0];
      const bare = bareEnumClause(tables, pl.prim);
      if (bare) {
        const vals = specValues(tables, bare.value);
        const sug = correction(tok.text, vals);
        if (sug) {
          diags.push({ severity: "error", code: "unknown-enum-value",
            message: `${bare.id} clause: '${tok.text}' is not one of ${vals.join(", ")}`,
            line: tok.line, col: tok.col, suggestion: sug, validSet: vals });
          continue;
        }
      }
      const cands = clauseCandidates(tables, pl.prim);
      diags.push({ severity: "error", code: "unknown-clause",
        message: `unknown clause '${tok.text}' on a ${pl.prim.name} line; ` +
                 `expected one of ${cands.join(", ")}`,
        line: tok.line, col: tok.col,
        suggestion: correction(tok.text, cands) || suggest(tok.text, cands),
        validSet: cands });
      continue;
    }
    if (seg.kind === "value") {
      const scalar = rangedScalar(pl.prim.value);
      if (!scalar) continue;
      for (const t of seg.toks) {
        if (!isNumberToken(t.text)) continue;
        const [v, ok] = numericValue(t.text);
        if (!ok) continue;
        if (t.text.endsWith("%") && !scalar.percent && scalar.unit !== "%")
          continue;
        if ((scalar.range.min != null && v < scalar.range.min) ||
            (scalar.range.max != null && v > scalar.range.max))
          diags.push({ severity: "error", code: "out-of-range",
            message: `${pl.prim.name} value: ${t.text} is outside range ` +
                     rangeString(scalar.range),
            line: t.line, col: t.col });
      }
      continue;
    }
    if (seg.kind !== "clause" && seg.kind !== "prefix") continue;
    const c = seg.clause, tok = seg.toks[0];
    if (seg.fixed) {
      diags.push({ severity: "error", code: "missing-clause-value",
        message: "a fixed duration needs a value, e.g. '0.35s fixed'",
        line: tok.line, col: tok.col });
      continue;
    }
    if (!c.value) continue;
    const vals = (c.lead || []).includes(tok.text) ? seg.toks.slice(1) : seg.toks;
    if (!vals.length && c.value.kind !== "duration-mode") {
      diags.push({ severity: "error", code: "missing-clause-value",
        message: `${c.id} clause needs a value, e.g. '${c.example}'`,
        line: tok.line, col: tok.col });
      continue;
    }
    if (c.value.kind === "enum") {
      if (vals.length && !enumMatch(specValues(tables, c.value), vals[0].text) &&
          IDENT.test(vals[0].text)) {
        const valsList = specValues(tables, c.value);
        diags.push({ severity: "error", code: "unknown-enum-value",
          message: `${c.id} clause: '${vals[0].text}' is not one of ${valsList.join(", ")}`,
          line: vals[0].line, col: vals[0].col,
          suggestion: correction(vals[0].text, valsList) ||
                      suggest(vals[0].text, valsList),
          validSet: valsList });
      }
    } else if (c.value.kind === "scalar") {
      if (vals.length && c.value.range) {
        const [v, ok] = numericValue(vals[0].text);
        if (ok && ((c.value.range.min != null && v < c.value.range.min) ||
                   (c.value.range.max != null && v > c.value.range.max)))
          diags.push(outOfRange(vals[0], c, c.value.range));
      }
    } else if (c.value.kind === "coord-pair") {
      const nums = vals.filter((t) => isNumberToken(t.text));
      nums.forEach((t, i) => {
        const comp = (c.value.components || [])[i];
        if (!comp?.range) return;
        const [v, ok] = numericValue(t.text);
        if (ok && ((comp.range.min != null && v < comp.range.min) ||
                   (comp.range.max != null && v > comp.range.max)))
          diags.push(outOfRange(t, c, comp.range));
      });
    } else if (c.value.kind === "duration-mode") {
      seg.toks.forEach((t, i) => {
        if (t.text !== "stretch" || i + 1 >= seg.toks.length) return;
        const fracTok = seg.toks[i + 1];
        const [v, ok] = numericValue(fracTok.text);
        if (ok && (v <= 0 || v > 1))
          diags.push({ severity: "error", code: "clause-out-of-range",
            message: `stretch fraction must be over 0 and at most 1, not ${fracTok.text}`,
            line: fracTok.line, col: fracTok.col });
      });
    }
  }
  diags.sort((a, b) => a.line - b.line || a.col - b.col ||
                       (a.code < b.code ? -1 : a.code > b.code ? 1 : 0));
  return diags;
}

function clauseScalarAt(tables, lt, offset) {
  const pl = analyzePrimLine(tables, lt);
  if (!pl) return null;
  for (const seg of pl.segs) {
    const tok = seg.toks.find((t) => offset >= t.start && offset <= t.end);
    if (!tok) continue;
    if (seg.clause?.value) {
      if (["scalar", "duration-mode"].includes(seg.clause.value.kind))
        return seg.clause.value;
      if (seg.clause.value.kind === "coord-pair") {
        let idx = 0;
        for (const nt of seg.toks) {
          if (nt.start === tok.start) break;
          if (isNumberToken(nt.text)) idx++;
        }
        return (seg.clause.value.components || [])[idx] || null;
      }
      return null;
    }
    if (seg.kind === "value") return rangedScalar(pl.prim.value);
    return null;
  }
  return null;
}

export function continuations(tables, text, caret) {
  const toks = scan(tables, text);
  const line = text.slice(0, caret).split("\n").length;
  const before = toks.filter((t) => t.line === line && t.end <= caret);
  const out = [];
  const addPrims = () => {
    for (const p of tables.prims) {
      if (p.value) {
        /* clause-shaped prim: composite insert is the declared
           value example, never a slot name (§16). */
        const ex = p.value.example || "";
        const insert = `${p.name}: ${ex}`;
        out.push({ kind: "prim", name: p.name, insertText: insert,
                   selectSpan: ex ? [p.name.length + 2, insert.length]
                                  : undefined,
                   docs: p.description });
        continue;
      }
      const slots = p.slots || [];
      const first = slots.find((s) => "default" in s && s.default !== null &&
                                      s.default !== undefined) || slots[0];
      if (first) {
        const ex = exampleValue(first);
        const insert = `${p.name} ${first.name} ${ex}`;
        out.push({ kind: "prim", name: p.name, insertText: insert,
                   selectSpan: ex ? [p.name.length + 1 + first.name.length + 1,
                                     insert.length] : undefined,
                   docs: p.description });
      } else {
        out.push({ kind: "prim", name: p.name, insertText: p.name + " ",
                   docs: p.description });
      }
    }
  };
  const addKeywords = () => {
    for (const k of tables.keywords || [])
      out.push({ kind: "keyword", name: k.name, insertText: k.name + " ",
                 docs: k.description + (k.usage ? " — e.g. " + k.usage : ""),
                 reopen: ["layer", "use", "blend", "fade"].includes(k.name) });
  };
  const defDocs = (df) =>
    df.kind === "sub" ? "a named subroutine — reference it by its bare name."
    : df.kind === "alias" ? "a parametrized effect — reference it by its bare name."
    : df.kind === "as" ? "a layer — copy it with `use " + df.name +
                         "` or reference it by its bare name."
    : `${df.kind} defined line ${df.line}`;
  const addDefs = (kinds) => {
    for (const df of definitions(tables, text)) {
      if (kinds && !kinds.includes(df.kind)) continue;
      out.push({ kind: df.kind === "as" ? "name" : df.kind, name: df.name,
                 insertText: df.name + " ", docs: defDocs(df) });
    }
  };
  if (!before.length) { addKeywords(); addPrims(); addDefs(); return out; }
  const last = before[before.length - 1].text;
  const blends = tables.enums?.blends || [];
  if ((last === "blend" || last === "fade") && blends.length)
    return blends.map((e) => ({ kind: "blend", name: e.name,
                                 insertText: e.name + " ",
                                 docs: e.description || "" }));
  if (blends.some((e) => e.name === last) && before.length >= 2 &&
      ["blend", "fade"].includes(before[before.length - 2].text))
    return [{ kind: "value", name: "80%", insertText: "80% ",
              docs: "blend opacity — a percent (80%), a fraction (1/2), or a plain number (0.8)." }];
  if (last === "layer") { addPrims(); return out; }
  if (last === "use") {
    if ((tables.catalogs || []).some((c) => c.name === "presets"))
      out.push({ kind: "keyword", name: "preset", insertText: "preset ",
                 docs: "inline another preset's layers", reopen: true });
    for (const df of definitions(tables, text))
      if (df.kind === "as")
        out.push({ kind: "name", name: df.name, insertText: df.name + " ",
                   docs: "re-use the layer named “" + df.name + "” — a flat copy" });
    return out;
  }
  if (last === "as" || last === "preset") return out;
  let prim = null, primIdx = -1;
  for (let i = 0; i < before.length; i++) {
    const p = primByName(tables, before[i].text);
    if (p) { prim = p; primIdx = i; break; }
  }
  if (prim) {
    if (clausesOf(tables).length && prim.value)
      return clauseContinuations(tables, before, prim);
    const slotItemsFor = (s) => {
      const vals = slotValues(tables, s);
      if (vals.length)
        return vals.map((v) => ({
          kind: s.name === "palette" ? "palette"
              : s.name === "detector" ? "detector" : "enum",
          name: v, insertText: v + " ", docs: "" }));
      if (s.type === "bool")
        return ["true", "false"].map((v) => ({ kind: "bool", name: v,
                                               insertText: v + " ", docs: "" }));
      const ex = exampleValue(s);
      if (ex)
        return [{ kind: "value", name: "e.g. " + ex, matchText: ex,
                  insertText: ex + " ", docs: numericHint(tables, s) }];
      return [{ kind: "literal", name: s.type, insertText: "",
                docs: slotDoc(tables, prim, s) }];
    };
    for (const s of prim.slots || [])
      if (s.name === last) return slotItemsFor(s);
    /* `palette dense mode ` — the mode keyword fills the prim's
       <keyword>_mode slot (palette_mode) when it has one. */
    const present0 = new Set(before.map((t) => t.text));
    const modeSlot = (prim.slots || []).find(
      (s) => s.name.endsWith("_" + last) &&
             present0.has(s.name.slice(0, -(last.length + 1))));
    if (modeSlot) return slotItemsFor(modeSlot);
    const present = new Set(before.slice(primIdx + 1).map((t) => t.text));
    for (const s of prim.slots || []) {
      if (present.has(s.name)) continue;
      const ex = exampleValue(s);
      const insert = `${s.name} ${ex}`;
      out.push({ kind: "slot", name: s.name, insertText: insert,
                 selectSpan: ex ? [s.name.length + 1, insert.length] : undefined,
                 docs: s.description || "", advanced: !!s.advanced });
    }
    for (const kw of ["blend", "fade", "as"]) {
      const k = keywordByName(tables, kw);
      if (k) out.push({ kind: "keyword", name: kw, insertText: kw + " ",
                        docs: kw === "as"
                          ? "name this layer so a later use line can copy it"
                          : kw === "blend"
                          ? "the blend — blend <blend> [<opacity>]"
                          : "fade means the same thing as blend",
                        reopen: kw !== "as" });
    }
    return out;
  }
  addKeywords(); addPrims(); addDefs();
  return out;
}

export function docsAtCaret(tables, text, caret) {
  const toks = scan(tables, text);
  const tok = toks.find((t) => caret > t.start && caret < t.end) ||
              toks.find((t) => t.start === caret) ||
              toks.find((t) => caret >= t.start && caret <= t.end);
  if (!tok) return { found: false };
  const name = unquote(tok.text);
  const blends = tables.enums?.blends || [];
  const p = primByName(tables, name);
  if (p) return { found: true, kind: "prim", name: p.name, label: p.name,
                  docs: p.description, listKind: "args",
                  list: primArgs(tables, p.name) };
  if ((name === "blend" || name === "fade") && blends.length) {
    const k = keywordByName(tables, name);
    return { found: true, kind: "keyword", name, label: "blend",
             docs: k ? k.description : "", listKind: "blends",
             list: enumList(tables, "blends", null) };
  }
  if (blends.some((e) => e.name === name))
    return { found: true, kind: "blend", name, label: "blend " + name,
             docs: blends.find((e) => e.name === name).description || "",
             listKind: "blends", list: enumList(tables, "blends", name) };
  if (clausesOf(tables).length) {
    const clauseDocs = clauseDocsAtCaret(
      tables, toks.filter((x) => x.line === tok.line), tok);
    if (clauseDocs) return clauseDocs;
  }
  const kwName = ["(", ")", ":"].includes(tok.text) ? "parens"
    : tok.text.startsWith("$") && tok.text.length > 1 ? "$" : name;
  const k = keywordByName(tables, kwName);
  if (k) return { found: true, kind: "keyword", name: k.name,
                  label: kwName === "$" ? tok.text : k.name,
                  docs: k.description + (k.usage ? " — e.g. " + k.usage : "") };
  for (const [kind, entries] of Object.entries(tables.enums || {}))
    for (const e of entries)
      if (e.name === name)
        return { found: true, kind: "enum-value", name: e.name,
                 label: e.name,
                 docs: `${kind}: ${e.description || ""}`.trim() };
  const lineToks = toks.filter((x) => x.line === tok.line);
  let linePrim = null;
  for (const t of lineToks) {
    const lp = primByName(tables, t.text);
    if (lp) { linePrim = lp; break; }
  }
  if (linePrim) {
    for (const s of linePrim.slots || [])
      if (s.name === name)
        return { found: true, kind: "slot", name: s.name,
                 label: linePrim.name + " " + s.name,
                 docs: slotDoc(tables, linePrim, s) };
    /* a value token: the slot it fills is the token before it
       (or the <keyword>_mode slot after a mode keyword). */
    const idx = lineToks.indexOf(tok);
    const prev = idx > 0 ? lineToks[idx - 1].text : "";
    const s = (linePrim.slots || []).find(
      (x) => x.name === prev || x.name === prev + "_mode");
    if (s) return { found: true, kind: "value", name: s.name,
                    label: prev === "mode" ? "mode " + name
                                           : linePrim.name + " " + s.name,
                    docs: slotDoc(tables, linePrim, s) };
  }
  for (const prim of tables.prims)
    for (const s of prim.slots || [])
      if (s.name === name)
        return { found: true, kind: "slot", name: s.name,
                 label: prim.name + " " + s.name,
                 docs: slotDoc(tables, prim, s) };
  for (const df of definitions(tables, text))
    if (df.name === name)
      return { found: true, kind: "definition", name: df.name,
               label: df.name,
               docs: `${df.kind} defined at line ${df.line}` };
  return { found: false, name };
}

function numericValue(text) {
  let m = FRACTION.exec(text);
  if (m) return Number(m[2]) ? [Number(m[1]) / Number(m[2]), true] : [0, false];
  m = NUMBER.exec(text);
  if (!m) return [0, false];
  let v = Number(m[1]);
  if (m[2] === "%") v /= 100;
  return [v, true];
}

export function diagnostics(tables, text) {
  const toks = scan(tables, text);
  const defs = definitions(tables, text);
  const defNames = new Set();
  const diags = [];
  const shadow = tables.definitions?.shadowPrims;
  for (const df of defs) {
    if (defNames.has(df.name))
      diags.push({ severity: "error", code: "duplicate-definition",
                   message: `name '${df.name}' is already defined`,
                   line: df.line, col: df.col });
    defNames.add(df.name);
    if (primByName(tables, df.name) && shadow === "warn")
      diags.push({ severity: "warning", code: "shadows-prim",
                   message: `definition '${df.name}' shadows the ${df.name} prim; the file definition wins`,
                   line: df.line, col: df.col });
  }
  const lines = new Map();
  for (const t of toks) {
    if (!lines.has(t.line)) lines.set(t.line, []);
    lines.get(t.line).push(t);
  }
  const primNames = tables.prims.map((p) => p.name);
  for (const ln of [...lines.keys()].sort((a, b) => a - b)) {
    const lt = lines.get(ln);
    let prim = null, primIdx = -1;
    if (lt[0].text === "layer" && lt.length > 1) primIdx = 1;
    else if (IDENT.test(lt[0].text) && !keywordByName(tables, lt[0].text) &&
             !primByName(tables, lt[0].text) && !defNames.has(lt[0].text) &&
             lt.length > 1 && lt[1].text !== "=" && lt[1].text !== "{") primIdx = 0;
    if (primIdx >= 0) {
      const name = lt[primIdx].text;
      prim = primByName(tables, name);
      if (!prim && !defNames.has(name)) {
        diags.push({ severity: "error", code: "unknown-prim",
                     message: `unknown prim '${name}'`,
                     line: lt[primIdx].line, col: lt[primIdx].col,
                     suggestion: suggest(name, primNames) });
        continue;
      }
    }
    if (!prim) for (const t of lt) { prim = primByName(tables, t.text); if (prim) break; }
    if (prim && clausesOf(tables).length && prim.value) {
      /* clause-shaped surface: slots are internal model fields,
         not dsl tokens; clause diagnostics apply (§16). */
      diags.push(...clauseDiagnostics(tables, lt));
    } else if (prim) {
      const slots = Object.fromEntries((prim.slots || []).map((s) => [s.name, s]));
      for (let i = 0; i + 1 < lt.length; i++) {
        const s = slots[lt[i].text];
        if (!s) continue;
        const val = lt[i + 1];
        const vals = slotValues(tables, s);
        if (vals.length && !vals.includes(val.text) && IDENT.test(val.text))
          diags.push({ severity: "error", code: "unknown-enum-value",
                       message: `${prim.name} ${s.name}: '${val.text}' is not one of ${vals.join(", ")}`,
                       line: val.line, col: val.col,
                       suggestion: suggest(val.text, vals), validSet: vals });
        if (s.range) {
          const [v, ok] = numericValue(val.text);
          if (ok && ((s.range.min != null && v < s.range.min) ||
                     (s.range.max != null && v > s.range.max)))
            diags.push({ severity: "error", code: "out-of-range",
                         message: `${prim.name} ${s.name}: ${val.text} is outside range ${rangeString(s.range)}`,
                         line: val.line, col: val.col });
        }
      }
    }
    for (let i = 0; i + 1 < lt.length; i++) {
      if (lt[i].text !== "use") continue;
      const n = lt[i + 1];
      if (n.text === "preset") continue;
      const name = unquote(n.text);
      if (name.startsWith("@") && name.includes("/")) {
        const [handle, rest] = name.slice(1).split(/\/(.*)/s).filter((x) => x !== "");
        if (handle === "system") {
          const cat = (tables.catalogs || []).find((c) => c.name === "strategies");
          if (cat?.entries?.length && !cat.entries.includes(rest))
            diags.push({ severity: "error", code: "unknown-system-strategy",
                         message: `unknown system strategy '${rest}'; system library: ${cat.entries.join(", ")}`,
                         line: n.line, col: n.col,
                         suggestion: suggest(rest, cat.entries), validSet: cat.entries });
        } else {
          diags.push({ severity: "warning", code: "deferred-namespace",
                       message: `'${name}' resolves through the @${handle} registry at render; not checked here`,
                       line: n.line, col: n.col });
        }
        continue;
      }
      if (!defNames.has(name) && !primByName(tables, name) &&
          tables.reuse?.policy === "flat-copy")
        diags.push({ severity: "error", code: "unknown-reference",
                     message: `use of undefined name '${name}'`,
                     line: n.line, col: n.col,
                     suggestion: suggest(name, [...defNames].sort()) });
    }
  }
  diags.sort((a, b) => a.line - b.line || a.col - b.col ||
                       (a.code < b.code ? -1 : a.code > b.code ? 1 : 0));
  return diags;
}

const gcd = (a, b) => (b === 0 ? a : gcd(b, a % b));

/* step one numeric literal in its written form (§6.4). host policy
   via opts: mult (default coarse ? 10 : 1), step (explicit amount
   in written units — percent points for a percent), decimalStep
   "written" (default: last written place) or "fixed" (0.01 base),
   intStep, range [lo, hi] in written units (percent points for a
   percent, value for a fraction), reduceFraction,
   fractionUnit [num, den] (remembered step unit), fractionInteger
   (a whole fraction writes as an integer). returns the replacement
   text, or null when the text is not a number or the step does
   not move it (pinned at a range boundary). */
export function stepNumberText(text, direction = 1, opts = {}) {
  const mult = opts.mult ?? (opts.coarse ? 10 : 1);
  const frac = /^(-?\d+)\s*\/\s*(-?\d+)(%|px|deg|ms|s)?$/.exec(text);
  if (frac) {
    const num = Number(frac[1]), den = Number(frac[2]);
    const unit = frac[3] || "";
    if (den === 0) return null;
    const [un, ud] = opts.fractionUnit || [1, den];
    if (!ud) return null;
    /* no remembered unit: step the numerator, keep the written
       denominator (1/2 -> 2/2, the fixture contract). */
    let n = opts.fractionUnit
      ? num * ud + direction * mult * un * den
      : num + direction * mult;
    let d = opts.fractionUnit ? den * ud : den;
    if (d < 0) { n = -n; d = -d; }
    if (opts.range) {
      const [lo, hi] = opts.range;
      if (lo != null) n = Math.max(n, Math.ceil(lo * d - 1e-9));
      if (hi != null) n = Math.min(n, Math.floor(hi * d + 1e-9));
    }
    if (n * den === num * d) return null;
    if (opts.reduceFraction) {
      const g = gcd(Math.abs(n), d) || 1;
      n /= g; d /= g;
    }
    if (opts.fractionInteger && d === 1) return String(n) + unit;
    return `${n}/${d}` + unit;
  }
  const m = NUMBER.exec(text);
  if (!m) return null;
  const written = m[1], unit = m[2] || "";
  const isPercent = unit === "%";
  const dot = written.indexOf(".");
  const dec = dot >= 0 ? written.length - dot - 1 : 0;
  let step;
  if (opts.step != null) step = opts.step;
  else if (isPercent) step = mult;
  else if (dec > 0)
    step = (opts.decimalStep === "fixed" ? 0.01 : 10 ** -dec) * mult;
  else step = (opts.intStep ?? 1) * mult;
  const stepText = String(step);
  const stepDec = stepText.includes(".")
    ? stepText.length - stepText.indexOf(".") - 1 : 0;
  const outDec = Math.max(
    opts.decimalStep === "fixed" && dec > 0 ? Math.max(dec, 2) : dec,
    stepDec);
  const cur = Number(written);
  let next = parseFloat((cur + direction * step).toFixed(Math.max(outDec, 10)));
  if (opts.range) {
    const [lo, hi] = opts.range;
    if (lo != null) next = Math.max(next, lo);
    if (hi != null) next = Math.min(next, hi);
  }
  next = parseFloat(next.toFixed(Math.max(outDec, 10)));
  if (next === cur) return null;
  let out = outDec ? next.toFixed(outDec) : String(Math.round(next));
  if (/^-?\./.test(written)) {
    if (out.startsWith("0.")) out = out.slice(1);
    else if (out.startsWith("-0.")) out = "-" + out.slice(2);
  }
  return out + unit;
}

const NUM_IN_TOKEN =
  /[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:\/(?:\d+(?:\.\d+)?|\.\d+))?(?:ms|deg|px|s|%)?/g;

function rationalOf(numText) {
  const slash = numText.indexOf("/");
  if (slash >= 0) {
    const a = rationalOf(numText.slice(0, slash));
    const b = rationalOf(numText.slice(slash + 1));
    if (b[0] === 0) return [0, 1];
    let n = a[0] * b[1], d = a[1] * b[0];
    if (d < 0) { n = -n; d = -d; }
    const g = gcd(Math.abs(n), d) || 1;
    return [n / g, d / g];
  }
  let t = numText, sign = 1;
  if (t.startsWith("+")) t = t.slice(1);
  else if (t.startsWith("-")) { sign = -1; t = t.slice(1); }
  const dot = t.indexOf(".");
  if (dot < 0) return [sign * Number(t), 1];
  const digits = t.slice(0, dot) + t.slice(dot + 1);
  const d = 10 ** (t.length - dot - 1);
  const n = sign * Number(digits || "0");
  const g = gcd(Math.abs(n), d) || 1;
  return [n / g, d / g];
}

/* the numeric literal under the caret (§6.4): span, written form,
   value (percent in points), exact rational, and a fraction's
   step unit. numbers inside strings, comments, regex literals,
   and hex colors do not count. a caret on the `..` of a range
   token returns both ends (both: true, parts) so one step slides
   the whole range. */
export function numberSpanAt(tables, text, caret) {
  const toks = scan(tables, text);
  const tok = toks.find((t) => caret > t.start && caret < t.end) ||
              toks.find((t) => t.end === caret && /\d/.test(t.text)) ||
              toks.find((t) => t.start === caret) ||
              toks.find((t) => caret >= t.start && caret <= t.end);
  if (!tok) return { found: false };
  if (tok.text[0] === '"' || tok.text[0] === "'" ||
      HEX_COLOR.test(tok.text) ||
      (tok.text[0] === "/" && tok.text.indexOf("/", 1) > 0))
    return { found: false };
  const rel = caret - tok.start;
  const rangeParts = tok.text.split("..");
  if (rangeParts.length === 2 && rangeParts.every(
        (part) => /^-?\d+(?:\.\d+)?(?:%|px)?$/.test(part) ||
                  /^\d+\/\d+$/.test(part))) {
    const dots = rangeParts[0].length;
    const parts = [
      { text: rangeParts[0], start: tok.start, end: tok.start + dots },
      { text: rangeParts[1], start: tok.start + dots + 2, end: tok.end },
    ];
    if (rel > dots && rel < dots + 2)
      return { found: true, both: true, start: tok.start, end: tok.end,
               text: tok.text, parts };
    const hit = parts.find((part) => caret >= part.start && caret <= part.end);
    if (hit) {
      const inner = numberSpanAt(tables, hit.text, caret - hit.start);
      return { ...inner, start: hit.start, end: hit.end };
    }
    return { found: false };
  }
  const matches = [];
  NUM_IN_TOKEN.lastIndex = 0;
  let m;
  while ((m = NUM_IN_TOKEN.exec(tok.text)))
    matches.push({ text: m[0], start: tok.start + m.index,
                   end: tok.start + m.index + m[0].length });
  for (const hit of matches) {
    if (caret < hit.start || caret > hit.end) continue;
    const unitM = /(ms|deg|px|s|%)$/.exec(hit.text);
    const unit = unitM ? unitM[0] : null;
    const numText = unit ? hit.text.slice(0, -unit.length) : hit.text;
    const fraction = numText.includes("/");
    const dot = numText.indexOf(".");
    const decimals = fraction ? 2 : dot >= 0 ? numText.length - dot - 1 : 0;
    const [rnum, rden] = rationalOf(numText);
    let unitNum = 0, unitDen = 1;
    if (fraction) {
      const den = rationalOf(numText.slice(numText.indexOf("/") + 1));
      if (den[0] !== 0) {
        let n = den[1], d = den[0];
        if (d < 0) { n = -n; d = -d; }
        const g = gcd(Math.abs(n), d) || 1;
        unitNum = n / g; unitDen = d / g;
      }
    }
    return { found: true, start: hit.start, end: hit.end, text: hit.text,
             value: rden ? rnum / rden : 0, unit, decimals, fraction,
             form: unit === "%" ? "percent" : fraction ? "fraction" : "decimal",
             rnum, rden, unitNum, unitDen, both: false };
  }
  const dots = tok.text.indexOf("..");
  if (dots >= 0 && rel >= dots && rel <= dots + 2 && matches.length === 2)
    return { found: true, both: true, start: tok.start, end: tok.end,
             text: tok.text, parts: matches };
  return { found: false };
}

export function nudge(tables, text, caret, direction = 1, coarse = false) {
  const span = numberSpanAt(tables, text, caret);
  if (!span.found || span.both) return { found: false };
  const toks = scan(tables, text);
  const line = text.slice(0, span.start).split("\n").length;
  let slot = null;
  for (const t of toks) {
    if (t.line === line && t.end <= span.start)
      for (const p of tables.prims)
        for (const s of p.slots || [])
          if (s.name === t.text) slot = s;
  }
  const opts = { coarse };
  if (slot?.step != null && !span.fraction && span.form === "decimal" &&
      span.decimals === 0)
    opts.intStep = slot.step;
  if (slot?.range) {
    let { min: lo, max: hi } = slot.range;
    if (span.unit === "%") {
      lo = lo != null ? lo * 100 : null;
      hi = hi != null ? hi * 100 : null;
    }
    opts.range = [lo ?? null, hi ?? null];
  }
  /* clause numbers step and clamp by their declared scalar spec
     (§16.3); written form still rules the step. */
  if (clausesOf(tables).length) {
    const scalar = clauseScalarAt(
      tables, toks.filter((t) => t.line === line), span.start);
    if (scalar) {
      if (scalar.step != null && !span.fraction &&
          span.form === "decimal" && span.decimals === 0)
        opts.intStep = scalar.step;
      if (scalar.range) {
        let { min: lo, max: hi } = scalar.range;
        if (span.unit === "%" && scalar.percent) {
          lo = lo != null ? lo * 100 : null;
          hi = hi != null ? hi * 100 : null;
        }
        opts.range = [lo ?? null, hi ?? null];
      }
    }
  }
  const replacement = stepNumberText(span.text, direction, opts);
  /* fixture contract: a clamped nudge still reports found with the
     (unchanged) replacement text. */
  return { found: true, start: span.start, end: span.end,
           replacement: replacement ?? span.text };
}

export function rename(tables, text, name, newName, opts = {}) {
  const edits = [];
  if (opts.namePositions) {
    for (const u of nameUses(tables, text, name))
      edits.push({ start: u.start, end: u.end, line: u.line, col: u.col,
                   replacement: newName });
  } else {
    for (const t of scan(tables, text)) {
      if (unquote(t.text) === name)
        edits.push({ start: t.start, end: t.end, line: t.line, col: t.col,
                     replacement: t.text.startsWith('"') ? `"${newName}"` : newName });
    }
  }
  return { edits, warning: tables.reuse?.policy === "deferred-reference"
    ? "deferred-reference reuse: external referrers may exist and are not rewritten" : "" };
}

export function query(tables, q) {
  const text = q.input || "";
  const caret = q.caret || 0;
  switch (q.op) {
    case "continuations": return { continuations: continuations(tables, text, caret) };
    case "docs": return docsAtCaret(tables, text, caret);
    case "diagnostics":
    case "validate": {
      const diags = diagnostics(tables, text);
      return { valid: !diags.some((d) => d.severity === "error"), diagnostics: diags };
    }
    case "nudge": return nudge(tables, text, caret, q.direction || 1, !!q.coarse);
    case "step": {
      const replacement = stepNumberText(text, q.direction || 1, q);
      return { found: replacement !== null, replacement };
    }
    case "number-span": return numberSpanAt(tables, text, caret);
    case "correction":
      return { suggestion: correction(
        q.name || "",
        q.candidates?.length ? q.candidates : correctionCandidates(tables)) };
    case "rename":
      return rename(tables, text, q.name || "", q.newName || "",
                    { namePositions: !!q.namePositions });
    case "definitions":
      return { definitions: definitions(tables, text),
               references: references(tables, text) };
    case "name-uses": return { uses: nameUses(tables, text, q.name || "") };
    default: return { error: `unknown op ${q.op}` };
  }
}

/* cli entry, node only: the guard must not touch `process`
   unguarded — this same file is vendored into browser ides,
   where `process` does not exist and a bare reference throws
   at module evaluation, killing every editor service that
   imports it (gigglebitch preview smoke, 2026-12-15). */
if (typeof process !== "undefined" && process.argv?.[1] &&
    import.meta.url === `file://${process.argv[1]}`) {
  const { TABLES } = await import(
    new URL(process.argv[2], `file://${process.cwd()}/`).href);
  let input = "";
  process.stdin.on("data", (d) => (input += d));
  process.stdin.on("end", () => {
    console.log(JSON.stringify(query(TABLES, JSON.parse(input))));
  });
}
