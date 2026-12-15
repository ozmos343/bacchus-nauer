// package editor is the reference implementation of bacchus-nauer
// editor services (spec §6): tolerant scan, valid continuations,
// docs-at-caret, written-form nudging, definition graph, diagnostics.
// pure functions over (declaration, text, caret). the python and js
// driver runtimes implement the same algorithms against generated
// tables; conformance fixtures (§8) keep all three honest.
package editor

import (
	"fmt"
	"math"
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
	var defs []Definition
	for i, t := range toks {
		next := func() (Token, bool) {
			if i+1 < len(toks) {
				return toks[i+1], true
			}
			return Token{}, false
		}
		switch t.Text {
		case "as", "alias", "sub", "group":
			if n, ok := next(); ok && identRe.MatchString(unquote(n.Text)) {
				defs = append(defs, Definition{unquote(n.Text), t.Text, n.Line, n.Col})
			}
		case "prim", "strategy", "playbook":
			if n, ok := next(); ok && (strings.HasPrefix(n.Text, `"`) || strings.HasPrefix(n.Text, "'")) {
				defs = append(defs, Definition{unquote(n.Text), t.Text, n.Line, n.Col})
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
	parts := []string{s.Description}
	if r := decl.RangeString(s.Range); r != "" {
		parts = append(parts, "range "+r)
	}
	if s.Unit != "" {
		parts = append(parts, "unit "+s.Unit)
	}
	if s.Percent {
		parts = append(parts, "accepts %")
	}
	if len(s.Default) > 0 {
		parts = append(parts, "default "+string(s.Default))
	}
	return strings.Join(parts, " · ")
}

// Continuations returns valid continuations at caret (§6.2).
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
	addPrim := func() {
		for _, p := range d.Vocabulary.Prims {
			out = append(out, Continuation{"prim", p.Name, p.Name, [2]int{}, p.Description, false})
		}
	}
	addKeywords := func() {
		for _, k := range d.Keywords {
			if identRe.MatchString(k.Name) {
				out = append(out, Continuation{"keyword", k.Name, k.Name, [2]int{}, k.Description, false})
			}
		}
	}
	addDefs := func() {
		for _, df := range Definitions(d, text) {
			out = append(out, Continuation{"definition-ref", df.Name, df.Name, [2]int{}, df.Kind + " defined line " + strconv.Itoa(df.Line), false})
		}
	}
	addSlots := func(p *decl.Prim, present map[string]bool) {
		for _, s := range p.Slots {
			if present[s.Name] {
				continue
			}
			def := "0"
			if len(s.Default) > 0 {
				def = strings.Trim(string(s.Default), `"`)
			}
			insert := s.Name + " " + def
			out = append(out, Continuation{"slot", s.Name, insert,
				[2]int{len(s.Name) + 1, len(insert)}, slotDoc(d, p, s), s.Advanced})
		}
	}

	if len(before) == 0 {
		addKeywords()
		addPrim()
		addDefs()
		return out
	}
	last := before[len(before)-1].Text
	// after blend/fade: blend enum values
	if (last == "blend" || last == "fade") && len(d.Vocabulary.Enums["blends"]) > 0 {
		for _, e := range d.Vocabulary.Enums["blends"] {
			out = append(out, Continuation{"enum-value", e.Name, e.Name, [2]int{}, e.Description, false})
		}
		return out
	}
	if last == "layer" {
		addPrim()
		addDefs()
		return out
	}
	if last == "use" {
		if d.KeywordByName("preset") != nil || hasCatalog(d, "presets") {
			out = append(out, Continuation{"keyword", "preset", "preset", [2]int{}, "reference a shipped preset", false})
		}
		addDefs()
		return out
	}
	// identify prim on this line: first prim token
	var prim *decl.Prim
	primIdx := -1
	for i, t := range before {
		if p := d.PrimByName(t.Text); p != nil {
			prim, primIdx = p, i
			break
		}
	}
	if prim != nil {
		// previous token is a slot of this prim -> its values
		for _, s := range prim.Slots {
			if s.Name == last {
				if vals := d.SlotValues(s); len(vals) > 0 {
					for _, v := range vals {
						out = append(out, Continuation{"enum-value", v, v, [2]int{}, slotDoc(d, prim, s), false})
					}
					return out
				}
				return []Continuation{{"literal", s.Type, "", [2]int{}, slotDoc(d, prim, s), false}}
			}
		}
		present := map[string]bool{}
		for _, t := range before[primIdx+1:] {
			present[t.Text] = true
		}
		addSlots(prim, present)
		for _, kw := range []string{"blend", "fade", "as"} {
			if k := d.KeywordByName(kw); k != nil {
				out = append(out, Continuation{"keyword", kw, kw, [2]int{}, k.Description, false})
			}
		}
		return out
	}
	addKeywords()
	addPrim()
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
func DocsAtCaret(d *decl.Declaration, text string, caret int) map[string]any {
	toks := Scan(d, text)
	var tok *Token
	for i := range toks {
		if caret >= toks[i].Start && caret <= toks[i].End {
			tok = &toks[i]
			break
		}
	}
	if tok == nil {
		return map[string]any{"found": false}
	}
	name := unquote(tok.Text)
	if p := d.PrimByName(name); p != nil {
		return map[string]any{"found": true, "kind": "prim", "name": p.Name, "docs": p.Description}
	}
	if k := d.KeywordByName(name); k != nil {
		docs := k.Description
		if k.Usage != "" {
			docs += " — " + k.Usage
		}
		return map[string]any{"found": true, "kind": "keyword", "name": k.Name, "docs": docs}
	}
	// slot of a prim on the same line, else any prim's slot
	line := lineTokens(toks, tok.Line)
	for _, t := range line {
		if p := d.PrimByName(t.Text); p != nil {
			for _, s := range p.Slots {
				if s.Name == name {
					return map[string]any{"found": true, "kind": "slot", "name": s.Name, "docs": slotDoc(d, p, s)}
				}
			}
		}
	}
	for i := range d.Vocabulary.Prims {
		p := &d.Vocabulary.Prims[i]
		for _, s := range p.Slots {
			if s.Name == name {
				return map[string]any{"found": true, "kind": "slot", "name": s.Name, "docs": slotDoc(d, p, s)}
			}
		}
	}
	for kind, entries := range d.Vocabulary.Enums {
		for _, e := range entries {
			if e.Name == name {
				return map[string]any{"found": true, "kind": "enum-value", "name": e.Name,
					"docs": strings.TrimSpace(kind + ": " + e.Description)}
			}
		}
	}
	for _, df := range Definitions(d, text) {
		if df.Name == name {
			return map[string]any{"found": true, "kind": "definition", "name": df.Name,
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
		if prim != nil {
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
func Nudge(d *decl.Declaration, text string, caret, direction int, coarse bool) map[string]any {
	toks := Scan(d, text)
	var tok *Token
	for i := range toks {
		if caret >= toks[i].Start && caret <= toks[i].End {
			tok = &toks[i]
			break
		}
	}
	if tok == nil {
		return map[string]any{"found": false}
	}
	// slot context for clamping/step
	var slot *decl.Slot
	line := lineTokens(toks, tok.Line)
	for _, t := range line {
		if t.End > tok.Start {
			break
		}
		if p := d.PrimByName(t.Text); p != nil {
			_ = p
		}
	}
	for _, t := range line {
		if t.End <= tok.Start {
			for i := range d.Vocabulary.Prims {
				for j := range d.Vocabulary.Prims[i].Slots {
					if d.Vocabulary.Prims[i].Slots[j].Name == t.Text {
						s := d.Vocabulary.Prims[i].Slots[j]
						slot = &s
					}
				}
			}
		}
	}
	mult := 1.0
	if coarse {
		mult = 10
	}
	dir := float64(direction)
	raw := tok.Text
	clamp := func(v float64) float64 {
		if slot != nil && slot.Range != nil {
			// percent written form clamps in percent space
			lo, hi := slot.Range.Min, slot.Range.Max
			if strings.HasSuffix(raw, "%") {
				if lo != nil {
					l := *lo * 100
					lo = &l
				}
				if hi != nil {
					h := *hi * 100
					hi = &h
				}
			}
			if lo != nil && v < *lo {
				v = *lo
			}
			if hi != nil && v > *hi {
				v = *hi
			}
		}
		return v
	}
	if m := fractionRe.FindStringSubmatch(raw); m != nil {
		n, _ := strconv.ParseFloat(m[1], 64)
		den, _ := strconv.ParseFloat(m[2], 64)
		n += dir * mult
		if slot != nil && slot.Range != nil {
			v := clamp(n / den * boolToFloat(strings.HasSuffix(raw, "%"), 100, 1))
			_ = v
			// clamp numerator against range in fraction space
			if slot.Range.Min != nil && n/den < *slot.Range.Min {
				n = math.Ceil(*slot.Range.Min * den)
			}
			if slot.Range.Max != nil && n/den > *slot.Range.Max {
				n = math.Floor(*slot.Range.Max * den)
			}
		}
		return map[string]any{"found": true, "start": tok.Start, "end": tok.End,
			"replacement": fmt.Sprintf("%d/%d", int64(n), int64(den))}
	}
	m := numberRe.FindStringSubmatch(raw)
	if m == nil {
		return map[string]any{"found": false}
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	unit := m[2]
	var step float64
	decimals := 0
	switch {
	case unit == "%":
		step = 1
	case strings.Contains(m[1], "."):
		decimals = len(strings.Split(m[1], ".")[1])
		step = math.Pow(10, -float64(decimals))
	case slot != nil && slot.Step != nil:
		step = *slot.Step
	default:
		step = 1
	}
	v = clamp(v + dir*step*mult)
	var repl string
	if decimals > 0 {
		repl = strconv.FormatFloat(v, 'f', decimals, 64)
	} else if v == math.Trunc(v) {
		repl = strconv.FormatInt(int64(v), 10)
	} else {
		repl = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return map[string]any{"found": true, "start": tok.Start, "end": tok.End,
		"replacement": repl + unit}
}

func boolToFloat(b bool, t, f float64) float64 {
	if b {
		return t
	}
	return f
}

// Rename returns the edit set for renaming a definition (§6.5).
func Rename(d *decl.Declaration, text, name, newName string) map[string]any {
	toks := Scan(d, text)
	var edits []map[string]any
	for _, t := range toks {
		if unquote(t.Text) == name {
			// quoted names keep quotes
			repl := newName
			if strings.HasPrefix(t.Text, `"`) {
				repl = `"` + newName + `"`
			}
			edits = append(edits, map[string]any{
				"start": t.Start, "end": t.End, "line": t.Line, "col": t.Col,
				"replacement": repl})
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
		dir := int(num(q["direction"]))
		if dir == 0 {
			dir = 1
		}
		coarse, _ := q["coarse"].(bool)
		return Nudge(d, input, caret, dir, coarse)
	case "rename":
		name, _ := q["name"].(string)
		newName, _ := q["newName"].(string)
		return Rename(d, input, name, newName)
	case "definitions":
		return map[string]any{"definitions": Definitions(d, input),
			"references": References(d, input)}
	}
	return map[string]any{"error": "unknown op " + op}
}

func num(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
