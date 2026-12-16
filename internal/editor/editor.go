// package editor is the reference implementation of bacchus-nauer
// editor services (spec §6): tolerant scan, valid continuations,
// docs-at-caret, written-form nudging, definition graph, diagnostics.
// pure functions over (declaration, text, caret). the python and js
// driver runtimes implement the same algorithms against generated
// tables; conformance fixtures (§8) keep all three honest.
package editor

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

type Token struct {
	Text  string `json:"text"`
	Line  int    `json:"line"`
	Col   int    `json:"col"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type Diagnostic struct {
	Severity   string   `json:"severity"`
	Code       string   `json:"code"`
	Message    string   `json:"message"`
	Line       int      `json:"line"`
	Col        int      `json:"col"`
	Suggestion string   `json:"suggestion,omitempty"`
	ValidSet   []string `json:"validSet,omitempty"`
}

type Continuation struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	InsertText string `json:"insertText"`
	SelectSpan [2]int `json:"selectSpan,omitempty"`
	Docs       string `json:"docs,omitempty"`
	Advanced   bool   `json:"advanced,omitempty"`
	Reopen     bool   `json:"reopen,omitempty"`
	MatchText  string `json:"matchText,omitempty"`
}

type Definition struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

type Reference struct {
	Name string `json:"name"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

var (
	hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	numberRe   = regexp.MustCompile(`^([+-]?(?:\d+\.?\d*|\.\d+))(%|px|deg|ms|s)?$`)
	fractionRe = regexp.MustCompile(`^([+-]?\d+)/(\d+)$`)
	rangeRe    = regexp.MustCompile(`^(.+?)\.\.(.+)$`)
	identRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// Scan tokenizes tolerantly, never throws (spec §6.1). comments per
// declaration; #rrggbb stays a color token. delimiters () , : ! split.
func Scan(d *decl.Declaration, text string) []Token {
	var toks []Token
	offset := 0
	for li, line := range strings.Split(text, "\n") {
		i := 0
		for i < len(line) {
			c := line[i]
			if c == ' ' || c == '\t' || c == '\r' {
				i++
				continue
			}
			if d.Language.Comment == "#" && c == '#' {
				rest := line[i:]
				word := strings.Fields(rest)
				if len(word) == 0 || !hexColorRe.MatchString(word[0]) {
					break // comment to end of line
				}
			}
			start := i
			if strings.ContainsRune("(),:!{}", rune(c)) {
				i++
			} else if c == '"' || c == '\'' {
				i++
				for i < len(line) && line[i] != c {
					i++
				}
				if i < len(line) {
					i++
				}
			} else {
				for i < len(line) && !strings.ContainsRune(" \t\r(),:!{}", rune(line[i])) {
					i++
				}
			}
			toks = append(toks, Token{
				Text: line[start:i], Line: li + 1, Col: start + 1,
				Start: offset + start, End: offset + i,
			})
		}
		offset += len(line) + 1
	}
	return toks
}

func lineTokens(toks []Token, line int) []Token {
	var out []Token
	for _, t := range toks {
		if t.Line == line {
			out = append(out, t)
		}
	}
	return out
}

func caretLine(text string, caret int) int {
	if caret > len(text) {
		caret = len(text)
	}
	return strings.Count(text[:caret], "\n") + 1
}

func unquote(s string) string {
	return strings.Trim(s, `"'`)
}

// Definitions extracts the definition graph's definition side (§6.5).
func Definitions(d *decl.Declaration, text string) []Definition {
	toks := Scan(d, text)
	lines := map[int][]Token{}
	for _, t := range toks {
		lines[t.Line] = append(lines[t.Line], t)
	}
	var lineNums []int
	for n := range lines {
		lineNums = append(lineNums, n)
	}
	sort.Ints(lineNums)
	var defs []Definition
	for _, ln := range lineNums {
		lt := lines[ln]
		// name-first layer: layer <name> as <effect> / <name> as <effect>
		if len(lt) >= 4 && lt[0].Text == "layer" && lt[2].Text == "as" &&
			identRe.MatchString(lt[1].Text) && d.PrimByName(lt[1].Text) == nil &&
			d.PrimByName(lt[3].Text) != nil {
			defs = append(defs, Definition{lt[1].Text, "as", lt[1].Line, lt[1].Col})
			continue
		}
		if len(lt) >= 3 && lt[1].Text == "as" && identRe.MatchString(lt[0].Text) &&
			d.PrimByName(lt[2].Text) != nil {
			defs = append(defs, Definition{lt[0].Text, "as", lt[0].Line, lt[0].Col})
			continue
		}
		for i := 0; i+1 < len(lt); i++ {
			t, n := lt[i], lt[i+1]
			switch t.Text {
			case "as", "alias", "sub", "group":
				if identRe.MatchString(unquote(n.Text)) {
					defs = append(defs, Definition{unquote(n.Text), t.Text, n.Line, n.Col})
				}
			case "prim", "strategy", "playbook":
				if strings.HasPrefix(n.Text, `"`) || strings.HasPrefix(n.Text, "'") {
					defs = append(defs, Definition{unquote(n.Text), t.Text, n.Line, n.Col})
				}
			}
		}
	}
	return defs
}

// References extracts use/bare-name references (§6.5).
func References(d *decl.Declaration, text string) []Reference {
	toks := Scan(d, text)
	defNames := map[string]bool{}
	for _, df := range Definitions(d, text) {
		defNames[df.Name] = true
	}
	var refs []Reference
	for i, t := range toks {
		if t.Text == "use" && i+1 < len(toks) {
			n := toks[i+1]
			if n.Text == "preset" && i+2 < len(toks) {
				n = toks[i+2]
			}
			refs = append(refs, Reference{unquote(n.Text), n.Line, n.Col})
			continue
		}
		// bare-name reference: sole token on its line naming a definition
		if defNames[t.Text] && len(lineTokens(toks, t.Line)) == 1 {
			refs = append(refs, Reference{t.Text, t.Line, t.Col})
		}
	}
	return refs
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	prev := make([]int, lb+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur := []int{i}
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur = append(cur, min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost))
		}
		prev = cur
	}
	return prev[lb]
}

