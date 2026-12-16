package gen

// llm prompt + help tool data (spec §4.11/§5) and the consumer
// registry projection (§4.12). the prompt renders what the hand
// builder prompts carried — full descriptions, declared guide/rules
// prose with vocabulary expansions — from the declaration alone;
// product policy stays in the host builder.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	strconvPkg "strconv"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

var promptExpansion = regexp.MustCompile(`\{\{([^}]+)\}\}`)

// expandPrompt renders {{version}} / {{prims}} / {{keywords}} /
// {{enums:<kind>[:pipe]}} / {{catalog:<name>[:pipe]}} in declared
// prompt prose, declaration order. unknown expansions fail loudly.
func expandPrompt(d *decl.Declaration, text string) (string, error) {
	var expandErr error
	out := promptExpansion.ReplaceAllStringFunc(text, func(m string) string {
		inner := promptExpansion.FindStringSubmatch(m)[1]
		joiner := ", "
		if strings.HasSuffix(inner, ":pipe") {
			inner = strings.TrimSuffix(inner, ":pipe")
			joiner = " | "
		}
		switch {
		case inner == "version":
			return d.Language.Version
		case inner == "prims":
			var names []string
			for _, p := range d.Vocabulary.Prims {
				names = append(names, p.Name)
			}
			return strings.Join(names, joiner)
		case inner == "keywords":
			var names []string
			for _, k := range d.Keywords {
				names = append(names, k.Name)
			}
			return strings.Join(names, joiner)
		case inner == "clauses":
			var names []string
			for _, c := range d.Clauses {
				names = append(names, c.ID)
			}
			return strings.Join(names, joiner)
		case strings.HasPrefix(inner, "enums:"):
			kind := strings.TrimPrefix(inner, "enums:")
			entries, ok := d.Vocabulary.Enums[kind]
			if !ok {
				expandErr = fmt.Errorf("prompt expansion %s: %q is not a declared enums kind", m, kind)
				return m
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name)
			}
			return strings.Join(names, joiner)
		case strings.HasPrefix(inner, "catalog:"):
			name := strings.TrimPrefix(inner, "catalog:")
			for _, c := range d.Vocabulary.Catalogs {
				if c.Name == name {
					return strings.Join(c.Entries, joiner)
				}
			}
			expandErr = fmt.Errorf("prompt expansion %s: %q is not a declared catalog", m, name)
			return m
		default:
			expandErr = fmt.Errorf("prompt expansion %s: unknown (want version|prims|keywords|clauses|enums:<kind>|catalog:<name>, optional :pipe)", m)
			return m
		}
	})
	return out, expandErr
}

// defaultText renders a slot default the way the dsl spells it:
// strings bare, bools lowercase, numbers as declared.
func defaultText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	default:
		return string(raw)
	}
}

// slotText is one slot, compact: name (default, range, values,
// % note) — description. shared by the prompt and help topics, so
// the two cannot drift.
func slotText(d *decl.Declaration, s decl.Slot) string {
	part := s.Name + " (default " + defaultText(s.Default)
	if r := decl.RangeString(s.Range); r != "" {
		part += ", " + r
	}
	if s.Unit != "" {
		part += ", unit " + s.Unit
	}
	if vals := d.SlotValues(s); len(vals) > 0 {
		part += ", one of " + strings.Join(vals, ", ")
	}
	if s.Percent {
		part += ", accepts % (60% = 0.6, checked against the range)"
	}
	part += ") — " + s.Description
	if s.Hint != "" {
		part += " (" + s.Hint + ")"
	}
	return part
}

