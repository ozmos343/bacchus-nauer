// package decl is the bacchus-nauer declaration schema (spec §4):
// a language's vocabulary declared as data, validated before any
// generator runs. unknown fields are errors, not ignored.
package decl

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

const SchemaVersion = 1
const GeneratorVersion = "0.3.0"

type Declaration struct {
	Bacchus         int                `json:"bacchus"`
	Language        Language           `json:"language"`
	Vocabulary      Vocabulary         `json:"vocabulary"`
	Clauses         []Clause           `json:"clauses,omitempty"`
	Keywords        []Keyword          `json:"keywords,omitempty"`
	Contexts        map[string]Context `json:"contexts,omitempty"`
	StatementShapes []Shape            `json:"statementShapes,omitempty"`
	Definitions     Definitions        `json:"definitions"`
	Reuse           Reuse              `json:"reuse"`
	Validate        Validate           `json:"validate"`
	Docs            Docs               `json:"docs,omitempty"`
	Editor          *Editor            `json:"editor,omitempty"`
	Prompt          *Prompt            `json:"prompt,omitempty"`
	Registry        *Registry          `json:"registry,omitempty"`

	Raw  []byte `json:"-"`
	Hash string `json:"-"`
}

type Language struct {
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	FileExtensions []string `json:"fileExtensions,omitempty"`
	Comment        string   `json:"comment,omitempty"`
}

type Vocabulary struct {
	Prims    []Prim             `json:"prims"`
	Enums    map[string][]Entry `json:"enums,omitempty"`
	Catalogs []Catalog          `json:"catalogs,omitempty"`
}

type Prim struct {
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	Aliases      []string   `json:"aliases,omitempty"`
	Contexts     []string   `json:"contexts,omitempty"`
	ValueGrammar string     `json:"valueGrammar,omitempty"`
	Value        *ValueSpec `json:"value,omitempty"`
	Clauses      []string   `json:"clauses,omitempty"`
	Slots        []Slot     `json:"slots,omitempty"`
}

// Clause is a named, typed, optionally-led unit of surface syntax
// attaching to a statement shape or a prim (spec §16.2). declared
// once at top level, referenced by id from shapes and prims, so a
// clause shared by every prim is declared once, not copied per prim.
type Clause struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Example     string     `json:"example"`
	Lead        []string   `json:"lead,omitempty"`
	Value       *ValueSpec `json:"value,omitempty"`
	Cardinality string     `json:"cardinality,omitempty"` // optional (default) | required | repeatable | one-or-more
	Position    string     `json:"position,omitempty"`    // trailing (default) | prefix | value
	Contexts    []string   `json:"contexts,omitempty"`
	Prims       []string   `json:"prims,omitempty"`
}

// ValueSpec is the typed grammar of one clause value or one prim
// value (spec §16.3). kinds are deliberately small and closed; a
// new kind is a schema conversation, not an escape hatch.
type ValueSpec struct {
	Kind         string          `json:"kind"`
	Name         string          `json:"name,omitempty"`
	Description  string          `json:"description,omitempty"`
	Example      string          `json:"example,omitempty"`
	Lead         []string        `json:"lead,omitempty"`
	Type         string          `json:"type,omitempty"` // scalar: slot type (§4.3)
	Unit         string          `json:"unit,omitempty"`
	Units        []string        `json:"units,omitempty"` // scalar: any of these units (coord components)
	Range        *Range          `json:"range,omitempty"`
	Percent      bool            `json:"percent,omitempty"`
	Step         *float64        `json:"step,omitempty"`
	Default      json.RawMessage `json:"default,omitempty"`
	Values       []string        `json:"values,omitempty"`
	ValuesRef    string          `json:"valuesRef,omitempty"`
	Bare         bool            `json:"bare,omitempty"` // enum/string value may stand without a lead/quote
	Scalar       *ValueSpec      `json:"scalar,omitempty"`
	Components   []ValueSpec     `json:"components,omitempty"`   // coord-pair: exactly two scalars
	Axes         []string        `json:"axes,omitempty"`         // axis-ranges
	Parts        []ValuePart     `json:"parts,omitempty"`        // sequence
	Alternatives []ValueSpec     `json:"alternatives,omitempty"` // alternatives
}

