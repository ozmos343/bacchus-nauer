// bacchus-nauer javascript driver runtime (spec §5/§6.7).
// small generic runtime implementing the editor-services algorithms
// against generated declaration tables; no language-specific
// vocabulary. fixture-verified against the go reference (§8).
// cli: node bacchus-driver.mjs <tables.mjs>  (query json stdin)
// library: import { query } and pass generated TABLES.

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
  const parts = [slot.description];
  if (rangeString(slot.range)) parts.push("range " + rangeString(slot.range));
  if (slot.unit) parts.push("unit " + slot.unit);
  if (slot.percent) parts.push("accepts %");
  if ("default" in slot) parts.push("default " + JSON.stringify(slot.default));
  return parts.join(" · ");
}

export function definitions(tables, text) {
  const toks = scan(tables, text);
  const defs = [];
  for (let i = 0; i + 1 < toks.length; i++) {
    const t = toks[i], n = toks[i + 1];
    if (["as", "alias", "sub", "group"].includes(t.text)) {
      if (IDENT.test(unquote(n.text)))
        defs.push({ name: unquote(n.text), kind: t.text, line: n.line, col: n.col });
    } else if (["prim", "strategy", "playbook"].includes(t.text)) {
      if (n.text[0] === '"' || n.text[0] === "'")
        defs.push({ name: unquote(n.text), kind: t.text, line: n.line, col: n.col });
    }
  }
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

export function continuations(tables, text, caret) {
  const toks = scan(tables, text);
  const line = text.slice(0, caret).split("\n").length;
  const before = toks.filter((t) => t.line === line && t.end <= caret);
  const out = [];
  const addPrims = () => {
    for (const p of tables.prims)
      out.push({ kind: "prim", name: p.name, insertText: p.name, docs: p.description });
  };
  const addKeywords = () => {
    for (const k of tables.keywords || [])
      if (IDENT.test(k.name))
        out.push({ kind: "keyword", name: k.name, insertText: k.name, docs: k.description });
  };
  const addDefs = () => {
    for (const df of definitions(tables, text))
      out.push({ kind: "definition-ref", name: df.name, insertText: df.name,
                 docs: `${df.kind} defined line ${df.line}` });
  };
  if (!before.length) { addKeywords(); addPrims(); addDefs(); return out; }
  const last = before[before.length - 1].text;
  const blends = tables.enums?.blends || [];
  if ((last === "blend" || last === "fade") && blends.length)
    return blends.map((e) => ({ kind: "enum-value", name: e.name,
                                 insertText: e.name, docs: e.description || "" }));
  if (last === "layer") { addPrims(); addDefs(); return out; }
  if (last === "use") {
    if ((tables.catalogs || []).some((c) => c.name === "presets"))
      out.push({ kind: "keyword", name: "preset", insertText: "preset",
                 docs: "reference a shipped preset" });
    addDefs();
    return out;
  }
  let prim = null, primIdx = -1;
  for (let i = 0; i < before.length; i++) {
    const p = primByName(tables, before[i].text);
    if (p) { prim = p; primIdx = i; break; }
  }
  if (prim) {
    for (const s of prim.slots || []) {
      if (s.name === last) {
        const vals = slotValues(tables, s);
        if (vals.length)
          return vals.map((v) => ({ kind: "enum-value", name: v, insertText: v,
                                     docs: slotDoc(tables, prim, s) }));
        return [{ kind: "literal", name: s.type, insertText: "",
                  docs: slotDoc(tables, prim, s) }];
      }
    }
    const present = new Set(before.slice(primIdx + 1).map((t) => t.text));
    for (const s of prim.slots || []) {
      if (present.has(s.name)) continue;
      const def = String(s.default ?? 0).replace(/^"|"$/g, "");
      const insert = `${s.name} ${def}`;
      out.push({ kind: "slot", name: s.name, insertText: insert,
                 selectSpan: [s.name.length + 1, insert.length],
                 docs: slotDoc(tables, prim, s), advanced: !!s.advanced });
    }
    for (const kw of ["blend", "fade", "as"]) {
      const k = keywordByName(tables, kw);
      if (k) out.push({ kind: "keyword", name: kw, insertText: kw, docs: k.description });
    }
    return out;
  }
  addKeywords(); addPrims(); addDefs();
  return out;
}

export function docsAtCaret(tables, text, caret) {
  const toks = scan(tables, text);
  const tok = toks.find((t) => caret >= t.start && caret <= t.end);
  if (!tok) return { found: false };
  const name = unquote(tok.text);
  const p = primByName(tables, name);
  if (p) return { found: true, kind: "prim", name: p.name, docs: p.description };
  const k = keywordByName(tables, name);
  if (k) return { found: true, kind: "keyword", name: k.name,
                  docs: k.description + (k.usage ? " — " + k.usage : "") };
  for (const t of toks.filter((x) => x.line === tok.line)) {
    const lp = primByName(tables, t.text);
    if (lp) for (const s of lp.slots || [])
      if (s.name === name)
        return { found: true, kind: "slot", name: s.name, docs: slotDoc(tables, lp, s) };
  }
  for (const prim of tables.prims)
    for (const s of prim.slots || [])
      if (s.name === name)
        return { found: true, kind: "slot", name: s.name, docs: slotDoc(tables, prim, s) };
  for (const [kind, entries] of Object.entries(tables.enums || {}))
    for (const e of entries)
      if (e.name === name)
        return { found: true, kind: "enum-value", name: e.name,
                 docs: `${kind}: ${e.description || ""}`.trim() };
  for (const df of definitions(tables, text))
    if (df.name === name)
      return { found: true, kind: "definition", name: df.name,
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
    if (prim) {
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

export function nudge(tables, text, caret, direction = 1, coarse = false) {
  const toks = scan(tables, text);
  const tok = toks.find((t) => caret >= t.start && caret <= t.end);
  if (!tok) return { found: false };
  let slot = null;
  for (const t of toks) {
    if (t.line === tok.line && t.end <= tok.start)
      for (const p of tables.prims)
        for (const s of p.slots || [])
          if (s.name === t.text) slot = s;
  }
  const mult = coarse ? 10 : 1;
  const raw = tok.text;
  let m = FRACTION.exec(raw);
  if (m) {
    let n = Number(m[1]) + direction * mult;
    const den = Number(m[2]);
    const rng = slot?.range;
    if (rng) {
      if (rng.min != null && n / den < rng.min) n = Math.ceil(rng.min * den);
      if (rng.max != null && n / den > rng.max) n = Math.floor(rng.max * den);
    }
    return { found: true, start: tok.start, end: tok.end,
             replacement: `${n}/${den}` };
  }
  m = NUMBER.exec(raw);
  if (!m) return { found: false };
  let v = Number(m[1]);
  const unit = m[2] || "";
  let step, decimals = 0;
  if (unit === "%") step = 1;
  else if (m[1].includes(".")) {
    decimals = m[1].split(".")[1].length;
    step = 10 ** -decimals;
  } else if (slot?.step != null) step = slot.step;
  else step = 1;
  v += direction * step * mult;
  const rng = slot?.range;
  if (rng) {
    let lo = rng.min, hi = rng.max;
    if (unit === "%") { lo = lo != null ? lo * 100 : null; hi = hi != null ? hi * 100 : null; }
    if (lo != null) v = Math.max(v, lo);
    if (hi != null) v = Math.min(v, hi);
  }
  const repl = decimals ? v.toFixed(decimals)
    : Number.isInteger(v) ? String(v) : String(v);
  return { found: true, start: tok.start, end: tok.end, replacement: repl + unit };
}

export function rename(tables, text, name, newName) {
  const edits = [];
  for (const t of scan(tables, text)) {
    if (unquote(t.text) === name)
      edits.push({ start: t.start, end: t.end, line: t.line, col: t.col,
                   replacement: t.text.startsWith('"') ? `"${newName}"` : newName });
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
    case "rename": return rename(tables, text, q.name || "", q.newName || "");
    case "definitions":
      return { definitions: definitions(tables, text),
               references: references(tables, text) };
    default: return { error: `unknown op ${q.op}` };
  }
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const { TABLES } = await import(
    new URL(process.argv[2], `file://${process.cwd()}/`).href);
  let input = "";
  process.stdin.on("data", (d) => (input += d));
  process.stdin.on("end", () => {
    console.log(JSON.stringify(query(TABLES, JSON.parse(input))));
  });
}
