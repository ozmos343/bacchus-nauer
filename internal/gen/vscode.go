package gen

// vscode grammar + snippets derivation (spec §5, §4.10). the grammar
// is a repository grammar: ordered rules declared in the declaration's
// editor section, with every vocabulary alternation (prims, keywords,
// slots, enum kinds, catalogs) derived from the declaration so the
// grammar cannot lag the vocabulary the way the hand grammars did
// (kinesys background/voices/output). definition/reference capture
// patterns, operators and sigils are declared rules — surface facts
// vocabulary alone cannot express. snippets are declaration-carried
// tabstop bodies whose choice lists expand from the vocabulary.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

type editorCtx struct {
	d      *decl.Declaration
	suffix string
}

func (c *editorCtx) scope(s string) string {
	if s == "" || strings.HasSuffix(s, "."+c.suffix) {
		return s
	}
	return s + "." + c.suffix
}

func marshalJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return buf.String()
}

func vscodeGrammar(d *decl.Declaration) (string, error) {
	ed := d.Editor
	if ed == nil {
		ed = defaultEditor(d)
	}
	suffix := ed.ScopeSuffix
	if suffix == "" {
		suffix = d.Language.Name
	}
	ctx := &editorCtx{d: d, suffix: suffix}
	repository := map[string]any{}
	var patterns []any
	for _, r := range ed.Rules {
		rendered, err := ctx.rule(r)
		if err != nil {
			return "", err
		}
		repository[r.ID] = rendered
		if !r.RepositoryOnly {
			patterns = append(patterns, map[string]any{"include": "#" + r.ID})
		}
	}
	name := ed.GrammarName
	if name == "" {
		name = d.Language.Name
	}
	scopeName := ed.ScopeName
	if scopeName == "" {
		scopeName = "source." + d.Language.Name
	}
	grammar := map[string]any{
		"$schema":     "https://raw.githubusercontent.com/martinring/tmlanguage/master/tmlanguage.json",
		"name":        name,
		"scopeName":   scopeName,
		"generatedBy": d.Stamp(),
		"patterns":    patterns,
		"repository":  repository,
	}
	if len(ed.FileTypes) > 0 {
		grammar["fileTypes"] = ed.FileTypes
	}
	if ed.UUID != "" {
		grammar["uuid"] = ed.UUID
	}
	return marshalJSON(grammar), nil
}

// defaultEditor is the fallback for a declaration with no editor
// section: the flat vocabulary grammar, repository-shaped.
func defaultEditor(d *decl.Declaration) *decl.Editor {
	return &decl.Editor{Rules: []decl.EditorRule{
		{ID: "comment", Builtin: "comment", Scope: "comment.line.number-sign"},
		{ID: "string", Builtin: "string-double", Scope: "string.quoted.double"},
		{ID: "keyword", Vocabulary: "keywords", Scope: "keyword.control"},
		{ID: "prim", Vocabulary: "prims", Scope: "support.function.prim"},
		{ID: "slot", Vocabulary: "slots", Scope: "variable.parameter.slot"},
		{ID: "enum", Vocabulary: "enums", Scope: "constant.language.enum"},
		{ID: "number", Builtin: "number", Scope: "constant.numeric",
			Number: &decl.NumberOptions{Sign: true, Fraction: true}},
		{ID: "definition", Match: `\$[A-Za-z_][A-Za-z0-9_-]*`, Scope: "variable.other.definition"},
	}}
}

func (c *editorCtx) caseInsensitive(r decl.EditorRule) bool {
	if r.CaseInsensitive != nil {
		return *r.CaseInsensitive
	}
	if c.d.Editor != nil {
		return c.d.Editor.CaseInsensitive
	}
	return false
}