// Suggest returns the did-you-mean candidate or "" (§6.6).
func Suggest(name string, candidates []string) string {
	best, bestDist := "", 1<<30
	for _, c := range candidates {
		dist := levenshtein(strings.ToLower(name), strings.ToLower(c))
		if dist < bestDist {
			best, bestDist = c, dist
		}
	}
	threshold := max(1, len(name)/3)
	if bestDist <= threshold {
		return best
	}
	return ""
}

func primNames(d *decl.Declaration) []string {
	var out []string
	for _, p := range d.Vocabulary.Prims {
		out = append(out, p.Name)
	}
	return out
}

func slotDoc(d *decl.Declaration, p *decl.Prim, s decl.Slot) string {
	var bits []string
	if r := decl.RangeString(s.Range); r != "" {
		bits = append(bits, "range "+r)
	}
	if s.Unit != "" {
		bits = append(bits, "unit "+s.Unit)
	}
	if s.Percent {
		bits = append(bits, "accepts %")
	}
	if len(s.Default) > 0 && string(s.Default) != "null" {
		bits = append(bits, "default "+strings.Trim(string(s.Default), `"`))
	}
	desc := s.Description
	if len(bits) > 0 {
		if desc != "" {
			desc += " — "
		}
		desc += strings.Join(bits, ", ")
	}
	return desc
}