// ValuePart is one part of a sequence value spec: a literal word
// (optionally followed by one of Choices, itself optional) or a
// nested value spec. Optional parts may be omitted whole.
type ValuePart struct {
	Literal  string     `json:"literal,omitempty"`
	Choices  []string   `json:"choices,omitempty"`
	Value    *ValueSpec `json:"value,omitempty"`
	Optional bool       `json:"optional,omitempty"`
}

type Slot struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Description string          `json:"description"`
	Default     json.RawMessage `json:"default,omitempty"`
	Required    bool            `json:"required,omitempty"`
	Range       *Range          `json:"range,omitempty"`
	Unit        string          `json:"unit,omitempty"`
	Percent     bool            `json:"percent,omitempty"`
	Step        *float64        `json:"step,omitempty"`
	Hint        string          `json:"hint,omitempty"`
	Advanced    bool            `json:"advanced,omitempty"`
	Values      []string        `json:"values,omitempty"`
	ValuesRef   string          `json:"valuesRef,omitempty"`
}

type Range struct {
	Min          *float64 `json:"min,omitempty"`
	Max          *float64 `json:"max,omitempty"`
	MinExclusive bool     `json:"minExclusive,omitempty"`
	MaxExclusive bool     `json:"maxExclusive,omitempty"`
}

type Entry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type Catalog struct {
	Name       string   `json:"name"`
	Resolution string   `json:"resolution"`
	Unknown    string   `json:"unknown"`
	Entries    []string `json:"entries,omitempty"`
	Open       bool     `json:"open,omitempty"`
}

type Keyword struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Usage       string   `json:"usage,omitempty"`
	Contexts    []string `json:"contexts,omitempty"`
	SynonymOf   string   `json:"synonymOf,omitempty"`
	Preferred   *bool    `json:"preferred,omitempty"`
}

type Context struct {
	Statements []string        `json:"statements,omitempty"`
	Prims      json.RawMessage `json:"prims,omitempty"` // "all" | "none" | [names]
	Meta       []string        `json:"meta,omitempty"`
	Nesting    []string        `json:"nesting,omitempty"`
}

type Shape struct {
	ID          string   `json:"id"`
	Spelling    Spelling `json:"spelling"`
	Binds       string   `json:"binds,omitempty"`
	Binding     *Binding `json:"binding,omitempty"`
	Clauses     []string `json:"clauses,omitempty"`
	ClauseOrder string   `json:"clauseOrder,omitempty"` // any | declared
	Contexts    []string `json:"contexts,omitempty"`
	Trailing    []string `json:"trailing,omitempty"`
	SameModelAs string   `json:"sameModelAs,omitempty"`
	Docs        ShapeDoc `json:"docs,omitempty"`
}

// Binding declares what a statement shape binds (spec §16.5): the
// definition kind, how its name is spelled and where, its scope and
// ordering, and which surface forms reference it. it supersedes the
// legacy binds string when both are present.
type Binding struct {
	Kind         string   `json:"kind"`
	NameForm     string   `json:"nameForm,omitempty"`     // quoted | bare | sigil
	NamePosition string   `json:"namePosition,omitempty"` // after-keyword | name-first | after-as
	Scope        string   `json:"scope,omitempty"`        // file | body | block
	Order        string   `json:"order,omitempty"`        // define-before-use | forward-refs
	ReferencedBy []string `json:"referencedBy,omitempty"`
}

type Spelling struct {
	Leading    string `json:"leading,omitempty"`   // keyword | prim | name | literal:<kw>
	SlotPairs  string `json:"slotPairs,omitempty"` // space | paren | clause-list | none
	Separators string `json:"separators,omitempty"`
	Example    string `json:"example,omitempty"`
}