func (c *editorCtx) rule(r decl.EditorRule) (map[string]any, error) {
	out := map[string]any{}
	if r.Include != "" {
		out["include"] = "#" + r.Include
		return out, nil
	}
	ci := ""
	if c.caseInsensitive(r) {
		ci = "(?i)"
	}
	switch {
	case r.Builtin != "":
		match, begin, end, err := c.builtin(r)
		if err != nil {
			return nil, err
		}
		if begin != "" {
			out["begin"] = begin
			out["end"] = end
		} else {
			out["match"] = match
		}
	case r.Vocabulary != "" || len(r.Extra) > 0:
		names, err := c.vocabularyNames(r)
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("editor rule %q: vocabulary alternation is empty", r.ID)
		}
		if r.LineStart {
			out["match"] = `^(\s*)(` + alternation(names) + `)\b`
		} else {
			out["match"] = ci + `\b(` + alternation(names) + `)\b`
		}
	case r.Match != "":
		out["match"] = ci + r.Match
	case r.Begin != "":
		out["begin"] = ci + r.Begin
		out["end"] = r.End
	}
	if r.Scope != "" {
		out["name"] = c.scope(r.Scope)
	}
	if len(r.Captures) > 0 {
		captures := map[string]any{}
		for group, scope := range r.Captures {
			captures[group] = map[string]any{"name": c.scope(scope)}
		}
		out["captures"] = captures
	}
	if len(r.Patterns) > 0 {
		var nested []any
		for _, sub := range r.Patterns {
			rendered, err := c.rule(sub)
			if err != nil {
				return nil, err
			}
			nested = append(nested, rendered)
		}
		out["patterns"] = nested
	}
	return out, nil
}

func (c *editorCtx) builtin(r decl.EditorRule) (match, begin, end string, err error) {
	switch r.Builtin {
	case "comment":
		marker := c.d.Language.Comment
		if marker == "" {
			marker = "#"
		}
		return regexpEscape(marker) + ".*$", "", "", nil
	case "string-double":
		return "", `"`, `(?<!\\)"`, nil
	case "string-single":
		return "", `'`, `(?<!\\)'`, nil
	case "regex":
		return `/(?:\\.|[^/\\\n]|\[[^\]\n]*\])+/`, "", "", nil
	case "color":
		return `#[0-9a-fA-F]{6}(?![0-9a-fA-F])|#[0-9a-fA-F]{3}(?![0-9a-fA-F])`, "", "", nil
	case "number":
		return c.numberPattern(r.Number), "", "", nil
	}
	return "", "", "", fmt.Errorf("editor rule %q: unknown builtin %q", r.ID, r.Builtin)
}

// numberPattern derives the numeric token from declared slot units
// and percent acceptance plus the rule's shape options.
func (c *editorCtx) numberPattern(o *decl.NumberOptions) string {
	if o == nil {
		o = &decl.NumberOptions{}
	}
	units := map[string]bool{}
	percent := false
	for _, p := range c.d.Vocabulary.Prims {
		for _, s := range p.Slots {
			if s.Percent || s.Unit == "%" {
				percent = true
			}
			// word-like units only: "ratio" is a model unit, never
			// written after a number.
			if s.Unit != "" && s.Unit != "%" && len(s.Unit) <= 3 {
				units[s.Unit] = true
			}
		}
	}
	// clause/prim-value scalar units are written units too (hold's
	// s, stagger's %): derive them so extraUnits only covers what
	// no declaration entry states.
	var collectUnits func(s *decl.ValueSpec)
	collectUnits = func(s *decl.ValueSpec) {
		if s == nil {
			return
		}
		if s.Percent || s.Unit == "%" {
			percent = true
		}
		for _, u := range append([]string{s.Unit}, s.Units...) {
			if u == "%" {
				percent = true
			} else if u != "" && len(u) <= 3 {
				units[u] = true
			}
		}
		collectUnits(s.Scalar)
		for i := range s.Components {
			collectUnits(&s.Components[i])
		}
		for i := range s.Alternatives {
			collectUnits(&s.Alternatives[i])
		}
		for _, part := range s.Parts {
			collectUnits(part.Value)
		}
	}
	for _, c := range c.d.Clauses {
		collectUnits(c.Value)
	}
	for _, p := range c.d.Vocabulary.Prims {
		collectUnits(p.Value)
	}
	for _, u := range o.ExtraUnits {
		units[u] = true
	}
	var unitNames []string
	for u := range units {
		unitNames = append(unitNames, u)
	}
	sort.Slice(unitNames, func(i, j int) bool {
		if len(unitNames[i]) != len(unitNames[j]) {
			return len(unitNames[i]) > len(unitNames[j])
		}
		return unitNames[i] < unitNames[j]
	})
	if percent {
		unitNames = append(unitNames, "%")
	}
	sign := ""
	if o.Sign {
		sign = "[+-]?"
	}
	core := sign + `[0-9]+(?:\.[0-9]+)?`
	if o.Fraction {
		core += `(?:/[0-9]+)?`
	}
	if o.LeadingDot {
		core = `(?:` + core + `|` + sign + `\.[0-9]+)`
	}
	if o.Range {
		core += `(?:\.\.[0-9]+(?:\.[0-9]+)?)?`
	}
	if len(unitNames) > 0 {
		var esc []string
		for _, u := range unitNames {
			esc = append(esc, regexpEscape(u))
		}
		core += `(?:` + strings.Join(esc, "|") + `)?`
	}
	if o.Guard {
		return `(?<![A-Za-z0-9_\-])` + core + `(?![A-Za-z0-9_])`
	}
	return `\b` + core
}

