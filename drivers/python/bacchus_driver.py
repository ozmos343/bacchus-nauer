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
    if prim.get("value") and clauses_of(tables):
        # clause-shaped prim: list value + clauses, the surface
        # vocabulary, not internal slot names (§16).
        desc = render_value_spec(tables, prim["value"])
        if prim["value"].get("example"):
            desc += " — e.g. " + prim["value"]["example"]
        out = [{"name": "value", "desc": desc}]
        for c in prefix_clauses(tables, prim) + trailing_clauses(tables, prim):
            out.append({"name": c["id"],
                        "desc": clause_position(c) + " clause: " +
                        clause_doc(tables, c)})
        return out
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



# clause editor services (spec §16): continuations, docs-at-caret,
# correction, and diagnostics for declared clauses and prim values.
# mirrored in the go reference and the js driver; fixtures (§8)
# keep all three honest. old tables without clauses never reach
# this code — slice-1 slot behavior is untouched.

def clauses_of(tables):
    return tables.get("clauses") or []


def clause_by_id(tables, cid):
    for c in clauses_of(tables):
        if c["id"] == cid:
            return c
    return None


def clause_position(clause):
    return clause.get("position") or "trailing"


def clause_cardinality(clause):
    return clause.get("cardinality") or "optional"


def spec_values(tables, spec):
    if not spec:
        return []
    if spec.get("values"):
        return spec["values"]
    ref = spec.get("valuesRef")
    if ref:
        return [e["name"] for e in (tables.get("enums") or {}).get(ref, [])]
    return []


def render_value_spec(tables, spec):
    if not spec:
        return ""
    kind = spec["kind"]
    if kind == "scalar":
        bits = [spec["type"]]
        if spec.get("unit"):
            bits.append("unit " + spec["unit"])
        if spec.get("units"):
            bits.append("unit " + "|".join(spec["units"]))
        if range_string(spec.get("range")):
            bits.append("range " + range_string(spec["range"]))
        if spec.get("percent"):
            bits.append("accepts %")
        if spec.get("default") is not None:
            bits.append("default " + str(spec["default"]))
        return ", ".join(bits)
    if kind == "enum":
        out = "one of " + ", ".join(spec_values(tables, spec))
        if spec.get("bare"):
            out += " (bare, or after the lead)"
        if spec.get("default") is not None:
            out += ", default " + str(spec["default"])
        return out
    if kind == "duration-mode":
        out = ("duration-mode: <d> [fixed|stretch], stretch [fraction], "
               "over <d>|fixed|stretch [fraction]")
        if spec.get("default") is not None:
            out += ", default " + str(spec["default"])
        return out
    if kind == "coord-pair":
        return "coord-pair (" + "; ".join(
            render_value_spec(tables, c)
            for c in spec.get("components") or []) + ")"
    if kind == "range":
        return "range: " + render_value_spec(tables, spec.get("scalar")) + " -> same"
    if kind == "tuple-range":
        return ("tuple-range: (" + render_value_spec(tables, spec.get("scalar"))
                + ", same) -> (same, same)")
    if kind == "axis-ranges":
        return ("axis-ranges " + "|".join(spec.get("axes") or []) + ": "
                + render_value_spec(tables, spec.get("scalar"))
                + " -> same, per axis")
    if kind == "sequence":
        parts = []
        for part in spec.get("parts") or []:
            if part.get("literal"):
                text = part["literal"]
                if part.get("choices"):
                    text += " [" + "|".join(part["choices"]) + "]"
            else:
                text = "<" + render_value_spec(tables, part.get("value")) + ">"
            parts.append("[" + text + "]" if part.get("optional") else text)
        return "sequence: " + " ".join(parts)
    if kind == "alternatives":
        alts = []
        for alt in spec.get("alternatives") or []:
            text = render_value_spec(tables, alt)
            alts.append(f"{alt['name']} ({text})" if alt.get("name") else text)
        return "alternatives: " + " | ".join(alts)
    if kind == "string":
        return "bare name" if spec.get("bare") else "quoted string"
    if kind == "regex-or-string":
        return "quoted string or /regex/"
    if kind == "target":
        return "target address (host addressing grammar)"
    return kind


