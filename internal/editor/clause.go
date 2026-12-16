package editor

// clause editor services (spec §16): continuations, docs-at-caret,
// correction, and diagnostics for declared clauses and prim values.
// mirrored in the js/python driver runtimes; conformance fixtures
// (§8) keep all three honest. a declaration without clauses never
// reaches this code — slice-1 slot behavior is untouched.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

// clauseSeg is one comma-separated segment of a prim line.
type clauseSeg struct {
	kind   string // prefix | value | clause | target | unknown
	clause *decl.Clause
	toks   []Token
	axis   bool // value segment led by an axis name
	fixed  bool // bare `fixed` duration segment (missing value)
}

type primLine struct {
	prim         *decl.Prim
	primIdx      int
	segs         []clauseSeg
	valueStarted bool
}

// trailingClauses is the shared trailing clause set for a prim:
// shape-referenced trailing clauses in shape order, then any
// trailing clauses the prim itself references. prims restrictions
// filter the set per prim.
func trailingClauses(d *decl.Declaration, prim *decl.Prim) []*decl.Clause {
	var out []*decl.Clause
	seen := map[string]bool{}
	add := func(c *decl.Clause) {
		if c == nil || seen[c.ID] || c.PositionOrDefault() != "trailing" {
			return
		}
		if len(c.Prims) > 0 {
			ok := false
			for _, p := range c.Prims {
				if p == prim.Name {
					ok = true
				}
			}
			if !ok {
				return
			}
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, s := range d.StatementShapes {
		for _, ref := range s.Clauses {
			add(d.ClauseByID(ref))
		}
	}
	for _, ref := range prim.Clauses {
		add(d.ClauseByID(ref))
	}
	return out
}

// prefixClauses is the prim's own prefix clauses, in declared order
// (list position is their relative order, §16.2).
func prefixClauses(d *decl.Declaration, prim *decl.Prim) []*decl.Clause {
	var out []*decl.Clause
	for _, ref := range prim.Clauses {
		if c := d.ClauseByID(ref); c != nil && c.PositionOrDefault() == "prefix" {
			out = append(out, c)
		}
	}
	return out
}

// bareEnumClause is the trailing clause whose enum value may stand
// bare (the easing clause), or nil.
func bareEnumClause(d *decl.Declaration, prim *decl.Prim) *decl.Clause {
	for _, c := range trailingClauses(d, prim) {
		if c.Value != nil && c.Value.Kind == "enum" && c.Value.Bare {
			return c
		}
	}
	return nil
}

func durationClause(d *decl.Declaration, prim *decl.Prim) *decl.Clause {
	for _, c := range trailingClauses(d, prim) {
		if c.Value != nil && c.Value.Kind == "duration-mode" {
			return c
		}
	}
	return nil
}

// valueAxes collects axis names declared anywhere in a prim value.
func valueAxes(s *decl.ValueSpec) []string {
	if s == nil {
		return nil
	}
	out := append([]string{}, s.Axes...)
	for i := range s.Alternatives {
		out = append(out, valueAxes(&s.Alternatives[i])...)
	}
	return out
}

// valueLeads collects alternative lead words in a prim value.
func valueLeads(s *decl.ValueSpec) []string {
	if s == nil {
		return nil
	}
	out := append([]string{}, s.Lead...)
	for i := range s.Alternatives {
		out = append(out, valueLeads(&s.Alternatives[i])...)
	}
	for _, part := range s.Parts {
		out = append(out, valueLeads(part.Value)...)
	}
	return out
}

func normalizeEnum(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "_", "-")
}

func enumMatch(values []string, tok string) bool {
	for _, v := range values {
		if normalizeEnum(v) == normalizeEnum(tok) {
			return true
		}
	}
	return false
}

// analyzePrimLine splits a prim line into prefix/value/clause
// segments. returns nil when the line is not a clause-shaped prim
// line (no clauses declared, prim has no value, or what follows
// the prim name cannot start a value, prefix clause, or target).
func analyzePrimLine(d *decl.Declaration, lt []Token) *primLine {
	if len(d.Clauses) == 0 {
		return nil
	}
	primIdx := -1
	var prim *decl.Prim
	for i, t := range lt {
		if p := d.PrimByName(t.Text); p != nil {
			prim, primIdx = p, i
			break
		}
	}
	if prim == nil || prim.Value == nil || primIdx+1 >= len(lt) {
		return nil
	}
	rest := lt[primIdx+1:]
	if rest[0].Text == ":" {
		rest = rest[1:]
		if len(rest) == 0 {
			return &primLine{prim: prim, primIdx: primIdx}
		}
	} else {
		// colon-less: value-first, prefix-first, or target-first
		// (target tokens, comma, value). anything else is not a
		// clause-shaped prim line.
		first := rest[0].Text
		valueStart := first == "(" || strings.HasPrefix(first, "\"") ||
			strings.HasPrefix(first, "'") || strings.HasPrefix(first, "#") ||
			containsStr(valueAxes(prim.Value), first) ||
			containsStr(valueLeads(prim.Value), first) ||
			isNumberToken(first)
		for _, c := range prefixClauses(d, prim) {
			if containsStr(c.Lead, first) {
				valueStart = true
			}
		}
		if !valueStart {
			comma := -1
			depth := 0
			for i, t := range rest {
				if t.Text == "(" {
					depth++
				} else if t.Text == ")" {
					depth--
				} else if t.Text == "," && depth == 0 {
					comma = i
					break
				}
			}
			if comma < 0 {
				return nil
			}
			pl := &primLine{prim: prim, primIdx: primIdx}
			pl.segs = append(pl.segs, clauseSeg{kind: "target", toks: rest[:comma]})
			rest = rest[comma+1:]
			if len(rest) == 0 {
				return pl
			}
			pl.classify(d, rest)
			return pl
		}
	}
	pl := &primLine{prim: prim, primIdx: primIdx}
	pl.classify(d, rest)
	return pl
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isNumberToken(s string) bool {
	return numberRe.MatchString(s) || fractionRe.MatchString(s)
}

// classify splits rest into comma segments (paren depth zero) and
// kinds each one: prefix clauses before the value, axis value
// segments while axes continue, the first other segment is the
// value, everything after is a trailing clause segment.
func (pl *primLine) classify(d *decl.Declaration, rest []Token) {
	var rawSegs [][]Token
	var cur []Token
	depth := 0
	for _, t := range rest {
		if t.Text == "(" {
			depth++
		} else if t.Text == ")" && depth > 0 {
			depth--
		}
		if t.Text == "," && depth == 0 {
			rawSegs = append(rawSegs, cur)
			cur = nil
			continue
		}
		cur = append(cur, t)
	}
	rawSegs = append(rawSegs, cur)

	axes := valueAxes(pl.prim.Value)
	axisRun := false
	for _, seg := range rawSegs {
		if len(seg) == 0 {
			continue
		}
		first := seg[0].Text
		if !pl.valueStarted {
			var prefix *decl.Clause
			for _, c := range prefixClauses(d, pl.prim) {
				if containsStr(c.Lead, first) {
					prefix = c
				}
			}
			if prefix != nil {
				pl.segs = append(pl.segs, clauseSeg{kind: "prefix", clause: prefix, toks: seg})
				axisRun = false
				continue
			}
		}
		if containsStr(axes, first) && (!pl.valueStarted || axisRun) {
			pl.segs = append(pl.segs, clauseSeg{kind: "value", toks: seg, axis: true})
			pl.valueStarted = true
			axisRun = true
			continue
		}
		if !pl.valueStarted {
			pl.segs = append(pl.segs, clauseSeg{kind: "value", toks: seg})
			pl.valueStarted = true
			axisRun = false
			continue
		}
		axisRun = false
		pl.segs = append(pl.segs, pl.identifyClause(d, seg))
	}
}

// identifyClause matches a trailing segment to its clause: lead
// word, bare enum value, duration number, or bare fixed.
func (pl *primLine) identifyClause(d *decl.Declaration, seg []Token) clauseSeg {
	first := seg[0].Text
	for _, c := range trailingClauses(d, pl.prim) {
		if containsStr(c.Lead, first) {
			return clauseSeg{kind: "clause", clause: c, toks: seg}
		}
	}
	if c := bareEnumClause(d, pl.prim); c != nil &&
		enumMatch(d.SpecValues(c.Value), first) {
		return clauseSeg{kind: "clause", clause: c, toks: seg}
	}
	if c := durationClause(d, pl.prim); c != nil {
		if isNumberToken(first) {
			return clauseSeg{kind: "clause", clause: c, toks: seg}
		}
		if first == "fixed" {
			return clauseSeg{kind: "clause", clause: c, toks: seg, fixed: true}
		}
	}
	return clauseSeg{kind: "unknown", toks: seg}
}

func (pl *primLine) presentClauses() map[string]bool {
	present := map[string]bool{}
	for _, seg := range pl.segs {
		if seg.clause != nil {
			present[seg.clause.ID] = true
		}
	}
	return present
}

func (pl *primLine) presentAxes() map[string]bool {
	present := map[string]bool{}
	for _, seg := range pl.segs {
		if seg.axis && len(seg.toks) > 0 {
			present[seg.toks[0].Text] = true
		}
	}
	return present
}

// clauseExampleValue is the value part of a clause example: the
// example with its lead word and any trailing comma stripped.
func clauseExampleValue(c *decl.Clause) string {
	ex := strings.TrimSuffix(c.Example, ",")
	for _, lead := range c.Lead {
		if strings.HasPrefix(ex, lead+" ") {
			return strings.TrimPrefix(ex, lead+" ")
		}
	}
	return ex
}

func clauseContinuation(d *decl.Declaration, c *decl.Clause, insertPrefix string) Continuation {
	insert := insertPrefix + c.Example
	cont := Continuation{Kind: "clause", Name: c.Name,
		InsertText: insert, Docs: d.ClauseDoc(c)}
	// select the value part of the example after insert
	for _, lead := range c.Lead {
		if strings.HasPrefix(c.Example, lead+" ") {
			start := len(insertPrefix) + len(lead) + 1
			end := len(insert)
			if strings.HasSuffix(c.Example, ",") {
				end--
			}
			if start < end {
				cont.SelectSpan = [2]int{start, end}
			}
			break
		}
	}
	return cont
}

// trailingContinuations offers trailing clauses not already
// present (repeatable clauses always), the duration-mode stretch
// spelling, and bare enum values.
func trailingContinuations(d *decl.Declaration, pl *primLine, insertPrefix string) []Continuation {
	present := pl.presentClauses()
	var out []Continuation
	for _, c := range trailingClauses(d, pl.prim) {
		if present[c.ID] && c.CardinalityOrDefault() != "repeatable" &&
			c.CardinalityOrDefault() != "one-or-more" {
			continue
		}
		out = append(out, clauseContinuation(d, c, insertPrefix))
		if c.Value != nil && c.Value.Kind == "duration-mode" {
			out = append(out, Continuation{Kind: "clause", Name: "stretch",
				InsertText: insertPrefix + "stretch ", Docs: d.ClauseDoc(c)})
		}
		if c.Value != nil && c.Value.Kind == "enum" && c.Value.Bare {
			for _, v := range d.SpecValues(c.Value) {
				docs := ""
				for _, e := range d.Vocabulary.Enums[c.Value.ValuesRef] {
					if e.Name == v {
						docs = e.Description
					}
				}
				out = append(out, Continuation{Kind: "enum", Name: v,
					InsertText: insertPrefix + v + " ", Docs: docs})
			}
		}
	}
	return out
}

func prefixContinuations(d *decl.Declaration, pl *primLine) []Continuation {
	present := pl.presentClauses()
	var out []Continuation
	for _, c := range prefixClauses(d, pl.prim) {
		if present[c.ID] && c.CardinalityOrDefault() != "repeatable" &&
			c.CardinalityOrDefault() != "one-or-more" {
			continue
		}
		cont := clauseContinuation(d, c, "")
		cont.InsertText += " "
		out = append(out, cont)
	}
	return out
}

// valueContinuations offers what may start the prim value:
// alternative leads, axis names, and the declared example.
func valueContinuations(d *decl.Declaration, prim *decl.Prim, insertPrefix string) []Continuation {
	var out []Continuation
	seen := map[string]bool{}
	add := func(c Continuation) {
		if c.Name == "" || seen[c.Name] {
			return
		}
		seen[c.Name] = true
		out = append(out, c)
	}
	var walk func(s *decl.ValueSpec)
	walk = func(s *decl.ValueSpec) {
		if s == nil {
			return
		}
		if s.Kind == "alternatives" {
			for i := range s.Alternatives {
				walk(&s.Alternatives[i])
			}
			return
		}
		for _, lead := range s.Lead {
			docs := s.Description
			if docs == "" {
				docs = d.RenderValueSpec(s)
			}
			add(Continuation{Kind: "value", Name: lead,
				InsertText: insertPrefix + lead + " ", Docs: docs, Reopen: true})
		}
		if s.Kind == "axis-ranges" {
			for _, axis := range s.Axes {
				add(Continuation{Kind: "value", Name: axis,
					InsertText: insertPrefix + axis + " ",
					Docs:       d.RenderValueSpec(s), Reopen: true})
			}
			return
		}
		if len(s.Lead) == 0 && s.Example != "" {
			add(Continuation{Kind: "value", Name: s.Example,
				InsertText: insertPrefix + s.Example,
				Docs:       d.RenderValueSpec(s)})
		}
	}
	walk(prim.Value)
	if len(out) == 0 && prim.Value != nil && prim.Value.Example != "" {
		add(Continuation{Kind: "value", Name: prim.Value.Example,
			InsertText: insertPrefix + prim.Value.Example,
			Docs:       d.RenderValueSpec(prim.Value)})
	}
	return out
}

// clauseValueContinuations offers values for a clause whose lead
// was just typed.
func clauseValueContinuations(d *decl.Declaration, c *decl.Clause) []Continuation {
	if c.Value == nil {
		return nil
	}
	if c.Value.Kind == "enum" {
		var out []Continuation
		for _, v := range d.SpecValues(c.Value) {
			docs := ""
			for _, e := range d.Vocabulary.Enums[c.Value.ValuesRef] {
				if e.Name == v {
					docs = e.Description
				}
			}
			out = append(out, Continuation{Kind: "enum", Name: v,
				InsertText: v + " ", Docs: docs})
		}
		return out
	}
	if c.Value.Kind == "duration-mode" {
		return []Continuation{
			{Kind: "value", Name: "0.35s fixed", InsertText: "0.35s fixed ",
				Docs: d.ClauseDoc(c)},
			{Kind: "value", Name: "stretch", InsertText: "stretch ",
				Docs: d.ClauseDoc(c)},
			{Kind: "value", Name: "stretch 1/2", InsertText: "stretch 1/2 ",
				Docs: d.ClauseDoc(c)},
		}
	}
	ex := clauseExampleValue(c)
	insert := ex + " "
	if c.PositionOrDefault() == "prefix" {
		insert = ex + ", "
	}
	return []Continuation{{Kind: "value", Name: "e.g. " + ex, MatchText: ex,
		InsertText: insert, Docs: d.ClauseDoc(c)}}
}

// clauseContinuations is the clause-shaped prim-line continuation
// set: prefix clauses before the value, trailing clauses after a
// comma, clause values after a lead.
func clauseContinuations(d *decl.Declaration, before []Token, prim *decl.Prim) []Continuation {
	pl := analyzePrimLine(d, before)
	if pl == nil {
		// prim name (maybe with colon) and nothing analyzable yet
		pl = &primLine{prim: prim}
		return append(prefixContinuations(d, pl),
			valueContinuations(d, prim, "")...)
	}
	last := before[len(before)-1].Text
	// a clause lead just typed, segment still only the lead:
	// offer its values. duration leads are spellings, not values.
	if len(pl.segs) > 0 {
		seg := pl.segs[len(pl.segs)-1]
		if seg.clause != nil && len(seg.toks) == 1 &&
			containsStr(seg.clause.Lead, last) &&
			seg.clause.Value != nil && seg.clause.Value.Kind != "duration-mode" {
			return clauseValueContinuations(d, seg.clause)
		}
		if seg.axis && len(seg.toks) == 1 {
			// axis name typed: the range example for that axis
			if prim.Value != nil && prim.Value.Example != "" {
				return []Continuation{{Kind: "value", Name: "e.g. " + prim.Value.Example,
					MatchText: prim.Value.Example, InsertText: prim.Value.Example + " ",
					Docs: d.RenderValueSpec(prim.Value)}}
			}
		}
	}
	if last == "," {
		if !pl.valueStarted {
			return append(prefixContinuations(d, pl),
				valueContinuations(d, prim, "")...)
		}
		out := trailingContinuations(d, pl, "")
		// remaining axes ride beside trailing clauses while an
		// axis value is in progress
		if len(pl.segs) > 0 && pl.segs[len(pl.segs)-1].axis {
			present := pl.presentAxes()
			for _, axis := range valueAxes(prim.Value) {
				if !present[axis] {
					out = append([]Continuation{{Kind: "value", Name: axis,
						InsertText: axis + " ", Docs: d.RenderValueSpec(prim.Value),
						Reopen: true}}, out...)
				}
			}
		}
		return out
	}
	if last == prim.Name || containsStr(prim.Aliases, last) || last == ":" {
		return append(prefixContinuations(d, pl),
			valueContinuations(d, prim, "")...)
	}
	if !pl.valueStarted {
		// prefix segment complete (or target typed): the value next
		return valueContinuations(d, prim, ", ")
	}
	if last == "->" {
		if prim.Value != nil && prim.Value.Example != "" {
			return []Continuation{{Kind: "value", Name: "e.g. " + prim.Value.Example,
				MatchText: prim.Value.Example, InsertText: prim.Value.Example + " ",
				Docs: d.RenderValueSpec(prim.Value)}}
		}
		return nil
	}
	// value or a complete clause segment: trailing clauses next,
	// comma included in the insert since none was typed yet
	out := trailingContinuations(d, pl, ", ")
	if len(pl.segs) > 0 && pl.segs[len(pl.segs)-1].axis {
		present := pl.presentAxes()
		for _, axis := range valueAxes(prim.Value) {
			if !present[axis] {
				out = append([]Continuation{{Kind: "value", Name: axis,
					InsertText: ", " + axis + " ", Docs: d.RenderValueSpec(prim.Value),
					Reopen: true}}, out...)
			}
		}
	}
	return out
}

// clauseDocsAtCaret returns clause/value docs when the token sits
// in a clause, prefix, or value segment of a prim line. ok=false
// means fall through to keyword/enum/slot docs (bare and lead enum
// values keep their enum-entry docs).
func clauseDocsAtCaret(d *decl.Declaration, lt []Token, tok *Token) (map[string]any, bool) {
	pl := analyzePrimLine(d, lt)
	if pl == nil {
		return nil, false
	}
	for _, seg := range pl.segs {
		for _, t := range seg.toks {
			if t.Start != tok.Start {
				continue
			}
			switch seg.kind {
			case "prefix", "clause":
				c := seg.clause
				if c.Value != nil && c.Value.Kind == "enum" &&
					enumMatch(d.SpecValues(c.Value), unquote(tok.Text)) {
					return nil, false
				}
				out := map[string]any{"found": true, "kind": "clause",
					"name": c.ID, "label": c.Name, "docs": d.ClauseDoc(c)}
				if c.Value != nil && c.Value.Kind == "enum" && c.Value.ValuesRef != "" {
					out["listKind"] = "enum"
					out["list"] = EnumList(d, c.Value.ValuesRef, "")
				}
				return out, true
			case "value":
				docs := d.RenderValueSpec(pl.prim.Value)
				if pl.prim.Value.Example != "" {
					docs += " — e.g. " + pl.prim.Value.Example
				}
				return map[string]any{"found": true, "kind": "value",
					"name": pl.prim.Name, "label": pl.prim.Name + " value",
					"docs": docs}, true
			case "unknown":
				cands := clauseCandidates(d, pl.prim)
				sug := Correction(tok.Text, cands)
				if sug == "" {
					sug = Suggest(tok.Text, cands)
				}
				docs := fmt.Sprintf("unknown clause %q on a %s line", tok.Text, pl.prim.Name)
				if sug != "" {
					docs += " — did you mean " + sug + "?"
				}
				return map[string]any{"found": false, "name": unquote(tok.Text),
					"docs": docs, "suggestion": sug}, true
			}
			return nil, false
		}
	}
	return nil, false
}

// clauseCandidates is the did-you-mean vocabulary for a prim line:
// trailing leads, duration spellings, and bare enum values.
func clauseCandidates(d *decl.Declaration, prim *decl.Prim) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, c := range trailingClauses(d, prim) {
		for _, lead := range c.Lead {
			add(lead)
		}
		if c.Value != nil && c.Value.Kind == "duration-mode" {
			add("fixed")
		}
		if c.Value != nil && c.Value.Kind == "enum" && c.Value.Bare {
			for _, v := range d.SpecValues(c.Value) {
				add(v)
			}
		}
	}
	return out
}

// correctionCandidates derives the correction vocabulary when the
// host supplies none: clause leads, bare enum values, prims, and
// keywords, deduplicated so a word declared twice cannot tie
// against itself.
func correctionCandidates(d *decl.Declaration) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, c := range d.Clauses {
		for _, lead := range c.Lead {
			add(lead)
		}
		if c.Value != nil && c.Value.Kind == "enum" && c.Value.Bare {
			for _, v := range d.SpecValues(c.Value) {
				add(v)
			}
		}
	}
	for _, p := range d.Vocabulary.Prims {
		add(p.Name)
	}
	for _, k := range d.Keywords {
		add(k.Name)
	}
	return out
}