// primText is one prim's prompt/help entry, in the declared style.
func primText(d *decl.Declaration, p decl.Prim) string {
	name := p.Name
	if len(p.Aliases) > 0 {
		name += " (alias " + strings.Join(p.Aliases, ", ") + ")"
	}
	line := "- " + name + ": " + p.Description
	style := "slots"
	if d.Prompt != nil && d.Prompt.PrimStyle != "" {
		style = d.Prompt.PrimStyle
	}
	if style == "slots" && len(p.Slots) > 0 {
		var slots []string
		for _, s := range p.Slots {
			slots = append(slots, slotText(d, s))
		}
		line += " Params: " + strings.Join(slots, "; ")
	}
	if p.Value != nil {
		line += " Value: " + d.RenderValueSpec(p.Value)
		if p.Value.Example != "" {
			line += " e.g. " + p.Value.Example
		}
		line += "."
	}
	for _, ref := range p.Clauses {
		if c := d.ClauseByID(ref); c != nil {
			line += " Clause " + c.ID + " (" + c.PositionOrDefault() + "): " +
				d.ClauseDoc(c) + "."
		}
	}
	if d.Prompt != nil {
		if def, ok := d.Prompt.PrimDefaults[p.Name]; ok {
			line += " (default " + def + ")"
		}
		if ex, ok := d.Prompt.PrimExamples[p.Name]; ok {
			line += " e.g. " + ex
		}
	}
	return line
}