def clause_doc(tables, clause):
    doc = clause["description"] + " — e.g. " + clause["example"]
    if clause.get("value"):
        doc += " (" + render_value_spec(tables, clause["value"]) + ")"
    return doc


def trailing_clauses(tables, prim):
    out, seen = [], set()

    def add(c):
        if not c or c["id"] in seen or clause_position(c) != "trailing":
            return
        if c.get("prims") and prim["name"] not in c["prims"]:
            return
        seen.add(c["id"])
        out.append(c)

    for shape in tables.get("statementShapes") or []:
        for ref in shape.get("clauses") or []:
            add(clause_by_id(tables, ref))
    for ref in prim.get("clauses") or []:
        add(clause_by_id(tables, ref))
    return out


def prefix_clauses(tables, prim):
    return [c for c in (clause_by_id(tables, ref)
                        for ref in prim.get("clauses") or [])
            if c and clause_position(c) == "prefix"]


def bare_enum_clause(tables, prim):
    for c in trailing_clauses(tables, prim):
        v = c.get("value") or {}
        if v.get("kind") == "enum" and v.get("bare"):
            return c
    return None


def duration_clause_of(tables, prim):
    for c in trailing_clauses(tables, prim):
        if (c.get("value") or {}).get("kind") == "duration-mode":
            return c
    return None


def value_axes(spec):
    if not spec:
        return []
    out = list(spec.get("axes") or [])
    for alt in spec.get("alternatives") or []:
        out += value_axes(alt)
    return out


def value_leads(spec):
    if not spec:
        return []
    out = list(spec.get("lead") or [])
    for alt in spec.get("alternatives") or []:
        out += value_leads(alt)
    for part in spec.get("parts") or []:
        out += value_leads(part.get("value"))
    return out


def _normalize_enum(s):
    return s.lower().replace("_", "-")


def enum_match(values, tok):
    return any(_normalize_enum(v) == _normalize_enum(tok) for v in values)


def is_number_token(s):
    return bool(NUMBER.match(s) or FRACTION.match(s))


def analyze_prim_line(tables, lt):
    """Split a prim line into prefix/value/clause segments. None
    when the line is not a clause-shaped prim line."""
    if not clauses_of(tables):
        return None
    prim, prim_idx = None, -1
    for i, t in enumerate(lt):
        p = prim_by_name(tables, t.text)
        if p:
            prim, prim_idx = p, i
            break
    if not prim or not prim.get("value") or prim_idx + 1 >= len(lt):
        return None
    rest = lt[prim_idx + 1:]
    pl = {"prim": prim, "prim_idx": prim_idx, "segs": [],
          "value_started": False}
    if rest[0].text == ":":
        rest = rest[1:]
        if not rest:
            return pl
    else:
        first = rest[0].text
        value_start = (
            first == "(" or first[0] in "\"'#" or
            first in value_axes(prim["value"]) or
            first in value_leads(prim["value"]) or
            is_number_token(first) or
            any(first in (c.get("lead") or [])
                for c in prefix_clauses(tables, prim)))
        if not value_start:
            comma, depth = -1, 0
            for i, t in enumerate(rest):
                if t.text == "(":
                    depth += 1
                elif t.text == ")":
                    depth -= 1
                elif t.text == "," and depth == 0:
                    comma = i
                    break
            if comma < 0:
                return None
            pl["segs"].append({"kind": "target", "toks": rest[:comma]})
            rest = rest[comma + 1:]
            if not rest:
                return pl
    _classify_prim_line(tables, pl, rest)
    return pl