// Continuations returns valid continuations at caret (§6.2).
// Continuations returns valid continuations at caret (§6.2):
// composite inserts carry the example value pre-selected.
func Continuations(d *decl.Declaration, text string, caret int) []Continuation {
	toks := Scan(d, text)
	line := caretLine(text, caret)
	var before []Token
	for _, t := range lineTokens(toks, line) {
		if t.End <= caret {
			before = append(before, t)
		}
	}
	var out []Continuation
	addPrims := func() {
		for _, p := range d.Vocabulary.Prims {
			if p.Value != nil {
				// clause-shaped prim: composite insert is the
				// declared value example, never a slot name (§16)
				ex := primValueExample(&p)
				insert := p.Name + ": " + ex
				c := Continuation{Kind: "prim", Name: p.Name,
					InsertText: insert, Docs: p.Description}
				if ex != "" {
					c.SelectSpan = [2]int{len(p.Name) + 2, len(insert)}
				}
				out = append(out, c)
				continue
			}
			var first *decl.Slot
			for i := range p.Slots {
				if len(p.Slots[i].Default) > 0 && string(p.Slots[i].Default) != "null" {
					first = &p.Slots[i]
					break
				}
			}
			if first == nil && len(p.Slots) > 0 {
				first = &p.Slots[0]
			}
			if first != nil {
				ex := ExampleValue(*first)
				insert := p.Name + " " + first.Name + " " + ex
				c := Continuation{Kind: "prim", Name: p.Name,
					InsertText: insert, Docs: p.Description}
				if ex != "" {
					c.SelectSpan = [2]int{len(p.Name) + 1 + len(first.Name) + 1, len(insert)}
				}
				out = append(out, c)
			} else {
				out = append(out, Continuation{Kind: "prim", Name: p.Name,
					InsertText: p.Name + " ", Docs: p.Description})
			}
		}
	}
	addKeywords := func() {
		for _, k := range d.Keywords {
			docs := k.Description
			if k.Usage != "" {
				docs += " — e.g. " + k.Usage
			}
			out = append(out, Continuation{Kind: "keyword", Name: k.Name,
				InsertText: k.Name + " ", Docs: docs,
				Reopen: k.Name == "layer" || k.Name == "use" ||
					k.Name == "blend" || k.Name == "fade"})
		}
	}
	defDocs := func(df Definition) string {
		switch df.Kind {
		case "sub":
			return "a named subroutine — reference it by its bare name."
		case "alias":
			return "a parametrized effect — reference it by its bare name."
		case "as":
			return "a layer — copy it with `use " + df.Name +
				"` or reference it by its bare name."
		}
		return df.Kind + " defined line " + strconv.Itoa(df.Line)
	}
	addDefs := func() {
		for _, df := range Definitions(d, text) {
			kind := df.Kind
			if kind == "as" {
				kind = "name"
			}
			out = append(out, Continuation{Kind: kind, Name: df.Name,
				InsertText: df.Name + " ", Docs: defDocs(df)})
		}
	}
	if len(before) == 0 {
		addKeywords()
		addPrims()
		addDefs()
		return out
	}
	last := before[len(before)-1].Text
	blends := d.Vocabulary.Enums["blends"]
	if (last == "blend" || last == "fade") && len(blends) > 0 {
		for _, e := range blends {
			out = append(out, Continuation{Kind: "blend", Name: e.Name,
				InsertText: e.Name + " ", Docs: e.Description})
		}
		return out
	}
	if len(before) >= 2 &&
		(before[len(before)-2].Text == "blend" || before[len(before)-2].Text == "fade") {
		for _, e := range blends {
			if e.Name == last {
				return []Continuation{{Kind: "value", Name: "80%",
					InsertText: "80% ",
					Docs:       "blend opacity — a percent (80%), a fraction (1/2), or a plain number (0.8)."}}
			}
		}
	}
	if last == "layer" {
		addPrims()
		return out
	}
	if last == "use" {
		if hasCatalog(d, "presets") {
			out = append(out, Continuation{Kind: "keyword", Name: "preset",
				InsertText: "preset ", Docs: "inline another preset's layers",
				Reopen: true})
		}
		for _, df := range Definitions(d, text) {
			if df.Kind == "as" {
				out = append(out, Continuation{Kind: "name", Name: df.Name,
					InsertText: df.Name + " ",
					Docs:       "re-use the layer named “" + df.Name + "” — a flat copy"})
			}
		}
		return out
	}
	if last == "as" || last == "preset" {
		return out
	}
	var prim *decl.Prim
	primIdx := -1
	for i, t := range before {
		if p := d.PrimByName(t.Text); p != nil {
			prim, primIdx = p, i
			break
		}
	}
	if prim != nil {
		if len(d.Clauses) > 0 && prim.Value != nil {
			return clauseContinuations(d, before, prim)
		}
		slotItemsFor := func(s decl.Slot) []Continuation {
			if vals := d.SlotValues(s); len(vals) > 0 {
				kind := "enum"
				if s.Name == "palette" || s.Name == "detector" {
					kind = s.Name
				}
				var items []Continuation
				for _, v := range vals {
					items = append(items, Continuation{Kind: kind, Name: v,
						InsertText: v + " "})
				}
				return items
			}
			if s.Type == "bool" {
				return []Continuation{
					{Kind: "bool", Name: "true", InsertText: "true "},
					{Kind: "bool", Name: "false", InsertText: "false "}}
			}
			if ex := ExampleValue(s); ex != "" {
				return []Continuation{{Kind: "value", Name: "e.g. " + ex,
					MatchText: ex, InsertText: ex + " ",
					Docs: NumericHint(d, s)}}
			}
			return []Continuation{{Kind: "literal", Name: s.Type,
				Docs: slotDoc(d, prim, s)}}
		}
		for _, s := range prim.Slots {
			if s.Name == last {
				return slotItemsFor(s)
			}
		}
		present0 := map[string]bool{}
		for _, t := range before {
			present0[t.Text] = true
		}
		for _, s := range prim.Slots {
			if strings.HasSuffix(s.Name, "_"+last) &&
				present0[strings.TrimSuffix(s.Name, "_"+last)] {
				return slotItemsFor(s)
			}
		}
		present := map[string]bool{}
		for _, t := range before[primIdx+1:] {
			present[t.Text] = true
		}
		for _, s := range prim.Slots {
			if present[s.Name] {
				continue
			}
			ex := ExampleValue(s)
			insert := s.Name + " " + ex
			c := Continuation{Kind: "slot", Name: s.Name,
				InsertText: insert, Docs: s.Description, Advanced: s.Advanced}
			if ex != "" {
				c.SelectSpan = [2]int{len(s.Name) + 1, len(insert)}
			}
			out = append(out, c)
		}
		for _, kw := range []string{"blend", "fade", "as"} {
			if d.KeywordByName(kw) != nil {
				docs := "fade means the same thing as blend"
				if kw == "as" {
					docs = "name this layer so a later use line can copy it"
				} else if kw == "blend" {
					docs = "the blend — blend <blend> [<opacity>]"
				}
				out = append(out, Continuation{Kind: "keyword", Name: kw,
					InsertText: kw + " ", Docs: docs, Reopen: kw != "as"})
			}
		}
		return out
	}
	addKeywords()
	addPrims()
	addDefs()
	return out
}