func (c *editorCtx) vocabularyNames(r decl.EditorRule) ([]string, error) {
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, src := range strings.Split(r.Vocabulary, "+") {
		switch {
		case src == "":
		case src == "prims":
			for _, p := range c.d.Vocabulary.Prims {
				add(p.Name)
				for _, a := range p.Aliases {
					add(a)
				}
			}
		case src == "keywords":
			for _, k := range c.d.Keywords {
				// word keywords only: sigil keywords (?, $, !) are
				// literal rules, not alternation words.
				if isWordName(k.Name) {
					add(k.Name)
				}
			}
		case src == "slots":
			for _, p := range c.d.Vocabulary.Prims {
				for _, s := range p.Slots {
					add(s.Name)
				}
			}
		case src == "slotValues":
			for _, p := range c.d.Vocabulary.Prims {
				for _, s := range p.Slots {
					for _, v := range s.Values {
						add(v)
					}
				}
			}
		case src == "booleans":
			add("true")
			add("false")
		case src == "clauses":
			// clause lead words, derived so a new clause highlights
			// the day it is declared (§16.2). bare enum values ride
			// their enums:<kind> rule, not this one.
			for _, c := range c.d.Clauses {
				for _, lead := range c.Lead {
					if isWordName(lead) {
						add(lead)
					}
				}
			}
		case src == "enums":
			for _, kind := range sortedKeys(c.d.Vocabulary.Enums) {
				for _, e := range c.d.Vocabulary.Enums[kind] {
					add(e.Name)
				}
			}
		case strings.HasPrefix(src, "enums:"):
			kind := strings.TrimPrefix(src, "enums:")
			entries, ok := c.d.Vocabulary.Enums[kind]
			if !ok {
				return nil, fmt.Errorf("editor rule %q: no enums kind %q", r.ID, kind)
			}
			for _, e := range entries {
				add(e.Name)
			}
		case strings.HasPrefix(src, "catalog:"):
			name := strings.TrimPrefix(src, "catalog:")
			found := false
			for _, cat := range c.d.Vocabulary.Catalogs {
				if cat.Name == name {
					found = true
					for _, e := range cat.Entries {
						add(e)
					}
				}
			}
			if !found {
				return nil, fmt.Errorf("editor rule %q: no catalog %q", r.ID, name)
			}
		default:
			return nil, fmt.Errorf("editor rule %q: unknown vocabulary source %q", r.ID, src)
		}
	}
	for _, n := range r.Extra {
		add(n)
	}
	exclude := map[string]bool{}
	for _, n := range r.Exclude {
		exclude[n] = true
	}
	var out []string
	for _, n := range names {
		if exclude[n] {
			continue
		}
		switch r.Form {
		case "hyphen":
			n = strings.ReplaceAll(n, " ", "-")
		case "underscore-variants":
			out = append(out, n)
			if strings.Contains(n, "-") {
				out = append(out, strings.ReplaceAll(n, "-", "_"))
			}
			continue
		}
		out = append(out, n)
	}
	// dedupe after form transforms, keep first occurrence
	seen = map[string]bool{}
	names = names[:0]
	for _, n := range out {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return names, nil
}

func isWordName(s string) bool {
	if s == "" {
		return false
	}
	for i, ch := range s {
		switch {
		case ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_':
		case i > 0 && (ch >= '0' && ch <= '9' || ch == '-'):
		default:
			return false
		}
	}
	return true
}

// alternation renders names longest-first (scan never eats scanline),
// ties alphabetical so generation is deterministic.
func alternation(names []string) string {
	esc := make([]string, len(names))
	for i, n := range names {
		esc[i] = regexpEscape(n)
	}
	sort.Slice(esc, func(i, j int) bool {
		if len(esc[i]) != len(esc[j]) {
			return len(esc[i]) > len(esc[j])
		}
		return esc[i] < esc[j]
	})
	return strings.Join(esc, "|")
}

func regexpEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `.`, `\.`, `+`, `\+`, `*`, `\*`,
		`?`, `\?`, `(`, `\(`, `)`, `\)`, `[`, `\[`, `]`, `\]`, `{`, `\{`,
		`}`, `\}`, `^`, `\^`, `$`, `\$`, `|`, `\|`)
	return r.Replace(s)
}