def _classify_prim_line(tables, pl, rest):
    raw_segs, cur, depth = [], [], 0
    for t in rest:
        if t.text == "(":
            depth += 1
        elif t.text == ")" and depth > 0:
            depth -= 1
        if t.text == "," and depth == 0:
            raw_segs.append(cur)
            cur = []
            continue
        cur.append(t)
    raw_segs.append(cur)
    axes = value_axes(pl["prim"]["value"])
    axis_run = False
    for seg in raw_segs:
        if not seg:
            continue
        first = seg[0].text
        if not pl["value_started"]:
            prefix = next((c for c in prefix_clauses(tables, pl["prim"])
                           if first in (c.get("lead") or [])), None)
            if prefix:
                pl["segs"].append({"kind": "prefix", "clause": prefix,
                                   "toks": seg})
                axis_run = False
                continue
        if first in axes and (not pl["value_started"] or axis_run):
            pl["segs"].append({"kind": "value", "toks": seg, "axis": True})
            pl["value_started"] = True
            axis_run = True
            continue
        if not pl["value_started"]:
            pl["segs"].append({"kind": "value", "toks": seg})
            pl["value_started"] = True
            axis_run = False
            continue
        axis_run = False
        pl["segs"].append(_identify_clause(tables, pl, seg))


def _identify_clause(tables, pl, seg):
    first = seg[0].text
    for c in trailing_clauses(tables, pl["prim"]):
        if first in (c.get("lead") or []):
            return {"kind": "clause", "clause": c, "toks": seg}
    bare = bare_enum_clause(tables, pl["prim"])
    if bare and enum_match(spec_values(tables, bare["value"]), first):
        return {"kind": "clause", "clause": bare, "toks": seg}
    duration = duration_clause_of(tables, pl["prim"])
    if duration:
        if is_number_token(first):
            return {"kind": "clause", "clause": duration, "toks": seg}
        if first == "fixed":
            return {"kind": "clause", "clause": duration, "toks": seg,
                    "fixed": True}
    return {"kind": "unknown", "toks": seg}


def _present_clauses(pl):
    return {s["clause"]["id"] for s in pl["segs"] if s.get("clause")}


def _present_axes(pl):
    return {s["toks"][0].text for s in pl["segs"]
            if s.get("axis") and s["toks"]}


def clause_example_value(clause):
    ex = clause["example"][:-1] if clause["example"].endswith(",") \
        else clause["example"]
    for lead in clause.get("lead") or []:
        if ex.startswith(lead + " "):
            return ex[len(lead) + 1:]
    return ex


def clause_continuation(tables, clause, insert_prefix):
    insert = insert_prefix + clause["example"]
    cont = {"kind": "clause", "name": clause["name"],
            "insertText": insert, "docs": clause_doc(tables, clause)}
    for lead in clause.get("lead") or []:
        if clause["example"].startswith(lead + " "):
            start = len(insert_prefix) + len(lead) + 1
            end = len(insert) - (1 if clause["example"].endswith(",") else 0)
            if start < end:
                cont["selectSpan"] = [start, end]
            break
    return cont


def enum_value_continuations(tables, clause, insert_prefix):
    out = []
    entries = (tables.get("enums") or {}).get(
        clause["value"].get("valuesRef"), [])
    for v in spec_values(tables, clause["value"]):
        entry = next((e for e in entries if e["name"] == v), None)
        out.append({"kind": "enum", "name": v,
                    "insertText": insert_prefix + v + " ",
                    "docs": entry.get("description", "") if entry else ""})
    return out


def trailing_continuations(tables, pl, insert_prefix):
    present = _present_clauses(pl)
    out = []
    for c in trailing_clauses(tables, pl["prim"]):
        if c["id"] in present and clause_cardinality(c) not in (
                "repeatable", "one-or-more"):
            continue
        out.append(clause_continuation(tables, c, insert_prefix))
        v = c.get("value") or {}
        if v.get("kind") == "duration-mode":
            out.append({"kind": "clause", "name": "stretch",
                        "insertText": insert_prefix + "stretch ",
                        "docs": clause_doc(tables, c)})
        if v.get("kind") == "enum" and v.get("bare"):
            out += enum_value_continuations(tables, c, insert_prefix)
    return out


