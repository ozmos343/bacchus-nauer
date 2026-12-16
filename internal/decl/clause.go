package decl

// clauses, value specs, and definition-binding (spec §16): the
// schema half of slice 2. a clause is declared once and referenced
// by id from statement shapes and prims; a value spec is the typed
// grammar of a clause value or a prim value; a binding declares
// what a shape binds. all additive — a declaration without any of
// it is a slice-1 declaration and generates as before.

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ClauseByID returns the clause or nil.
func (d *Declaration) ClauseByID(id string) *Clause {
	for i := range d.Clauses {
		if d.Clauses[i].ID == id {
			return &d.Clauses[i]
		}
	}
	return nil
}

// Position is the clause's position with the trailing default.
func (c *Clause) PositionOrDefault() string {
	if c.Position == "" {
		return "trailing"
	}
	return c.Position
}

// CardinalityOrDefault is the clause's cardinality, optional default.
func (c *Clause) CardinalityOrDefault() string {
	if c.Cardinality == "" {
		return "optional"
	}
	return c.Cardinality
}

// SpecValues resolves enum values for a value spec.
func (d *Declaration) SpecValues(s *ValueSpec) []string {
	if s == nil {
		return nil
	}
	if len(s.Values) > 0 {
		return s.Values
	}
	if s.ValuesRef != "" {
		var out []string
		for _, e := range d.Vocabulary.Enums[s.ValuesRef] {
			out = append(out, e.Name)
		}
		return out
	}
	return nil
}

var valueKinds = map[string]bool{
	"scalar": true, "enum": true, "duration-mode": true,
	"coord-pair": true, "range": true, "tuple-range": true,
	"axis-ranges": true, "sequence": true, "alternatives": true,
	"string": true, "regex-or-string": true, "target": true,
}

// checkClauses validates clauses, prim values/clause refs, shape
// clause refs/order, and bindings. primNames is the declared prim
// set from the main check pass.
func (d *Declaration) checkClauses(add func(string, ...any), primNames map[string]bool) {
	clauseIDs := map[string]bool{}
	for _, c := range d.Clauses {
		where := fmt.Sprintf("clause %q", c.ID)
		if c.ID == "" {
			add("clause with empty id")
			continue
		}
		if clauseIDs[c.ID] {
			add("%s: duplicate id", where)
		}
		clauseIDs[c.ID] = true
		if c.Name == "" {
			add("%s: name required", where)
		}
		if c.Description == "" {
			add("%s: description required (undocumented vocabulary rots)", where)
		}
		if c.Example == "" {
			add("%s: example required (undocumented vocabulary rots)", where)
		}
		leadSeen := map[string]bool{}
		for _, lead := range c.Lead {
			if lead == "" {
				add("%s: empty lead word", where)
			}
			if leadSeen[lead] {
				add("%s: duplicate lead %q", where, lead)
			}
			leadSeen[lead] = true
		}
		switch c.Cardinality {
		case "", "optional", "required", "repeatable", "one-or-more":
		default:
			add("%s: cardinality %q, want optional|required|repeatable|one-or-more",
				where, c.Cardinality)
		}
		switch c.Position {
		case "", "trailing", "prefix", "value":
		default:
			add("%s: position %q, want trailing|prefix|value", where, c.Position)
		}
		for _, ctx := range c.Contexts {
			if len(d.Contexts) > 0 {
				if _, ok := d.Contexts[ctx]; !ok {
					add("%s: context %q is not a declared context", where, ctx)
				}
			}
		}
		for _, p := range c.Prims {
			if !primNames[p] {
				add("%s: prims restriction %q is not a declared prim", where, p)
			}
		}
		if c.Value != nil {
			d.checkValueSpec(add, where+" value", c.Value, 0)
		}
	}

	referenced := map[string]bool{}
	checkRefs := func(where string, refs []string) {
		refSeen := map[string]bool{}
		for _, ref := range refs {
			if !clauseIDs[ref] {
				add("%s: clause %q is not declared", where, ref)
			}
			if refSeen[ref] {
				add("%s: clause %q referenced twice", where, ref)
			}
			refSeen[ref] = true
			referenced[ref] = true
		}
	}
	for _, p := range d.Vocabulary.Prims {
		checkRefs(fmt.Sprintf("prim %q", p.Name), p.Clauses)
		if p.Value != nil {
			d.checkValueSpec(add, fmt.Sprintf("prim %q value", p.Name), p.Value, 0)
			d.checkValueUnits(add, p)
		}
	}
	for _, s := range d.StatementShapes {
		where := fmt.Sprintf("statementShape %q", s.ID)
		checkRefs(where, s.Clauses)
		switch s.ClauseOrder {
		case "", "any", "declared":
		default:
			add("%s: clauseOrder %q, want any|declared", where, s.ClauseOrder)
		}
		if s.ClauseOrder != "" && len(s.Clauses) == 0 {
			add("%s: clauseOrder without clauses", where)
		}
		if s.Binding != nil {
			d.checkBinding(add, where, s)
		}
	}
	for _, c := range d.Clauses {
		if c.ID != "" && !referenced[c.ID] {
			add("clause %q: referenced by no shape or prim (dead declaration)", c.ID)
		}
	}
}

