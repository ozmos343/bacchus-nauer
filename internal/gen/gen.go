// package gen turns one declaration into every derived artifact
// (spec §5): python/js driver tables, cheat sheet, llm prompt,
// vscode grammar/snippets, registry payload, copilot instructions.
// generated files are checked in by consumers with a drift check.
package gen

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

// Artifacts returns filename -> content for one declaration.
func Artifacts(d *decl.Declaration) (map[string]string, error) {
	out := map[string]string{}
	tables, err := tablesJSON(d)
	if err != nil {
		return nil, err
	}
	out["tables.py"] = pythonTables(d, tables)
	out["tables.mjs"] = jsTables(d, tables)
	out["cheat-sheet.md"] = CheatSheet(d)
	out["llm-prompt.txt"] = LLMPrompt(d)
	out["vscode-grammar.json"] = vscodeGrammar(d)
	out["vscode-snippets.json"] = vscodeSnippets(d)
	out["registry.json"] = registryPayload(d)
	out["copilot-instructions.md"] = copilot(d)
	out["declaration.hash"] = d.Hash + "\n"
	return out, nil
}

// tablesJSON is the projection both drivers consume: the declaration
// vocabulary in driver-neutral form.
func tablesJSON(d *decl.Declaration) ([]byte, error) {
	proj := map[string]any{
		"language":        d.Language,
		"prims":           d.Vocabulary.Prims,
		"enums":           d.Vocabulary.Enums,
		"catalogs":        d.Vocabulary.Catalogs,
		"keywords":        d.Keywords,
		"contexts":        d.Contexts,
		"statementShapes": d.StatementShapes,
		"definitions":     d.Definitions,
		"reuse":           d.Reuse,
		"validate":        d.Validate,
		"hash":            d.Hash,
	}
	return json.MarshalIndent(proj, "", "  ")
}

func pythonTables(d *decl.Declaration, tables []byte) string {
	var b strings.Builder
	b.WriteString("# " + d.Stamp() + "\n")
	b.WriteString("\"\"\"generated vocabulary tables for " + d.Language.Name +
		" — the declaration is the authored artifact; this file is derived.\"\"\"\n")
	b.WriteString("import json as _json\n\n")
	b.WriteString("DECLARATION_HASH = " + strconv(d.Hash) + "\n")
	b.WriteString("TABLES = _json.loads(r'''" + string(tables) + "''')\n\n")
	// derived convenience tables host parsers consume directly
	b.WriteString("PRIM_NAMES = [p[\"name\"] for p in TABLES[\"prims\"]]\n")
	b.WriteString("KEYWORDS = [k[\"name\"] for k in TABLES.get(\"keywords\") or []]\n")
	b.WriteString("ENUMS = {k: [e[\"name\"] for e in v] for k, v in (TABLES.get(\"enums\") or {}).items()}\n")
	b.WriteString("SLOT_SPECS = {p[\"name\"]: {s[\"name\"]: s for s in p.get(\"slots\") or []} for p in TABLES[\"prims\"]}\n")
	b.WriteString("PARAM_RANGES = {\n")
	for _, p := range d.Vocabulary.Prims {
		var parts []string
		for _, s := range p.Slots {
			if s.Range != nil {
				parts = append(parts, fmt.Sprintf("%s: (%s, %s)", strconv(s.Name),
					numOrNone(s.Range.Min), numOrNone(s.Range.Max)))
			}
		}
		if len(parts) > 0 {
			b.WriteString(fmt.Sprintf("    %s: {%s},\n", strconv(p.Name), strings.Join(parts, ", ")))
		}
	}
	b.WriteString("}\n")
	b.WriteString("PERCENT_PARAMS = {\n")
	for _, p := range d.Vocabulary.Prims {
		var parts []string
		for _, s := range p.Slots {
			if s.Percent && s.Range != nil {
				parts = append(parts, fmt.Sprintf("%s: (%s, %s)", strconv(s.Name),
					numOrNone(s.Range.Min), numOrNone(s.Range.Max)))
			}
		}
		if len(parts) > 0 {
			b.WriteString(fmt.Sprintf("    %s: {%s},\n", strconv(p.Name), strings.Join(parts, ", ")))
		}
	}
	b.WriteString("}\n")
	px := map[string]bool{}
	for _, p := range d.Vocabulary.Prims {
		for _, s := range p.Slots {
			if s.Unit == "px" {
				px[s.Name] = true
			}
		}
	}
	var pxNames []string
	for n := range px {
		pxNames = append(pxNames, strconv(n))
	}
	sort.Strings(pxNames)
	b.WriteString("PX_PARAMS = {" + strings.Join(pxNames, ", ") + "}\n")
	hooks, prims := d.HookCount()
	b.WriteString(fmt.Sprintf("HOOK_COUNT = %d  # value-grammar hooks of %d prims (spec §4.6 budget)\n", hooks, prims))
	return b.String()
}