func hasCatalog(d *decl.Declaration, name string) bool {
	for _, c := range d.Vocabulary.Catalogs {
		if c.Name == name {
			return true
		}
	}
	return false
}

// DocsAtCaret returns documentation for the token under caret (§6.3).
// DocsAtCaret returns documentation for the token under caret (§6.3),
// structured: label, docs, and an arg/enum list where one applies.
func DocsAtCaret(d *decl.Declaration, text string, caret int) map[string]any {
	toks := Scan(d, text)
	var tok *Token
	for i := range toks {
		if caret > toks[i].Start && caret < toks[i].End {
			tok = &toks[i]
			break
		}
	}
	if tok == nil {
		for i := range toks {
			if toks[i].Start == caret {
				tok = &toks[i]
				break
			}
		}
	}
	if tok == nil {
		for i := range toks {
			if caret >= toks[i].Start && caret <= toks[i].End {
				tok = &toks[i]
				break
			}
		}
	}
	if tok == nil {
		return map[string]any{"found": false}
	}
	name := unquote(tok.Text)
	blends := d.Vocabulary.Enums["blends"]
	if p := d.PrimByName(name); p != nil {
		return map[string]any{"found": true, "kind": "prim", "name": p.Name,
			"label": p.Name, "docs": p.Description,
			"listKind": "args", "list": PrimArgs(d, p.Name)}
	}
	if (name == "blend" || name == "fade") && len(blends) > 0 {
		docs := ""
		if k := d.KeywordByName(name); k != nil {
			docs = k.Description
		}
		return map[string]any{"found": true, "kind": "keyword", "name": name,
			"label": "blend", "docs": docs,
			"listKind": "blends", "list": EnumList(d, "blends", "")}
	}
	for _, e := range blends {
		if e.Name == name {
			return map[string]any{"found": true, "kind": "blend", "name": name,
				"label": "blend " + name, "docs": e.Description,
				"listKind": "blends", "list": EnumList(d, "blends", name)}
		}
	}
	if len(d.Clauses) > 0 {
		if out, ok := clauseDocsAtCaret(d, lineTokens(toks, tok.Line), tok); ok {
			return out
		}
	}
	kwName := name
	if tok.Text == "(" || tok.Text == ")" || tok.Text == ":" {
		kwName = "parens"
	} else if strings.HasPrefix(tok.Text, "$") && len(tok.Text) > 1 {
		kwName = "$"
	}
	if k := d.KeywordByName(kwName); k != nil {
		docs := k.Description
		if k.Usage != "" {
			docs += " — e.g. " + k.Usage
		}
		label := k.Name
		if kwName == "$" {
			label = tok.Text
		}
		return map[string]any{"found": true, "kind": "keyword", "name": k.Name,
			"label": label, "docs": docs}
	}
	for kind, entries := range d.Vocabulary.Enums {
		for _, e := range entries {
			if e.Name == name {
				return map[string]any{"found": true, "kind": "enum-value",
					"name": e.Name, "label": e.Name,
					"docs": strings.TrimSpace(kind + ": " + e.Description)}
			}
		}
	}
	line := lineTokens(toks, tok.Line)
	var linePrim *decl.Prim
	for _, t := range line {
		if p := d.PrimByName(t.Text); p != nil {
			linePrim = p
			break
		}
	}
	if linePrim != nil {
		for _, s := range linePrim.Slots {
			if s.Name == name {
				return map[string]any{"found": true, "kind": "slot",
					"name": s.Name, "label": linePrim.Name + " " + s.Name,
					"docs": slotDoc(d, linePrim, s)}
			}
		}
		idx := -1
		for i, t := range line {
			if t.Start == tok.Start {
				idx = i
			}
		}
		if idx > 0 {
			prev := line[idx-1].Text
			for _, s := range linePrim.Slots {
				if s.Name == prev || s.Name == prev+"_mode" {
					label := linePrim.Name + " " + s.Name
					if prev == "mode" {
						label = "mode " + name
					}
					return map[string]any{"found": true, "kind": "value",
						"name": s.Name, "label": label,
						"docs": slotDoc(d, linePrim, s)}
				}
			}
		}
	}
	for i := range d.Vocabulary.Prims {
		p := &d.Vocabulary.Prims[i]
		for _, s := range p.Slots {
			if s.Name == name {
				return map[string]any{"found": true, "kind": "slot",
					"name": s.Name, "label": p.Name + " " + s.Name,
					"docs": slotDoc(d, p, s)}
			}
		}
	}
	for _, df := range Definitions(d, text) {
		if df.Name == name {
			return map[string]any{"found": true, "kind": "definition",
				"name": df.Name, "label": df.Name,
				"docs": fmt.Sprintf("%s defined at line %d", df.Kind, df.Line)}
		}
	}
	return map[string]any{"found": false, "name": name}
}