type ShapeDoc struct {
	Description string `json:"description,omitempty"`
	Example     string `json:"example,omitempty"`
}

type Definitions struct {
	Order       string   `json:"order"`
	Namespace   []string `json:"namespace"`
	ShadowPrims string   `json:"shadowPrims"`
	MaxDepth    int      `json:"maxDepth,omitempty"`
	MaxExpanded int      `json:"maxExpanded,omitempty"`
}

type Reuse struct {
	Policy           string   `json:"policy"`
	Args             []string `json:"args,omitempty"`
	ExternalResolver bool     `json:"externalResolver,omitempty"`
	ResolutionOrder  string   `json:"resolutionOrder,omitempty"`
}

type Validate struct {
	Unit   string `json:"unit"`
	DryRun string `json:"dryRun"`
}

type Docs struct {
	Syntax string `json:"syntax,omitempty"`
}

// Editor is the declaration-carried editor surface (spec §4.10): the
// tmLanguage grammar identity, the ordered highlight rules, and the
// tabstop snippets. vocabulary alternations are derived by the
// generator; rules declare only what vocabulary cannot express
// (definition/reference captures, operators, sigils, removed words).
type Editor struct {
	ScopeName       string          `json:"scopeName,omitempty"`
	GrammarName     string          `json:"grammarName,omitempty"`
	ScopeSuffix     string          `json:"scopeSuffix,omitempty"`
	FileTypes       []string        `json:"fileTypes,omitempty"`
	UUID            string          `json:"uuid,omitempty"`
	CaseInsensitive bool            `json:"caseInsensitive,omitempty"`
	Rules           []EditorRule    `json:"rules,omitempty"`
	Snippets        []EditorSnippet `json:"snippets,omitempty"`
}

// EditorRule is one repository rule. exactly one form per rule:
// builtin, vocabulary (optionally lineStart), literal match/begin+end,
// a group of nested patterns, or an include (nested only).
type EditorRule struct {
	ID              string            `json:"id,omitempty"`
	Scope           string            `json:"scope,omitempty"` // suffix appended by generator
	Builtin         string            `json:"builtin,omitempty"`
	Vocabulary      string            `json:"vocabulary,omitempty"` // prims|keywords|slots|slotValues|booleans|enums[:kind]|catalog:name, "+"-joined
	Extra           []string          `json:"extra,omitempty"`
	Exclude         []string          `json:"exclude,omitempty"`
	Form            string            `json:"form,omitempty"` // hyphen | underscore-variants
	LineStart       bool              `json:"lineStart,omitempty"`
	Match           string            `json:"match,omitempty"`
	Begin           string            `json:"begin,omitempty"`
	End             string            `json:"end,omitempty"`
	Captures        map[string]string `json:"captures,omitempty"`
	CaseInsensitive *bool             `json:"caseInsensitive,omitempty"`
	RepositoryOnly  bool              `json:"repositoryOnly,omitempty"`
	Include         string            `json:"include,omitempty"`
	Number          *NumberOptions    `json:"number,omitempty"`
	Patterns        []EditorRule      `json:"patterns,omitempty"`
}

// NumberOptions shapes the builtin number pattern. units are derived
// from slot units + percent; ExtraUnits covers clause units no slot
// declares (kinesys durations).
type NumberOptions struct {
	Sign       bool     `json:"sign,omitempty"`
	LeadingDot bool     `json:"leadingDot,omitempty"`
	Fraction   bool     `json:"fraction,omitempty"`
	Range      bool     `json:"range,omitempty"`
	Guard      bool     `json:"guard,omitempty"`
	ExtraUnits []string `json:"extraUnits,omitempty"`
}