// LLMPrompt renders the generated prompt text (§4.11).
func LLMPrompt(d *decl.Declaration) (string, error) {
	var b strings.Builder
	b.WriteString("# " + d.Stamp() + "\n")
	intro := ""
	if d.Prompt != nil {
		intro = d.Prompt.Intro
	}
	if intro == "" {
		intro = "you write " + d.Language.Name + " dsl (version " +
			d.Language.Version + ")."
	}
	intro, err := expandPrompt(d, intro)
	if err != nil {
		return "", err
	}
	b.WriteString(intro + "\n\n")
	if d.Docs.Syntax != "" {
		b.WriteString(d.Docs.Syntax + "\n\n")
	}
	if d.Prompt != nil && d.Prompt.Guide != "" {
		guide, err := expandPrompt(d, d.Prompt.Guide)
		if err != nil {
			return "", err
		}
		b.WriteString(guide + "\n\n")
	}
	enumsFull := d.Prompt != nil && d.Prompt.Enums == "full"
	for _, kind := range sortedKeys(d.Vocabulary.Enums) {
		entries := d.Vocabulary.Enums[kind]
		described := false
		for _, e := range entries {
			if e.Description != "" {
				described = true
			}
		}
		if enumsFull && described {
			b.WriteString(strings.ToUpper(kind) + " (name: what it does):\n")
			for _, e := range entries {
				b.WriteString("- " + e.Name)
				if e.Description != "" {
					b.WriteString(": " + e.Description)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		} else {
			var names []string
			for _, e := range entries {
				names = append(names, e.Name)
			}
			b.WriteString(kind + ": " + strings.Join(names, ", ") + "\n")
		}
	}
	if len(d.Vocabulary.Enums) > 0 && !enumsFull {
		b.WriteString("\n")
	}
	style := "slots"
	if d.Prompt != nil && d.Prompt.PrimStyle != "" {
		style = d.Prompt.PrimStyle
	}
	if style == "slots" {
		b.WriteString("PRIMS (name: what it does; parameters with defaults and ranges):\n")
	} else {
		b.WriteString("PRIMS (name: what it does; one syntax example each):\n")
	}
	for _, p := range d.Vocabulary.Prims {
		b.WriteString(primText(d, p) + "\n")
	}
	b.WriteString("\n")
	if len(d.Clauses) > 0 {
		b.WriteString("CLAUSES (declared clause list; trailing clauses ride " +
			"the prim line's comma list in the shape's clause order, " +
			"prefix clauses come before the value):\n")
		for _, c := range d.Clauses {
			cc := c
			b.WriteString("- " + c.ID + " (" + cc.PositionOrDefault() + ", " +
				cc.CardinalityOrDefault() + "): " + d.ClauseDoc(&cc) + "\n")
		}
		b.WriteString("\n")
	}
	if len(d.Keywords) > 0 {
		if d.Prompt != nil && d.Prompt.Keywords == "full" {
			b.WriteString("KEYWORDS (syntax words, with their meaning):\n")
			for _, k := range d.Keywords {
				b.WriteString("- " + k.Name + ": " + k.Description)
				if k.Usage != "" {
					b.WriteString(" e.g. " + k.Usage)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		} else {
			var names []string
			for _, k := range d.Keywords {
				names = append(names, k.Name)
			}
			b.WriteString("keywords: " + strings.Join(names, ", ") + "\n\n")
		}
	}
	if d.Prompt != nil && d.Prompt.Rules != "" {
		rules, err := expandPrompt(d, d.Prompt.Rules)
		if err != nil {
			return "", err
		}
		b.WriteString(rules + "\n")
	}
	return b.String(), nil
}

// helpTopics is the dsl_help lookup table: topic -> text. prims win
// over enum entries over keywords over shapes over catalogs, the
// precedence the hand help tools used.
func helpTopics(d *decl.Declaration) map[string]string {
	topics := map[string]string{}
	put := func(topic, text string) {
		if _, taken := topics[topic]; !taken {
			topics[topic] = text
		}
	}
	for _, p := range d.Vocabulary.Prims {
		text := primText(d, p)
		put(p.Name, text)
		for _, a := range p.Aliases {
			put(a, text)
		}
	}
	for _, kind := range sortedKeys(d.Vocabulary.Enums) {
		entries := d.Vocabulary.Enums[kind]
		var names []string
		for _, e := range entries {
			names = append(names, e.Name)
		}
		for _, e := range entries {
			if e.Description != "" {
				put(e.Name, kind+" "+e.Name+": "+e.Description)
			} else {
				put(e.Name, kind+" "+e.Name+" — one of "+
					strings.Join(names, ", "))
			}
		}
	}
	for _, k := range d.Keywords {
		text := k.Name + ": " + k.Description
		if k.Usage != "" {
			text += " e.g. " + k.Usage
		}
		put(k.Name, text)
	}
	for _, s := range d.StatementShapes {
		text := s.ID
		if s.Docs.Description != "" {
			text += ": " + s.Docs.Description
		}
		example := s.Docs.Example
		if example == "" {
			example = s.Spelling.Example
		}
		if example != "" {
			text += " e.g. " + example
		}
		put(s.ID, text)
	}
	for _, c := range d.Vocabulary.Catalogs {
		text := "catalog " + c.Name + ": resolution " + c.Resolution +
			", unknown names " + c.Unknown
		if len(c.Entries) > 0 {
			text += ". entries: " + strings.Join(c.Entries, ", ")
		}
		put(c.Name, text)
	}
	for _, c := range d.Clauses {
		cc := c
		text := "clause " + c.ID + " (" + cc.PositionOrDefault() + ", " +
			cc.CardinalityOrDefault() + "): " + d.ClauseDoc(&cc)
		// clause:<id> always resolves; the bare id/name/leads fill
		// only unclaimed topics, so a keyword topic (on, ease)
		// keeps its meaning and the clause stays reachable.
		topics["clause:"+c.ID] = text
		put(c.ID, text)
		put(c.Name, text)
		for _, lead := range c.Lead {
			put(lead, text)
		}
	}
	return topics
}

func llmHelp(d *decl.Declaration) string {
	payload := map[string]any{
		"generated_from":   d.Stamp(),
		"declaration_hash": d.Hash,
		"hash":             d.Hash,
		"language":         d.Language.Name,
		"topics":           helpTopics(d),
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return string(b) + "\n"
}

// registryPayload renders registry.json: the declared consumer
// projection (§4.12) when the declaration carries one, else the
// declaration-shaped projection. stamp fields ride along either way.
func registryPayload(d *decl.Declaration) (string, error) {
	hooks, prims := d.HookCount()
	payload := map[string]any{
		"generated_from":   d.Stamp(),
		"declaration_hash": d.Hash,
		"language":         d.Language,
		"hash":             d.Hash,
		"hookCount":        hooks,
		"primCount":        prims,
	}
	if len(d.Clauses) > 0 {
		payload["clauses"] = d.Clauses
		payload["clauseCount"] = len(d.Clauses)
	}
	if d.Registry == nil {
		payload["prims"] = d.Vocabulary.Prims
		payload["enums"] = d.Vocabulary.Enums
		payload["catalogs"] = d.Vocabulary.Catalogs
		payload["keywords"] = d.Keywords
		payload["contexts"] = d.Contexts
		payload["statementShapes"] = d.StatementShapes
		b, _ := json.MarshalIndent(payload, "", "  ")
		return string(b) + "\n", nil
	}
	r := d.Registry
	primsKey := r.PrimsKey
	if primsKey == "" {
		primsKey = "prims"
	}
	slotsKey := r.SlotsKey
	if slotsKey == "" {
		slotsKey = "slots"
	}
	var projected []any
	for _, p := range d.Vocabulary.Prims {
		slots := []any{}
		for _, s := range p.Slots {
			slot := map[string]any{
				"name":        s.Name,
				"type":        s.Type,
				"description": s.Description,
			}
			if len(s.Default) > 0 {
				var v any
				if err := json.Unmarshal(s.Default, &v); err != nil {
					return "", fmt.Errorf("registry projection: prim %q slot %q default: %w", p.Name, s.Name, err)
				}
				slot["default"] = v
			}
			if rng := decl.RangeString(s.Range); rng != "" {
				slot["range"] = rng
			}
			if vals := d.SlotValues(s); len(vals) > 0 {
				slot["values"] = vals
			}
			if s.Percent {
				slot["percent"] = true
			}
			slots = append(slots, slot)
		}
		projected = append(projected, map[string]any{
			"name":        p.Name,
			"description": p.Description,
			slotsKey:      slots,
		})
	}
	payload[primsKey] = projected
	// deterministic enum/catalog projection order is irrelevant to
	// json consumers (map keys marshal sorted), but iterate sorted
	// so error paths are stable too.
	kinds := make([]string, 0, len(r.Enums))
	for kind := range r.Enums {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		proj := r.Enums[kind]
		entries := d.Vocabulary.Enums[kind]
		if proj.Form == "names" {
			names := []string{}
			for _, e := range entries {
				names = append(names, e.Name)
			}
			payload[proj.Key] = names
		} else {
			list := []any{}
			for _, e := range entries {
				entry := map[string]any{"name": e.Name}
				if e.Description != "" {
					entry["description"] = e.Description
				}
				list = append(list, entry)
			}
			payload[proj.Key] = list
		}
	}
	catalogNames := make([]string, 0, len(r.Catalogs))
	for name := range r.Catalogs {
		catalogNames = append(catalogNames, name)
	}
	sort.Strings(catalogNames)
	for _, name := range catalogNames {
		for _, c := range d.Vocabulary.Catalogs {
			if c.Name == name {
				entries := c.Entries
				if entries == nil {
					entries = []string{}
				}
				payload[r.Catalogs[name].Key] = entries
			}
		}
	}
	if r.KeywordsKey != "" {
		keywords := []any{}
		for _, k := range d.Keywords {
			kw := map[string]any{
				"name":        k.Name,
				"description": k.Description,
			}
			if k.Usage != "" {
				kw["usage"] = k.Usage
			}
			keywords = append(keywords, kw)
		}
		payload[r.KeywordsKey] = keywords
	}
	if r.SyntaxKey != "" {
		payload[r.SyntaxKey] = d.Docs.Syntax
	}
	if r.VersionKey != "" {
		if r.VersionForm == "int" {
			v, err := strconvPkg.Atoi(d.Language.Version)
			if err != nil {
				return "", fmt.Errorf("registry projection: versionForm int but language.version %q is not an integer", d.Language.Version)
			}
			payload[r.VersionKey] = v
		} else {
			payload[r.VersionKey] = d.Language.Version
		}
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return string(b) + "\n", nil
}