func (d *Declaration) checkBinding(add func(string, ...any), where string, s Shape) {
	b := s.Binding
	if b.Kind == "" {
		add("%s: binding.kind required", where)
	}
	// legacy binds "definition" is the generic category a binding
	// refines; any other legacy value must agree on kind.
	if s.Binds != "" && s.Binds != "definition" && b.Kind != "" && s.Binds != b.Kind {
		add("%s: binds %q disagrees with binding.kind %q", where, s.Binds, b.Kind)
	}
	switch b.NameForm {
	case "", "quoted", "bare", "sigil":
	default:
		add("%s: binding.nameForm %q, want quoted|bare|sigil", where, b.NameForm)
	}
	switch b.NamePosition {
	case "", "after-keyword", "name-first", "after-as":
	default:
		add("%s: binding.namePosition %q, want after-keyword|name-first|after-as",
			where, b.NamePosition)
	}
	switch b.Scope {
	case "", "file", "body", "block":
	default:
		add("%s: binding.scope %q, want file|body|block", where, b.Scope)
	}
	switch b.Order {
	case "", "define-before-use", "forward-refs":
	default:
		add("%s: binding.order %q, want define-before-use|forward-refs", where, b.Order)
	}
	refSeen := map[string]bool{}
	for _, ref := range b.ReferencedBy {
		if ref == "" {
			add("%s: binding.referencedBy has an empty entry", where)
		}
		if refSeen[ref] {
			add("%s: binding.referencedBy duplicates %q", where, ref)
		}
		refSeen[ref] = true
	}
}

