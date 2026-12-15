#!/usr/bin/env python3
"""bacchus-nauer python driver runtime (spec §5/§6.7).

small generic runtime implementing the editor-services algorithms
against generated declaration tables. contains no language-specific
vocabulary. fixture-verified against the go reference (§8).

cli: bacchus_driver.py <tables.py>  (query json stdin -> result json)
library: load_tables(path) then query(tables, q).
"""
import importlib.util
import json
import math
import re
import sys

HEX_COLOR = re.compile(r"^#[0-9a-fA-F]{6}$")
NUMBER = re.compile(r"^([+-]?(?:\d+\.?\d*|\.\d+))(%|px|deg|ms|s)?$")
FRACTION = re.compile(r"^([+-]?\d+)/(\d+)$")
IDENT = re.compile(r"^[A-Za-z_][A-Za-z0-9_-]*$")
DELIMS = set("(),:!{}")


def load_tables(path):
    spec = importlib.util.spec_from_file_location("bacchus_tables", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod.TABLES


class Tok:
    __slots__ = ("text", "line", "col", "start", "end")

    def __init__(self, text, line, col, start, end):
        self.text, self.line, self.col = text, line, col
        self.start, self.end = start, end


def scan(tables, text):
    comment = (tables.get("language") or {}).get("comment", "#")
    toks, offset = [], 0
    for li, line in enumerate(text.split("\n")):
        i = 0
        while i < len(line):
            c = line[i]
            if c in " \t\r":
                i += 1
                continue
            if comment == "#" and c == "#":
                word = line[i:].split()
                if not word or not HEX_COLOR.match(word[0]):
                    break
            start = i
            if c in DELIMS:
                i += 1
            elif c in "\"'":
                i += 1
                while i < len(line) and line[i] != c:
                    i += 1
                if i < len(line):
                    i += 1
            else:
                while i < len(line) and line[i] not in " \t\r" and line[i] not in DELIMS:
                    i += 1
            toks.append(Tok(line[start:i], li + 1, start + 1,
                            offset + start, offset + i))
        offset += len(line) + 1
    return toks


def unquote(s):
    return s.strip("\"'")


def prim_by_name(tables, name):
    for p in tables["prims"]:
        if p["name"] == name or name in (p.get("aliases") or []):
            return p
    return None


def keyword_by_name(tables, name):
    for k in tables.get("keywords") or []:
        if k["name"] == name:
            return k
    return None


def slot_values(tables, slot):
    if slot.get("values"):
        return slot["values"]
    ref = slot.get("valuesRef")
    if ref:
        return [e["name"] for e in (tables.get("enums") or {}).get(ref, [])]
    return []


def range_string(rng):
    if not rng:
        return ""
    fmt = lambda f: str(int(f)) if float(f) == int(f) else ("%g" % f)
    lo, hi = rng.get("min"), rng.get("max")
    if lo is not None and hi is not None:
        return f"{fmt(lo)} to {fmt(hi)}"
    if lo is not None:
        return f"{fmt(lo)} and up"
    if hi is not None:
        return f"up to {fmt(hi)}"
    return ""


def slot_doc(tables, prim, slot):
    parts = [slot["description"]]
    if range_string(slot.get("range")):
        parts.append("range " + range_string(slot["range"]))
    if slot.get("unit"):
        parts.append("unit " + slot["unit"])
    if slot.get("percent"):
        parts.append("accepts %")
    if "default" in slot:
        parts.append("default " + json.dumps(slot["default"]))
    return " · ".join(parts)


def definitions(tables, text):
    toks = scan(tables, text)
    defs = []
    for i, t in enumerate(toks):
        if i + 1 >= len(toks):
            continue
        n = toks[i + 1]
        if t.text in ("as", "alias", "sub", "group"):
            if IDENT.match(unquote(n.text)):
                defs.append({"name": unquote(n.text), "kind": t.text,
                             "line": n.line, "col": n.col})
        elif t.text in ("prim", "strategy", "playbook"):
            if n.text[:1] in ("\"", "'"):
                defs.append({"name": unquote(n.text), "kind": t.text,
                             "line": n.line, "col": n.col})
    return defs


def references(tables, text):
    toks = scan(tables, text)
    def_names = {d["name"] for d in definitions(tables, text)}
    refs = []
    for i, t in enumerate(toks):
        if t.text == "use" and i + 1 < len(toks):
            n = toks[i + 1]
            if n.text == "preset" and i + 2 < len(toks):
                n = toks[i + 2]
            refs.append({"name": unquote(n.text), "line": n.line, "col": n.col})
        elif t.text in def_names and len([x for x in toks if x.line == t.line]) == 1:
            refs.append({"name": t.text, "line": t.line, "col": t.col})
    return refs


def levenshtein(a, b):
    prev = list(range(len(b) + 1))
    for i, ca in enumerate(a, 1):
        cur = [i]
        for j, cb in enumerate(b, 1):
            cur.append(min(prev[j] + 1, cur[j - 1] + 1,
                           prev[j - 1] + (0 if ca == cb else 1)))
        prev = cur
    return prev[-1]


def suggest(name, candidates):
    if not candidates:
        return ""
    best = min(candidates, key=lambda c: levenshtein(name.lower(), c.lower()))
    if levenshtein(name.lower(), best.lower()) <= max(1, len(name) // 3):
        return best
    return ""


def continuations(tables, text, caret):
    toks = scan(tables, text)
    line = text[:caret].count("\n") + 1
    before = [t for t in toks if t.line == line and t.end <= caret]
    out = []

    def add_prims():
        for p in tables["prims"]:
            out.append({"kind": "prim", "name": p["name"], "insertText": p["name"],
                        "docs": p["description"]})

    def add_keywords():
        for k in tables.get("keywords") or []:
            if IDENT.match(k["name"]):
                out.append({"kind": "keyword", "name": k["name"],
                            "insertText": k["name"], "docs": k["description"]})

    def add_defs():
        for df in definitions(tables, text):
            out.append({"kind": "definition-ref", "name": df["name"],
                        "insertText": df["name"],
                        "docs": f"{df['kind']} defined line {df['line']}"})

    if not before:
        add_keywords(); add_prims(); add_defs()
        return out
    last = before[-1].text
    blends = (tables.get("enums") or {}).get("blends") or []
    if last in ("blend", "fade") and blends:
        return [{"kind": "enum-value", "name": e["name"], "insertText": e["name"],
                 "docs": e.get("description", "")} for e in blends]
    if last == "layer":
        add_prims(); add_defs()
        return out
    if last == "use":
        if any(c["name"] == "presets" for c in tables.get("catalogs") or []):
            out.append({"kind": "keyword", "name": "preset", "insertText": "preset",
                        "docs": "reference a shipped preset"})
        add_defs()
        return out
    prim, prim_idx = None, -1
    for i, t in enumerate(before):
        p = prim_by_name(tables, t.text)
        if p:
            prim, prim_idx = p, i
            break
    if prim:
        for s in prim.get("slots") or []:
            if s["name"] == last:
                vals = slot_values(tables, s)
                if vals:
                    return [{"kind": "enum-value", "name": v, "insertText": v,
                             "docs": slot_doc(tables, prim, s)} for v in vals]
                return [{"kind": "literal", "name": s["type"], "insertText": "",
                         "docs": slot_doc(tables, prim, s)}]
        present = {t.text for t in before[prim_idx + 1:]}
        for s in prim.get("slots") or []:
            if s["name"] in present:
                continue
            default = str(s.get("default", 0)).strip('"')
            insert = f"{s['name']} {default}"
            out.append({"kind": "slot", "name": s["name"], "insertText": insert,
                        "selectSpan": [len(s["name"]) + 1, len(insert)],
                        "docs": slot_doc(tables, prim, s),
                        "advanced": bool(s.get("advanced"))})
        for kw in ("blend", "fade", "as"):
            k = keyword_by_name(tables, kw)
            if k:
                out.append({"kind": "keyword", "name": kw, "insertText": kw,
                            "docs": k["description"]})
        return out
    add_keywords(); add_prims(); add_defs()
    return out


def docs_at_caret(tables, text, caret):
    toks = scan(tables, text)
    tok = next((t for t in toks if t.start <= caret <= t.end), None)
    if tok is None:
        return {"found": False}
    name = unquote(tok.text)
    p = prim_by_name(tables, name)
    if p:
        return {"found": True, "kind": "prim", "name": p["name"], "docs": p["description"]}
    k = keyword_by_name(tables, name)
    if k:
        docs = k["description"] + ((" — " + k["usage"]) if k.get("usage") else "")
        return {"found": True, "kind": "keyword", "name": k["name"], "docs": docs}
    line = [t for t in toks if t.line == tok.line]
    for t in line:
        p = prim_by_name(tables, t.text)
        if p:
            for s in p.get("slots") or []:
                if s["name"] == name:
                    return {"found": True, "kind": "slot", "name": s["name"],
                            "docs": slot_doc(tables, p, s)}
    for p in tables["prims"]:
        for s in p.get("slots") or []:
            if s["name"] == name:
                return {"found": True, "kind": "slot", "name": s["name"],
                        "docs": slot_doc(tables, p, s)}
    for kind, entries in (tables.get("enums") or {}).items():
        for e in entries:
            if e["name"] == name:
                return {"found": True, "kind": "enum-value", "name": e["name"],
                        "docs": (kind + ": " + e.get("description", "")).strip()}
    for df in definitions(tables, text):
        if df["name"] == name:
            return {"found": True, "kind": "definition", "name": df["name"],
                    "docs": f"{df['kind']} defined at line {df['line']}"}
    return {"found": False, "name": name}


def numeric_value(text):
    m = FRACTION.match(text)
    if m:
        den = float(m.group(2))
        return (float(m.group(1)) / den, True) if den else (0, False)
    m = NUMBER.match(text)
    if not m:
        return 0, False
    v = float(m.group(1))
    if m.group(2) == "%":
        v /= 100
    return v, True


def diagnostics(tables, text):
    toks = scan(tables, text)
    defs = definitions(tables, text)
    def_names, diags = set(), []
    shadow = (tables.get("definitions") or {}).get("shadowPrims")
    for df in defs:
        if df["name"] in def_names:
            diags.append({"severity": "error", "code": "duplicate-definition",
                          "message": f"name {df['name']!r} is already defined",
                          "line": df["line"], "col": df["col"]})
        def_names.add(df["name"])
        if prim_by_name(tables, df["name"]) and shadow == "warn":
            diags.append({"severity": "warning", "code": "shadows-prim",
                          "message": f"definition {df['name']!r} shadows the {df['name']} prim; the file definition wins",
                          "line": df["line"], "col": df["col"]})
    lines = {}
    for t in toks:
        lines.setdefault(t.line, []).append(t)
    prim_names = [p["name"] for p in tables["prims"]]
    for ln in sorted(lines):
        lt = lines[ln]
        prim, prim_idx = None, -1
        if lt[0].text == "layer" and len(lt) > 1:
            prim_idx = 1
        elif (IDENT.match(lt[0].text) and not keyword_by_name(tables, lt[0].text)
              and not prim_by_name(tables, lt[0].text)
              and lt[0].text not in def_names and len(lt) > 1
              and lt[1].text not in ("=", "{")):
            prim_idx = 0
        if prim_idx >= 0:
            name = lt[prim_idx].text
            prim = prim_by_name(tables, name)
            if prim is None and name not in def_names:
                diags.append({"severity": "error", "code": "unknown-prim",
                              "message": f"unknown prim {name!r}",
                              "line": lt[prim_idx].line, "col": lt[prim_idx].col,
                              "suggestion": suggest(name, prim_names)})
                continue
        if prim is None:
            for t in lt:
                prim = prim_by_name(tables, t.text)
                if prim:
                    break
        if prim:
            slots = {s["name"]: s for s in prim.get("slots") or []}
            for i, t in enumerate(lt):
                s = slots.get(t.text)
                if not s or i + 1 >= len(lt):
                    continue
                val = lt[i + 1]
                vals = slot_values(tables, s)
                if vals and val.text not in vals and IDENT.match(val.text):
                    diags.append({"severity": "error", "code": "unknown-enum-value",
                                  "message": f"{prim['name']} {s['name']}: {val.text!r} is not one of {', '.join(vals)}",
                                  "line": val.line, "col": val.col,
                                  "suggestion": suggest(val.text, vals),
                                  "validSet": vals})
                rng = s.get("range")
                if rng:
                    v, ok = numeric_value(val.text)
                    if ok and ((rng.get("min") is not None and v < rng["min"]) or
                               (rng.get("max") is not None and v > rng["max"])):
                        diags.append({"severity": "error", "code": "out-of-range",
                                      "message": f"{prim['name']} {s['name']}: {val.text} is outside range {range_string(rng)}",
                                      "line": val.line, "col": val.col})
        for i, t in enumerate(lt):
            if t.text != "use" or i + 1 >= len(lt):
                continue
            n = lt[i + 1]
            if n.text == "preset":
                continue
            name = unquote(n.text)
            if name.startswith("@") and "/" in name:
                handle, rest = name[1:].split("/", 1)
                if handle == "system":
                    cat = next((c for c in tables.get("catalogs") or []
                                if c["name"] == "strategies"), None)
                    if cat and cat.get("entries") and rest not in cat["entries"]:
                        diags.append({"severity": "error", "code": "unknown-system-strategy",
                                      "message": f"unknown system strategy {rest!r}; system library: {', '.join(cat['entries'])}",
                                      "line": n.line, "col": n.col,
                                      "suggestion": suggest(rest, cat["entries"]),
                                      "validSet": cat["entries"]})
                else:
                    diags.append({"severity": "warning", "code": "deferred-namespace",
                                  "message": f"{name!r} resolves through the @{handle} registry at render; not checked here",
                                  "line": n.line, "col": n.col})
                continue
            if (name not in def_names and not prim_by_name(tables, name)
                    and (tables.get("reuse") or {}).get("policy") == "flat-copy"):
                diags.append({"severity": "error", "code": "unknown-reference",
                              "message": f"use of undefined name {name!r}",
                              "line": n.line, "col": n.col,
                              "suggestion": suggest(name, sorted(def_names))})
    diags.sort(key=lambda d: (d["line"], d["col"], d["code"]))
    return diags


def nudge(tables, text, caret, direction=1, coarse=False):
    toks = scan(tables, text)
    tok = next((t for t in toks if t.start <= caret <= t.end), None)
    if tok is None:
        return {"found": False}
    slot = None
    for t in toks:
        if t.line == tok.line and t.end <= tok.start:
            for p in tables["prims"]:
                for s in p.get("slots") or []:
                    if s["name"] == t.text:
                        slot = s
    mult = 10 if coarse else 1
    raw = tok.text
    m = FRACTION.match(raw)
    if m:
        n, den = float(m.group(1)), float(m.group(2))
        n += direction * mult
        rng = (slot or {}).get("range")
        if rng:
            if rng.get("min") is not None and n / den < rng["min"]:
                n = math.ceil(rng["min"] * den)
            if rng.get("max") is not None and n / den > rng["max"]:
                n = math.floor(rng["max"] * den)
        return {"found": True, "start": tok.start, "end": tok.end,
                "replacement": f"{int(n)}/{int(den)}"}
    m = NUMBER.match(raw)
    if not m:
        return {"found": False}
    v, unit = float(m.group(1)), m.group(2) or ""
    decimals = 0
    if unit == "%":
        step = 1
    elif "." in m.group(1):
        decimals = len(m.group(1).split(".")[1])
        step = 10 ** -decimals
    elif slot and slot.get("step") is not None:
        step = slot["step"]
    else:
        step = 1
    v += direction * step * mult
    rng = (slot or {}).get("range")
    if rng:
        lo, hi = rng.get("min"), rng.get("max")
        if unit == "%":
            lo = lo * 100 if lo is not None else None
            hi = hi * 100 if hi is not None else None
        if lo is not None:
            v = max(v, lo)
        if hi is not None:
            v = min(v, hi)
    if decimals:
        repl = f"{v:.{decimals}f}"
    elif v == int(v):
        repl = str(int(v))
    else:
        repl = ("%g" % v)
    return {"found": True, "start": tok.start, "end": tok.end,
            "replacement": repl + unit}


def rename(tables, text, name, new_name):
    edits = []
    for t in scan(tables, text):
        if unquote(t.text) == name:
            repl = f'"{new_name}"' if t.text.startswith('"') else new_name
            edits.append({"start": t.start, "end": t.end, "line": t.line,
                          "col": t.col, "replacement": repl})
    warn = ""
    if (tables.get("reuse") or {}).get("policy") == "deferred-reference":
        warn = "deferred-reference reuse: external referrers may exist and are not rewritten"
    return {"edits": edits, "warning": warn}


def query(tables, q):
    op, text = q.get("op"), q.get("input", "")
    caret = int(q.get("caret") or 0)
    if op == "continuations":
        return {"continuations": continuations(tables, text, caret)}
    if op == "docs":
        return docs_at_caret(tables, text, caret)
    if op in ("diagnostics", "validate"):
        diags = diagnostics(tables, text)
        return {"valid": not any(d["severity"] == "error" for d in diags),
                "diagnostics": diags}
    if op == "nudge":
        return nudge(tables, text, caret, int(q.get("direction") or 1),
                     bool(q.get("coarse")))
    if op == "rename":
        return rename(tables, text, q.get("name", ""), q.get("newName", ""))
    if op == "definitions":
        return {"definitions": definitions(tables, text),
                "references": references(tables, text)}
    return {"error": f"unknown op {op}"}


if __name__ == "__main__":
    tables = load_tables(sys.argv[1])
    print(json.dumps(query(tables, json.load(sys.stdin))))
