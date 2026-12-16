package editor

// gap-4 editor-services swap (2026-12-15): the services the ides
// consume — composite continuations with example values, structured
// docs (arg/enum lists), written-form stepping with a host policy,
// number spans, the name-position definition graph, and did-you-mean
// correction. mirrored in the js/python driver runtimes; conformance
// fixtures (§8) keep all three honest.

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

// SlotDocs returns docs for one slot by prim/slot name.
func SlotDocs(d *decl.Declaration, primName, slotName string) string {
	p := d.PrimByName(primName)
	if p == nil {
		return ""
	}
	for _, s := range p.Slots {
		if s.Name == slotName {
			return slotDoc(d, p, s)
		}
	}
	return ""
}

// PrimArgs returns the argument reference list for a prim. a
// clause-shaped prim lists its value and clauses — the surface
// vocabulary — not its internal slot names (§16).
func PrimArgs(d *decl.Declaration, primName string) []map[string]any {
	p := d.PrimByName(primName)
	if p == nil {
		return nil
	}
	if p.Value != nil && len(d.Clauses) > 0 {
		desc := d.RenderValueSpec(p.Value)
		if p.Value.Example != "" {
			desc += " — e.g. " + p.Value.Example
		}
		out := []map[string]any{{"name": "value", "desc": desc}}
		for _, c := range prefixClauses(d, p) {
			out = append(out, map[string]any{"name": c.ID,
				"desc": c.PositionOrDefault() + " clause: " + d.ClauseDoc(c)})
		}
		for _, c := range trailingClauses(d, p) {
			out = append(out, map[string]any{"name": c.ID,
				"desc": c.PositionOrDefault() + " clause: " + d.ClauseDoc(c)})
		}
		return out
	}
	var out []map[string]any
	for _, s := range p.Slots {
		bits := []string{s.Type}
		if vals := d.SlotValues(s); len(vals) > 0 {
			bits = append(bits, "one of "+strings.Join(vals, ", "))
		}
		if len(s.Default) > 0 && string(s.Default) != "null" {
			bits = append(bits, "default "+strings.Trim(string(s.Default), `"`))
		}
		if r := decl.RangeString(s.Range); r != "" {
			bits = append(bits, "range "+r)
		}
		desc := strings.Join(bits, ", ")
		if s.Description != "" {
			if desc != "" {
				desc += " — "
			}
			desc += s.Description
		}
		out = append(out, map[string]any{"name": s.Name, "desc": desc})
	}
	return out
}

// EnumList returns an enum's entries as a docs list with sel marked.
func EnumList(d *decl.Declaration, kind, sel string) []map[string]any {
	var out []map[string]any
	for _, e := range d.Vocabulary.Enums[kind] {
		out = append(out, map[string]any{
			"name": e.Name, "desc": e.Description, "sel": e.Name == sel})
	}
	return out
}

