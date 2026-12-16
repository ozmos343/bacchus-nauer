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
	prompt, err := LLMPrompt(d)
	if err != nil {
		return nil, err
	}
	out["llm-prompt.txt"] = prompt
	out["llm-help.json"] = llmHelp(d)
	grammar, err := vscodeGrammar(d)
	if err != nil {
		return nil, err
	}
	out["vscode-grammar.json"] = grammar
	snippets, err := vscodeSnippets(d)
	if err != nil {
		return nil, err
	}
	out["vscode-snippets.json"] = snippets
	registry, err := registryPayload(d)
	if err != nil {
		return nil, err
	}
	out["registry.json"] = registry
	out["copilot-instructions.md"] = copilot(d, prompt)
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
	// clauses ride only when declared: a clause-less declaration
	// generates byte-identical tables except the version stamp
	// (spec §16.7, gigglebitch is the proof).
	if len(d.Clauses) > 0 {
		proj["clauses"] = d.Clauses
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
	if len(d.Clauses) > 0 {
		b.WriteString("CLAUSES = TABLES.get(\"clauses\") or []\n")
		b.WriteString("CLAUSE_SPECS = {c[\"id\"]: c for c in CLAUSES}\n")
	}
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
	if len(d.Clauses) > 0 {
		b.WriteString("export const CLAUSES = TABLES.clauses || [];\n")
	}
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
			if len(s.Clauses) > 0 {
				order := s.ClauseOrder
				if order == "" {
					order = "any"
				}
				b.WriteString("\n  clauses (" + order + " order): " +
					strings.Join(s.Clauses, ", "))
			}
			if s.Binding != nil {
				b.WriteString("\n  binds: " + bindingText(s.Binding))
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
	if len(d.Clauses) > 0 {
		b.WriteString("## clauses\n\n")
		for _, c := range d.Clauses {
			cc := c
			b.WriteString("- `" + c.ID + "` (" + cc.PositionOrDefault() + ", " +
				cc.CardinalityOrDefault() + ") — " + d.ClauseDoc(&cc) + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("## prims\n\n")
	for _, p := range d.Vocabulary.Prims {
		b.WriteString("### " + p.Name + "\n\n" + p.Description + "\n\n")
		if p.ValueGrammar != "" {
			b.WriteString("value grammar hook: `" + p.ValueGrammar + "` (host-supplied parser for its value span)\n\n")
		}
		if p.Value != nil {
			b.WriteString("value: " + d.RenderValueSpec(p.Value))
			if p.Value.Example != "" {
				b.WriteString(" — e.g. `" + p.Value.Example + "`")
			}
			b.WriteString("\n\n")
		}
		for _, ref := range p.Clauses {
			if c := d.ClauseByID(ref); c != nil {
				b.WriteString("clause `" + c.ID + "` (" + c.PositionOrDefault() +
					"): " + d.ClauseDoc(c) + "\n\n")
			}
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

func copilot(d *decl.Declaration, prompt string) string {
	return "<!-- " + d.Stamp() + " -->\n# " + d.Language.Name +
		" dsl — generated instructions\n\n" + prompt
}

func sortedKeys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// bindingText renders a shape binding as one docs line (§16.5).
func bindingText(b *decl.Binding) string {
	bits := []string{b.Kind}
	if b.NameForm != "" {
		bits = append(bits, b.NameForm+" name")
	}
	if b.NamePosition != "" {
		bits = append(bits, b.NamePosition)
	}
	if b.Scope != "" {
		bits = append(bits, "scope "+b.Scope)
	}
	if b.Order != "" {
		bits = append(bits, b.Order)
	}
	if len(b.ReferencedBy) > 0 {
		bits = append(bits, "referenced by "+strings.Join(b.ReferencedBy, ", "))
	}
	return strings.Join(bits, ", ")
}