// EditorSnippet is one tabstop snippet. body lines may carry
// {{prims}} / {{enums:kind}} / {{catalog:name[:hyphen]}} expansions,
// rendered by the generator as comma-joined choice lists so snippet
// vocabulary cannot drift from the declaration.
type EditorSnippet struct {
	Name        string   `json:"name"`
	Prefix      string   `json:"prefix"`
	Body        []string `json:"body"`
	Description string   `json:"description"`
}

// Prompt is the declaration-carried prompt surface (spec §4.11):
// prompt-only prose (intro/guide/rules) and rendering choices for
// the generated llm prompt + help data. vocabulary descriptions
// already live on prims/slots/keywords/enum entries; product policy
// (reply shape, apply mode) stays in the host builder.
type Prompt struct {
	Intro        string            `json:"intro,omitempty"`
	Guide        string            `json:"guide,omitempty"`
	Rules        string            `json:"rules,omitempty"`
	PrimStyle    string            `json:"primStyle,omitempty"` // slots (default) | prose
	Keywords     string            `json:"keywords,omitempty"`  // names (default) | full
	Enums        string            `json:"enums,omitempty"`     // names (default) | full
	PrimExamples map[string]string `json:"primExamples,omitempty"`
	PrimDefaults map[string]string `json:"primDefaults,omitempty"`
}

// Registry is the declared consumer projection of the registry
// endpoint payload (spec §4.12): the keys/forms clients already
// speak, projected from the declaration by the generator.
type Registry struct {
	PrimsKey    string                     `json:"primsKey,omitempty"`
	SlotsKey    string                     `json:"slotsKey,omitempty"`
	Enums       map[string]RegistryEnum    `json:"enums,omitempty"`
	Catalogs    map[string]RegistryCatalog `json:"catalogs,omitempty"`
	KeywordsKey string                     `json:"keywordsKey,omitempty"`
	SyntaxKey   string                     `json:"syntaxKey,omitempty"`
	VersionKey  string                     `json:"versionKey,omitempty"`
	VersionForm string                     `json:"versionForm,omitempty"` // int | string
}

type RegistryEnum struct {
	Key  string `json:"key"`
	Form string `json:"form"` // entries | names
}

type RegistryCatalog struct {
	Key string `json:"key"`
}

func Load(path string) (*Declaration, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

func Parse(raw []byte) (*Declaration, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var d Declaration
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("declaration parse: %w", err)
	}
	d.Raw = raw
	sum := sha256.Sum256(raw)
	d.Hash = hex.EncodeToString(sum[:])[:16]
	if errs := d.Check(); len(errs) > 0 {
		return nil, fmt.Errorf("declaration invalid:\n  %s", strings.Join(errs, "\n  "))
	}
	return &d, nil
}

var slotTypes = map[string]bool{
	"int": true, "float": true, "enum": true, "bool": true,
	"string": true, "color": true, "duration": true, "fraction": true,
	"custom": true,
}

