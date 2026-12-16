#!/usr/bin/env python3
"""bacchus-nauer python driver runtime (spec §5/§6.7).

small generic runtime implementing the editor-services algorithms
against generated declaration tables. contains no language-specific
vocabulary. fixture-verified against the go reference (§8).

cli: bacchus_driver.py <tables.py>  (query json stdin -> result json)
library: load_tables(path) then query(tables, q).

gap-4 editor-services swap (2026-12-15): composite continuations
with example values, structured docs (arg/enum lists), written-form
stepping with a host policy, number spans, the name-position
definition graph, and did-you-mean correction — mirrored in the go
reference and the js driver; fixtures (§8) keep all three honest.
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



def _default_text(slot):
    v = slot.get("default")
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, float) and v == int(v):
        return str(int(v))
    return str(v)


def slot_doc(tables, prim, slot):
    bits = []
    if range_string(slot.get("range")):
        bits.append("range " + range_string(slot["range"]))
    if slot.get("unit"):
        bits.append("unit " + slot["unit"])
    if slot.get("percent"):
        bits.append("accepts %")
    if slot.get("default") is not None:
        bits.append("default " + _default_text(slot))
    desc = slot.get("description") or ""
    if bits:
        desc += (" — " if desc else "") + ", ".join(bits)
    return desc


def slot_docs(tables, prim_name, slot_name):
    prim = prim_by_name(tables, prim_name)
    if prim:
        for s in prim.get("slots") or []:
            if s["name"] == slot_name:
                return slot_doc(tables, prim, s)
    return ""


def prim_args(tables, prim_name):
    prim = prim_by_name(tables, prim_name)
    if not prim:
        return []
    out = []
    for s in prim.get("slots") or []:
        bits = [s["type"]]
        vals = slot_values(tables, s)
        if vals:
            bits.append("one of " + ", ".join(vals))
        if s.get("default") is not None:
            bits.append("default " + _default_text(s))
        if range_string(s.get("range")):
            bits.append("range " + range_string(s["range"]))
        desc = ", ".join(bits)
        if s.get("description"):
            desc += (" — " if desc else "") + s["description"]
        out.append({"name": s["name"], "desc": desc})
    return out


def enum_list(tables, kind, sel):
    return [{"name": e["name"], "desc": e.get("description", ""),
             "sel": e["name"] == sel}
            for e in (tables.get("enums") or {}).get(kind, [])]


def example_value(slot):
    if slot and isinstance(slot.get("default"), (int, float)) \
            and not isinstance(slot.get("default"), bool):
        v = slot["default"]
        return str(int(v)) if float(v) == int(v) else ("%g" % v)
    if slot and slot.get("type") == "int":
        return "10"
    if slot and slot.get("type") == "float":
        return "0.35"
    return ""


def numeric_hint(tables, slot):
    h = "a number — 50% is a percent, 1/2 a fraction"
    if slot and slot.get("unit") == "px":
        h += ", 10px is pixels"
    if slot and range_string(slot.get("range")):
        h += " — range " + range_string(slot["range"])
    return h + "."



def definitions(tables, text):
    toks = scan(tables, text)
    lines = {}
    for t in toks:
        lines.setdefault(t.line, []).append(t)
    defs = []
    for ln in sorted(lines):
        lt = lines[ln]
        # name-first layer: layer <name> as <effect> / <name> as <effect>
        if (len(lt) >= 4 and lt[0].text == "layer" and lt[2].text == "as"
                and IDENT.match(lt[1].text)
                and not prim_by_name(tables, lt[1].text)
                and prim_by_name(tables, lt[3].text)):
            defs.append({"name": lt[1].text, "kind": "as",
                         "line": lt[1].line, "col": lt[1].col})
            continue
        if (len(lt) >= 3 and lt[1].text == "as" and IDENT.match(lt[0].text)
                and prim_by_name(tables, lt[2].text)):
            defs.append({"name": lt[0].text, "kind": "as",
                         "line": lt[0].line, "col": lt[0].col})
            continue
        for i in range(len(lt) - 1):
            t, n = lt[i], lt[i + 1]
            if t.text in ("as", "alias", "sub", "group"):
                if IDENT.match(unquote(n.text)):
                    defs.append({"name": unquote(n.text), "kind": t.text,
                                 "line": n.line, "col": n.col})
            elif t.text in ("prim", "strategy", "playbook"):
                if n.text[:1] in ("\"", "'"):
                    defs.append({"name": unquote(n.text), "kind": t.text,
                                 "line": n.line, "col": n.col})
    return defs


def _is_name_use(tables, lt, i):
    if i == 0:
        as_idx = next((j for j, t in enumerate(lt) if t.text == "as"), -1)
        return not (prim_by_name(tables, lt[0].text) and as_idx > 1)
    prev = lt[i - 1].text
    if prev in ("use", "sub", "alias", "preset"):
        return True
    if prev == "layer":
        return not prim_by_name(tables, lt[i].text)
    if prev == "as":
        if i - 1 <= 2 and prim_by_name(tables, lt[i].text):
            return False
        return True
    return False


def name_uses(tables, text, name):
    toks = scan(tables, text)
    lines = {}
    for t in toks:
        lines.setdefault(t.line, []).append(t)
    uses = []
    for lt in lines.values():
        for i, t in enumerate(lt):
            if t.text == name and _is_name_use(tables, lt, i):
                uses.append({"line": t.line, "col": t.col,
                             "start": t.start, "end": t.end})
    uses.sort(key=lambda u: u["start"])
    return uses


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


def _damerau(a, b):
    m, n = len(a), len(b)
    d = [[i if j == 0 else j if i == 0 else 0 for j in range(n + 1)]
         for i in range(m + 1)]
    for i in range(1, m + 1):
        for j in range(1, n + 1):
            cost = 0 if a[i - 1] == b[j - 1] else 1
            d[i][j] = min(d[i - 1][j] + 1, d[i][j - 1] + 1,
                          d[i - 1][j - 1] + cost)
            if i > 1 and j > 1 and a[i - 1] == b[j - 2] and a[i - 2] == b[j - 1]:
                d[i][j] = min(d[i][j], d[i - 2][j - 2] + 1)
    return d[m][n]


def correction(name, candidates):
    if len(name) < 2:
        return ""
    max_dist = 2 if len(name) >= 5 else 1
    best, best_dist, ties = "", None, 0
    for c in candidates:
        dist = _damerau(name.lower(), c.lower())
        if best_dist is None or dist < best_dist:
            best, best_dist, ties = c, dist, 1
        elif dist == best_dist:
            ties += 1
    if best and 1 <= best_dist <= max_dist and ties == 1:
        return best
    return ""



def continuations(tables, text, caret):
    toks = scan(tables, text)
    line = text[:caret].count("\n") + 1
    before = [t for t in toks if t.line == line and t.end <= caret]
    out = []

    def add_prims():
        for p in tables["prims"]:
            slots = p.get("slots") or []
            first = next((x for x in slots if x.get("default") is not None),
                         slots[0] if slots else None)
            if first:
                ex = example_value(first)
                insert = f"{p['name']} {first['name']} {ex}"
                item = {"kind": "prim", "name": p["name"],
                        "insertText": insert, "docs": p["description"]}
                if ex:
                    item["selectSpan"] = [len(p["name"]) + 1 +
                                          len(first["name"]) + 1, len(insert)]
                out.append(item)
            else:
                out.append({"kind": "prim", "name": p["name"],
                            "insertText": p["name"] + " ",
                            "docs": p["description"]})

    def add_keywords():
        for k in tables.get("keywords") or []:
            docs = k["description"] + ((" — e.g. " + k["usage"])
                                       if k.get("usage") else "")
            out.append({"kind": "keyword", "name": k["name"],
                        "insertText": k["name"] + " ", "docs": docs,
                        "reopen": k["name"] in ("layer", "use", "blend", "fade")})

    def def_docs(df):
        if df["kind"] == "sub":
            return "a named subroutine — reference it by its bare name."
        if df["kind"] == "alias":
            return "a parametrized effect — reference it by its bare name."
        if df["kind"] == "as":
            return ("a layer — copy it with `use " + df["name"] +
                    "` or reference it by its bare name.")
        return f"{df['kind']} defined line {df['line']}"

    def add_defs():
        for df in definitions(tables, text):
            out.append({"kind": "name" if df["kind"] == "as" else df["kind"],
                        "name": df["name"], "insertText": df["name"] + " ",
                        "docs": def_docs(df)})

    if not before:
        add_keywords(); add_prims(); add_defs()
        return out
    last = before[-1].text
    blends = (tables.get("enums") or {}).get("blends") or []
    if last in ("blend", "fade") and blends:
        return [{"kind": "blend", "name": e["name"],
                 "insertText": e["name"] + " ",
                 "docs": e.get("description", "")} for e in blends]
    if (len(before) >= 2 and before[-2].text in ("blend", "fade")
            and any(e["name"] == last for e in blends)):
        return [{"kind": "value", "name": "80%", "insertText": "80% ",
                 "docs": "blend opacity — a percent (80%), a fraction "
                         "(1/2), or a plain number (0.8)."}]
    if last == "layer":
        add_prims()
        return out
    if last == "use":
        if any(c["name"] == "presets" for c in tables.get("catalogs") or []):
            out.append({"kind": "keyword", "name": "preset",
                        "insertText": "preset ",
                        "docs": "inline another preset's layers",
                        "reopen": True})
        for df in definitions(tables, text):
            if df["kind"] == "as":
                out.append({"kind": "name", "name": df["name"],
                            "insertText": df["name"] + " ",
                            "docs": "re-use the layer named \u201c" +
                                    df["name"] + "\u201d — a flat copy"})
        return out
    if last in ("as", "preset"):
        return out
    prim, prim_idx = None, -1
    for i, t in enumerate(before):
        p = prim_by_name(tables, t.text)
        if p:
            prim, prim_idx = p, i
            break
    if prim:
        def slot_items_for(s):
            vals = slot_values(tables, s)
            if vals:
                kind = s["name"] if s["name"] in ("palette", "detector") \
                    else "enum"
                return [{"kind": kind, "name": v, "insertText": v + " ",
                         "docs": ""} for v in vals]
            if s["type"] == "bool":
                return [{"kind": "bool", "name": v, "insertText": v + " ",
                         "docs": ""} for v in ("true", "false")]
            ex = example_value(s)
            if ex:
                return [{"kind": "value", "name": "e.g. " + ex,
                         "matchText": ex, "insertText": ex + " ",
                         "docs": numeric_hint(tables, s)}]
            return [{"kind": "literal", "name": s["type"], "insertText": "",
                     "docs": slot_doc(tables, prim, s)}]

        for s in prim.get("slots") or []:
            if s["name"] == last:
                return slot_items_for(s)
        present0 = {t.text for t in before}
        for s in prim.get("slots") or []:
            if (s["name"].endswith("_" + last)
                    and s["name"][:-(len(last) + 1)] in present0):
                return slot_items_for(s)
        present = {t.text for t in before[prim_idx + 1:]}
        for s in prim.get("slots") or []:
            if s["name"] in present:
                continue
            ex = example_value(s)
            insert = f"{s['name']} {ex}"
            item = {"kind": "slot", "name": s["name"], "insertText": insert,
                    "docs": s.get("description", ""),
                    "advanced": bool(s.get("advanced"))}
            if ex:
                item["selectSpan"] = [len(s["name"]) + 1, len(insert)]
            out.append(item)
        for kw in ("blend", "fade", "as"):
            if keyword_by_name(tables, kw):
                docs = {"as": "name this layer so a later use line can copy it",
                        "blend": "the blend — blend <blend> [<opacity>]",
                        "fade": "fade means the same thing as blend"}[kw]
                out.append({"kind": "keyword", "name": kw,
                            "insertText": kw + " ", "docs": docs,
                            "reopen": kw != "as"})
        return out
    add_keywords(); add_prims(); add_defs()
    return out



def docs_at_caret(tables, text, caret):
    toks = scan(tables, text)
    tok = (next((t for t in toks if t.start < caret < t.end), None)
           or next((t for t in toks if t.start == caret), None)
           or next((t for t in toks if t.start <= caret <= t.end), None))
    if tok is None:
        return {"found": False}
    name = unquote(tok.text)
    blends = (tables.get("enums") or {}).get("blends") or []
    p = prim_by_name(tables, name)
    if p:
        return {"found": True, "kind": "prim", "name": p["name"],
                "label": p["name"], "docs": p["description"],
                "listKind": "args", "list": prim_args(tables, p["name"])}
    if name in ("blend", "fade") and blends:
        k = keyword_by_name(tables, name)
        return {"found": True, "kind": "keyword", "name": name,
                "label": "blend", "docs": k["description"] if k else "",
                "listKind": "blends", "list": enum_list(tables, "blends", None)}
    for e in blends:
        if e["name"] == name:
            return {"found": True, "kind": "blend", "name": name,
                    "label": "blend " + name,
                    "docs": e.get("description", ""),
                    "listKind": "blends",
                    "list": enum_list(tables, "blends", name)}
    kw_name = ("parens" if tok.text in ("(", ")", ":")
               else "$" if tok.text.startswith("$") and len(tok.text) > 1
               else name)
    k = keyword_by_name(tables, kw_name)
    if k:
        docs = k["description"] + ((" — e.g. " + k["usage"])
                                   if k.get("usage") else "")
        return {"found": True, "kind": "keyword", "name": k["name"],
                "label": tok.text if kw_name == "$" else k["name"],
                "docs": docs}
    for kind, entries in (tables.get("enums") or {}).items():
        for e in entries:
            if e["name"] == name:
                return {"found": True, "kind": "enum-value", "name": e["name"],
                        "label": e["name"],
                        "docs": (kind + ": " + e.get("description", "")).strip()}
    line = [t for t in toks if t.line == tok.line]
    line_prim = None
    for t in line:
        line_prim = prim_by_name(tables, t.text)
        if line_prim:
            break
    if line_prim:
        for s in line_prim.get("slots") or []:
            if s["name"] == name:
                return {"found": True, "kind": "slot", "name": s["name"],
                        "label": line_prim["name"] + " " + s["name"],
                        "docs": slot_doc(tables, line_prim, s)}
        idx = next((i for i, t in enumerate(line) if t.start == tok.start), -1)
        if idx > 0:
            prev = line[idx - 1].text
            for s in line_prim.get("slots") or []:
                if s["name"] in (prev, prev + "_mode"):
                    label = ("mode " + name if prev == "mode"
                             else line_prim["name"] + " " + s["name"])
                    return {"found": True, "kind": "value", "name": s["name"],
                            "label": label,
                            "docs": slot_doc(tables, line_prim, s)}
    for p in tables["prims"]:
        for s in p.get("slots") or []:
            if s["name"] == name:
                return {"found": True, "kind": "slot", "name": s["name"],
                        "label": p["name"] + " " + s["name"],
                        "docs": slot_doc(tables, p, s)}
    for df in definitions(tables, text):
        if df["name"] == name:
            return {"found": True, "kind": "definition", "name": df["name"],
                    "label": df["name"],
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



STEP_FRACTION = re.compile(r"^(-?\d+)\s*/\s*(-?\d+)(%|px|deg|ms|s)?$")
NUM_IN_TOKEN = re.compile(
    r"[+-]?(?:\d+(?:\.\d+)?|\.\d+)"
    r"(?:/(?:\d+(?:\.\d+)?|\.\d+))?(?:ms|deg|px|s|%)?")
RANGE_PART = re.compile(r"^-?\d+(?:\.\d+)?(?:%|px)?$|^\d+/\d+$")
UNIT_SUFFIX = re.compile(r"(ms|deg|px|s|%)$")


def _gcd(a, b):
    return a if b == 0 else _gcd(b, a % b)


def step_number_text(text, direction=1, opts=None):
    """Step one numeric literal in its written form (§6.4). Host
    policy via opts; returns replacement text or None."""
    opts = opts or {}
    mult = opts.get("mult")
    if mult is None:
        mult = 10 if opts.get("coarse") else 1
    m = STEP_FRACTION.match(text)
    if m:
        num, den, unit = int(m.group(1)), int(m.group(2)), m.group(3) or ""
        if den == 0:
            return None
        fu = opts.get("fractionUnit")
        if fu:
            un, ud = int(fu[0]), int(fu[1])
            if not ud:
                return None
            n = num * ud + direction * mult * un * den
            d = den * ud
        else:
            n = num + direction * mult
            d = den
        if d < 0:
            n, d = -n, -d
        rng = opts.get("range")
        if rng:
            lo, hi = rng
            if lo is not None:
                n = max(n, math.ceil(lo * d - 1e-9))
            if hi is not None:
                n = min(n, math.floor(hi * d + 1e-9))
        if n * den == num * d:
            return None
        if opts.get("reduceFraction"):
            g = _gcd(abs(n), d) or 1
            n, d = n // g, d // g
        if opts.get("fractionInteger") and d == 1:
            return str(n) + unit
        return f"{n}/{d}" + unit
    m = NUMBER.match(text)
    if not m:
        return None
    written, unit = m.group(1), m.group(2) or ""
    dec = len(written.split(".")[1]) if "." in written else 0
    if opts.get("step") is not None:
        step = opts["step"]
    elif unit == "%":
        step = mult
    elif dec > 0:
        step = (0.01 if opts.get("decimalStep") == "fixed"
                else 10 ** -dec) * mult
    elif opts.get("intStep") is not None:
        step = opts["intStep"] * mult
    else:
        step = mult
    out_dec = max(dec, 2) if opts.get("decimalStep") == "fixed" and dec else dec
    step_text = repr(step)
    if "." in step_text:
        out_dec = max(out_dec, len(step_text) - step_text.index(".") - 1)
    cur = float(written)
    rnd = lambda v: round(v, max(out_dec, 10))
    nxt = rnd(cur + direction * step)
    rng = opts.get("range")
    if rng:
        lo, hi = rng
        if lo is not None:
            nxt = max(nxt, lo)
        if hi is not None:
            nxt = min(nxt, hi)
    nxt = rnd(nxt)
    if nxt == cur:
        return None
    out = f"{nxt:.{out_dec}f}" if out_dec else str(round(nxt))
    if re.match(r"^-?\.", written):
        if out.startswith("0."):
            out = out[1:]
        elif out.startswith("-0."):
            out = "-" + out[2:]
    return out + unit


def _rational_of(num_text):
    if "/" in num_text:
        a = _rational_of(num_text.split("/", 1)[0])
        b = _rational_of(num_text.split("/", 1)[1])
        if b[0] == 0:
            return 0, 1
        n, d = a[0] * b[1], a[1] * b[0]
        if d < 0:
            n, d = -n, -d
        g = _gcd(abs(n), d) or 1
        return n // g, d // g
    t, sign = num_text, 1
    if t.startswith("+"):
        t = t[1:]
    elif t.startswith("-"):
        sign, t = -1, t[1:]
    if "." not in t:
        return sign * int(t), 1
    dot = t.index(".")
    digits = t[:dot] + t[dot + 1:]
    d = 10 ** (len(t) - dot - 1)
    n = sign * int(digits or "0")
    g = _gcd(abs(n), d) or 1
    return n // g, d // g


def number_span_at(tables, text, caret):
    toks = scan(tables, text)
    tok = (next((t for t in toks if t.start < caret < t.end), None)
           or next((t for t in toks
                    if t.end == caret and any(c.isdigit() for c in t.text)), None)
           or next((t for t in toks if t.start == caret), None)
           or next((t for t in toks if t.start <= caret <= t.end), None))
    if tok is None:
        return {"found": False}
    if (tok.text[:1] in ("\"", "'") or HEX_COLOR.match(tok.text)
            or (tok.text.startswith("/") and "/" in tok.text[1:])):
        return {"found": False}
    rel = caret - tok.start
    parts = tok.text.split("..")
    if len(parts) == 2 and all(RANGE_PART.match(x) for x in parts):
        dots = len(parts[0])
        part_maps = [
            {"text": parts[0], "start": tok.start, "end": tok.start + dots},
            {"text": parts[1], "start": tok.start + dots + 2, "end": tok.end}]
        if dots < rel < dots + 2:
            return {"found": True, "both": True, "start": tok.start,
                    "end": tok.end, "text": tok.text, "parts": part_maps}
        for part in part_maps:
            if part["start"] <= caret <= part["end"]:
                inner = number_span_at(tables, part["text"],
                                       caret - part["start"])
                inner["start"], inner["end"] = part["start"], part["end"]
                return inner
        return {"found": False}
    for m in NUM_IN_TOKEN.finditer(tok.text):
        start, end = tok.start + m.start(), tok.start + m.end()
        if not start <= caret <= end:
            continue
        hit = m.group(0)
        um = UNIT_SUFFIX.search(hit)
        unit = um.group(0) if um else None
        num_text = hit[:-len(unit)] if unit else hit
        fraction = "/" in num_text
        if fraction:
            decimals = 2
        elif "." in num_text:
            decimals = len(num_text.split(".")[1])
        else:
            decimals = 0
        rnum, rden = _rational_of(num_text)
        unit_num, unit_den = 0, 1
        if fraction:
            den = _rational_of(num_text.split("/", 1)[1])
            if den[0] != 0:
                n, d = den[1], den[0]
                if d < 0:
                    n, d = -n, -d
                g = _gcd(abs(n), d) or 1
                unit_num, unit_den = n // g, d // g
        form = ("percent" if unit == "%"
                else "fraction" if fraction else "decimal")
        return {"found": True, "start": start, "end": end, "text": hit,
                "value": rnum / rden if rden else 0, "unit": unit,
                "decimals": decimals, "fraction": fraction, "form": form,
                "rnum": rnum, "rden": rden, "unitNum": unit_num,
                "unitDen": unit_den, "both": False}
    return {"found": False}


def nudge(tables, text, caret, direction=1, coarse=False):
    span = number_span_at(tables, text, caret)
    if not span.get("found") or span.get("both"):
        return {"found": False}
    line = text[:span["start"]].count("\n") + 1
    slot = None
    for t in scan(tables, text):
        if t.line == line and t.end <= span["start"]:
            for p in tables["prims"]:
                for s in p.get("slots") or []:
                    if s["name"] == t.text:
                        slot = s
    opts = {"coarse": coarse}
    if (slot and slot.get("step") is not None and not span["fraction"]
            and span["form"] == "decimal" and span["decimals"] == 0):
        opts["intStep"] = slot["step"]
    rng = (slot or {}).get("range")
    if rng:
        lo, hi = rng.get("min"), rng.get("max")
        if span["unit"] == "%":
            lo = lo * 100 if lo is not None else None
            hi = hi * 100 if hi is not None else None
        opts["range"] = [lo, hi]
    repl = step_number_text(span["text"], direction, opts)
    return {"found": True, "start": span["start"], "end": span["end"],
            "replacement": repl if repl is not None else span["text"]}



def rename(tables, text, name, new_name, name_positions=False):
    edits = []
    if name_positions:
        for u in name_uses(tables, text, name):
            edits.append({"start": u["start"], "end": u["end"],
                          "line": u["line"], "col": u["col"],
                          "replacement": new_name})
    else:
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
    direction = int(q.get("direction") or 1)
    if op == "continuations":
        return {"continuations": continuations(tables, text, caret)}
    if op == "docs":
        return docs_at_caret(tables, text, caret)
    if op in ("diagnostics", "validate"):
        diags = diagnostics(tables, text)
        return {"valid": not any(d["severity"] == "error" for d in diags),
                "diagnostics": diags}
    if op == "nudge":
        return nudge(tables, text, caret, direction, bool(q.get("coarse")))
    if op == "step":
        repl = step_number_text(text, direction, q)
        return {"found": repl is not None, "replacement": repl}
    if op == "number-span":
        return number_span_at(tables, text, caret)
    if op == "correction":
        return {"suggestion": correction(q.get("name", ""),
                                         q.get("candidates") or [])}
    if op == "rename":
        return rename(tables, text, q.get("name", ""), q.get("newName", ""),
                      bool(q.get("namePositions")))
    if op == "definitions":
        return {"definitions": definitions(tables, text),
                "references": references(tables, text)}
    if op == "name-uses":
        return {"uses": name_uses(tables, text, q.get("name", ""))}
    return {"error": f"unknown op {op}"}


if __name__ == "__main__":
    tables = load_tables(sys.argv[1])
    print(json.dumps(query(tables, json.load(sys.stdin))))