// ExampleValue is the example a composite insert carries.
func ExampleValue(s decl.Slot) string {
	if len(s.Default) > 0 {
		if v, err := strconv.ParseFloat(string(s.Default), 64); err == nil {
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	switch s.Type {
	case "int":
		return "10"
	case "float":
		return "0.35"
	}
	return ""
}

// NumericHint describes a numeric slot's written forms.
func NumericHint(d *decl.Declaration, s decl.Slot) string {
	h := "a number — 50% is a percent, 1/2 a fraction"
	if s.Unit == "px" {
		h += ", 10px is pixels"
	}
	if r := decl.RangeString(s.Range); r != "" {
		h += " — range " + r
	}
	return h + "."
}

func isNameUse(d *decl.Declaration, lt []Token, i int) bool {
	if i == 0 {
		asIdx := -1
		for j, t := range lt {
			if t.Text == "as" {
				asIdx = j
				break
			}
		}
		return !(d.PrimByName(lt[0].Text) != nil && asIdx > 1)
	}
	switch lt[i-1].Text {
	case "use", "sub", "alias", "preset":
		return true
	case "layer":
		return d.PrimByName(lt[i].Text) == nil
	case "as":
		if i-1 <= 2 && d.PrimByName(lt[i].Text) != nil {
			return false
		}
		return true
	}
	return false
}

// NameUses returns every name-position occurrence of a defined name.
func NameUses(d *decl.Declaration, text, name string) []map[string]any {
	toks := Scan(d, text)
	lines := map[int][]Token{}
	for _, t := range toks {
		lines[t.Line] = append(lines[t.Line], t)
	}
	var uses []map[string]any
	for _, lt := range lines {
		for i, t := range lt {
			if t.Text == name && isNameUse(d, lt, i) {
				uses = append(uses, map[string]any{
					"line": t.Line, "col": t.Col,
					"start": t.Start, "end": t.End})
			}
		}
	}
	sort.Slice(uses, func(i, j int) bool {
		return uses[i]["start"].(int) < uses[j]["start"].(int)
	})
	return uses
}

func damerau(a, b string) int {
	m, n := len(a), len(b)
	d := make([][]int, m+1)
	for i := range d {
		d[i] = make([]int, n+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= m; i++ {
		for j := 1; j <= n; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[m][n]
}

// Correction returns the unique near-miss candidate, or "".
func Correction(name string, candidates []string) string {
	if len(name) < 2 {
		return ""
	}
	maxDist := 1
	if len(name) >= 5 {
		maxDist = 2
	}
	best, bestDist, ties := "", 1<<30, 0
	for _, c := range candidates {
		dist := damerau(strings.ToLower(name), strings.ToLower(c))
		if dist < bestDist {
			best, bestDist, ties = c, dist, 1
		} else if dist == bestDist {
			ties++
		}
	}
	if best != "" && bestDist >= 1 && bestDist <= maxDist && ties == 1 {
		return best
	}
	return ""
}

// StepOpts is the host stepping policy (§6.4).
type StepOpts struct {
	Mult            float64
	Coarse          bool
	Step            *float64
	DecimalStep     string // "written" (default) | "fixed"
	IntStep         *float64
	Range           *[2]*float64 // written units; percent points for %
	ReduceFraction  bool
	FractionUnit    *[2]int64
	FractionInteger bool
}

func gcd64(a, b int64) int64 {
	if b == 0 {
		return a
	}
	return gcd64(b, a%b)
}

var stepFractionRe = regexp.MustCompile(`^(-?\d+)\s*/\s*(-?\d+)(%|px|deg|ms|s)?$`)

// StepNumberText steps one numeric literal in its written form.
// Returns "" when the text is not a number or the step does not
// move it (pinned at a range boundary).
func StepNumberText(text string, direction int, opts StepOpts) string {
	mult := opts.Mult
	if mult == 0 {
		mult = 1
		if opts.Coarse {
			mult = 10
		}
	}
	dir := float64(direction)
	if m := stepFractionRe.FindStringSubmatch(text); m != nil {
		num, _ := strconv.ParseInt(m[1], 10, 64)
		den, _ := strconv.ParseInt(m[2], 10, 64)
		unit := m[3]
		if den == 0 {
			return ""
		}
		var n, dd int64
		if opts.FractionUnit != nil {
			un, ud := opts.FractionUnit[0], opts.FractionUnit[1]
			if ud == 0 {
				return ""
			}
			n = num*ud + int64(dir*mult)*un*den
			dd = den * ud
		} else {
			n = num + int64(dir*mult)
			dd = den
		}
		if dd < 0 {
			n, dd = -n, -dd
		}
		if opts.Range != nil {
			if opts.Range[0] != nil {
				lo := int64(math.Ceil(*opts.Range[0]*float64(dd) - 1e-9))
				if n < lo {
					n = lo
				}
			}
			if opts.Range[1] != nil {
				hi := int64(math.Floor(*opts.Range[1]*float64(dd) + 1e-9))
				if n > hi {
					n = hi
				}
			}
		}
		if n*den == num*dd {
			return ""
		}
		if opts.ReduceFraction {
			g := gcd64(abs64(n), dd)
			if g == 0 {
				g = 1
			}
			n, dd = n/g, dd/g
		}
		if opts.FractionInteger && dd == 1 {
			return strconv.FormatInt(n, 10) + unit
		}
		return strconv.FormatInt(n, 10) + "/" + strconv.FormatInt(dd, 10) + unit
	}
	m := numberRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	written, unit := m[1], m[2]
	dec := 0
	if dot := strings.Index(written, "."); dot >= 0 {
		dec = len(written) - dot - 1
	}
	var step float64
	switch {
	case opts.Step != nil:
		step = *opts.Step
	case unit == "%":
		step = mult
	case dec > 0 && opts.DecimalStep == "fixed":
		step = 0.01 * mult
	case dec > 0:
		step = math.Pow(10, -float64(dec)) * mult
	case opts.IntStep != nil:
		step = *opts.IntStep * mult
	default:
		step = mult
	}
	outDec := dec
	if opts.DecimalStep == "fixed" && dec > 0 && outDec < 2 {
		outDec = 2
	}
	if stepText := strconv.FormatFloat(step, 'f', -1, 64); strings.Contains(stepText, ".") {
		if sd := len(stepText) - strings.Index(stepText, ".") - 1; sd > outDec {
			outDec = sd
		}
	}
	cur, _ := strconv.ParseFloat(written, 64)
	round := func(v float64) float64 {
		p := math.Pow(10, float64(max(outDec, 10)))
		return math.Round(v*p) / p
	}
	next := round(cur + dir*step)
	if opts.Range != nil {
		if opts.Range[0] != nil && next < *opts.Range[0] {
			next = *opts.Range[0]
		}
		if opts.Range[1] != nil && next > *opts.Range[1] {
			next = *opts.Range[1]
		}
	}
	next = round(next)
	if next == cur {
		return ""
	}
	var out string
	if outDec > 0 {
		out = strconv.FormatFloat(next, 'f', outDec, 64)
	} else {
		out = strconv.FormatInt(int64(math.Round(next)), 10)
	}
	if strings.HasPrefix(written, ".") || strings.HasPrefix(written, "-.") {
		out = strings.Replace(out, "0.", ".", 1)
		out = strings.Replace(out, "-0.", "-.", 1)
		if strings.HasPrefix(out, ".") || strings.HasPrefix(out, "-.") {
			// already in leading-dot form
		}
	}
	return out + unit
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

var numInTokenRe = regexp.MustCompile(
	`[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:/(?:\d+(?:\.\d+)?|\.\d+))?(?:ms|deg|px|s|%)?`)
var rangePartRe = regexp.MustCompile(`^-?\d+(?:\.\d+)?(?:%|px)?$|^\d+/\d+$`)
var unitSuffixRe = regexp.MustCompile(`(ms|deg|px|s|%)$`)

func rationalOf(numText string) (int64, int64) {
	if slash := strings.Index(numText, "/"); slash >= 0 {
		an, ad := rationalOf(numText[:slash])
		bn, bd := rationalOf(numText[slash+1:])
		if bn == 0 {
			return 0, 1
		}
		n, d := an*bd, ad*bn
		if d < 0 {
			n, d = -n, -d
		}
		g := gcd64(abs64(n), d)
		if g == 0 {
			g = 1
		}
		return n / g, d / g
	}
	t, sign := numText, int64(1)
	if strings.HasPrefix(t, "+") {
		t = t[1:]
	} else if strings.HasPrefix(t, "-") {
		sign, t = -1, t[1:]
	}
	dot := strings.Index(t, ".")
	if dot < 0 {
		v, _ := strconv.ParseInt(t, 10, 64)
		return sign * v, 1
	}
	digits := t[:dot] + t[dot+1:]
	d := int64(math.Pow(10, float64(len(t)-dot-1)))
	v, _ := strconv.ParseInt(digits, 10, 64)
	n := sign * v
	g := gcd64(abs64(n), d)
	if g == 0 {
		g = 1
	}
	return n / g, d / g
}

// NumberSpanAt returns the numeric literal under the caret (§6.4).
func NumberSpanAt(d *decl.Declaration, text string, caret int) map[string]any {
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
			if toks[i].End == caret && strings.ContainsAny(toks[i].Text, "0123456789") {
				tok = &toks[i]
				break
			}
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
	if strings.HasPrefix(tok.Text, `"`) || strings.HasPrefix(tok.Text, "'") ||
		hexColorRe.MatchString(tok.Text) ||
		(strings.HasPrefix(tok.Text, "/") && strings.Index(tok.Text[1:], "/") >= 0) {
		return map[string]any{"found": false}
	}
	rel := caret - tok.Start
	if parts := strings.Split(tok.Text, ".."); len(parts) == 2 &&
		rangePartRe.MatchString(parts[0]) && rangePartRe.MatchString(parts[1]) {
		dots := len(parts[0])
		partMaps := []map[string]any{
			{"text": parts[0], "start": tok.Start, "end": tok.Start + dots},
			{"text": parts[1], "start": tok.Start + dots + 2, "end": tok.End},
		}
		if rel > dots && rel < dots+2 {
			return map[string]any{"found": true, "both": true,
				"start": tok.Start, "end": tok.End, "text": tok.Text,
				"parts": partMaps}
		}
		for _, part := range partMaps {
			if caret >= part["start"].(int) && caret <= part["end"].(int) {
				inner := NumberSpanAt(d, part["text"].(string),
					caret-part["start"].(int))
				inner["start"], inner["end"] = part["start"], part["end"]
				return inner
			}
		}
		return map[string]any{"found": false}
	}
	for _, loc := range numInTokenRe.FindAllStringIndex(tok.Text, -1) {
		start, end := tok.Start+loc[0], tok.Start+loc[1]
		if caret < start || caret > end {
			continue
		}
		hit := tok.Text[loc[0]:loc[1]]
		unit := ""
		if um := unitSuffixRe.FindString(hit); um != "" {
			unit = um
		}
		numText := strings.TrimSuffix(hit, unit)
		fraction := strings.Contains(numText, "/")
		decimals := 0
		if fraction {
			decimals = 2
		} else if dot := strings.Index(numText, "."); dot >= 0 {
			decimals = len(numText) - dot - 1
		}
		rnum, rden := rationalOf(numText)
		var unitNum, unitDen int64 = 0, 1
		if fraction {
			denN, denD := rationalOf(numText[strings.Index(numText, "/")+1:])
			if denN != 0 {
				n, dd := denD, denN
				if dd < 0 {
					n, dd = -n, -dd
				}
				g := gcd64(abs64(n), dd)
				if g == 0 {
					g = 1
				}
				unitNum, unitDen = n/g, dd/g
			}
		}
		form := "decimal"
		if unit == "%" {
			form = "percent"
		} else if fraction {
			form = "fraction"
		}
		value := 0.0
		if rden != 0 {
			value = float64(rnum) / float64(rden)
		}
		var unitAny any
		if unit != "" {
			unitAny = unit
		}
		return map[string]any{
			"found": true, "start": start, "end": end, "text": hit,
			"value": value, "unit": unitAny, "decimals": decimals,
			"fraction": fraction, "form": form,
			"rnum": rnum, "rden": rden,
			"unitNum": unitNum, "unitDen": unitDen, "both": false}
	}
	return map[string]any{"found": false}
}