// checkValueSpec validates one value spec recursively. the kind
// list is closed (§16.3); each kind checks the fields it owns and
// refuses fields that belong to other kinds where confusion is
// likely (a scalar inside a string spec is a declaration bug).
func (d *Declaration) checkValueSpec(add func(string, ...any), where string, s *ValueSpec, depth int) {
	if depth > 8 {
		add("%s: value spec nested too deep", where)
		return
	}
	if !valueKinds[s.Kind] {
		add("%s: unknown value kind %q", where, s.Kind)
		return
	}
	leadSeen := map[string]bool{}
	for _, lead := range s.Lead {
		if lead == "" || leadSeen[lead] {
			add("%s: bad lead %q", where, lead)
		}
		leadSeen[lead] = true
	}
	if s.ValuesRef != "" {
		if _, ok := d.Vocabulary.Enums[s.ValuesRef]; !ok {
			add("%s: valuesRef %q not in vocabulary.enums", where, s.ValuesRef)
		}
	}
	if s.Step != nil && *s.Step <= 0 {
		add("%s: step must be positive", where)
	}
	if s.Range != nil && s.Range.Min != nil && s.Range.Max != nil &&
		*s.Range.Min > *s.Range.Max {
		add("%s: range min > max", where)
	}
	if s.Unit != "" && len(s.Units) > 0 {
		add("%s: unit and units both declared; pick one", where)
	}
	switch s.Kind {
	case "scalar":
		if !slotTypes[s.Type] {
			add("%s: scalar type %q is not a slot type", where, s.Type)
		}
		if s.Type == "enum" && len(s.Values) == 0 && s.ValuesRef == "" {
			add("%s: enum scalar needs values or valuesRef", where)
		}
		if s.Percent && s.Type != "float" && s.Type != "int" {
			add("%s: percent only on numeric scalars", where)
		}
		if s.Scalar != nil || len(s.Components) > 0 || len(s.Parts) > 0 ||
			len(s.Alternatives) > 0 || len(s.Axes) > 0 {
			add("%s: scalar spec carries nested-spec fields", where)
		}
	case "enum":
		if len(s.Values) == 0 && s.ValuesRef == "" {
			add("%s: enum value needs values or valuesRef", where)
		}
		if len(s.Default) > 0 {
			var def string
			if err := json.Unmarshal(s.Default, &def); err == nil {
				found := false
				for _, v := range d.SpecValues(s) {
					if v == def {
						found = true
					}
				}
				if !found && len(d.SpecValues(s)) > 0 {
					add("%s: default %q is not one of the enum values", where, def)
				}
			}
		}
	case "duration-mode":
		if s.Unit != "" && s.Unit != "s" && s.Unit != "ms" {
			add("%s: duration-mode unit %q, want s|ms", where, s.Unit)
		}
	case "coord-pair":
		if len(s.Components) != 2 {
			add("%s: coord-pair needs exactly two components, got %d",
				where, len(s.Components))
		}
		for i := range s.Components {
			comp := &s.Components[i]
			if comp.Kind != "scalar" {
				add("%s: coord-pair component %d is %q, want scalar",
					where, i, comp.Kind)
			}
			d.checkValueSpec(add, fmt.Sprintf("%s component %d", where, i), comp, depth+1)
		}
	case "range", "tuple-range":
		if s.Scalar == nil {
			add("%s: %s needs a scalar spec", where, s.Kind)
		} else {
			if s.Scalar.Kind != "scalar" {
				add("%s: %s scalar is %q, want scalar", where, s.Kind, s.Scalar.Kind)
			}
			d.checkValueSpec(add, where+" scalar", s.Scalar, depth+1)
		}
	case "axis-ranges":
		if len(s.Axes) == 0 {
			add("%s: axis-ranges needs axes", where)
		}
		axisSeen := map[string]bool{}
		for _, axis := range s.Axes {
			if axis == "" || axisSeen[axis] {
				add("%s: bad axis %q", where, axis)
			}
			axisSeen[axis] = true
		}
		if s.Scalar == nil {
			add("%s: axis-ranges needs a scalar spec", where)
		} else {
			if s.Scalar.Kind != "scalar" {
				add("%s: axis-ranges scalar is %q, want scalar", where, s.Scalar.Kind)
			}
			d.checkValueSpec(add, where+" scalar", s.Scalar, depth+1)
		}
	case "sequence":
		if len(s.Parts) == 0 {
			add("%s: sequence needs parts", where)
		}
		for i, part := range s.Parts {
			pwhere := fmt.Sprintf("%s part %d", where, i)
			if (part.Literal == "") == (part.Value == nil) {
				add("%s: exactly one of literal|value required", pwhere)
			}
			if len(part.Choices) > 0 && part.Literal == "" {
				add("%s: choices need a literal part", pwhere)
			}
			choiceSeen := map[string]bool{}
			for _, choice := range part.Choices {
				if choice == "" || choiceSeen[choice] {
					add("%s: bad choice %q", pwhere, choice)
				}
				choiceSeen[choice] = true
			}
			if part.Value != nil {
				d.checkValueSpec(add, pwhere+" value", part.Value, depth+1)
			}
		}
	case "alternatives":
		if len(s.Alternatives) < 2 {
			add("%s: alternatives needs at least two alternatives", where)
		}
		altLeads := map[string]bool{}
		for i := range s.Alternatives {
			alt := &s.Alternatives[i]
			for _, lead := range alt.Lead {
				if altLeads[lead] {
					add("%s: alternative lead %q declared twice", where, lead)
				}
				altLeads[lead] = true
			}
			d.checkValueSpec(add, fmt.Sprintf("%s alternative %d", where, i), alt, depth+1)
		}
	case "string", "regex-or-string", "target":
		if s.Scalar != nil || len(s.Components) > 0 || len(s.Parts) > 0 ||
			len(s.Alternatives) > 0 {
			add("%s: %s spec carries nested-spec fields", where, s.Kind)
		}
	}
}