// rangedScalar finds the first scalar with a declared range in a
// value spec, for prim-value range diagnostics and nudge clamping.
func rangedScalar(s *decl.ValueSpec) *decl.ValueSpec {
	if s == nil {
		return nil
	}
	if s.Kind == "scalar" && s.Range != nil {
		return s
	}
	if got := rangedScalar(s.Scalar); got != nil {
		return got
	}
	for i := range s.Alternatives {
		if got := rangedScalar(&s.Alternatives[i]); got != nil {
			return got
		}
	}
	return nil
}

// clauseDiagnostics validates one clause-shaped prim line: unknown
// and duplicate clauses, missing clause values, unknown enum
// values, and clause/prim-value ranges. codes are stable (§6.6).
func clauseDiagnostics(d *decl.Declaration, lt []Token) []Diagnostic {
	pl := analyzePrimLine(d, lt)
	if pl == nil {
		return nil
	}
	var diags []Diagnostic
	counts := map[string]int{}
	for _, seg := range pl.segs {
		if seg.clause == nil {
			continue
		}
		counts[seg.clause.ID]++
		card := seg.clause.CardinalityOrDefault()
		if counts[seg.clause.ID] > 1 && card != "repeatable" && card != "one-or-more" {
			tok := seg.toks[0]
			diags = append(diags, Diagnostic{"error", "duplicate-clause",
				fmt.Sprintf("duplicate %s clause on a %s line; the clause is %s, e.g. '%s'",
					seg.clause.ID, pl.prim.Name, card, seg.clause.Example),
				tok.Line, tok.Col, "", nil})
		}
	}
	for _, seg := range pl.segs {
		switch seg.kind {
		case "unknown":
			tok := seg.toks[0]
			if c := bareEnumClause(d, pl.prim); c != nil {
				vals := d.SpecValues(c.Value)
				if sug := Correction(tok.Text, vals); sug != "" {
					diags = append(diags, Diagnostic{"error", "unknown-enum-value",
						fmt.Sprintf("%s clause: %q is not one of %s",
							c.ID, tok.Text, strings.Join(vals, ", ")),
						tok.Line, tok.Col, sug, vals})
					continue
				}
			}
			cands := clauseCandidates(d, pl.prim)
			sug := Correction(tok.Text, cands)
			if sug == "" {
				sug = Suggest(tok.Text, cands)
			}
			diags = append(diags, Diagnostic{"error", "unknown-clause",
				fmt.Sprintf("unknown clause %q on a %s line; expected one of %s",
					tok.Text, pl.prim.Name, strings.Join(cands, ", ")),
				tok.Line, tok.Col, sug, cands})
		case "clause", "prefix":
			c := seg.clause
			tok := seg.toks[0]
			if seg.fixed {
				diags = append(diags, Diagnostic{"error", "missing-clause-value",
					"a fixed duration needs a value, e.g. '0.35s fixed'",
					tok.Line, tok.Col, "", nil})
				continue
			}
			if c.Value == nil {
				continue
			}
			// value tokens: everything after the lead word
			vals := seg.toks
			if containsStr(c.Lead, tok.Text) {
				vals = seg.toks[1:]
			}
			if len(vals) == 0 && c.Value.Kind != "duration-mode" {
				diags = append(diags, Diagnostic{"error", "missing-clause-value",
					fmt.Sprintf("%s clause needs a value, e.g. '%s'", c.ID, c.Example),
					tok.Line, tok.Col, "", nil})
				continue
			}
			switch c.Value.Kind {
			case "enum":
				if len(vals) > 0 && !enumMatch(d.SpecValues(c.Value), vals[0].Text) &&
					identRe.MatchString(vals[0].Text) {
					valsList := d.SpecValues(c.Value)
					sug := Correction(vals[0].Text, valsList)
					if sug == "" {
						sug = Suggest(vals[0].Text, valsList)
					}
					diags = append(diags, Diagnostic{"error", "unknown-enum-value",
						fmt.Sprintf("%s clause: %q is not one of %s",
							c.ID, vals[0].Text, strings.Join(valsList, ", ")),
						vals[0].Line, vals[0].Col, sug, valsList})
				}
			case "scalar":
				if len(vals) > 0 {
					if v, ok := numericValue(vals[0].Text, decl.Slot{}); ok &&
						c.Value.Range != nil &&
						((c.Value.Range.Min != nil && v < *c.Value.Range.Min) ||
							(c.Value.Range.Max != nil && v > *c.Value.Range.Max)) {
						diags = append(diags, Diagnostic{"error", "clause-out-of-range",
							fmt.Sprintf("%s clause: %s is outside range %s, e.g. '%s'",
								c.ID, vals[0].Text, decl.RangeString(c.Value.Range), c.Example),
							vals[0].Line, vals[0].Col, "", nil})
					}
				}
			case "coord-pair":
				var nums []Token
				for _, t := range vals {
					if isNumberToken(t.Text) {
						nums = append(nums, t)
					}
				}
				for i, t := range nums {
					if i >= len(c.Value.Components) {
						break
					}
					comp := c.Value.Components[i]
					if comp.Range == nil {
						continue
					}
					if v, ok := numericValue(t.Text, decl.Slot{}); ok &&
						((comp.Range.Min != nil && v < *comp.Range.Min) ||
							(comp.Range.Max != nil && v > *comp.Range.Max)) {
						diags = append(diags, Diagnostic{"error", "clause-out-of-range",
							fmt.Sprintf("%s clause: %s is outside range %s, e.g. '%s'",
								c.ID, t.Text, decl.RangeString(comp.Range), c.Example),
							t.Line, t.Col, "", nil})
					}
				}
			case "duration-mode":
				// stretch [fraction]: the fraction must be in (0, 1]
				for i, t := range seg.toks {
					if t.Text == "stretch" && i+1 < len(seg.toks) {
						fracTok := seg.toks[i+1]
						if v, ok := numericValue(fracTok.Text, decl.Slot{}); ok &&
							(v <= 0 || v > 1) {
							diags = append(diags, Diagnostic{"error", "clause-out-of-range",
								fmt.Sprintf("stretch fraction must be over 0 and at most 1, not %s",
									fracTok.Text),
								fracTok.Line, fracTok.Col, "", nil})
						}
					}
				}
			}
		case "value":
			scalar := rangedScalar(pl.prim.Value)
			if scalar == nil {
				continue
			}
			for _, t := range seg.toks {
				if !isNumberToken(t.Text) {
					continue
				}
				v, ok := numericValue(t.Text, decl.Slot{})
				if !ok {
					continue
				}
				if strings.HasSuffix(t.Text, "%") && !scalar.Percent &&
					scalar.Unit != "%" {
					continue
				}
				if (scalar.Range.Min != nil && v < *scalar.Range.Min) ||
					(scalar.Range.Max != nil && v > *scalar.Range.Max) {
					diags = append(diags, Diagnostic{"error", "out-of-range",
						fmt.Sprintf("%s value: %s is outside range %s",
							pl.prim.Name, t.Text, decl.RangeString(scalar.Range)),
						t.Line, t.Col, "", nil})
				}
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
	return diags
}

// clauseScalarAt finds the scalar spec governing the number at a
// byte offset on a prim line, for nudge range/step policy.
func clauseScalarAt(d *decl.Declaration, lt []Token, offset int) *decl.ValueSpec {
	pl := analyzePrimLine(d, lt)
	if pl == nil {
		return nil
	}
	for _, seg := range pl.segs {
		for i, t := range seg.toks {
			if offset < t.Start || offset > t.End {
				continue
			}
			_ = i
			if seg.clause != nil && seg.clause.Value != nil {
				switch seg.clause.Value.Kind {
				case "scalar", "duration-mode":
					return seg.clause.Value
				case "coord-pair":
					// component by numeric-token order in segment
					idx := 0
					for _, nt := range seg.toks {
						if nt.Start == t.Start {
							break
						}
						if isNumberToken(nt.Text) {
							idx++
						}
					}
					if idx < len(seg.clause.Value.Components) {
						return &seg.clause.Value.Components[idx]
					}
				}
				return nil
			}
			if seg.kind == "value" {
				return rangedScalar(pl.prim.Value)
			}
			return nil
		}
	}
	return nil
}

// primValueExample is the composite-insert example for a prim with
// a declared value, or "" for slot-shaped prims.
func primValueExample(p *decl.Prim) string {
	if p.Value == nil {
		return ""
	}
	return p.Value.Example
}