func (d *Declaration) Check() []string {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if d.Bacchus != SchemaVersion {
		add("bacchus: schema version %d, this generator speaks %d", d.Bacchus, SchemaVersion)
	}
	if d.Language.Name == "" {
		add("language.name: required")
	}
	if d.Language.Version == "" {
		add("language.version: required")
	}
	if len(d.Vocabulary.Prims) == 0 {
		add("vocabulary.prims: at least one prim required")
	}
	seen := map[string]bool{}
	for _, p := range d.Vocabulary.Prims {
		if p.Name == "" {
			add("prim with empty name")
			continue
		}
		if seen[p.Name] {
			add("prim %q: duplicate", p.Name)
		}
		seen[p.Name] = true
		if p.Description == "" {
			add("prim %q: description required (undocumented vocabulary rots)", p.Name)
		}
		slotSeen := map[string]bool{}
		for _, s := range p.Slots {
			where := fmt.Sprintf("prim %q slot %q", p.Name, s.Name)
			if s.Name == "" {
				add("prim %q: slot with empty name", p.Name)
				continue
			}
			if slotSeen[s.Name] {
				add("%s: duplicate slot", where)
			}
			slotSeen[s.Name] = true
			if !slotTypes[s.Type] {
				add("%s: unknown type %q", where, s.Type)
			}
			if s.Description == "" {
				add("%s: description required", where)
			}
			if !s.Required && len(s.Default) == 0 {
				add("%s: default required unless required:true ('omitted means what' must be declared)", where)
			}
			if s.Type == "enum" && len(s.Values) == 0 && s.ValuesRef == "" {
				add("%s: enum slot needs values or valuesRef", where)
			}
			if s.ValuesRef != "" {
				if _, ok := d.Vocabulary.Enums[s.ValuesRef]; !ok {
					add("%s: valuesRef %q not in vocabulary.enums", where, s.ValuesRef)
				}
			}
			if s.Range != nil && s.Range.Min != nil && s.Range.Max != nil && *s.Range.Min > *s.Range.Max {
				add("%s: range min > max", where)
			}
			if s.Percent && s.Type != "float" && s.Type != "int" {
				add("%s: percent only on numeric slots", where)
			}
		}
	}
	d.checkClauses(add, seen)
	for kind, entries := range d.Vocabulary.Enums {
		seenE := map[string]bool{}
		for _, e := range entries {
			if e.Name == "" {
				add("enums.%s: entry with empty name", kind)
			}
			if seenE[e.Name] {
				add("enums.%s: duplicate %q", kind, e.Name)
			}
			seenE[e.Name] = true
		}
	}
	for _, c := range d.Vocabulary.Catalogs {
		switch c.Resolution {
		case "shipped", "store", "workspace-first", "namespaced":
		default:
			add("catalog %q: unknown resolution %q", c.Name, c.Resolution)
		}
		switch c.Unknown {
		case "error", "warning", "deferred":
		default:
			add("catalog %q: unknown must be error|warning|deferred", c.Name)
		}
	}
	kwSeen := map[string]bool{}
	for _, k := range d.Keywords {
		if kwSeen[k.Name] {
			add("keyword %q: duplicate", k.Name)
		}
		kwSeen[k.Name] = true
		if k.Description == "" {
			add("keyword %q: description required", k.Name)
		}
	}
	shapeIDs := map[string]bool{}
	for _, s := range d.StatementShapes {
		if shapeIDs[s.ID] {
			add("statementShape %q: duplicate id", s.ID)
		}
		shapeIDs[s.ID] = true
	}
	for name, ctx := range d.Contexts {
		for _, st := range ctx.Statements {
			if len(shapeIDs) > 0 && !shapeIDs[st] {
				add("context %q: statement %q is not a declared shape", name, st)
			}
		}
	}
	switch d.Definitions.Order {
	case "define-before-use", "forward-refs":
	default:
		add("definitions.order: %q, want define-before-use|forward-refs", d.Definitions.Order)
	}
	switch d.Reuse.Policy {
	case "flat-copy", "deferred-reference":
	default:
		add("reuse.policy: %q, want flat-copy|deferred-reference", d.Reuse.Policy)
	}
	switch d.Validate.DryRun {
	case "render", "resolve", "none":
	default:
		add("validate.dryRun: %q, want render|resolve|none", d.Validate.DryRun)
	}

	if d.Editor != nil {
		ruleIDs := map[string]bool{}
		var checkRule func(r EditorRule, nested bool)
		checkRule = func(r EditorRule, nested bool) {
			where := "editor rule"
			if r.ID != "" {
				where = fmt.Sprintf("editor rule %q", r.ID)
			}
			if !nested {
				if r.ID == "" {
					add("editor rule: id required at top level")
				} else if ruleIDs[r.ID] {
					add("editor rule %q: duplicate id", r.ID)
				}
				ruleIDs[r.ID] = true
			}
			forms := 0
			for _, set := range []bool{r.Builtin != "", r.Vocabulary != "" || len(r.Extra) > 0,
				r.Match != "", r.Begin != "",
				len(r.Patterns) > 0 && r.Begin == "" && r.Builtin == "", r.Include != ""} {
				if set {
					forms++
				}
			}
			if forms != 1 {
				add("%s: exactly one of builtin|vocabulary/extra|match|begin|patterns|include required, got %d", where, forms)
			}
			if r.Include != "" && !nested {
				add("%s: include is nested-only", where)
			}
			if r.LineStart && r.Vocabulary == "" && len(r.Extra) == 0 {
				add("%s: lineStart needs a vocabulary alternation", where)
			}
			if r.Scope == "" && len(r.Patterns) == 0 && r.Include == "" {
				add("%s: scope required", where)
			}
			switch r.Builtin {
			case "", "comment", "string-double", "string-single", "regex", "color", "number":
			default:
				add("%s: unknown builtin %q", where, r.Builtin)
			}
			switch r.Form {
			case "", "hyphen", "underscore-variants":
			default:
				add("%s: unknown form %q", where, r.Form)
			}
			for _, src := range strings.Split(r.Vocabulary, "+") {
				if src == "" {
					continue
				}
				switch {
				case src == "prims" || src == "keywords" || src == "slots" ||
					src == "slotValues" || src == "booleans" || src == "enums" ||
					src == "clauses":
				case strings.HasPrefix(src, "enums:"):
					if _, ok := d.Vocabulary.Enums[strings.TrimPrefix(src, "enums:")]; !ok {
						add("%s: vocabulary %q is not a declared enums kind", where, src)
					}
				case strings.HasPrefix(src, "catalog:"):
					found := false
					for _, c := range d.Vocabulary.Catalogs {
						if c.Name == strings.TrimPrefix(src, "catalog:") {
							found = true
						}
					}
					if !found {
						add("%s: vocabulary %q is not a declared catalog", where, src)
					}
				default:
					add("%s: unknown vocabulary source %q", where, src)
				}
			}
			for g := range r.Captures {
				if g == "" || strings.Trim(g, "0123456789") != "" {
					add("%s: capture key %q is not a group number", where, g)
				}
			}
			for _, sub := range r.Patterns {
				checkRule(sub, true)
			}
		}
		for _, r := range d.Editor.Rules {
			checkRule(r, false)
		}
		snipNames := map[string]bool{}
		snipPrefixes := map[string]bool{}
		for _, sn := range d.Editor.Snippets {
			if sn.Name == "" || sn.Prefix == "" || len(sn.Body) == 0 || sn.Description == "" {
				add("editor snippet %q: name, prefix, body and description all required", sn.Name)
			}
			if snipNames[sn.Name] {
				add("editor snippet %q: duplicate name", sn.Name)
			}
			if snipPrefixes[sn.Prefix] {
				add("editor snippet %q: duplicate prefix %q", sn.Name, sn.Prefix)
			}
			snipNames[sn.Name] = true
			snipPrefixes[sn.Prefix] = true
		}
	}
	if d.Prompt != nil {
		p := d.Prompt
		switch p.PrimStyle {
		case "", "slots", "prose":
		default:
			add("prompt.primStyle: %q, want slots|prose", p.PrimStyle)
		}
		for field, v := range map[string]string{
			"prompt.keywords": p.Keywords, "prompt.enums": p.Enums} {
			switch v {
			case "", "names", "full":
			default:
				add("%s: %q, want names|full", field, v)
			}
		}
		for field, m := range map[string]map[string]string{
			"prompt.primExamples": p.PrimExamples,
			"prompt.primDefaults": p.PrimDefaults} {
			for name, text := range m {
				if d.PrimByName(name) == nil {
					add("%s: %q is not a declared prim", field, name)
				}
				if text == "" {
					add("%s.%s: empty text", field, name)
				}
			}
		}
	}
	if d.Registry != nil {
		r := d.Registry
		for kind, proj := range r.Enums {
			if _, ok := d.Vocabulary.Enums[kind]; !ok {
				add("registry.enums: %q is not a declared enums kind", kind)
			}
			if proj.Key == "" {
				add("registry.enums.%s: key required", kind)
			}
			switch proj.Form {
			case "entries", "names":
			default:
				add("registry.enums.%s.form: %q, want entries|names",
					kind, proj.Form)
			}
		}
		for name, proj := range r.Catalogs {
			found := false
			for _, c := range d.Vocabulary.Catalogs {
				if c.Name == name {
					found = true
				}
			}
			if !found {
				add("registry.catalogs: %q is not a declared catalog", name)
			}
			if proj.Key == "" {
				add("registry.catalogs.%s: key required", name)
			}
		}
		switch r.VersionForm {
		case "", "int", "string":
		default:
			add("registry.versionForm: %q, want int|string", r.VersionForm)
		}
		if r.VersionKey == "" && r.VersionForm != "" {
			add("registry.versionForm without versionKey")
		}
		// projected keys must not collide with each other or with
		// the stamp fields the payload always carries
		keys := map[string]string{
			"generated_from": "stamp", "declaration_hash": "stamp",
			"language": "stamp", "hash": "stamp",
			"primCount": "stamp", "hookCount": "stamp",
			"clauses": "clause projection"}
		claim := func(key, where string) {
			if key == "" {
				return
			}
			if prev, ok := keys[key]; ok {
				add("registry: key %q claimed by both %s and %s",
					key, prev, where)
			}
			keys[key] = where
		}
		claim(r.PrimsKey, "primsKey")
		claim(r.KeywordsKey, "keywordsKey")
		claim(r.SyntaxKey, "syntaxKey")
		claim(r.VersionKey, "versionKey")
		for kind, proj := range r.Enums {
			claim(proj.Key, "enums."+kind)
		}
		for name, proj := range r.Catalogs {
			claim(proj.Key, "catalogs."+name)
		}
	}
	sort.Strings(errs)
	return errs
}