// vscodeSnippets renders declaration-carried tabstop snippets with
// vocabulary choice-list expansions. without an editor section it
// falls back to one snippet per statement-shape example.
func vscodeSnippets(d *decl.Declaration) (string, error) {
	snips := map[string]any{}
	if d.Editor != nil && len(d.Editor.Snippets) > 0 {
		for _, sn := range d.Editor.Snippets {
			body := make([]string, len(sn.Body))
			for i, line := range sn.Body {
				expanded, err := expandSnippet(d, line)
				if err != nil {
					return "", fmt.Errorf("editor snippet %q: %w", sn.Name, err)
				}
				body[i] = expanded
			}
			snips[sn.Name] = map[string]any{
				"prefix":      sn.Prefix,
				"body":        body,
				"description": sn.Description,
			}
		}
		return marshalJSON(snips), nil
	}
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
	return marshalJSON(snips), nil
}

// expandSnippet replaces {{prims}}, {{enums:kind}} and
// {{catalog:name[:hyphen]}} with comma-joined vocabulary, in
// declaration order (choice lists read in authored order).
func expandSnippet(d *decl.Declaration, line string) (string, error) {
	for {
		start := strings.Index(line, "{{")
		if start < 0 {
			return line, nil
		}
		end := strings.Index(line[start:], "}}")
		if end < 0 {
			return "", fmt.Errorf("unterminated {{{{ expansion in %q", line)
		}
		token := line[start+2 : start+end]
		var names []string
		switch {
		case token == "prims":
			for _, p := range d.Vocabulary.Prims {
				names = append(names, p.Name)
			}
		case token == "clauses":
			for _, c := range d.Clauses {
				names = append(names, c.ID)
			}
		case strings.HasPrefix(token, "enums:"):
			kind := strings.TrimPrefix(token, "enums:")
			entries, ok := d.Vocabulary.Enums[kind]
			if !ok {
				return "", fmt.Errorf("no enums kind %q", kind)
			}
			for _, e := range entries {
				names = append(names, e.Name)
			}
		case strings.HasPrefix(token, "catalog:"):
			rest := strings.TrimPrefix(token, "catalog:")
			hyphen := strings.HasSuffix(rest, ":hyphen")
			name := strings.TrimSuffix(rest, ":hyphen")
			found := false
			for _, cat := range d.Vocabulary.Catalogs {
				if cat.Name == name {
					found = true
					for _, e := range cat.Entries {
						if hyphen {
							e = strings.ReplaceAll(e, " ", "-")
						}
						names = append(names, e)
					}
				}
			}
			if !found {
				return "", fmt.Errorf("no catalog %q", name)
			}
		default:
			return "", fmt.Errorf("unknown expansion {{%s}}", token)
		}
		line = line[:start] + strings.Join(names, ",") + line[start+end+2:]
	}
}
