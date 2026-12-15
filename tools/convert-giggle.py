#!/usr/bin/env python3
"""one-off migration converter: gigglebitch primitives.json + dsl.py
PARAM_RANGES/_PERCENT_ACCEPTING/PX_PARAMS -> bacchus-nauer declaration.
after migration the declaration is the authored artifact and this
script is history (kept so the conversion is auditable/reproducible).
python because it parses python literals out of dsl.py."""
import ast, json, re, sys
from pathlib import Path

ws = Path.home() / "workspace"
reg = json.loads((ws / "gigglebitch-core/gigglebitch/primitives.json").read_text())
dsl = (ws / "gigglebitch-core/gigglebitch/dsl.py").read_text()

def grab(name):
    m = re.search(rf"^{name} = (\{{.*?\n\}})", dsl, re.S | re.M)
    return ast.literal_eval(m.group(1))

ranges = grab("PARAM_RANGES")
percent = grab("_PERCENT_ACCEPTING")
px = ast.literal_eval(re.search(r"^PX_PARAMS = (\{.*?\})", dsl, re.M).group(1))

prims = []
for e in reg["effects"]:
    slots = []
    for p in e["params"]:
        s = {"name": p["name"], "type": p["type"], "description": p["description"]}
        if "default" in p:
            s["default"] = p["default"]
        r = ranges.get(e["name"], {}).get(p["name"])
        if r:
            lo, hi = r
            rng = {}
            if lo is not None:
                rng["min"] = lo
            if hi is not None:
                rng["max"] = hi
            if rng:
                s["range"] = rng
        if p["name"] in px:
            s["unit"] = "px"
        if p.get("percent") or p["name"] in percent.get(e["name"], []):
            s["percent"] = True
        if p["type"] == "int":
            s["step"] = 1
        elif p["type"] == "float":
            s["step"] = 0.01
        if p.get("values"):
            s["values"] = p["values"]
        slots.append(s)
    prim = {"name": e["name"], "description": e["description"], "slots": slots}
    # palette <name> mode <mode> contextual sub-syntax = value-grammar hook
    if any(s["name"] == "palette" for s in slots):
        prim["valueGrammar"] = "palette-mode"
    prims.append(prim)

keywords = []
for k in reg["keywords"]:
    kw = {"name": k["name"], "description": k["description"]}
    if k.get("usage"):
        kw["usage"] = k["usage"]
    if k["name"] == "fade":
        kw["synonymOf"] = "blend"
        kw["preferred"] = False
    if k["name"] == "blend":
        kw["preferred"] = True
    keywords.append(kw)

decl = {
    "bacchus": 1,
    "language": {"name": "gigglebitch", "version": "2",
                 "fileExtensions": [".glitch"], "comment": "#"},
    "vocabulary": {
        "prims": prims,
        "enums": {
            "blends": reg["blends"],
            "detectors": [{"name": d} if isinstance(d, str) else d
                          for d in reg["detectors"]],
        },
        "catalogs": [
            {"name": "palettes", "resolution": "store", "unknown": "warning",
             "entries": reg["palettes"], "open": True},
            {"name": "presets", "resolution": "store", "unknown": "error",
             "open": True},
        ],
    },
    "keywords": keywords,
    "contexts": {
        "document": {"statements": ["keyword-led", "paren", "bare-value",
                                    "reference", "definition"],
                     "prims": "all", "nesting": ["sub-body"]},
        "sub-body": {"statements": ["keyword-led", "paren", "bare-value",
                                    "reference", "definition"],
                     "prims": "all", "nesting": ["sub-body"]},
    },
    "statementShapes": [
        {"id": "keyword-led", "spelling": {"leading": "keyword:layer",
         "slotPairs": "space", "example": "layer scanline bands 12 fade screen 80%"},
         "contexts": ["document", "sub-body"], "trailing": ["trailing-clause"],
         "docs": {"description": "keyword-led layer: layer <effect> <param> <value> ...",
                  "example": "layer scanline bands 12 fade screen 80%"}},
        {"id": "paren", "spelling": {"leading": "prim", "slotPairs": "paren",
         "example": "blur(radius: 8) normal 50%"},
         "contexts": ["document", "sub-body"], "trailing": ["trailing-clause"],
         "sameModelAs": "keyword-led",
         "docs": {"description": "paren form, layer keyword optional, may span lines",
                  "example": "blur(radius: 8) normal 50%"}},
        {"id": "bare-value", "spelling": {"leading": "prim", "slotPairs": "none",
         "example": "mirror vertical"},
         "contexts": ["document", "sub-body"], "trailing": ["trailing-clause"],
         "docs": {"description": "single-slot effect filled positionally",
                  "example": "mirror vertical"}},
        {"id": "reference", "spelling": {"leading": "keyword:use",
         "slotPairs": "none", "example": "use grain"},
         "contexts": ["document", "sub-body"], "trailing": ["trailing-clause"],
         "docs": {"description": "reference a named layer, alias, sub, or preset (use preset <name>); bare name also works",
                  "example": "use preset vhs_ghost"}},
        {"id": "definition", "spelling": {"leading": "keyword:sub",
         "slotPairs": "paren", "example": "sub celshade(edge: 0.3) { ... }"},
         "binds": "definition", "contexts": ["document", "sub-body"],
         "docs": {"description": "named definition: layer <effect> as <name>, alias <name> <effect> ... ?, sub <name>(args) { ... }",
                  "example": "alias softblur blur mode gaussian radius ?"}},
        {"id": "trailing-clause", "spelling": {"leading": "keyword:blend",
         "slotPairs": "space", "example": "blend overlay 60%"},
         "contexts": ["document", "sub-body"],
         "docs": {"description": "trailing blend/fade clause: blend|fade <blend> [<opacity>]; written synonym preserved",
                  "example": "fade screen 80%"}},
    ],
    "definitions": {"order": "define-before-use", "namespace": ["single"],
                    "shadowPrims": "warn", "maxDepth": 3, "maxExpanded": 20},
    "reuse": {"policy": "flat-copy",
              "args": ["placeholder", "declared-signature"],
              "externalResolver": True, "resolutionOrder": "user>server>global"},
    "validate": {"unit": "layers", "dryRun": "render"},
    "docs": {"syntax": reg["dsl_syntax"]},
}

out = Path(sys.argv[1]) if len(sys.argv) > 1 else Path("declarations/gigglebitch.json")
out.write_text(json.dumps(decl, indent=2, ensure_ascii=False) + "\n")
hooks = sum(1 for p in prims if "valueGrammar" in p)
print(f"wrote {out}: {len(prims)} prims, {sum(len(p['slots']) for p in prims)} slots, {hooks} value-grammar hooks")