// PrimByName returns the prim or nil.
func (d *Declaration) PrimByName(name string) *Prim {
	for i := range d.Vocabulary.Prims {
		if d.Vocabulary.Prims[i].Name == name {
			return &d.Vocabulary.Prims[i]
		}
		for _, a := range d.Vocabulary.Prims[i].Aliases {
			if a == name {
				return &d.Vocabulary.Prims[i]
			}
		}
	}
	return nil
}

func (d *Declaration) KeywordByName(name string) *Keyword {
	for i := range d.Keywords {
		if d.Keywords[i].Name == name {
			return &d.Keywords[i]
		}
	}
	return nil
}

// SlotValues resolves enum values for a slot.
func (d *Declaration) SlotValues(s Slot) []string {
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

// HookCount counts value-grammar hooks vs prims (spec §4.6 budget).
func (d *Declaration) HookCount() (hooks, prims int) {
	for _, p := range d.Vocabulary.Prims {
		prims++
		if p.ValueGrammar != "" {
			hooks++
		}
	}
	return
}

// RangeString renders the derived display form, never stored (spec §5).
func RangeString(r *Range) string {
	if r == nil {
		return ""
	}
	fmtNum := func(f float64) string {
		if f == float64(int64(f)) {
			return fmt.Sprintf("%d", int64(f))
		}
		return fmt.Sprintf("%g", f)
	}
	switch {
	case r.Min != nil && r.Max != nil:
		return fmtNum(*r.Min) + " to " + fmtNum(*r.Max)
	case r.Min != nil:
		return fmtNum(*r.Min) + " and up"
	case r.Max != nil:
		return "up to " + fmtNum(*r.Max)
	}
	return ""
}

// Stamp is the generated-by header content (spec §4.9).
func (d *Declaration) Stamp() string {
	return fmt.Sprintf("generated by bacchus-nauer %s (schema %d) from %s declaration %s hash %s — do not edit; regenerate from the definition",
		GeneratorVersion, SchemaVersion, d.Language.Name, d.Language.Version, d.Hash)
}