func jsTables(d *decl.Declaration, tables []byte) string {
	var b strings.Builder
	b.WriteString("// " + d.Stamp() + "\n")
	b.WriteString("export const DECLARATION_HASH = " + strconv(d.Hash) + ";\n")
	b.WriteString("export const TABLES = " + string(tables) + ";\n")
	b.WriteString("export const PRIM_NAMES = TABLES.prims.map((p) => p.name);\n")
	b.WriteString("export const KEYWORDS = (TABLES.keywords || []).map((k) => k.name);\n")
	b.WriteString("export const ENUMS = Object.fromEntries(Object.entries(TABLES.enums || {}).map(([k, v]) => [k, v.map((e) => e.name)]));\n")
	hooks, prims := d.HookCount()
	b.WriteString(fmt.Sprintf("export const HOOK_COUNT = %d; // value-grammar hooks of %d prims\n", hooks, prims))
	return b.String()
}

func strconv(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func numOrNone(f *float64) string {
	if f == nil {
		return "None"
	}
	if *f == float64(int64(*f)) {
		return fmt.Sprintf("%d.0", int64(*f))
	}
	return fmt.Sprintf("%g", *f)
}

// CheatSheet renders the generated markdown cheat sheet (§5).
func CheatSheet(d *decl.Declaration) string {
	var b strings.Builder
	b.WriteString("<!-- " + d.Stamp() + " -->\n")
	b.WriteString("# " + d.Language.Name + " dsl cheat sheet\n\n")
	b.WriteString("generated from the " + d.Language.Name + " declaration (version " +
		d.Language.Version + ") by bacchus-nauer. do not hand-edit; change the definition and regenerate.\n\n")
	if d.Docs.Syntax != "" {
		b.WriteString("## syntax\n\n" + d.Docs.Syntax + "\n\n")
	}
	if len(d.StatementShapes) > 0 {
		b.WriteString("## statement shapes\n\n")
		for _, s := range d.StatementShapes {
			b.WriteString("- `" + s.ID + "`")
			if s.Docs.Description != "" {
				b.WriteString(" — " + s.Docs.Description)
			}
			if s.Docs.Example != "" {
				b.WriteString("\n  example: `" + s.Docs.Example + "`")
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if len(d.Keywords) > 0 {
		b.WriteString("## keywords\n\n")
		for _, k := range d.Keywords {
			b.WriteString("- `" + k.Name + "` — " + k.Description + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## prims\n\n")
	for _, p := range d.Vocabulary.Prims {
		b.WriteString("### " + p.Name + "\n\n" + p.Description + "\n\n")
		if p.ValueGrammar != "" {
			b.WriteString("value grammar hook: `" + p.ValueGrammar + "` (host-supplied parser for its value span)\n\n")
		}
		if len(p.Slots) > 0 {
			b.WriteString("| slot | type | default | range | unit | % | description |\n")
			b.WriteString("|---|---|---|---|---|---|---|\n")
			for _, s := range p.Slots {
				def := ""
				if len(s.Default) > 0 {
					def = string(s.Default)
				}
				percent := ""
				if s.Percent {
					percent = "yes"
				}
				b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s |\n",
					s.Name, s.Type, def, decl.RangeString(s.Range), s.Unit, percent,
					strings.ReplaceAll(s.Description, "|", "\\|")))
			}
			b.WriteString("\n")
		}
	}
	for _, kind := range sortedKeys(d.Vocabulary.Enums) {
		entries := d.Vocabulary.Enums[kind]
		b.WriteString("## " + kind + "\n\n")
		for _, e := range entries {
			b.WriteString("- `" + e.Name + "`")
			if e.Description != "" {
				b.WriteString(" — " + e.Description)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	for _, c := range d.Vocabulary.Catalogs {
		b.WriteString("## catalog: " + c.Name + "\n\n")
		b.WriteString(fmt.Sprintf("resolution: %s · unknown names: %s\n\n", c.Resolution, c.Unknown))
		if len(c.Entries) > 0 {
			b.WriteString(strings.Join(c.Entries, ", ") + "\n\n")
		}
	}
	hooks, prims := d.HookCount()
	b.WriteString(fmt.Sprintf("---\nvalue-grammar hooks: %d of %d prims.\n", hooks, prims))
	return b.String()
}

// LLMPrompt renders the generated prompt/help text (§5).
func LLMPrompt(d *decl.Declaration) string {
	var b strings.Builder
	b.WriteString("# " + d.Stamp() + "\n")
	b.WriteString("you write " + d.Language.Name + " dsl (version " + d.Language.Version + ").\n\n")
	if d.Docs.Syntax != "" {
		b.WriteString(d.Docs.Syntax + "\n\n")
	}
	b.WriteString("prims (name: slots with type/default/range):\n")
	for _, p := range d.Vocabulary.Prims {
		var slots []string
		for _, s := range p.Slots {
			part := s.Name + " " + s.Type
			if len(s.Default) > 0 {
				part += "=" + string(s.Default)
			}
			if r := decl.RangeString(s.Range); r != "" {
				part += " [" + r + "]"
			}
			if s.Percent {
				part += " %ok"
			}
			if vals := d.SlotValues(s); len(vals) > 0 {
				part += " one of " + strings.Join(vals, "|")
			}
			slots = append(slots, part)
		}
		b.WriteString("- " + p.Name + ": " + strings.Join(slots, ", ") + " — " + firstSentence(p.Description) + "\n")
	}
	for _, kind := range sortedKeys(d.Vocabulary.Enums) {
		entries := d.Vocabulary.Enums[kind]
		var names []string
		for _, e := range entries {
			names = append(names, e.Name)
		}
		b.WriteString(kind + ": " + strings.Join(names, ", ") + "\n")
	}
	if len(d.Keywords) > 0 {
		var names []string
		for _, k := range d.Keywords {
			names = append(names, k.Name)
		}
		b.WriteString("keywords: " + strings.Join(names, ", ") + "\n")
	}
	return b.String()
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

func vscodeGrammar(d *decl.Declaration) string {
	alt := func(names []string) string {
		var esc []string
		for _, n := range names {
			esc = append(esc, regexpEscape(n))
		}
		sort.Slice(esc, func(i, j int) bool { return len(esc[i]) > len(esc[j]) })
		return "\\b(" + strings.Join(esc, "|") + ")\\b"
	}
	var primNames, kwNames, slotNames, enumNames []string
	slotSeen := map[string]bool{}
	for _, p := range d.Vocabulary.Prims {
		primNames = append(primNames, p.Name)
		primNames = append(primNames, p.Aliases...)
		for _, s := range p.Slots {
			if !slotSeen[s.Name] {
				slotSeen[s.Name] = true
				slotNames = append(slotNames, s.Name)
			}
		}
	}
	for _, k := range d.Keywords {
		if len(k.Name) > 1 {
			kwNames = append(kwNames, k.Name)
		}
	}
	for _, kind := range sortedKeys(d.Vocabulary.Enums) {
		for _, e := range d.Vocabulary.Enums[kind] {
			enumNames = append(enumNames, e.Name)
		}
	}
	for _, c := range d.Vocabulary.Catalogs {
		enumNames = append(enumNames, c.Entries...)
	}
	grammar := map[string]any{
		"$schema":     "https://raw.githubusercontent.com/martinring/tmlanguage/master/tmlanguage.json",
		"name":        d.Language.Name,
		"scopeName":   "source." + d.Language.Name,
		"generatedBy": d.Stamp(),
		"patterns": []map[string]any{
			{"name": "comment.line.number-sign." + d.Language.Name, "match": "#.*$"},
			{"name": "string.quoted.double." + d.Language.Name, "match": "\"[^\"]*\""},
			{"name": "keyword.control." + d.Language.Name, "match": alt(kwNames)},
			{"name": "support.function.prim." + d.Language.Name, "match": alt(primNames)},
			{"name": "variable.parameter.slot." + d.Language.Name, "match": alt(slotNames)},
			{"name": "constant.language.enum." + d.Language.Name, "match": alt(enumNames)},
			{"name": "constant.numeric." + d.Language.Name,
				"match": "[+-]?\\b\\d+(\\.\\d+)?(%|px|deg|ms|s)?\\b|[+-]?\\b\\d+/\\d+\\b"},
			{"name": "variable.other.definition." + d.Language.Name, "match": "\\$[A-Za-z_][A-Za-z0-9_-]*"},
		},
	}
	b, _ := json.MarshalIndent(grammar, "", "  ")
	return string(b) + "\n"
}

func regexpEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `.`, `\.`, `+`, `\+`, `*`, `\*`,
		`?`, `\?`, `(`, `\(`, `)`, `\)`, `[`, `\[`, `]`, `\]`, `{`, `\{`,
		`}`, `\}`, `^`, `\^`, `$`, `\$`, `|`, `\|`)
	return r.Replace(s)
}

func vscodeSnippets(d *decl.Declaration) string {
	snips := map[string]any{}
	for _, s := range d.StatementShapes {
		if s.Docs.Example == "" {
			continue
		}
		snips[d.Language.Name+" "+s.ID] = map[string]any{
			"prefix":      s.ID,
			"body":        []string{s.Docs.Example},
			"description": s.Docs.Description,
		}
	}
	b, _ := json.MarshalIndent(snips, "", "  ")
	return string(b) + "\n"
}

func registryPayload(d *decl.Declaration) string {
	payload := map[string]any{
		"language": d.Language, "hash": d.Hash,
		"prims": d.Vocabulary.Prims, "enums": d.Vocabulary.Enums,
		"catalogs": d.Vocabulary.Catalogs, "keywords": d.Keywords,
		"contexts": d.Contexts, "statementShapes": d.StatementShapes,
	}
	hooks, prims := d.HookCount()
	payload["hookCount"] = hooks
	payload["primCount"] = prims
	b, _ := json.MarshalIndent(payload, "", "  ")
	return string(b) + "\n"
}

func copilot(d *decl.Declaration) string {
	return "<!-- " + d.Stamp() + " -->\n# " + d.Language.Name +
		" dsl — generated instructions\n\n" + LLMPrompt(d)
}

func sortedKeys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