// Diagnostics returns collect-all diagnostics (§6.6).
func Diagnostics(d *decl.Declaration, text string) []Diagnostic {
	toks := Scan(d, text)
	defs := Definitions(d, text)
	defNames := map[string]bool{}
	var diags []Diagnostic
	for _, df := range defs {
		if defNames[df.Name] && d.Definitions.ShadowPrims != "" {
			// duplicate definition only when same kind family; keep simple:
			diags = append(diags, Diagnostic{"error", "duplicate-definition",
				fmt.Sprintf("name %q is already defined", df.Name), df.Line, df.Col, "", nil})
		}
		defNames[df.Name] = true
		if d.PrimByName(df.Name) != nil && d.Definitions.ShadowPrims == "warn" {
			diags = append(diags, Diagnostic{"warning", "shadows-prim",
				fmt.Sprintf("definition %q shadows the %s prim; the file definition wins", df.Name, df.Name),
				df.Line, df.Col, "", nil})
		}
	}
	lines := map[int][]Token{}
	for _, t := range toks {
		lines[t.Line] = append(lines[t.Line], t)
	}
	var lineNums []int
	for n := range lines {
		lineNums = append(lineNums, n)
	}
	sort.Ints(lineNums)
	for _, ln := range lineNums {
		lt := lines[ln]
		if len(lt) == 0 {
			continue
		}
		// keyword-led prim check: layer <name> ...
		primTokIdx := -1
		if lt[0].Text == "layer" && len(lt) > 1 {
			primTokIdx = 1
		} else if identRe.MatchString(lt[0].Text) && d.KeywordByName(lt[0].Text) == nil &&
			d.PrimByName(lt[0].Text) == nil && !defNames[lt[0].Text] && len(lt) > 1 &&
			lt[1].Text != "=" && lt[1].Text != "{" {
			// possible prim-led line with unknown prim (only when second
			// token looks like a slot/clause, to avoid flagging prose)
			primTokIdx = 0
		}
		var prim *decl.Prim
		if primTokIdx >= 0 {
			name := lt[primTokIdx].Text
			prim = d.PrimByName(name)
			if prim == nil && !defNames[name] {
				diags = append(diags, Diagnostic{"error", "unknown-prim",
					fmt.Sprintf("unknown prim %q", name), lt[primTokIdx].Line, lt[primTokIdx].Col,
					Suggest(name, primNames(d)), nil})
				continue
			}
		}
		if prim == nil {
			for _, t := range lt {
				if p := d.PrimByName(t.Text); p != nil {
					prim = p
					break
				}
			}
		}
		if prim != nil && len(d.Clauses) > 0 && prim.Value != nil {
			// clause-shaped surface: slots are internal model
			// fields, not dsl tokens, so slot-name diagnostics
			// do not apply; clause diagnostics do (§16)
			diags = append(diags, clauseDiagnostics(d, lt)...)
		} else if prim != nil {
			slotByName := map[string]decl.Slot{}
			for _, s := range prim.Slots {
				slotByName[s.Name] = s
			}
			for i, t := range lt {
				s, ok := slotByName[t.Text]
				if !ok || i+1 >= len(lt) {
					continue
				}
				val := lt[i+1]
				if vals := d.SlotValues(s); len(vals) > 0 {
					found := false
					for _, v := range vals {
						if v == val.Text {
							found = true
						}
					}
					if !found && identRe.MatchString(val.Text) {
						diags = append(diags, Diagnostic{"error", "unknown-enum-value",
							fmt.Sprintf("%s %s: %q is not one of %s", prim.Name, s.Name, val.Text, strings.Join(vals, ", ")),
							val.Line, val.Col, Suggest(val.Text, vals), vals})
					}
				}
				if s.Range != nil {
					if v, ok := numericValue(val.Text, s); ok {
						if (s.Range.Min != nil && v < *s.Range.Min) || (s.Range.Max != nil && v > *s.Range.Max) {
							diags = append(diags, Diagnostic{"error", "out-of-range",
								fmt.Sprintf("%s %s: %s is outside range %s", prim.Name, s.Name, val.Text, decl.RangeString(s.Range)),
								val.Line, val.Col, "", nil})
						}
					}
				}
			}
		}
		// reference checks incl. namespace outcomes
		for i, t := range lt {
			if t.Text != "use" || i+1 >= len(lt) {
				continue
			}
			n := lt[i+1]
			if n.Text == "preset" {
				continue
			}
			name := unquote(n.Text)
			if strings.HasPrefix(name, "@") {
				parts := strings.SplitN(name[1:], "/", 2)
				if len(parts) == 2 {
					if parts[0] == "system" {
						if cat := catalog(d, "strategies"); cat != nil && len(cat.Entries) > 0 {
							found := false
							for _, e := range cat.Entries {
								if e == parts[1] {
									found = true
								}
							}
							if !found {
								diags = append(diags, Diagnostic{"error", "unknown-system-strategy",
									fmt.Sprintf("unknown system strategy %q; system library: %s", parts[1], strings.Join(cat.Entries, ", ")),
									n.Line, n.Col, Suggest(parts[1], cat.Entries), cat.Entries})
							}
						}
					} else {
						diags = append(diags, Diagnostic{"warning", "deferred-namespace",
							fmt.Sprintf("%q resolves through the @%s registry at render; not checked here", name, parts[0]),
							n.Line, n.Col, "", nil})
					}
					continue
				}
			}
			if !defNames[name] && d.PrimByName(name) == nil && d.Reuse.Policy == "flat-copy" {
				diags = append(diags, Diagnostic{"error", "unknown-reference",
					fmt.Sprintf("use of undefined name %q", name), n.Line, n.Col,
					Suggest(name, keys(defNames)), nil})
			}
		}
	}
	sort.Slice(diags, func(i, j int) bool {
		if diags[i].Line != diags[j].Line {
			return diags[i].Line < diags[j].Line
		}
		if diags[i].Col != diags[j].Col {
			return diags[i].Col < diags[j].Col
		}
		return diags[i].Code < diags[j].Code
	})
	if diags == nil {
		diags = []Diagnostic{}
	}
	return diags
}

