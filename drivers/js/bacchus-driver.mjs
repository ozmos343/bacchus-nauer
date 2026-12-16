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

export function continuations(tables, text, caret) {
  const toks = scan(tables, text);
  const line = text.slice(0, caret).split("\n").length;
  const before = toks.filter((t) => t.line === line && t.end <= caret);
  const out = [];
  const addPrims = () => {
    for (const p of tables.prims) {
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
      return { suggestion: correction(q.name || "", q.candidates || []) };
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