// checkValueUnits compares a prim value's scalar units against its
// slots where the slot names follow a from/to pattern (x0/x1,
// a_from/a_to, from/to): the surface grammar and the internal
// model must not contradict on units (§16.4). silent otherwise.
func (d *Declaration) checkValueUnits(add func(string, ...any), p Prim) {
	slotUnits := map[string]bool{}
	byName := map[string]Slot{}
	for _, s := range p.Slots {
		byName[s.Name] = s
	}
	for _, s := range p.Slots {
		var pair string
		switch {
		case strings.HasSuffix(s.Name, "0"):
			pair = strings.TrimSuffix(s.Name, "0") + "1"
		case strings.HasSuffix(s.Name, "_from"):
			pair = strings.TrimSuffix(s.Name, "_from") + "_to"
		case s.Name == "from":
			pair = "to"
		default:
			continue
		}
		if other, ok := byName[pair]; ok {
			if s.Unit != "" {
				slotUnits[s.Unit] = true
			}
			if other.Unit != "" {
				slotUnits[other.Unit] = true
			}
		}
	}
	if len(slotUnits) == 0 {
		return
	}
	var walk func(s *ValueSpec)
	walk = func(s *ValueSpec) {
		if s == nil {
			return
		}
		if s.Kind == "scalar" {
			units := s.Units
			if s.Unit != "" {
				units = []string{s.Unit}
			}
			for _, unit := range units {
				if !slotUnits[unit] {
					add("prim %q value: unit %q contradicts slot units %s",
						p.Name, unit, strings.Join(sortedBoolKeys(slotUnits), ", "))
				}
			}
		}
		walk(s.Scalar)
		for i := range s.Alternatives {
			walk(&s.Alternatives[i])
		}
		for _, part := range s.Parts {
			walk(part.Value)
		}
		// coord-pair components are clause territory (pivot/offset),
		// not the prim value's from/to span; not compared here.
	}
	walk(p.Value)
}

func sortedBoolKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// RenderValueSpec renders a value spec as one docs line, derived
// from the structured fields (§5: display forms are derived).
func (d *Declaration) RenderValueSpec(s *ValueSpec) string {
	if s == nil {
		return ""
	}
	switch s.Kind {
	case "scalar":
		bits := []string{s.Type}
		if s.Unit != "" {
			bits = append(bits, "unit "+s.Unit)
		}
		if len(s.Units) > 0 {
			bits = append(bits, "unit "+strings.Join(s.Units, "|"))
		}
		if r := RangeString(s.Range); r != "" {
			bits = append(bits, "range "+r)
		}
		if s.Percent {
			bits = append(bits, "accepts %")
		}
		if len(s.Default) > 0 && string(s.Default) != "null" {
			bits = append(bits, "default "+strings.Trim(string(s.Default), `"`))
		}
		return strings.Join(bits, ", ")
	case "enum":
		out := "one of " + strings.Join(d.SpecValues(s), ", ")
		if s.Bare {
			out += " (bare, or after the lead)"
		}
		if len(s.Default) > 0 {
			out += ", default " + strings.Trim(string(s.Default), `"`)
		}
		return out
	case "duration-mode":
		out := "duration-mode: <d> [fixed|stretch], stretch [fraction], " +
			"over <d>|fixed|stretch [fraction]"
		if len(s.Default) > 0 {
			out += ", default " + strings.Trim(string(s.Default), `"`)
		}
		return out
	case "coord-pair":
		var comps []string
		for i := range s.Components {
			comps = append(comps, d.RenderValueSpec(&s.Components[i]))
		}
		return "coord-pair (" + strings.Join(comps, "; ") + ")"
	case "range":
		return "range: " + d.RenderValueSpec(s.Scalar) + " -> same"
	case "tuple-range":
		return "tuple-range: (" + d.RenderValueSpec(s.Scalar) +
			", same) -> (same, same)"
	case "axis-ranges":
		return "axis-ranges " + strings.Join(s.Axes, "|") + ": " +
			d.RenderValueSpec(s.Scalar) + " -> same, per axis"
	case "sequence":
		var parts []string
		for _, part := range s.Parts {
			var text string
			if part.Literal != "" {
				text = part.Literal
				if len(part.Choices) > 0 {
					text += " [" + strings.Join(part.Choices, "|") + "]"
				}
			} else {
				text = "<" + d.RenderValueSpec(part.Value) + ">"
			}
			if part.Optional {
				text = "[" + text + "]"
			}
			parts = append(parts, text)
		}
		return "sequence: " + strings.Join(parts, " ")
	case "alternatives":
		var alts []string
		for i := range s.Alternatives {
			alt := &s.Alternatives[i]
			text := d.RenderValueSpec(alt)
			if alt.Name != "" {
				text = alt.Name + " (" + text + ")"
			}
			alts = append(alts, text)
		}
		return "alternatives: " + strings.Join(alts, " | ")
	case "string":
		if s.Bare {
			return "bare name"
		}
		return "quoted string"
	case "regex-or-string":
		return "quoted string or /regex/"
	case "target":
		return "target address (host addressing grammar)"
	}
	return s.Kind
}

// ClauseDoc is the one-line docs form of a clause: description,
// example, and the rendered value spec.
func (d *Declaration) ClauseDoc(c *Clause) string {
	doc := c.Description + " — e.g. " + c.Example
	if c.Value != nil {
		doc += " (" + d.RenderValueSpec(c.Value) + ")"
	}
	return doc
}