func catalog(d *decl.Declaration, name string) *decl.Catalog {
	for i := range d.Vocabulary.Catalogs {
		if d.Vocabulary.Catalogs[i].Name == name {
			return &d.Vocabulary.Catalogs[i]
		}
	}
	return nil
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func numericValue(text string, s decl.Slot) (float64, bool) {
	if m := fractionRe.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseFloat(m[1], 64)
		den, _ := strconv.ParseFloat(m[2], 64)
		if den == 0 {
			return 0, false
		}
		return n / den, true
	}
	m := numberRe.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if m[2] == "%" {
		v /= 100
	}
	return v, true
}

// Nudge steps the number at caret by its written form (§6.4).
// Nudge steps the number at caret by its written form (§6.4), over
// NumberSpanAt + StepNumberText with the default policy.
func Nudge(d *decl.Declaration, text string, caret, direction int, coarse bool) map[string]any {
	span := NumberSpanAt(d, text, caret)
	if span["found"] != true || span["both"] == true {
		return map[string]any{"found": false}
	}
	start := span["start"].(int)
	line := caretLine(text, start)
	var slot *decl.Slot
	for _, t := range lineTokens(Scan(d, text), line) {
		if t.End <= start {
			for i := range d.Vocabulary.Prims {
				for j := range d.Vocabulary.Prims[i].Slots {
					if d.Vocabulary.Prims[i].Slots[j].Name == t.Text {
						sl := d.Vocabulary.Prims[i].Slots[j]
						slot = &sl
					}
				}
			}
		}
	}
	opts := StepOpts{Coarse: coarse}
	if slot != nil && slot.Step != nil && span["fraction"] != true &&
		span["form"] == "decimal" && span["decimals"] == 0 {
		opts.IntStep = slot.Step
	}
	if slot != nil && slot.Range != nil {
		lo, hi := slot.Range.Min, slot.Range.Max
		if span["unit"] == "%" {
			if lo != nil {
				l := *lo * 100
				lo = &l
			}
			if hi != nil {
				h := *hi * 100
				hi = &h
			}
		}
		opts.Range = &[2]*float64{lo, hi}
	}
	// clause numbers step and clamp by their declared scalar spec
	// (§16.3): stagger 35% -> 36%, clamped at 100%; hold/offset/
	// pivot numbers likewise. written form still rules the step.
	if len(d.Clauses) > 0 {
		if scalar := clauseScalarAt(d, lineTokens(Scan(d, text), line), start); scalar != nil {
			if scalar.Step != nil && span["fraction"] != true &&
				span["form"] == "decimal" && span["decimals"] == 0 {
				opts.IntStep = scalar.Step
			}
			if scalar.Range != nil {
				lo, hi := scalar.Range.Min, scalar.Range.Max
				if span["unit"] == "%" && scalar.Percent {
					if lo != nil {
						l := *lo * 100
						lo = &l
					}
					if hi != nil {
						h := *hi * 100
						hi = &h
					}
				}
				opts.Range = &[2]*float64{lo, hi}
			}
		}
	}
	repl := StepNumberText(span["text"].(string), direction, opts)
	if repl == "" {
		// fixture contract: a clamped nudge reports found, unchanged
		repl = span["text"].(string)
	}
	return map[string]any{"found": true, "start": start,
		"end": span["end"], "replacement": repl}
}