def prefix_continuations(tables, pl):
    present = _present_clauses(pl)
    out = []
    for c in prefix_clauses(tables, pl["prim"]):
        if c["id"] in present and clause_cardinality(c) not in (
                "repeatable", "one-or-more"):
            continue
        cont = clause_continuation(tables, c, "")
        cont["insertText"] += " "
        out.append(cont)
    return out


def value_continuations(tables, prim, insert_prefix):
    out, seen = [], set()

    def add(c):
        if c["name"] and c["name"] not in seen:
            seen.add(c["name"])
            out.append(c)

    def walk(spec):
        if not spec:
            return
        if spec["kind"] == "alternatives":
            for alt in spec.get("alternatives") or []:
                walk(alt)
            return
        for lead in spec.get("lead") or []:
            add({"kind": "value", "name": lead,
                 "insertText": insert_prefix + lead + " ",
                 "docs": spec.get("description") or
                 render_value_spec(tables, spec), "reopen": True})
        if spec["kind"] == "axis-ranges":
            for axis in spec.get("axes") or []:
                add({"kind": "value", "name": axis,
                     "insertText": insert_prefix + axis + " ",
                     "docs": render_value_spec(tables, spec),
                     "reopen": True})
            return
        if not spec.get("lead") and spec.get("example"):
            add({"kind": "value", "name": spec["example"],
                 "insertText": insert_prefix + spec["example"],
                 "docs": render_value_spec(tables, spec)})

    walk(prim["value"])
    if not out and (prim["value"] or {}).get("example"):
        add({"kind": "value", "name": prim["value"]["example"],
             "insertText": insert_prefix + prim["value"]["example"],
             "docs": render_value_spec(tables, prim["value"])})
    return out


def clause_value_continuations(tables, clause):
    v = clause.get("value")
    if not v:
        return []
    if v["kind"] == "enum":
        return enum_value_continuations(tables, clause, "")
    if v["kind"] == "duration-mode":
        return [{"kind": "value", "name": name, "insertText": name + " ",
                 "docs": clause_doc(tables, clause)}
                for name in ("0.35s fixed", "stretch", "stretch 1/2")]
    ex = clause_example_value(clause)
    return [{"kind": "value", "name": "e.g. " + ex, "matchText": ex,
             "insertText": ex + (", " if clause_position(clause) == "prefix"
                                 else " "),
             "docs": clause_doc(tables, clause)}]


def remaining_axis_continuations(tables, pl, insert_prefix):
    present = _present_axes(pl)
    return [{"kind": "value", "name": axis,
             "insertText": insert_prefix + axis + " ",
             "docs": render_value_spec(tables, pl["prim"]["value"]),
             "reopen": True}
            for axis in value_axes(pl["prim"]["value"])
            if axis not in present]


def clause_continuations(tables, before, prim):
    pl = analyze_prim_line(tables, before) or {
        "prim": prim, "prim_idx": -1, "segs": [], "value_started": False}
    last = before[-1].text
    if not pl["segs"] and not pl["value_started"] and last != ",":
        return (prefix_continuations(tables, pl) +
                value_continuations(tables, prim, ""))
    seg = pl["segs"][-1] if pl["segs"] else None
    if (seg and seg.get("clause") and len(seg["toks"]) == 1 and
            last in (seg["clause"].get("lead") or []) and
            seg["clause"].get("value") and
            seg["clause"]["value"]["kind"] != "duration-mode"):
        return clause_value_continuations(tables, seg["clause"])
    if seg and seg.get("axis") and len(seg["toks"]) == 1 and \
            (prim["value"] or {}).get("example"):
        ex = prim["value"]["example"]
        return [{"kind": "value", "name": "e.g. " + ex, "matchText": ex,
                 "insertText": ex + " ",
                 "docs": render_value_spec(tables, prim["value"])}]
    if last == ",":
        if not pl["value_started"]:
            return (prefix_continuations(tables, pl) +
                    value_continuations(tables, prim, ""))
        out = trailing_continuations(tables, pl, "")
        if seg and seg.get("axis"):
            out = remaining_axis_continuations(tables, pl, "") + out
        return out
    if last == prim["name"] or last in (prim.get("aliases") or []) \
            or last == ":":
        return (prefix_continuations(tables, pl) +
                value_continuations(tables, prim, ""))
    if not pl["value_started"]:
        return value_continuations(tables, prim, ", ")
    if last == "->":
        if not (prim["value"] or {}).get("example"):
            return []
        ex = prim["value"]["example"]
        return [{"kind": "value", "name": "e.g. " + ex, "matchText": ex,
                 "insertText": ex + " ",
                 "docs": render_value_spec(tables, prim["value"])}]
    out = trailing_continuations(tables, pl, ", ")
    if seg and seg.get("axis"):
        out = remaining_axis_continuations(tables, pl, ", ") + out
    return out