// Rename returns the edit set for renaming a definition (§6.5).
// namePositions restricts edits to name positions (the ide graph);
// otherwise every token spelling the name is edited.
func Rename(d *decl.Declaration, text, name, newName string, namePositions bool) map[string]any {
	var edits []map[string]any
	if namePositions {
		for _, u := range NameUses(d, text, name) {
			edits = append(edits, map[string]any{
				"start": u["start"], "end": u["end"],
				"line": u["line"], "col": u["col"],
				"replacement": newName})
		}
	} else {
		for _, t := range Scan(d, text) {
			if unquote(t.Text) == name {
				repl := newName
				if strings.HasPrefix(t.Text, `"`) {
					repl = `"` + newName + `"`
				}
				edits = append(edits, map[string]any{
					"start": t.Start, "end": t.End, "line": t.Line,
					"col": t.Col, "replacement": repl})
			}
		}
	}
	warn := ""
	if d.Reuse.Policy == "deferred-reference" {
		warn = "deferred-reference reuse: external referrers may exist and are not rewritten"
	}
	return map[string]any{"edits": edits, "warning": warn}
}

// Query dispatches one editor-services query (fixture/driver contract).
func Query(d *decl.Declaration, q map[string]any) map[string]any {
	op, _ := q["op"].(string)
	input, _ := q["input"].(string)
	caret := int(num(q["caret"]))
	dir := int(num(q["direction"]))
	if dir == 0 {
		dir = 1
	}
	switch op {
	case "continuations":
		return map[string]any{"continuations": Continuations(d, input, caret)}
	case "docs":
		return DocsAtCaret(d, input, caret)
	case "diagnostics", "validate":
		diags := Diagnostics(d, input)
		valid := true
		for _, dg := range diags {
			if dg.Severity == "error" {
				valid = false
			}
		}
		return map[string]any{"valid": valid, "diagnostics": diags}
	case "nudge":
		coarse, _ := q["coarse"].(bool)
		return Nudge(d, input, caret, dir, coarse)
	case "step":
		opts := StepOpts{Mult: num(q["mult"])}
		opts.Coarse, _ = q["coarse"].(bool)
		if v, ok := q["step"].(float64); ok {
			opts.Step = &v
		}
		if v, ok := q["intStep"].(float64); ok {
			opts.IntStep = &v
		}
		opts.DecimalStep, _ = q["decimalStep"].(string)
		opts.ReduceFraction, _ = q["reduceFraction"].(bool)
		opts.FractionInteger, _ = q["fractionInteger"].(bool)
		if r, ok := q["range"].([]any); ok && len(r) == 2 {
			var lo, hi *float64
			if v, ok := r[0].(float64); ok {
				lo = &v
			}
			if v, ok := r[1].(float64); ok {
				hi = &v
			}
			opts.Range = &[2]*float64{lo, hi}
		}
		if fu, ok := q["fractionUnit"].([]any); ok && len(fu) == 2 {
			opts.FractionUnit = &[2]int64{int64(num(fu[0])), int64(num(fu[1]))}
		}
		repl := StepNumberText(input, dir, opts)
		if repl == "" {
			return map[string]any{"found": false, "replacement": nil}
		}
		return map[string]any{"found": true, "replacement": repl}
	case "number-span":
		return NumberSpanAt(d, input, caret)
	case "correction":
		name, _ := q["name"].(string)
		var cands []string
		if raw, ok := q["candidates"].([]any); ok {
			for _, c := range raw {
				if cs, ok := c.(string); ok {
					cands = append(cands, cs)
				}
			}
		}
		if len(cands) == 0 {
			// no host candidates: derive from the declaration —
			// clause leads, bare enum values, prims, keywords
			cands = correctionCandidates(d)
		}
		return map[string]any{"suggestion": Correction(name, cands)}
	case "rename":
		name, _ := q["name"].(string)
		newName, _ := q["newName"].(string)
		np, _ := q["namePositions"].(bool)
		return Rename(d, input, name, newName, np)
	case "definitions":
		return map[string]any{"definitions": Definitions(d, input),
			"references": References(d, input)}
	case "name-uses":
		name, _ := q["name"].(string)
		return map[string]any{"uses": NameUses(d, input, name)}
	}
	return map[string]any{"error": "unknown op " + op}
}

func num(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