def clause_docs_at_caret(tables, lt, tok):
    pl = analyze_prim_line(tables, lt)
    if not pl:
        return None
    for seg in pl["segs"]:
        if not any(t.start == tok.start for t in seg["toks"]):
            continue
        if seg["kind"] in ("prefix", "clause"):
            c = seg["clause"]
            v = c.get("value") or {}
            if v.get("kind") == "enum" and enum_match(
                    spec_values(tables, v), unquote(tok.text)):
                return None
            out = {"found": True, "kind": "clause", "name": c["id"],
                   "label": c["name"], "docs": clause_doc(tables, c)}
            if v.get("kind") == "enum" and v.get("valuesRef"):
                out["listKind"] = "enum"
                out["list"] = enum_list(tables, v["valuesRef"], None)
            return out
        if seg["kind"] == "value":
            docs = render_value_spec(tables, pl["prim"]["value"])
            if pl["prim"]["value"].get("example"):
                docs += " — e.g. " + pl["prim"]["value"]["example"]
            return {"found": True, "kind": "value",
                    "name": pl["prim"]["name"],
                    "label": pl["prim"]["name"] + " value", "docs": docs}
        if seg["kind"] == "unknown":
            cands = clause_candidates(tables, pl["prim"])
            sug = correction(tok.text, cands) or suggest(tok.text, cands)
            docs = f"unknown clause {tok.text!r} on a {pl['prim']['name']} line"
            if sug:
                docs += " — did you mean " + sug + "?"
            return {"found": False, "name": unquote(tok.text),
                    "docs": docs, "suggestion": sug}
        return None
    return None


def clause_candidates(tables, prim):
    seen, out = set(), []

    def add(s):
        if s and s not in seen:
            seen.add(s)
            out.append(s)

    for c in trailing_clauses(tables, prim):
        for lead in c.get("lead") or []:
            add(lead)
        v = c.get("value") or {}
        if v.get("kind") == "duration-mode":
            add("fixed")
        if v.get("kind") == "enum" and v.get("bare"):
            for val in spec_values(tables, v):
                add(val)
    return out


def correction_candidates(tables):
    seen, out = set(), []

    def add(s):
        if s and s not in seen:
            seen.add(s)
            out.append(s)

    for c in clauses_of(tables):
        for lead in c.get("lead") or []:
            add(lead)
        v = c.get("value") or {}
        if v.get("kind") == "enum" and v.get("bare"):
            for val in spec_values(tables, v):
                add(val)
    for p in tables["prims"]:
        add(p["name"])
    for k in tables.get("keywords") or []:
        add(k["name"])
    return out


def ranged_scalar(spec):
    if not spec:
        return None
    if spec["kind"] == "scalar" and spec.get("range"):
        return spec
    got = ranged_scalar(spec.get("scalar"))
    if got:
        return got
    for alt in spec.get("alternatives") or []:
        got = ranged_scalar(alt)
        if got:
            return got
    return None


def clause_diagnostics(tables, lt):
    pl = analyze_prim_line(tables, lt)
    if not pl:
        return []
    diags, counts = [], {}
    for seg in pl["segs"]:
        if not seg.get("clause"):
            continue
        cid = seg["clause"]["id"]
        counts[cid] = counts.get(cid, 0) + 1
        card = clause_cardinality(seg["clause"])
        if counts[cid] > 1 and card not in ("repeatable", "one-or-more"):
            tok = seg["toks"][0]
            diags.append({
                "severity": "error", "code": "duplicate-clause",
                "message": f"duplicate {cid} clause on a "
                           f"{pl['prim']['name']} line; the clause is "
                           f"{card}, e.g. '{seg['clause']['example']}'",
                "line": tok.line, "col": tok.col})

    def out_of_range(tok, clause, rng):
        return {"severity": "error", "code": "clause-out-of-range",
                "message": f"{clause['id']} clause: {tok.text} is outside "
                           f"range {range_string(rng)}, "
                           f"e.g. '{clause['example']}'",
                "line": tok.line, "col": tok.col}

    def range_violated(v, rng):
        return ((rng.get("min") is not None and v < rng["min"]) or
                (rng.get("max") is not None and v > rng["max"]))

    for seg in pl["segs"]:
        if seg["kind"] == "unknown":
            tok = seg["toks"][0]
            bare = bare_enum_clause(tables, pl["prim"])
            if bare:
                vals = spec_values(tables, bare["value"])
                sug = correction(tok.text, vals)
                if sug:
                    diags.append({
                        "severity": "error", "code": "unknown-enum-value",
                        "message": f"{bare['id']} clause: {tok.text!r} is "
                                   f"not one of {', '.join(vals)}",
                        "line": tok.line, "col": tok.col,
                        "suggestion": sug, "validSet": vals})
                    continue
            cands = clause_candidates(tables, pl["prim"])
            diags.append({
                "severity": "error", "code": "unknown-clause",
                "message": f"unknown clause {tok.text!r} on a "
                           f"{pl['prim']['name']} line; expected one of "
                           f"{', '.join(cands)}",
                "line": tok.line, "col": tok.col,
                "suggestion": correction(tok.text, cands) or
                suggest(tok.text, cands), "validSet": cands})
            continue
        if seg["kind"] == "value":
            scalar = ranged_scalar(pl["prim"]["value"])
            if not scalar:
                continue
            for t in seg["toks"]:
                if not is_number_token(t.text):
                    continue
                v, ok = numeric_value(t.text)
                if not ok:
                    continue
                if t.text.endswith("%") and not scalar.get("percent") \
                        and scalar.get("unit") != "%":
                    continue
                if range_violated(v, scalar["range"]):
                    diags.append({
                        "severity": "error", "code": "out-of-range",
                        "message": f"{pl['prim']['name']} value: {t.text} "
                                   f"is outside range "
                                   f"{range_string(scalar['range'])}",
                        "line": t.line, "col": t.col})
            continue
        if seg["kind"] not in ("clause", "prefix"):
            continue
        c, tok = seg["clause"], seg["toks"][0]
        if seg.get("fixed"):
            diags.append({
                "severity": "error", "code": "missing-clause-value",
                "message": "a fixed duration needs a value, "
                           "e.g. '0.35s fixed'",
                "line": tok.line, "col": tok.col})
            continue
        v = c.get("value")
        if not v:
            continue
        vals = seg["toks"][1:] if tok.text in (c.get("lead") or []) \
            else seg["toks"]
        if not vals and v["kind"] != "duration-mode":
            diags.append({
                "severity": "error", "code": "missing-clause-value",
                "message": f"{c['id']} clause needs a value, "
                           f"e.g. '{c['example']}'",
                "line": tok.line, "col": tok.col})
            continue
        if v["kind"] == "enum":
            if vals and not enum_match(spec_values(tables, v),
                                       vals[0].text) \
                    and IDENT.match(vals[0].text):
                vals_list = spec_values(tables, v)
                diags.append({
                    "severity": "error", "code": "unknown-enum-value",
                    "message": f"{c['id']} clause: {vals[0].text!r} is "
                               f"not one of {', '.join(vals_list)}",
                    "line": vals[0].line, "col": vals[0].col,
                    "suggestion": correction(vals[0].text, vals_list) or
                    suggest(vals[0].text, vals_list),
                    "validSet": vals_list})
        elif v["kind"] == "scalar":
            if vals and v.get("range"):
                val, ok = numeric_value(vals[0].text)
                if ok and range_violated(val, v["range"]):
                    diags.append(out_of_range(vals[0], c, v["range"]))
        elif v["kind"] == "coord-pair":
            nums = [t for t in vals if is_number_token(t.text)]
            for i, t in enumerate(nums):
                comps = v.get("components") or []
                if i >= len(comps) or not comps[i].get("range"):
                    continue
                val, ok = numeric_value(t.text)
                if ok and range_violated(val, comps[i]["range"]):
                    diags.append(out_of_range(t, c, comps[i]["range"]))
        elif v["kind"] == "duration-mode":
            for i, t in enumerate(seg["toks"]):
                if t.text != "stretch" or i + 1 >= len(seg["toks"]):
                    continue
                frac_tok = seg["toks"][i + 1]
                val, ok = numeric_value(frac_tok.text)
                if ok and (val <= 0 or val > 1):
                    diags.append({
                        "severity": "error", "code": "clause-out-of-range",
                        "message": "stretch fraction must be over 0 and "
                                   f"at most 1, not {frac_tok.text}",
                        "line": frac_tok.line, "col": frac_tok.col})
    diags.sort(key=lambda d: (d["line"], d["col"], d["code"]))
    return diags


def clause_scalar_at(tables, lt, offset):
    pl = analyze_prim_line(tables, lt)
    if not pl:
        return None
    for seg in pl["segs"]:
        tok = next((t for t in seg["toks"]
                    if t.start <= offset <= t.end), None)
        if not tok:
            continue
        clause = seg.get("clause")
        if clause and clause.get("value"):
            v = clause["value"]
            if v["kind"] in ("scalar", "duration-mode"):
                return v
            if v["kind"] == "coord-pair":
                idx = 0
                for nt in seg["toks"]:
                    if nt.start == tok.start:
                        break
                    if is_number_token(nt.text):
                        idx += 1
                comps = v.get("components") or []
                return comps[idx] if idx < len(comps) else None
            return None
        if seg["kind"] == "value":
            return ranged_scalar(pl["prim"]["value"])
        return None
    return None


def continuations(tables, text, caret):
    toks = scan(tables, text)
    line = text[:caret].count("\n") + 1
    before = [t for t in toks if t.line == line and t.end <= caret]
    out = []

    def add_prims():
        for p in tables["prims"]:
            if p.get("value"):
                # clause-shaped prim: composite insert is the
                # declared value example, never a slot name (§16).
                ex = p["value"].get("example") or ""
                insert = f"{p['name']}: {ex}"
                item = {"kind": "prim", "name": p["name"],
                        "insertText": insert, "docs": p["description"]}
                if ex:
                    item["selectSpan"] = [len(p["name"]) + 2, len(insert)]
                out.append(item)
                continue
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
        if clauses_of(tables) and prim.get("value"):
            return clause_continuations(tables, before, prim)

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
    if clauses_of(tables):
        clause_docs = clause_docs_at_caret(
            tables, [x for x in toks if x.line == tok.line], tok)
        if clause_docs:
            return clause_docs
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
        if prim and clauses_of(tables) and prim.get("value"):
            # clause-shaped surface: slots are internal model
            # fields, not dsl tokens; clause diagnostics apply (§16).
            diags += clause_diagnostics(tables, lt)
        elif prim:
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
    # clause numbers step and clamp by their declared scalar spec
    # (§16.3); written form still rules the step.
    if clauses_of(tables):
        scalar = clause_scalar_at(
            tables, [t for t in scan(tables, text) if t.line == line],
            span["start"])
        if scalar:
            if (scalar.get("step") is not None and not span["fraction"]
                    and span["form"] == "decimal" and span["decimals"] == 0):
                opts["intStep"] = scalar["step"]
            rng = scalar.get("range")
            if rng:
                lo, hi = rng.get("min"), rng.get("max")
                if span["unit"] == "%" and scalar.get("percent"):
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
        return {"suggestion": correction(
            q.get("name", ""),
            q.get("candidates") or correction_candidates(tables))}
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
