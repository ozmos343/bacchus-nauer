# bacchus-nauer — a language kit for making dsls

status: spec v0 + slice-1 build record (§14), 2026-12-15. commissioned by oz ("spec the kit — registry
+ editor services first") after a same-day audit of gigglebitch, kinesys,
and poop-structures. this document is the formalized spec: slice 1 is
defined tightly enough to build without a second go; underspecified edges
are decided here and marked as decisions (§11); the spec gets amended as
building teaches.

the name is oz's typo — "Bacchus Nauer" for Backus-Naur form (John Backus,
Peter Naur) — kept per the typos-become-infrastructure rule. rename is
cheap if oz objects; nothing else in this spec depends on the name.

## 1. what it is, what it is not

bacchus-nauer is a **layered language kit**: shared machinery for building
small domain languages of the kind we keep building — keyword-led,
vocabulary-driven, edited in a browser ide, validated by an api, taught
to an llm through a generated prompt. a language built on the kit is
"declare vocabulary + semantics," not "write another little compiler."

it is **not a parser generator**. bnf is a notation for writing a grammar
down; yacc and its descendants (Peggy, nearley, Ohm, Langium, tree-sitter)
turn a grammar into a parser. that layer is solved, and it is the cheap
20% of each of our dsls. if all bacchus-nauer did was grammar-in,
parser-out, it would save the easiest part and leave the expensive part —
registry, editor services, error model, docs, validation, drift control —
to be rebuilt per language, which is exactly the cost the audit measured.

it is also not:

- **a grammar notation.** no new syntax for describing syntax in slice 1.
  a bnf-like input format may arrive later as one way to declare statement
  shapes (§4.7); it is not the product.
- **a runtime.** no rendering, no audio, no typography. semantics stay in
  the host language's engine. the kit knows vocabulary, values, names, and
  editing; the host knows what anything *does*.
- **a forced common surface.** gigglebitch layers and kinesys playbooks do
  not become the same language. where the audit found divergences, the kit
  parameterizes them (§3.3); it does not pick a winner.
- **a pre-decision about poop-structures.** that language's surface waits
  on oz's answer to what arrives first when a song starts in his head.
  slice 1 must be buildable and useful without touching that question,
  and must not silently answer it (§3.4).

the central thesis, in oz's framing (2026-12-15): **the language
definition is the only authored artifact.** a central generator — the go
core — produces all the tooling and all the structure around it:
browser-side editor tools included (generated js/ts, not hand-written
ide services per language), parsers/validators/serializers, python and
js drivers, docs, cheat sheet, llm prompt, vscode grammar and snippets,
validate-endpoint scaffolding, fixture scaffolding. human work
concentrates on defining the language, plus the explicit semantics
hooks (§4.6, §5) where behavior genuinely cannot be generated. "we have
a central thing that can generate all the tooling and all the structure
needed for the language and we can just focus on defining the language."

two corollaries bind the whole design:

- **semantics is the seam that cannot be generated.** effect
  constructors, renderer behavior, kinesys stretch-to-sung-window,
  gigglebitch sub snapshot semantics — these are hand-written, and the
  definition format must make those hooks explicit, typed, and few.
  everything else is generated. if a language finds itself hand-writing
  *tooling* around the generator, that is a generator bug or gap to
  record and fix in the kit, not normal workflow.
- **generated artifacts are checked in** (§5): each consuming repo
  carries the generated code with a generated-by header and definition
  hash, a drift check (regenerate, diff must be empty) runs in tests,
  and consumers never need the go toolchain to build or run. drift
  becomes a failing test instead of a silent fork. regeneration is one
  command from the definition.

the one-sentence version: **define the language once, as data; the go
generator produces everything else; a conformance-fixture corpus is the
contract that keeps every generated artifact and driver honest.**

## 2. audit evidence

audited 2026-12-15, reading code and specs, not memory. numbers below are
the reason this project exists; if they stop being true, the spec's
priorities should be revisited.

### 2.1 gigglebitch

- canonical parser/compiler/serializer:
  `~/workspace/gigglebitch-core/gigglebitch/dsl.py`, 3,037 lines,
  hand-written recursive descent, no parser generator.
- a **second full parser implementation in js** inside
  `~/workspace/vercel-apps/gigglebitch/index.html` (7,568 lines total;
  parser/serializer ≈ lines 1313–2878), plus ~1,900 lines of ide services
  (≈ lines 4137–6100): slot-aware autocomplete, docs-at-caret, written-form
  number nudging, highlighting, live validation, go-to-definition,
  find-all-uses, rename. tested separately by `test-frontend-dsl.mjs`
  (2,610 lines).
- registry: `gigglebitch-core/gigglebitch/primitives.json` (953 lines) —
  29 effects, 71 params, 20 blends, 16 palettes, 4 detectors, 12 keywords —
  **duplicated** at `gigglebitch-api/primitives.json`.
- ranges are stored as human strings (`"4 to 20"`,
  `"0.0 and up (no cap)"`), so the parser **re-declares** them as
  structured data in `PARAM_RANGES` / `_PERCENT_ACCEPTING`
  (dsl.py:156–215), and a test cross-checks that the copies agree. the
  registry is the source of truth except where it isn't.
- the cheat sheet (`DSL-CHEAT-SHEET.md`, 488 lines) is a static file,
  despite a docstring in `gigglebitch-api/server.py` claiming it is
  generated from the registry "so the two cannot drift." the code reads
  the file. drift is real and currently unguarded.
- what already works and must be preserved: slot-aware autocomplete
  derived from the live registry (`GET /builder/primitives`), docs strip
  following the caret, nudging that follows the written form (`50%` steps
  a point, `1/8` steps an eighth), `ParamValue{raw, value}` written-form
  preservation as a designed invariant (text view ⇄ slider view is
  lossless), collect-all per-line errors with did-you-mean, warnings on a
  separate channel, `POST /dsl/validate` always-200
  `{valid, layers, errors, warnings, normalized}` plus a 128×128 dry-run
  render, because parseable ≠ renderable.
- reuse model: named layers with flat-copy `use` (expansion baked at parse
  time), alias `?` placeholders that omit rather than error, subs with
  declared signatures validated against every destination slot the arg
  fills, enter/exit scope ops in the ir (snapshot semantics, not macro
  expansion), define-before-use, definitions may shadow effect names with
  a warning.

### 2.2 kinesys

- canonical python package `~/workspace/suno/lyric-video/dsl/` — parser
  1,723 lines, ~2,950 lines total, spec at v0.3 (1,062 lines), 127 tests.
- a **byte-identical vendored copy** in `~/workspace/kinesys-service/`,
  synced by hand; currently in sync, nothing enforces it.
- a **3,790-line typescript fork** (`vercel-apps/kinesys/src/dsl.ts`)
  diverged in both directions: it has the serializer, exact-rational
  written-form preservation, and did-you-mean that python lacks; it lacks
  `build`, named prims, `voices`, `background`, `output` that python has;
  and it has playground-only extension clauses python would reject.
- vocabulary declared in **at least six places**: parser module constants,
  service `PRIMS` table, `prims.ts` `PRIMS`, `dsl.ts` name lists, the
  vscode tmLanguage grammar, snippets, copilot instructions, the builder
  prompt. they already disagree: python knows 5 easings, ts completion
  offers 10.
- a live namespace bug in three places: checks test the literal string
  `"handle"` where the parser stores the actual handle, so
  `use "@oz/the slam"` silently resolves as if unqualified — no warning,
  no registry error. hand-rolled namespace handling is exactly what a
  kernel gets right once.
- vocabulary model: prims closed (10 attributes, bespoke value grammars —
  rotation `pivot (50%, -120%)`, kerning `pair "av"`, content
  `replace … with …`), strategies open and user-defined, zero-argument
  invocation, by-name deferred resolution at render, versions float by
  default and pin with `@ v2`, workspace shadows system, system library
  of 8 strategies written in the language itself.
- `prims.ts` `PrimDef` is the richest registry shape in the codebase:
  `fields[]` with min/max/step/hint/advanced. slice 1's schema starts
  from that shape, not from gigglebitch's string ranges.
- validate endpoint: same always-200 shape as gigglebitch, no dry-run —
  a deliberate deviation, recorded as such. additive json ir with
  omit-when-unset keys, so old files compile byte-identical; a discipline
  worth stealing wholesale (§7.3).

### 2.3 poop-structures

spec-seed only (`~/workspace/poop-structures/SPEC.md`), no implementation,
and — the audit's most important fact about it — **not one example program
or syntax fragment in the entire spec**. the surface is a set of
constraints: its own grammar (embedded javascript secondary, never the
core), programmatic for real (loops, conditionals, variables, functions),
audio and notes both first-class values, live-coding first, two file
kinds declared by preamble (live process vs finished reproducible
product), freeze/bake carrying timing metadata, rapid entry without a
keyboard via a specialised input layer, partial/broken text as the normal
state with quarantine-and-keep-playing as the correct behavior.

it breaks the prim/slot model in five places: general programming with
user-extensible vocabulary; streaming/process semantics (the program is a
process that runs, where gigglebitch/kinesys programs are values that
compile); partial programs as the normal state; non-keyboard input
constraining the grammar itself, upstream of any kit; audio values that
are big, binary, and provenance-carrying. where it fits: the built-in
layer (voices, transforms, sample sources) is registry-shaped, and "valid
continuations as large tap targets" is slot-aware completion generalized
to grammar positions — the same machinery, pointed elsewhere.

### 2.4 the conclusion the spec encodes

neither parser is the expensive part. keeping three to six descriptions
of the same language in agreement is. both built languages forked the
same way — python canonical, js/ts ide — because editor services live in
the browser and canonical validation lives in the service. any kit that
is itself written in one of those languages and consumed by the other
side as a copy re-creates the fork one level up. hence the central
decisions (§11): declaration-as-data was tacitus's call; the kit's
implementation language is oz's, and he overruled tacitus's first
proposal mid-flight (2026-12-15) — recorded as declined in §11, not
erased.

**the declaration is data** — a typed, schema-validated registry document
— and **the core implementation is go**: schema validation, code
generation, the reference implementation of editor services / slot
analysis / diagnostics, and the conformance fixture runner. the go core
generates per-language code: python tables + driver, javascript/
typescript tables + driver, vscode grammar/snippets, cheat sheet, llm
prompt, registry endpoint payload. a **driver** is generated declaration
tables plus a small hand-written runtime in that language implementing
the editor-services/validation algorithms against the declaration,
fixture-verified against the go reference (§8). a **shared
conformance-fixture corpus** (input text → expected parse/validate/
completion results) is what every driver must pass. go is the compiler
and the reference; drivers are replaceable; the declaration and the
fixtures are the contract. this extends oz's standing direction — go
daemons/backends/clis — to the kit itself: more of what we build in go,
generating code for other languages where those languages are where the
code has to run.

## 3. layer map

### 3.1 slice 1: registry + editor services

slice 1 is exactly two things, and the derivation machinery between them:

1. **the registry declaration** (§4): a schema for declaring a language's
   vocabulary — prims, slots, vocabulary kinds, keywords, context
   legality, statement shapes, value-grammar hooks — as data, validated
   against a versioned schema.
2. **editor services** (§6): the tolerant, never-throwing analysis layer
   an ide needs — slot analysis at caret, docs-at-caret, number spans and
   nudging, definition-graph navigation, diagnostics — reference
   implementation in the go core, python and js drivers generated +
   fixture-verified against it (§6.7 for how this runs in the browser).
3. **derivation** (§5): the go core's generators turn one declaration
   into per-language tables + drivers (python, javascript/typescript),
   autocomplete model, docs data, cheat
   sheet, llm prompt/help, vscode grammar + snippets, registry endpoint
   payload, copilot instructions. generated artifacts are checked in by
   the consuming project and stamped with the declaration hash; hand
   edits to generated files are a build error, not a workflow.
4. **conformance fixtures** (§8): the corpus that proves the go
   reference and both drivers agree, replacing cross-check tests between
   hand copies with generation + fixtures.

slice 1 does not include a parser. both existing parsers keep parsing.
what changes is where their vocabulary, ranges, docs, and editor behavior
come from: one declaration instead of three to six hand copies.

### 3.2 later layers, as named seams

each later layer is named here with what slice 1 must not foreclose. none
of them is designed in this spec beyond the seam.

- **values/literals.** raw + resolved value pairs, exact rationals,
  `%`/fraction/px/deg/s/ms spellings, range literals with roll-timing as
  policy, written-form nudging, serializer that never rewrites spelling,
  verbatim raw spans. slice 1 seam: slot types and units are declared
  structurally (§4.3) so the literal layer has something to attach to;
  number-span lookup and nudging (§6.4) are specified against written
  forms, not float values.
- **definitions/reuse/resolution.** namespaces, shadowing-with-warning,
  flat-copy vs deferred-reference policy, float/pin versions, resolver
  callbacks, depth/size caps, args validated against destination slots,
  scope-op hooks. slice 1 seam: the definition graph (§6.5) is specified
  as data the host parser supplies, and reuse policy is a declaration
  field (§4.8), not a kit assumption.
- **expression/control-flow core.** literals, names, calls, let/fn, if,
  loops, pattern combinators — the general-programming substrate
  poop-structures demands, opt-in per language, with the registry
  vocabulary callable from inside it. gigglebitch/kinesys would use little
  or none. slice 1 seam: statement shapes (§4.7) are declared, so an
  expression statement is one more shape, not a redesign.
- **incremental, error-tolerant parsing.** partial asts, chunk
  quarantine, valid-continuation queries over incomplete input. required
  by poop-structures; honestly useful for both existing ides. slice 1
  seam: editor services already operate on tolerant scans of partial
  input (§6.1); the seam is that scan results must be expressible as
  partial structure, not just token lists.
- **host/runtime contract.** clock/cycle, transactional hot-swap at
  boundaries, stream/record sinks, seeded-vs-live capability
  declarations, bake/cache/provenance value model. this is where
  "language kit" shades into "live runtime"; the kit defines the
  interface, never owns webaudio or a renderer. slice 1 seam: the
  validate contract's dry-run hook (§7.2) is the thin end of this —
  host-supplied execution behind a declared interface.

### 3.3 divergences the kit parameterizes, not picks

the audit found places where the two built languages made opposite
choices, both right for their domain. slice 1 encodes each as declaration
data or a host hook. a kit that picks a winner here makes one language
contort, and contortion is how kits die.

| divergence | gigglebitch | kinesys | kit treatment |
|---|---|---|---|
| reuse semantics | flat copy, baked at parse time | by-name reference, resolved at render | `reuse.policy` declaration field (§4.8) |
| invocation arguments | rich: `?` placeholders, declared sub signatures | zero-argument; name/version/target only | zero-arg is a first-class shape, not a degenerate case (§4.7) |
| definition order | define-before-use; cycles structurally impossible | forward references allowed, validation pass | `definitions.order` field; definition graph carries both (§6.5) |
| value syntax | uniform slot types | per-prim bespoke value grammars | custom value-grammar hook per prim (§4.6) |
| statement shapes | trailing `blend/fade` clause, synonym memory, contextual `palette … mode …` | dual spellings, any-order comma clauses, context legality as 8 boolean flags | statement shapes + context legality as declaration data (§4.5, §4.7) |
| error recovery | collect-all per line, did-you-mean | python fail-fast; ts tolerant with did-you-mean | collect-all tolerant model is the kit contract (§6.6); fail-fast hosts adapt at their boundary |
| written-form preservation | full, both implementations | ts full, python half | kit contract is full (§7.3); python kinesys catching up is migration work, not a spec concession |
| validate dry-run | 128px render, parseable ≠ renderable | none, deliberate | host hook, declared per language (§7.2) |

### 3.4 what slice 1 must not foreclose

- **poop-structures' surface.** no slice-1 decision may assume
  keyboard-entered keyword lines as the only input mode, complete valid
  input as the normal state, or a fixed prim vocabulary as the whole
  language. concretely: valid-continuation queries (§6.2) return
  structured continuations an input layer can render as large targets,
  not just completion strings; diagnostics (§6.6) support quarantine
  (this chunk is broken, the rest stands), not only reject; the registry
  (§4) describes a built-in layer, with user-extensible vocabulary named
  as a seam, not ruled out.
- **a third driver language.** declaration-as-data + fixtures means a
  rust consumer is a new codegen target in the go core plus a fixture
  run, not a rewrite of the kit. generators are therefore specified by
  their output contract (§5), not by shared code with the reference.
- **languages without an ide.** everything derived must be usable
  headless: validation tables, cheat sheet, and llm prompt have no
  browser dependency. editor services are one consumer of the
  declaration, not the reason it exists.

## 4. the registry declaration

a language's declaration is a single json document (decision, §11:
json, because both existing registries and both consumer languages
already speak it; a typed authoring layer may generate it later, the
document is the contract). it is validated against the bacchus-nauer
schema before any generator runs; an invalid declaration is a build
error with positioned messages, never a runtime surprise. every field
below exists because at least one audited language needs it; fields are
marked with their origin where that is not obvious.

### 4.1 document shape

```json
{
  "bacchus": 1,
  "language": {
    "name": "gigglebitch",
    "version": "2",
    "fileExtensions": [".glitch"],
    "comment": "#"
  },
  "vocabulary": { "...": "kinds, §4.2" },
  "keywords": [ "... §4.4" ],
  "contexts": { "...": "§4.5" },
  "statementShapes": [ "... §4.7" ],
  "definitions": { "...": "§4.8" },
  "reuse": { "...": "§4.8" },
  "validate": { "...": "§7" }
}
```

- `bacchus` is the schema version (§4.9). required, integer.
- `language.name` / `language.version` identify the language and its
  surface version. the version is the language's own (gigglebitch dsl v2,
  kinesys v0.3), carried into generated artifacts and the registry
  endpoint so consumers can tell what they are looking at.
- unknown top-level fields are an error, not ignored. silent ignoring is
  how declarations drift from schemas.

### 4.2 vocabulary kinds

vocabulary is organized into **kinds**. a kind is a named category of
things the language can reference, with a declaration shape per kind.
slice 1 defines four kind shapes; a language declares the kinds it has.

- **`prims`** — invocable vocabulary with slots: gigglebitch effects,
  kinesys attributes. each prim: `name`, `description`, `slots[]`
  (§4.3), optional `valueGrammar` hook (§4.6), optional `aliases[]`
  (alternate spellings, e.g. hyphen→space sugar), optional `contexts[]`
  restricting where it may appear (§4.5).
- **`enums`** — closed value sets referenced by slots and clauses:
  gigglebitch blends (20), detectors (4), kinesys easings. each entry:
  `name`, `description`, optional per-entry fields the host needs
  (a blend's behavior binding stays host-side; the declaration carries
  name + docs + any editor-relevant metadata). **easings single-sourced
  here is a slice-1 acceptance item** (§10): the 5-vs-10 disagreement
  becomes impossible because there is one list.
- **`catalogs`** — open name sets resolved against a store at validate
  or render time: gigglebitch palettes (16 shipped, custom palettes
  spliced in per caller), kinesys system strategies. each catalog
  declares: `name`, `resolution` (`shipped` | `store` | `workspace-first`
  | `namespaced`), and whether unknown names are errors, warnings, or
  deferred. palettes are the warning case (custom palettes resolve
  through the store; dry-run warns); `@system/` strategies are the
  parse-time-error case; `@handle/` is the deferred case — and the
  declaration makes the three visibly different, which is the namespace
  bug class designed out (§10).
- **`keywords`** — §4.4.

a kind may be marked `open: true` when user code extends it in-language
(kinesys strategies, later poop-structures functions). open kinds declare
the shape of a user definition; the kit derives completion/docs for
shipped entries and merges user definitions supplied by the host parser
through the definition graph (§6.5).

### 4.3 slots

a slot is one parameter of a prim. the schema starts from kinesys
`prims.ts` `PrimDef.fields[]` (the richest shape found) merged with
gigglebitch's param model, with ranges made structural:

```json
{
  "name": "bands",
  "type": "int",
  "description": "number of scanline bands",
  "default": 12,
  "range": { "min": 4, "max": 20 },
  "unit": "px",
  "percent": false,
  "step": 1,
  "hint": "higher = finer bands",
  "advanced": false,
  "required": false
}
```

- `type`: `int` | `float` | `enum` | `bool` | `string` | `color` |
  `duration` | `fraction` | `custom` (with §4.6 hook). gigglebitch's
  current four (int/float/enum/bool, 25/23/18/5 across 71 params) are
  the floor; kinesys needs color, duration, and custom.
- `range`: **structured** `{min, max, minExclusive?, maxExclusive?}`,
  either bound optional. this field deletes gigglebitch's
  `PARAM_RANGES` duplicate: the human string (`"4 to 20"`) becomes a
  *derived* display form (§5), never the stored form. a range that
  cannot be structured is a schema error, forcing the conversation at
  declaration time instead of at drift time.
- `unit`: declared per slot (`px`, `deg`, `s`, `ms`, …), replacing
  gigglebitch's name-based `PX_PARAMS` set, where unit legality depended
  on the param's name across all effects. unit checking errors name the
  written form (`bands 12px` is wrong because `bands` takes no unit,
  and the error says so).
- `percent`: whether `%` spelling is accepted, per slot, replacing
  `_PERCENT_ACCEPTING`. percent values range-check after conversion;
  errors name the written form (`150%`, not `1.5`).
- `step`: editor nudging increment in the slot's canonical unit.
  written-form nudging (§6.4) derives per-spelling steps from this.
- `default`: required unless `required: true`. a slot with neither is a
  schema error — "omitted means what" must be declared, because alias
  placeholders (§4.8) and any-order clauses both depend on it.
- `values`: for `enum` slots, either an inline list or a reference to an
  enums kind (§4.2). referenced is preferred; inline is for one-off sets.
- `hint` / `advanced`: editor presentation (kinesys origin). `advanced`
  slots are omitted from default completion and cheat-sheet summaries,
  present in full docs.
- `description`: required. undocumented vocabulary is how cheat sheets
  and llm prompts rot; the schema refuses it. (gigglebitch's parser
  currently unions registry specs with engine constructor signatures via
  `inspect` so undocumented engine params still parse — under the kit,
  that union becomes a build-time check that every engine param is
  declared, not a runtime fallback.)

### 4.4 keywords

each keyword: `name`, `description`, `usage` (one-line example),
`contexts[]` where legal. gigglebitch already declares 12 keywords this
way; the kit keeps the shape. keywords drive completion, docs-at-caret,
cheat sheet, llm prompt, and tmLanguage patterns from the same entries.
synonym keywords (gigglebitch `blend`/`fade`) declare `synonymOf` and
`preferred: true|false`; written-form memory (the serializer preserves
which synonym was written) is a values-layer concern the declaration
must not erase — the synonym relationship is data, the written choice
is the user's.

### 4.5 context legality

which statements are legal where is declaration data, replacing kinesys's
eight boolean flags (`allow_section`, `allow_use`, …) and gigglebitch's
implicit line grammar. a **context** is a named body kind — kinesys:
`strategy`, `playbook`, `section`, `create`, `build`, `on-target`;
gigglebitch: `document`, `sub-body` — declaring:

- `statements[]`: statement shape ids (§4.7) legal in this context.
- `prims`: `all` | explicit list | `none`.
- `meta[]`: context-only declarations (kinesys `layout:`/`target:` in
  strategy, `voices`/`output` in playbook, `phrase per line` in section).
- `nesting`: which contexts may appear inside this one.

wrong-context statements are explicit, teaching errors ("`voices` is
playbook-only; this is a strategy body"), never silent drops — kinesys
fixed that bug class in v0.2 by hand; the kit makes it structural.
editor services use the same data: completion inside a context offers
only what that context allows (§6.2).

### 4.6 custom value-grammar hook

some prims' values are not slot-shaped: kinesys rotation
`pivot (50%, -120%) -12deg -> 0deg`, kerning `pair "av"`, content
`replace … with … [morph chars]`; gigglebitch `palette <name> mode
<mode>` contextual sub-syntax after an enum value. a prim may declare
`valueGrammar: "<hook-id>"`, naming a host-supplied parser for its value
span. the hook interface (both languages, same contract):

- input: token stream for the value span, declaration entry for the prim,
  context.
- output: parsed value (host-shaped), consumed span, diagnostics in the
  kit model (§6.6), and — required, not optional — **completion
  continuations** for partial input (§6.2) and **docs spans** mapping
  sub-spans to documentation. a hook that cannot complete or document
  its own syntax degrades the ide to a hole; the interface makes that a
  visible omission, not a silent one.
- hooks are registered by id in host code; the declaration references,
  never contains, code. declaration-as-data survives because the hook is
  named, versioned with the language, and covered by fixtures (§8).

decision (§11): hooks are the escape hatch, and escape hatches get
counted. the registry endpoint and cheat sheet derivation report how
many prims use hooks; if a language's hook count approaches its prim
count, the slot schema is wrong for that language and that is a spec
conversation, not more hooks.

### 4.7 statement shapes

a statement shape declares a surface form: how a line/block is spelled,
what it binds, what may trail it. slice 1 shapes needed by the audited
languages:

- `keyword-led`: `layer scanline bands 12 …` — leading keyword, prim
  name, `name value` slot pairs, optional trailing clause.
- `paren`: `blur(radius: 8) normal 50%` — name, parenthesized
  `name: value` pairs, may span physical lines, layer keyword optional.
- `bare-value`: `mirror vertical` — single-slot prim filled positionally.
- `reference`: `use grain`, bare `grain`, `use preset vhs_ghost`,
  kinesys `use "@system/line fade" as "slam-1" on word[3]` — name
  resolution per §4.8, optional alias/target/version metadata.
  **zero-argument reference is this shape with no slots, first-class.**
- `definition`: `layer grain as dither …`, `alias softblur …`,
  `sub celshade(edge: 0.3) { … }`, kinesys `prim "drop" = …`,
  `group hook = …` — binds a name in the definition graph (§6.5).
- `block`: `on <target> { … }`, `section … { … }`, `create`/`build`
  nested bodies — a header plus a context (§4.5) for the body.
- `clause-list`: kinesys prim lines' any-order comma clauses (duration,
  easing, hold, stagger, target, offset) — declared clause set with
  per-clause value types and defaults.
- `link`: `when <target|name> <lands|starts|ends> then <action>`,
  condition triggers — declared trigger/action vocabularies.
- `trailing-clause`: gigglebitch `blend|fade <blend> [<opacity>]` —
  declared as an attachable suffix with synonym handling (§4.4).

each shape declares: `id`, `spelling` (a small structured description —
leading keyword or name position, slot-pair syntax, separators — not a
grammar string in slice 1), `binds` (definition kind or none),
`contexts[]`, `trailing[]` attachable clauses, and `docs` (description +
example, feeding cheat sheet and llm prompt). dual spellings (kinesys
colon form vs target-first) are two shapes producing the same model;
the declaration says so explicitly (`sameModelAs`), so completion and
docs cover both and fixtures pin both.

### 4.8 definitions and reuse

```json
{
  "definitions": {
    "order": "define-before-use",
    "namespace": "single",
    "shadowPrims": "warn",
    "maxDepth": 3,
    "maxExpanded": 20
  },
  "reuse": {
    "policy": "flat-copy",
    "args": "declared-signature",
    "externalResolver": true
  }
}
```

- `definitions.order`: `define-before-use` (gigglebitch) |
  `forward-refs` (kinesys). drives diagnostics and rename safety.
- `definitions.namespace`: `single` (one namespace per file, gigglebitch)
  | `scoped` (per-body with outer visibility, kinesys) |
  `namespaced` (`@system/`, `@handle/`, workspace-first resolution).
  combinations are declared as a list when a language has more than one
  (kinesys: scoped + namespaced).
- `shadowPrims`: `warn` | `error` | `forbid`. gigglebitch: warn, file
  wins. the warning travels the warnings channel (§6.6), never silently.
- caps: `maxDepth` (preset inlining / sub nesting), `maxExpanded`
  (gigglebitch 20 layers after expansion). policy values, declared, so
  hostile-input bounds are visible in the declaration, not buried in
  parser constants.
- `reuse.policy`: `flat-copy` (expansion baked at parse time) |
  `deferred-reference` (by-name, resolved later, versions float/pin).
  slice 1 declares the policy; the resolution engine is a later layer
  (§3.2). what slice 1 must do now: editor services and diagnostics
  behave correctly under either (rename under flat-copy rewrites uses;
  under deferred-reference it must also consider external referrers, and
  says so).
- `reuse.args`: `none` (kinesys) | `placeholder` (gigglebitch alias `?`,
  omit-rather-than-error) | `declared-signature` (gigglebitch subs,
  args validated against every destination slot). a language may declare
  several, per definition kind.
- `externalResolver`: whether references may resolve outside the file
  (preset resolver callback, workspace strategies). the resolver itself
  is a host hook; the declaration states that it exists and what
  resolution order applies (`workspace-first`, `system-first`, …), so
  the namespace bug class — resolution behavior scattered across three
  call sites — has one declared home.

### 4.9 schema versioning

- `bacchus` integer, bumped on breaking schema change. additive fields
  do not bump; generators must ignore-or-error per §4.1's unknown-field
  rule within a version, so additive changes ship as schema minor
  releases with the field documented here first.
- every generated artifact is stamped: schema version, language name +
  version, declaration content hash, generator version. a stale artifact
  is detectable by hash mismatch in ci, which is the mechanical form of
  "the copies cannot drift."
- migrations: when the schema bumps, bacchus-nauer ships a migrator for
  declarations (they are data; migrating data is the easy kind). host
  code hooks (§4.6) version with the language, not the schema.

### 4.10 editor surface (additive, generator 0.2.0)

the vscode rows of §5 need more than vocabulary: repository capture
patterns (definition/reference scopes), operators, sigils, removed
words, and tabstop snippets. §14.3 recorded the choice — generator
repository/capture support plus declaration-carried snippet bodies —
and this is that field. a declaration may carry an `editor` section:

- identity: `scopeName`, `grammarName`, `scopeSuffix` (appended to
  every rule scope), `fileTypes`, `uuid`, `caseInsensitive` default.
- `rules[]`: ordered repository rules. each rule is exactly one form:
  - `builtin`: `comment` (from `language.comment`), `string-double`,
    `string-single`, `regex`, `color` (hex), `number` (pattern derived
    from slot units + percent acceptance, shaped by `number` options:
    sign, leadingDot, fraction, range, guard, extraUnits for clause
    units no slot declares).
  - `vocabulary`: an alternation derived from the declaration —
    `prims` (+aliases), `keywords` (word keywords only; sigils are
    literal rules), `slots`, `slotValues` (inline enum values),
    `booleans`, `enums`, `enums:<kind>`, `catalog:<name>`, `+`-joined
    for unions, with `extra`/`exclude` adjustments, `form: hyphen`
    (catalog names spelled with hyphens) or `underscore-variants`
    (hyphenated names also match their underscore spelling), and
    `lineStart` for `^(\s*)(vocab)\b` capture rules. this is the
    anti-lag mechanism: a new keyword/prim/easing highlights the day
    it is declared, with no grammar edit.
  - literal `match` / `begin`+`end` with `captures` (group → scope):
    definition/reference shapes and other surface facts vocabulary
    cannot express.
  - a group of nested `patterns`, or an `include` of another rule
    (nested only; `repositoryOnly` rules exist for includes).
- `snippets[]`: declaration-carried tabstop bodies (`name`, `prefix`,
  `body[]`, `description` — all required, prefixes unique). choice
  lists expand from the vocabulary: `{{prims}}`, `{{enums:<kind>}}`,
  `{{catalog:<name>[:hyphen]}}`, declaration order; an unknown
  expansion fails generation loudly (§5 derivation is total or loud).

without an `editor` section the generator falls back to the flat
vocabulary grammar and one snippet per statement-shape example.
snippets json carries no in-file stamp (a stamp key would parse as a
snippet); the grammar carries `generatedBy`, and the drift check
covers both files byte for byte.

### 4.11 prompt surface (additive, generator 0.3.0)

the llm prompt row of §5 needs more than vocabulary either: the
hand-built builder prompts carried an intro, worked file-shape
examples, a rules block, full prim/slot/blend/keyword descriptions,
and per-prim examples — the first generated prompt carried syntax
prose plus first sentences and was thinner (§14.3). descriptions
already live in the declaration (prim, slot, enum entry, keyword);
what was missing is the prompt-only prose and the rendering choices.
a declaration may carry a `prompt` section:

- `intro`: opening line(s). default: `you write <name> dsl
  (version <version>).`
- `guide`: language-facing prose/examples rendered after
  `docs.syntax` and before the vocabulary (file shapes, addressing,
  clause rules — the condensed grammar a model writes from).
- `rules`: language-facing rules rendered after the vocabulary.
  product policy is NOT language: reply shape, layer budgets,
  apply-mode decisions stay in the host builder, appended after the
  generated prompt. the boundary is the same one §5 draws for
  semantics hooks — if it would be wrong in copilot instructions,
  it is not in the declaration.
- `primStyle`: `slots` (default; prims render full description plus
  every slot with default/range/values/% and its description — for
  languages whose slots are surface syntax) or `prose` (full
  description only — for clause-list languages whose slots are
  internal model fields a model must never be taught to write).
- `keywords` / `enums`: `full` (every entry with description and
  usage) or `names` (default; one name-list line per kind). a
  12-keyword language teaches them; a 70-keyword language names
  them and lets the help tool carry the detail.
- `primExamples` / `primDefaults`: per-prim example line and
  default phrasing, keyed by prim name (unknown keys are a
  declaration error). rendered in both styles and in help topics.
- expansions in `intro`/`guide`/`rules`: `{{version}}`,
  `{{prims}}`, `{{keywords}}`, `{{enums:<kind>}}`,
  `{{catalog:<name>}}`, comma-joined in declaration order, with an
  optional `:pipe` suffix for ` | `-joining. an unknown expansion
  fails generation loudly. this is the anti-lag mechanism for
  prose: an easings list inside a rules block cannot drift from
  the declared easings.

the help tool data (§5) is generated beside the prompt as
`llm-help.json`: topic → text for every prim (same rendering as
the prompt entry), enum entry, keyword, statement shape, and
catalog, hash-stamped. builders load the generated prompt and help
data; live data the declaration cannot know (custom palettes,
system strategies with their moves) is appended by the host at
call time, never spliced into the generated text.

### 4.12 registry projection (additive, generator 0.3.0)

the registry endpoint payload (§5) is consumed in the shape the
clients already speak — gigglebitch's is `effects`/`params`/
`blends`/`detectors`/`palettes`/`dsl_syntax`, not the declaration's
`prims`/`slots`. that shape is a projection, and the projection is
declared, not hardcoded per language in the generator. a
declaration may carry a `registry` section:

- `primsKey`, `slotsKey`: payload keys for prims and their slots
  (defaults `prims`/`slots`). a prim projects to
  `{name, description, <slotsKey>: [...]}`; a slot projects to
  `{name, type, description, default, range, values, percent}`
  with `range` the derived display string (§5), `values` resolved
  through `valuesRef`, and absent facts absent (no `percent: false`,
  no empty `values`).
- `enums`: map of enum kind → `{key, form}` where form is
  `entries` (`{name, description}` list) or `names` (bare names).
- `catalogs`: map of catalog name → `{key}`; the payload value is
  the declared entry names (live entries are spliced by the host
  per caller, §5).
- `keywordsKey`, `syntaxKey`: payload keys for the keyword list
  (`{name, description, usage}`) and `docs.syntax`.
- `versionKey` + `versionForm`: `int` parses `language.version`
  as an integer (generation fails loudly if it cannot), `string`
  carries it verbatim.

the payload always carries the stamp fields (`generated_from`,
`declaration_hash`, `language`, `hash`, `primCount`, `hookCount`)
beside the projected keys, so a consumer-shaped file is still
hash-pinned. without a `registry` section the payload is the
declaration-shaped projection slice 1 shipped. with one, the
generated `registry.json` IS the consumer file — gigglebitch lands
it as `primitives.json` in the engine package, and the hand copy
and its cross-check tests are deleted because there is no second
copy left to police.

## 5. derivation: one declaration, every artifact

each row: what is derived, its format, and where it lands in the two
built languages. generated files are checked into the consuming repo,
stamped (§4.9), and regenerated by one command; a hand edit is overwritten
and flagged by hash mismatch, never merged.

| derived artifact | format | gigglebitch landing | kinesys landing |
|---|---|---|---|
| python driver | generated `.py` tables (slot specs, structured ranges, units, percent flags, enum sets, context legality) + small hand-written runtime (§6.7) | replaces `PARAM_RANGES`/`_PERCENT_ACCEPTING` in `dsl.py`; registry union-via-`inspect` becomes a build check | replaces parser module constants + service `PRIMS` table |
| javascript/typescript driver | generated `.ts`/`.js` tables, same content typed, + small hand-written runtime (§6.7) | replaces hand lists in the ide page parser | replaces `PRIM_NAMES`/`EASING_NAMES`/… in `dsl.ts`, `PRIMS` in `prims.ts` |
| registry endpoint payload | json, declaration projected for clients in the shape they consume (§4.12; custom catalog entries spliced per caller) | `primitives.json` in the engine package, served by `GET /builder/primitives` | `GET /prims`, `GET /strategies` metadata |
| cheat sheet | markdown, generated | `DSL-CHEAT-SHEET.md` — actually generated this time; the docstring becomes true | new; replaces hand grammar summaries |
| llm prompt + help tool data | generated text (`llm-prompt.txt`, §4.11) + topic lookup (`llm-help.json`) | `builder.py` loads both; host appends custom palettes + reply policy | `pipeline/builder.py` loads both; host appends live strategies + apply mode |
| vscode grammar | tmLanguage json | `gigglebitch-vscode` grammar | kinesys `.vsix` grammar (currently behind: no background/voices/output patterns) |
| vscode snippets | snippets json | extension snippets | extension snippets (8, hand-maintained today) |
| copilot instructions | markdown | `.github/copilot-instructions.md` where present | 67-line hand summary, generated instead |
| docs-at-caret data | part of js driver tables: span→doc mapping | ide docs strip | playground docs |
| conformance fixture expectations | §8 | both implementations run the corpus | both implementations run the corpus |

rules:

- **generated code is checked in, with a drift check.** every generated
  artifact lands in the consuming repo carrying a generated-by header
  (generator version, schema version, definition hash, §4.9), and the
  consumer's test suite includes a drift check: regenerate from the
  definition, diff must be empty. consumers never need the go toolchain
  to build, run, or deploy — only to regenerate, which is one command
  from the definition. this is the mechanical opposite of the audit's
  finding: copies that drift silently become tests that fail loudly.
  *(tacitus's recommendation, encoded; oz can overrule)*
- **hand-written code around the generator is a finding.** the only
  hand-written parts in a consuming repo are semantics hooks (§4.6) and
  the host engine. hand-written tooling — a bespoke completion list, a
  hand-maintained cheat sheet, a copied registry — means the generator
  has a gap; record it as a kit issue, fix the generator, regenerate.
- **derivation is total or loud.** if a declaration entry cannot produce
  an artifact row (a prim with no description, a slot with no default),
  generation fails naming the entry. partial generation is how the
  static cheat sheet happened.
- **display forms are derived, never stored.** range strings
  (`"4 to 20"`), usage lines, and cheat-sheet tables render from
  structured fields. the declaration contains no prose that duplicates
  a structured fact; `description`/`hint` are prose about meaning, not
  restatements of numbers.
- **generators are specified by output contract**, so a future rust
  target is a new codegen backend in the go core against §4 + fixtures,
  not a port of a driver (§3.4).
- drivers consume generated tables; neither driver parses the
  declaration json at runtime (decision, §11: generated tables keep the
  ide bundle static and the hash stamp meaningful). the registry
  endpoint serves the projection for clients that need live data
  (custom palettes, workspace strategies).
- **driver runtimes are small and generic.** the hand-written part of a
  driver implements the §6 algorithms once per language, against
  whatever declaration tables it is handed; it contains no
  language-specific vocabulary. if a driver runtime starts accumulating
  per-language branches, that is the fork re-forming and a spec finding,
  same as hook sprawl (§4.6).

## 6. editor services

reference implementation in the go core; both ides consume the js driver
(§6.7 weighs the alternatives). services are pure functions over
(declaration model, document text, caret/selection, host-supplied
definition graph). no dom, no framework, no fetch: the ide owns
rendering and transport; the kit owns analysis. that boundary is what
makes the services testable by fixtures (§8), portable across the go
reference and both drivers, and reusable by a future non-browser
editor.

### 6.1 tolerant scan contract

the foundation: a scanner that **never throws**, on any input, including
empty, hostile, and half-typed text. it produces logical lines/blocks,
tokens with 1-based line/col spans, comment handling per declaration,
multi-line joining where statement shapes require it (gigglebitch paren
form), and a best-effort structural sketch (contexts entered, shapes
matched, spans claimed by value-grammar hooks). unmatched or malformed
regions are marked as such with spans, not dropped — quarantine (§3.4)
starts here: a broken chunk is a located region, the rest of the
document still analyzes. kinesys's ts tolerant scanner and gigglebitch's
per-line tolerance are the existence proofs; the kit contract is their
union.

### 6.2 slot analysis at caret — valid continuations

given text + caret, return the set of **valid continuations**: what may
legally come next, as structured entries, not strings:

```ts
type Continuation = {
  kind: "keyword" | "prim" | "slot" | "enum-value" | "definition-ref"
      | "clause" | "literal" | "shape";
  name: string;
  insertText: string;          // composite insert, e.g. "bands 12"
  selectSpan?: [number, number]; // part to select after insert (the value)
  docs: string;                // one-line, from declaration
  advanced?: boolean;
};
```

- only tokens valid at the caret: context legality (§4.5), slots not yet
  present on the statement, enum values for the slot being filled,
  definition names in scope, clause keywords not yet used. gigglebitch's
  `slotItems` (~310 lines) and kinesys's slot popup are the models;
  both reimplement this against hand lists today.
- composite inserts carry the slot default with the value pre-selected,
  so accepting a completion leaves the user typing the number, not
  hunting for it.
- `advanced` continuations are returned flagged, filtered by the ide,
  not withheld by the kit.
- the structured form is the poop-structures seam: an input layer
  renders continuations as large tap targets; a keyboard ide renders
  them as a popup. same query, two renderers (§3.4).
- value-grammar hooks contribute continuations inside their spans
  (§4.6); outside hook spans, the kit's analysis is authoritative.

### 6.3 docs-at-caret

given text + caret, return documentation for the token/span under the
caret: prim description, slot description + range/unit/default rendered
from structured fields, keyword usage, enum entry docs, definition
summary (where defined, its signature), catalog entry docs. sourced
entirely from the declaration model + definition graph; the ide renders
it as gigglebitch's docs strip or anything else. unknown token under
caret returns the diagnostic for it (§6.6), not empty docs — the strip
should teach, especially when the text is wrong.

### 6.4 number spans and written-form nudging

- `numberSpanAt(text, caret)`: locate the numeric literal under/near the
  caret, parse its written form (`50%`, `0.35`, `1/8`, `12px`, `-12deg`,
  `0.35s`, range endpoints `40%..80%`), return span, written form,
  resolved value, and the slot it belongs to when known.
- `nudge(span, direction, coarse)`: step by the written form — percent
  steps a point, fraction steps its denominator unit, decimal steps its
  last place, unit values step the slot's declared `step` — coarse
  (shift) ×10, clamped to the slot's structured range. returns
  replacement text in the same written form. `50%` nudged is `51%`,
  never `0.51`. gigglebitch `stepNumText` and kinesys ts number stepping
  already agree on this behavior; the kit specifies it once and
  fixtures pin it.
- written form is data through the whole pipeline (§7.3). nudging is
  where users feel it; the serializer is where it is proven.

### 6.5 definition graph: rename, find-uses, go-to-definition

the host parser supplies definitions and references as data; the kit
provides the graph operations both ides need:

```ts
type Definition = {
  name: string; kind: string; span: Span; scope: string;
  signature?: Slot[]; bodySpan?: Span;
};
type Reference = { name: string; span: Span; resolvesTo?: string };
```

- `goToDefinition`, `findUses`, `rename` (returns the edit set; the ide
  applies it). rename covers definition, all uses, and — gigglebitch
  already proves this is needed — sub/alias argument names at definition
  and use sites.
- behavior under declaration policy: define-before-use languages get
  rename safety for free; forward-ref languages get the same operations
  with scope-aware resolution; deferred-reference reuse (§4.8) makes
  rename warn that external referrers may exist. shadowing (§4.8) is
  represented in the graph, so find-uses on a shadowed prim name finds
  the file definition's uses, not the prim's.
- duplicate definitions and unknown references are diagnostics (§6.6),
  produced from the graph, with both spans attached.

### 6.6 diagnostics model

one model for parse, validation, and editor analysis, both languages:

```ts
type Diagnostic = {
  severity: "error" | "warning";
  message: string;
  span: { line: number; col: number; endLine?: number; endCol?: number };
  suggestion?: string;        // did-you-mean target
  validSet?: string[];        // enumerated legal values, when finite
  relatedSpans?: Span[];      // e.g. first definition of a duplicate
  code: string;               // stable machine code, e.g. "unknown-prim"
};
```

- **positioned, collect-all.** analysis returns every diagnostic it can
  find, not the first. gigglebitch's per-line tolerance is the contract;
  kinesys python's fail-fast adapts at its boundary until its parser
  catches up (migration, §10 — the validate endpoint shape already
  carries a list).
- **did-you-mean** over the relevant vocabulary (prims, slots, enum
  values, keywords, in-scope definitions), edit-distance based with a
  declared threshold; gigglebitch `difflib` cutoff 0.6 and kinesys ts
  damerau-levenshtein are close enough that fixtures, not taste, settle
  the exact algorithm (§8).
- **teaching messages**: name the parameter and the written value,
  enumerate the valid set when finite, show an example where kinesys
  already does (`a fixed duration needs a value, e.g. '0.35s fixed'`).
  messages are generated from declaration data where possible, so a new
  prim gets good errors by being declared well.
- **warnings channel** separate from errors: shadowing, dry-run catalog
  warnings, deferred-resolution notices. warnings never block validity;
  they are never silently dropped either.
- **instructional migration errors**: renamed/removed vocabulary
  declares its successor in the declaration (`renamedFrom`,
  `removedIn` + `useInstead`), producing errors like gigglebitch's
  `'block' is now 'sub' — rename…`, with the body consumed so one
  migration does not cascade into twenty errors.
- **stable codes** so ides, fixtures, and llm repair loops can match on
  `code` instead of message text. message text may improve freely;
  codes are api.
- formatted form is `dsl:line:col: message` (gigglebitch) /
  `file:line:col: message` (kinesys) — one formatter, host supplies the
  prefix. never a traceback, never a bare exception string.

### 6.7 how editor services run in the browser

oz's ruling puts the reference implementation in go; the ides are in the
browser. three ways to bridge that, weighed honestly:

**(a) go core compiled to wasm.** one implementation, zero algorithmic
drift, works offline once loaded. costs: a go wasm binary carries the
runtime and gc — even a small program lands around 2mb uncompressed,
roughly 600kb–1mb gzipped, before our code does anything; that is real
weight on a phone ide, paid on first load and cache eviction. the
js↔wasm boundary marshals strings/objects per call; editor services run
per keystroke, so the api must be batched and the module kept resident,
which is doable but is design constraint forever. debugging across the
boundary is worse. tinygo shrinks the binary substantially but is a
subset with its own compatibility risks; betting slice 1 on it trades a
known cost for an unknown one.

**(b) js driver implements the generic algorithms once.** generated
tables carry everything language-specific; a small hand-written js
runtime implements scan/slot/docs/nudge/diagnostics against those
tables; conformance fixtures (§8) verify it against the go reference on
every corpus case. costs: the algorithms exist twice (go reference, js
runtime) — that is the honest price, and it is bounded, because the
algorithm set is small and closed (§6.1–6.6) and both existing ides
already prove these algorithms in js. benefits: bundle stays small,
latency is zero, offline is trivial, debugging is native. drift risk is
real but it is exactly what fixtures exist to catch, mechanically, in
ci, before a consumer ships.

**(c) service call to a go daemon.** always current, no bundle cost.
dead on arrival for the interactive services: completion, docs-at-caret,
and nudging are per-keystroke and must be synchronous and offline-capable
— the gigglebitch ide already treats its validate call as debounced
enhancement with local fallback, which is the right shape for
validation and the wrong shape for typing. a daemon remains the right
home for validate/dry-run (§7), where it already lives.

**recommendation (tacitus's, under oz's go ruling and thesis): generated
editor tools are the default.** this is option (b) stated in the thesis's
terms: the go generator produces the browser-side tooling from the
definition — generated js/ts tables and editor model per language, over
one small generic js runtime that belongs to the kit, not to any
language. no language hand-writes ide services; that was the fork. the
generic runtime is held honest by fixtures against the go reference.
wasm (a) is only for if generated js proves insufficient, with a concrete
trigger: if fixtures start catching driver drift regularly, or the js
runtime grows per-language branches (§5), the generated approach has
stopped paying for itself and wasm's bundle cost becomes the cheaper
option. that decision gets made from fixture evidence, not taste.

## 7. validate contract and serializer contract

### 7.1 validate endpoint

both languages already converged on this shape by hand; the kit makes it
the contract:

```json
{
  "valid": true,
  "layers": 3,
  "errors": [ { "code": "unknown-prim", "message": "…",
                "line": 4, "col": 7, "suggestion": "scanline" } ],
  "warnings": [ ],
  "normalized": "layer scanline bands 12 fade screen 80%\n"
}
```

- **always 200** for well-formed requests, valid or not. invalid dsl is
  data, not a transport error. (auth/rate-limit/malformed-json remain
  transport errors; the contract covers dsl validity only.)
- `errors`/`warnings` are diagnostic objects (§6.6), collect-all. the
  current kinesys single-string error list migrates to this; gigglebitch
  already returns structured errors.
- `layers` is the host's unit count (layers, moves, sections) — named
  per language in the declaration (`validate.unit`), shape unchanged.
- `normalized` is the serializer output (§7.3) when parseable, else
  null. clients diff normalized against input to show what the parser
  understood; that only works because the serializer never rewrites
  spelling.
- request carries the dsl text plus host context (catalog splices,
  workspace definitions, resolver inputs). response carries declaration
  stamp (language version + hash, §4.9) so a client can tell which
  vocabulary validated it.

### 7.2 dry-run hook

validation depth is declared per language: `validate.dryRun: "render" |
"resolve" | "none"`, with a host hook behind it. gigglebitch: render at
128×128, because parseable ≠ renderable. kinesys: resolve-only (compile
+ resolution check, no render — timings/assets are render-time inputs).
a future language: whatever its host can cheaply execute. dry-run
failures are diagnostics with spans where attributable, warnings where
not (palette substitution). the hook is the thin end of the
host/runtime contract seam (§3.2): host execution behind a declared
interface, kit-owned reporting.

### 7.3 serializer contract: never rewrite spelling

- every value carries raw written form + resolved value
  (gigglebitch `ParamValue{raw, value}`, kinesys ts
  `Rational {num, den, as}`); the serializer emits raw. `50%` stays
  `50%`, `1/2` stays `1/2`, `fade` vs `blend` preserved, optional
  keyword presence preserved, bare-value form preserved, paren inner
  text verbatim including newlines.
- definitions re-emit verbatim from raw spans; statements reconstruct
  from model + raw values. there is no canonicalizing formatter, by
  design: text view ⇄ graphical view losslessness is worth more than
  uniform style. a formatter may arrive later as an explicit,
  opt-in rewrite; it is not the serializer.
- ir evolution is additive with omit-when-unset keys (kinesys
  discipline): old files compile byte-identical across kit versions.
  fixtures pin this (§8).
- round-trip is a fixture property, not a hope: parse → serialize →
  parse is identity on model and on text for every fixture input that
  is valid.

## 8. conformance fixtures

the contract that stops drift one level up. a fixture corpus, owned by
bacchus-nauer, consumed by every implementation (python tables + host
parser, go reference, future targets).

### 8.1 format

one json file per language per area, cases as data:

```json
{
  "language": "gigglebitch",
  "declarationHash": "…",
  "cases": [
    {
      "id": "unknown-effect-suggests",
      "input": "layer scanlien bands 12",
      "expect": {
        "valid": false,
        "diagnostics": [
          { "code": "unknown-prim", "line": 1, "col": 7,
            "suggestion": "scanline" }
        ]
      }
    },
    {
      "id": "caret-after-effect-offers-slots",
      "input": "layer scanline ",
      "caret": 15,
      "expect": { "continuationsInclude": ["bands", "fade"],
                  "continuationsExclude": ["palette"] }
    }
  ]
}
```

case kinds: `validate` (validity + diagnostics by code/span/suggestion),
`continuations` (include/exclude sets at a caret — sets, not exact
ordering, so ranking may improve without fixture churn), `docs`
(span → doc key), `nudge` (input span + direction → replacement text),
`roundTrip` (input → normalized text), `rename` (input + target + new
name → edit set), `namespace` (resolution outcomes, §10).

### 8.2 who runs them, what passing means

- bacchus-nauer's own ci runs the go reference and both drivers
  (python, js) against the full corpus; a driver that disagrees with
  the reference fails here first, before any consumer sees it.
- each consuming repo runs the corpus subset for its language against
  its python driver + host parser and its ide build, in its own ci. a fixture
  failure in a consumer is a consumer bug or a spec change — never a
  fixture to quietly edit. fixture changes land in bacchus-nauer with a
  spec amendment note (§11) and propagate by version bump.
- diagnostics match on `code`, span, and suggestion; message text is
  matched loosely (substring) or not at all. codes are api (§6.6);
  prose is free to improve.
- the corpus starts from the audited languages' existing test suites:
  gigglebitch `test_dsl_v2.py` / `test-frontend-dsl.mjs`, kinesys
  `tests/test_dsl.py` (127 tests). cases that pin vocabulary behavior
  migrate; cases that pin engine semantics stay home. migration of
  cases is part of slice 1 acceptance (§10), because a corpus written
  from imagination instead of from the existing suites would pin the
  wrong things.

## 9. slice 1 scope, non-goals, build order

**in scope:** go core with declaration schema + validator, code
generators (§5 table), reference editor services (§6), fixture runner;
python and js drivers; diagnostics model; validate contract shape;
fixture corpus; migration of gigglebitch registry and kinesys prims
(§10).

**explicit non-goals for slice 1:**

- no parser, no grammar notation, no bnf input. host parsers keep
  parsing; they consume generated tables.
- no changes to either language's surface syntax. if migration requires
  a surface change, that is a finding to report, not a change to sneak.
- no definition/reuse engine, no resolution engine. policy is declared
  (§4.8); engines are later layers.
- no expression/control-flow core, no incremental parser, no runtime
  contract. seams only (§3.2).
- no poop-structures declaration. its built-in layer will be declarable
  when its surface exists; declaring it now would pre-decide syntax
  (§3.4).
- no new ide ui. services plug into the existing ides; rendering stays
  theirs.
- no lsp server. vscode gets generated grammar + snippets (§5); an lsp
  wrapping §6 services is a later, obvious consumer, not slice 1.

**build order** (each step independently useful, each lands with
fixtures):

1. go core skeleton: schema + declaration validator + gigglebitch
   declaration migrated from `primitives.json` (structured ranges
   throughout).
2. python + js codegen and driver runtimes; gigglebitch parser and ide
   consume generated tables; `PARAM_RANGES`/`_PERCENT_ACCEPTING`
   deleted.
3. cheat-sheet + llm-prompt + registry-payload generators; static cheat
   sheet replaced by generated, docstring made true.
4. go reference editor services + js driver parity behind fixtures;
   gigglebitch ide slot analysis/docs/nudging swapped to the js driver.
5. kinesys declaration (prims from `prims.ts` shape, easings
   single-sourced, contexts declared); generators land in python
   package, service, and playground; six vocabulary copies collapse to
   generated artifacts.
6. vscode grammar/snippet generation for both; copilot instructions
   generated.
7. fixture corpus consolidated from both suites; both repos' ci runs
   it; cross-check tests between hand copies deleted, replaced by
   generation + hash stamps.

## 10. migration proof: what "done" means for slice 1

slice 1 is accepted when all of the following are verified, not
asserted, **without changing either language's surface**:

**gigglebitch:**

- registry declared once in bacchus-nauer schema; core and api copies
  replaced by generated artifacts with hash stamps.
- `PARAM_RANGES` and `_PERCENT_ACCEPTING` deleted from `dsl.py`; ranges,
  units, percent flags come from generated tables. the cross-check test
  that policed the duplicate is deleted because the duplicate is gone.
- cheat sheet actually generated; regenerating produces the committed
  file byte-identical; the server docstring claim becomes true.
- ide slot analysis, docs-at-caret, and nudging run on kit editor
  services; existing ide tests pass against them.
- validate endpoint shape unchanged for clients; diagnostics carry
  stable codes.

**kinesys:**

- prims declared once (from the `prims.ts` shape); parser constants,
  service `PRIMS`, `dsl.ts` name lists, and `prims.ts` tables replaced
  by generated artifacts.
- **easings single-sourced**: one list in the declaration; python and
  ts both derive; the 5-vs-10 disagreement is gone and fixture-pinned.
- **namespace bug class covered**: fixtures pin `@system/` parse-time
  validation, `@handle/` deferred behavior, workspace-shadows-system,
  and specifically `use "@oz/the slam"` producing the declared outcome
  instead of silent unqualified resolution. whether the three call
  sites are fixed by generated resolution tables or by hand against the
  fixtures, the fixtures are the proof.
- context legality declared (§4.5); the eight boolean flags derive from
  or are replaced by generated context tables.
- vscode grammar generated, covering current keywords
  (background/voices/output included).

**both:**

- fixture corpus (§8) runs in both repos' ci against the go reference
  and both drivers; round-trip identity holds on all valid fixtures.
- no surface syntax change: every existing example/preset/strategy file
  parses and validates identically before and after migration, proven
  by running the existing suites, not by inspection.
- hook count (§4.6) reported for both languages; if either language
  needed hooks for a large fraction of its prims, that is reported as a
  schema finding, not buried.

## 11. decisions log and open questions

### 11.1 decisions

each decision names whose call it was. oz's calls bind; tacitus's calls
are encoded so building can proceed and are cheap to overrule before
slice 1 step 2 (§9) makes them load-bearing.

- **name: bacchus-nauer.** oz's typo, kept as infrastructure. oz can
  rename; nothing depends on it. *(oz, by typo; tacitus, by keeping it)*
- **slice 1 = registry + editor services.** not a parser, not a grammar
  notation. *(oz, 2026-12-15 tap)*
- **kit language: go core + codegen + python/js drivers.** the core
  implementation is go — schema validation, code generation, reference
  editor services, fixture runner — generating per-language code
  (python tables + driver, javascript/typescript tables + driver,
  vscode grammar/snippets, cheat sheet, llm prompt, registry payload).
  drivers are generated tables plus a small generic runtime,
  fixture-verified against the go reference. extends oz's standing
  more-go direction (go daemons/backends/clis) to the kit itself.
  *(oz's call, 2026-12-15 ~15:32 cst, overruling tacitus — see declined
  below)*
- **declined: typescript reference implementation.** tacitus's original
  proposal — ts reference editor services, generated python tables —
  overruled by oz in favor of the go core above. recorded as declined,
  not erased: the reasoning (editor services live in the browser) is
  answered by the js driver + fixtures (§6.7), and if driver drift ever
  makes wasm or a ts reference attractive again, this entry is where
  that conversation resumes. *(tacitus proposed, oz declined)*
- **declaration-as-data.** the vocabulary declaration is a typed,
  schema-validated json document; drivers consume generated tables
  derived from it; shared conformance fixtures are the anti-drift
  contract. rationale: both languages forked python-canonical + js-ide;
  a kit whose vocabulary lived in one implementation and was copied to
  the other would re-create the fork one level up. implementations
  replaceable, declaration + fixtures are the contract. *(tacitus's
  call, stands under oz's go ruling)*
- **generated tables, not runtime declaration parsing in the browser.**
  the ide consumes the generated js driver; the registry endpoint
  serves live projections. *(tacitus)*
- **central thesis: the definition is the only authored artifact.**
  the go generator produces all tooling and structure — browser editor
  tools, parsers/validators/serializers, drivers, docs, cheat sheet,
  llm prompt, vscode grammar/snippets, validate scaffolding, fixture
  scaffolding. semantics hooks are the explicit, typed, few hand-written
  seam; hand-written tooling around the generator is a generator gap,
  not workflow. *(oz's thesis, 2026-12-15 ~15:34 cst)*
- **generated artifacts checked in + drift check in tests** (§5):
  generated-by header + definition hash, regenerate-and-diff-empty as a
  test, consumers never need the go toolchain to build/run, regeneration
  is one command. *(tacitus's recommendation, encoded)*
- **browser execution: generated editor tools by default, wasm only if
  generated js proves insufficient** (§6.7). *(tacitus's recommendation
  under oz's go ruling and thesis)*
- **json declaration format.** both existing registries and both
  consumer languages already speak it. a typed authoring layer may
  generate the document later. *(tacitus)*
- **structured ranges, derived display strings.** the stored form is
  data; `"4 to 20"` is rendered, never authored. *(tacitus, from audit
  evidence)*
- **collect-all tolerant diagnostics as the kit contract**, even though
  kinesys python is fail-fast today; the endpoint shape already carries
  a list, and editor services require tolerance anyway. *(tacitus)*
- **written-form preservation is a contract**, full form, even though
  kinesys python implements half today. *(tacitus, from gigglebitch's
  designed invariant)*
- **value-grammar hooks are counted and reported** (§4.6); hook sprawl
  is a schema finding. *(tacitus)*
- **no surface changes during migration** (§10). findings get reported,
  not snuck. *(tacitus)*
- **spec before implementation; repo + discord registration at spec
  time**, per standing rules (every project a repo from the start, new
  public repo evaluated for the discord git feed same session).
  *(oz, standing rules 2026-12-10 and 2026-12-15)*
- **language preferences around the kit.** oz personally likes ruby and
  javascript (scripts default ruby/js), perl is "also pretty cool",
  python is his least liked — nothing wrong with it, just preference.
  implications: the python driver exists because gigglebitch/kinesys
  canonical parsers are python — maintenance reality, not preference;
  new scripting/tooling around the kit defaults ruby/js/go, not python,
  where the ecosystem does not force python; a ruby driver is the
  natural third-driver candidate and a good generality test for the
  codegen — later slice, not slice-1 scope creep. *(oz, 2026-12-15)*

### 11.2 open questions

- **browser execution confirmation** — §6.7 recommends generated
  editor tools by default, wasm only if generated js proves
  insufficient (fixture-evidenced drift). if oz wants wasm from the
  start despite bundle cost, that changes build step 4. *(oz's call,
  tacitus recommendation recorded)*
- **where declarations live**: in bacchus-nauer (one repo, both
  languages' declarations) or in each language's repo (kit ships schema
  + generators + fixtures only)? spec lean: language repos own their
  declarations, bacchus-nauer owns schema/generators/services/fixtures
  and the fixture corpus references declarations by hash. fixtures
  living apart from declarations is the friction; unresolved.
  *(oz's call, tacitus lean recorded)*
- **package distribution**: how consumers get the go core and drivers —
  go binary release, `go run` from a sibling checkout, vendored
  generated artifacts only, npm package for the js driver? slice 1 can
  start with generated artifacts checked in and the core run from a
  sibling checkout; that will not survive a third consumer. *(tacitus
  to propose during build step 1, oz to rule)*
- **did-you-mean algorithm**: difflib-style vs damerau-levenshtein,
  threshold value. fixtures settle it; someone has to write the first
  fixtures from both suites and see where they disagree. *(tacitus,
  during build)*
- **kinesys python serializer + written-form completion**: required by
  §7.3 contract, currently ts-only. is that slice-1 migration work or a
  declared deviation with a fixture-marked gap? spec lean: declared
  deviation, gap visible in fixtures, closed when the definitions/
  values layer lands. *(oz's call)*
- **llm prompt derivation depth**: generated prompt text from
  declaration is in §5; whether the builder chat's repair loop should
  consume diagnostics codes (§6.6) directly is a builder-design
  question this spec does not decide. *(later, with builder work)*
- **poop-structures seams**: §3.2/§3.4 name them; nothing here should be
  read as designing its syntax, its input layer, or its runtime. the
  what-arrives-first question remains oz's to answer in its own time,
  and layer 5 design waits for it. *(oz's call, explicitly not rushed
  by this spec)*

## 12. consolidation roadmap for the existing dsls

oz, same conversation as the go ruling: "we need to go through and
consolidate everything for the other DSLs and make sure they all make
sense and don't have all the unnecessary duplication." this section
sequences that work against slice 1. the rule: **consolidate by hand
only what the kit will not replace; anything whose consolidated shape
the kit will generate waits for the kit**, or we pay for the same
consolidation twice — once into a hand shape, once into the generated
shape. this task specs the roadmap; it does not start the consolidation.

### 12.1 do-now class: kit-independent, safe immediately

none of these depend on bacchus-nauer existing, and none of their fixes
get thrown away when slice 1 lands:

- **kinesys namespace bug** (three sites testing literal `"handle"`,
  §2.2): `use "@oz/the slam"` silently resolving unqualified is a live
  correctness bug, not duplication. fix now, by hand, in all three
  sites; slice 1 later pins the behavior with fixtures (§10) so it
  cannot regress. waiting for the kit to fix a silent mis-resolution
  would be exactly backwards.
- **easings drift, 5 vs 10** (§2.2): decide which list is true — that
  is a language decision only oz/the renderer can make, and the kit
  cannot make it either; it can only single-source the answer. decide
  now, align the hand lists now, single-sourcing arrives with §10.
- **hand-synced vendored dsl copy in kinesys-service** (§2.2): currently
  byte-identical, nothing enforces it. add the enforcement now — a
  sync script plus a ci diff check, or a documented copy step with a
  hash check — whichever is smallest. slice 1 replaces the copy with
  generated artifacts; until then, "currently in sync" should be a
  checked fact, not a memory.
- **gigglebitch cheat-sheet docstring** claiming generation that does
  not happen (§2.1): fix the docstring now to say the file is static
  and hand-maintained until bacchus-nauer generates it. one line, and
  it stops the next reader trusting a guard that does not exist. the
  generated cheat sheet itself is kit-dependent (§12.2).
- **stale spec numbers**: kinesys spec cli section claiming 61 tests
  against 127 actual, v0.2 references where v0.3 shipped, gigglebitch
  spec location drift. correct the records now; stale numbers are how
  audits waste their first hour. (this spec's §2 is the corrected
  baseline as of 2026-12-15.)
- **vscode grammars behind both languages** (kinesys grammar missing
  background/voices/output; gigglebitch extension deferred items):
  hand-update now only if someone is actively editing those files in
  vscode and hitting the gaps; otherwise this is the one do-now item
  that may rationally wait, because generated grammars are a slice-1
  derivation (§5) and hand tmLanguage work is precisely what generation
  replaces. judgment call per language, recorded either way.

### 12.2 kit-dependent class: waits for slice 1

hand-consolidating any of these now builds a shape the kit then
replaces:

- **registry single-sourcing** (gigglebitch core/api duplicate +
  `PARAM_RANGES` re-declaration; kinesys six vocabulary copies):
  this *is* slice 1 (§9 steps 1–2, 5). a hand-merged registry in the
  meantime would be a seventh shape.
- **retiring the python/js parser forks** (gigglebitch ide parser,
  kinesys `dsl.ts`): slice 1 does not retire the parsers (§9 non-goals)
  but collapses their vocabulary/editor layers onto generated tables +
  drivers. parser-level unification, if ever, is a later-layer
  decision made with fixture evidence about where the forks actually
  disagree.
- **generated cheat sheet, llm prompt, vscode grammar/snippets,
  copilot instructions** (§5): all derivation outputs. hand-polishing
  the static versions beyond the §12.1 docstring fix is waste.
- **serializer + did-you-mean parity** (kinesys python lacks both,
  §2.2): the kit contract (§6.6, §7.3) defines the target; closing the
  gap is migration work under §10, possibly as a declared deviation
  (§11.2). hand-porting ts behavior into python before the contract
  and fixtures exist risks porting the wrong half.
- **context-legality tables, namespace resolution tables**: generated
  from declaration (§4.5, §4.8). the §12.1 bug fix is hand work; the
  tables that make the bug class impossible are kit work.

### 12.3 sequence

1. **now, independent**: namespace bug fix, easings truth decision,
   vendored-copy enforcement, cheat-sheet docstring, stale numbers.
   small, separate commits in their own repos, each verified.
2. **slice 1 build** (§9 order): gigglebitch declaration → codegen +
   drivers → derivation artifacts → editor services parity → kinesys
   declaration → vscode generation → fixture consolidation.
3. **after slice 1 acceptance** (§10): delete what generation replaced
   (cross-check tests, hand lists, static cheat sheet), then re-audit
   both languages for the next duplication layer — parser forks,
   builder prompts, service tables — with the same method as §2:
   read code, count copies, sequence by what the next kit layer
   replaces.

the consolidation is done when a vocabulary change is a one-line
declaration edit plus regeneration, in both languages, proven by
fixtures — not when the copies merely agree today.

## 13. risks and mitigations

oz asked what downsides of the central-generator approach he might not
be noticing. these, in priority order. each risk is marked with whether
slice 1 actually tests it or it remains open after slice 1 — a risk
slice 1 does not test does not get to be called handled.

### 13.1 sample bias / overfit

the audit's n=2 built languages are not independent samples.
gigglebitch took its surface from kinesys; then kinesys adopted
gigglebitch's design plan back (§2). what looks like a shared kernel may
be one family's shape, converged by hand, not a universal. a generator
built from this sample may generate *our* languages beautifully and be
wrong about languages in general — and worse, may bias the next language
toward the family shape before its own shape is known.
poop-structures is the standing counterexample: general programming,
process semantics, partial programs, non-keyboard input (§2.3). it does
not fit, and the spec's seams (§3.2, §3.4) are a bet about where it will
press, made without a single example program to test against.

mitigations: slice 1's migration proof runs on both built languages
without surface changes (§10), which at least proves the kernel covers
the family without contortion; poop-structures seams are named and its
syntax explicitly not pre-decided; a ruby driver (§11.1) is a generality
test for codegen against a language family the kit was not derived
from; the definition format is versioned (§4.9) so it can change when a
real counterexample lands.

**slice 1 tests:** family coverage. **remains open:** universality —
only poop-structures (or a genuinely foreign language) tests that, and
it cannot until its surface exists.

### 13.2 abstraction tax / meta-recursion

every language quirk needs definition-format expressiveness or a hook:
kinesys pivot/replace-with value grammars, gigglebitch blend clause and
sub snapshot semantics, dual spellings, synonym memory. too weak a
format and escape hatches proliferate until generated tooling is no
longer the whole story — the declaration becomes a fig leaf over
hand-written everything. too strong and the definition format becomes
another dsl, needing its own editor services, diagnostics, and docs —
the kit, recursively, with the same drift problems one level up. there
is no stable point that can be derived in advance; there is only
watching which side the pressure comes from.

mitigations: explicit hook budget — hook count reported per language
(§4.6, §10), hooks typed and few; every escape recorded as
generator-gap evidence (§5), so format growth is driven by counted
need, not speculation; definition format stays data (json, §4) rather
than growing syntax, which caps how dsl-like it can become without a
deliberate spec change.

**slice 1 tests:** hook counts on both languages, format expressiveness
against real quirks. **remains open:** where the equilibrium sits;
that is learned over languages, not in one slice.

### 13.3 blast radius / versioning

one generator change regenerates every language. the central thing is
also the central failure: a generator bug, a schema change, or a bad
release touches gigglebitch, kinesys, and everything after them at
once. the same centralization that deletes drift concentrates risk.

mitigations: generator version pinned per consuming language — a
language regenerates when it chooses, not when the kit releases;
definition hash + generator version in every generated header (§4.9);
staged regeneration (one language first, fixtures green, then the
rest); drift test (§5) makes regeneration diffs reviewable before they
land; checked-in generated code means a broken generator cannot break
running languages — they keep shipping the last good generation while
the generator gets fixed.

**slice 1 tests:** pinning, headers, drift test, staged regeneration
across two languages. **remains open:** blast radius at n>2 languages,
and schema-major migration (§4.9) under real pressure.

### 13.4 generated-code debugging

errors and stack traces will point into generated code nobody wrote.
debugging a validation failure through generated tables is slower than
through hand-written code, and the temptation to just edit the
generated file — recreating the fork — arrives exactly when someone is
tired and the bug is urgent.

mitigations: generated code is readable code — named tables, comments
citing the definition entry each block came from, no minified cleverness;
diagnostics carry definition-line attribution where the fault is in the
definition, so the error points at the authored artifact; the
never-edit-generated rule is enforced by the drift test (§5), not by
convention — an edited generated file fails tests immediately, while
the context is fresh, instead of drifting silently.

**slice 1 tests:** readability and drift enforcement in practice.
**remains open:** attribution quality for deep semantic errors; learned
from real debugging sessions.

### 13.5 homogenization

a registry-shaped definition biases future languages toward looking
alike: keyword-led lines, slot pairs, the same completion popup, the
same docs strip. languages must feel like themselves — the same rule as
themes being reskins that must feel like the thing, not palette swaps.
bespoke editor ux may not generate well: gigglebitch's slider mirror and
written-form nudging, kinesys's stage preview, poop-structures' chunk
input. if the generated editor is merely adequate everywhere, each
language loses the specific feel that made it worth building, and the
kit becomes a homogenizer with good intentions.

mitigations: statement shapes and editor services are declared/generated
at the analysis layer (§6), while rendering and bespoke interaction stay
host-owned — the kit generates what is valid, documented, and
completable, not how it feels; per-language editor extensions are
allowed on top of generated services, recorded as extensions rather
than forks; the poop-structures seam (§3.4) explicitly protects a
non-keyboard, non-popup input model from being designed out.

**slice 1 tests:** whether gigglebitch/kinesys ides keep their feel on
generated services. **remains open:** whether the *next* language gets
designed toward the kit instead of toward itself. that is a discipline
risk, not a code risk, and no test catches it.

### 13.6 per-language work does not go to zero

driver runtimes are hand-written per language (§5, §6.7): python and js
runtimes implement the §6 algorithms against generated tables. fixtures
are the only thing keeping them honest, so fixture completeness becomes
load-bearing — and incomplete fixtures give false confidence, which is
worse than no fixtures, because it converts unknown drift into assumed
agreement. the audit's forks diverged in exactly the places nobody
tested.

mitigations: fixture corpus seeded from both existing suites, not
imagination (§8.2); fixture gaps declared visibly (the kinesys python
serializer deviation, §11.2, is marked in fixtures, not hidden);
continuation/diagnostic fixture kinds cover editor behavior, not just
validity; a driver change without fixture coverage for the changed
behavior is incomplete work by definition.

**slice 1 tests:** fixture corpus against go reference + both drivers.
**remains open:** completeness itself — unknowable in advance, only
improvable every time a real divergence is found and pinned.

### 13.7 opportunity cost / yak-shave

kit work is not language work and not music work. a generator for dsls
is two levels of meta away from a song a day, and meta work expands:
there is always one more derivation, one more layer, one more language
it could host. the failure mode is a beautiful kit and no new languages
written in it.

mitigations: migration-proof acceptance (§10) — slice 1 is done when
two real languages run on it, not when the kit feels complete; slice
discipline (§9 non-goals) with later layers as named seams, not
roadmap commitments; the consolidation roadmap (§12) sequences kit work
against direct fixes so the kit never becomes the reason a live bug
waits.

**slice 1 tests:** whether slice 1 ships at slice size. **remains
open:** every later layer's cost/benefit, judged when proposed, with
this section as the standing objection.

### 13.8 hostile-input properties replicate too

generated parsers and validators must preserve the properties the
hand-written ones earned: expansion caps, depth limits, no eval,
tolerant collect-all errors, bounded work on hostile input (§4.8,
§6.1, §6.6). centralization cuts both ways — a generator bug in cap
handling or error tolerance replicates into every language at once,
including the public validate endpoints.

mitigations: caps and bounds are declaration data (§4.8), generated
into every driver, not re-implemented per language; hostile-input cases
are fixture cases (§8) — oversized expansion, deep nesting, malformed
unicode, unterminated blocks — run against reference and drivers alike;
the tolerant-scan never-throws contract (§6.1) is fixture-tested with
fuzz-ish inputs, not just curated ones.

**slice 1 tests:** caps/tolerance fixtures on both languages' drivers.
**remains open:** novel hostile classes; the fixture corpus grows by
incident, like every security corpus.

## 14. build record: consolidation + slice 1 (2026-12-15)

oz commissioned "do the consolidation fixes then build slice one"
2026-12-15 ~15:54 cst. phase order held: §12.1 first, then slice 1.

### 14.1 consolidation (§12.1) — done, with named remainders

- kinesys namespace bug fixed at all three sites (kinesys-service
  `9355d10`), regression suite `pipeline/test_namespaces.py` (10 tests;
  pre-fix exactly the 3 handle tests failed). **prod deploy still owed**
  (`./deploy.sh` in kinesys-service; canonical-switch flip is oz's).
- easings truth established from the renderer: **5** (kinetic.py
  implements five; render hard-errors otherwise). python lists already
  equaled the five and are now test-pinned; ts completion/parser shrunk
  10→5 during slice 1. internal playground easings easeIn/snap had no
  dsl spelling then; declared end to end 2026-12-15 (§14.3, gap 5).
- vendored-copy enforcement landed: `scripts/sync-dsl.mjs` + sha256
  manifest + in-suite test (kinesys-service `2fc2cde`). canonical
  kinesys dsl remains unversioned on disk (`suno/lyric-video/dsl/`);
  the vendored copy + manifest are its versioned record.
- gigglebitch cheat-sheet generation lie fixed at 5 sites, guard test
  added (every registry name mentioned in sheet), stale numbers
  corrected in both languages, vscode judgment recorded per language:
  wait for generated grammars (§14.3 records why generated is not yet
  wired).
- suites: kinesys canonical/vendored dsl 127→129, pipeline 50→67;
  gigglebitch core paren 53, subs 114, builder 58→59, frontend 640.

### 14.2 slice 1 — built

- go core (`cmd/bacchus`, `internal/{decl,gen,editor,fixtures}`):
  declaration schema + validator (unknown fields error, structured
  ranges, description/default required), generators for the full §5
  table, reference editor services (§6), fixture runner crossing the
  real driver seam (cli json stdin/stdout). deterministic generation
  is test-pinned (map iteration drifting artifacts was caught twice).
- drivers: small generic python + js runtimes (`drivers/`), no
  language vocabulary. one driver bug found by fixtures and fixed in
  all three implementations: nudge dropped the sign on negative
  numbers (`-38deg` → `39deg`).
- declarations: gigglebitch 29 prims/71 slots, kinesys 10 prims/44
  slots, each byte-identical between language repo (authored home:
  gigglebitch-core `gigglebitch/declaration.json`, kinesys-service
  `pipeline/declaration.json`) and this repo's fixture copy, hash-
  stamped everywhere. **decision (tacitus): declarations live in
  language repos; bacchus-nauer carries fixture copies; hash equality
  is the contract** — resolves §11.2 declaration-home lean.
- fixtures: gigglebitch 28 cases, kinesys 32 cases, **all green on go
  reference + python driver + js driver**. namespace bug class pinned
  (`@oz/the slam` → valid + deferred-namespace warning;
  `@system/nope` → error). bare-clause `snap` undiagnosed by reference
  diagnostics was pinned as-is then; snap is declared now (§14.3).
- migration proof, gigglebitch: `PARAM_RANGES`/`_PERCENT_ACCEPTING`/
  `PX_PARAMS` hand tables deleted from `dsl.py`, generated tables
  imported; cheat sheet actually generated and guard-green; validate
  diagnostics carry stable codes additively (error string list
  unchanged); ide offline fallbacks read generated tables + driver
  exposed (full slot/docs/nudge swap remaining, §14.4); core suites
  paren 53, subs 114, **test_dsl_v2 100 pass**; api builder 63;
  frontend 647. no surface change (two error messages gain `.0` on
  float bounds the hand table spelled as ints).
- migration proof, kinesys: parser constants, context-legality flags
  (all 6 contexts derived, tuple-identical verified before swap),
  server PRIMS/EASINGS, builder lists, ts name lists all derive from
  generated tables; easings single-sourced (remaining hand lists are
  semantics: kinetic.py functions, prims.ts internal model, spec
  prose test-pinned, vscode pattern, EASING_IN keys); copilot
  instructions generated; suites canonical/vendored 129, pipeline 71.
- **hook budget: gigglebitch 2/29 prims, kinesys 5/10 prims**
  (position/scale axes, rotation pivot, kerning pair, content
  replace). combined 7/39. kill criterion not triggered — gigglebitch
  fits the slot schema cleanly; kinesys at half is the §4.6 schema
  conversation, recorded: clause-list shapes have no slot declaration
  of their own (the per-prim `ease` slot is a workaround), and
  reference diagnostics mismatch kinesys in places (`as` extraction
  pollutes the definition graph; slot continuations insert registry
  field names that are not dsl). next schema revision should declare
  clauses as first-class slots and definition-binding per shape.

### 14.3 honest gaps against §10

- **vscode grammars: gap closed 2026-12-15** (oz held prod deploy
  until the kit "supports all the things properly"; no prod deploys
  in this work). generator 0.2.0 learned repository/capture rules +
  tabstop snippets via the declaration `editor` section (§4.10):
  vocabulary alternations derive from the declaration, capture/
  operator/sigil rules and snippet bodies are declaration-carried,
  snippet choice lists expand from the vocabulary. parity proven by
  pattern/scope inventory diff against the hand grammars:
  gigglebitch identical scope set and identical word lists per rule
  (12 repository rules; 29 effects, 20 blends, 51 parameters, 47 enum
  values; number fraction folded into the main pattern, 19→18 leaf
  patterns, same tokens); kinesys identical scope set, same 22
  includes/23 rules, gen-only coverage persist/x/y keywords and
  underscore easing spellings. snippets: gigglebitch 5/5 identical;
  kinesys 12/15 identical, 3 choice lists reordered to declaration
  order, +3 new (background/voices/output). wired into both
  extensions with regenerate-and-diff drift checks
  (`scripts/generate.mjs --check`, in gigglebitch `npm test`;
  standalone checkouts skip loudly, same contract as the language
  repos); local `generate-grammar.py` retired. vsix repackaged:
  gigglebitch 0.1.2 (disk was 0.1.0 vs package.json 0.1.1), kinesys
  0.2.1. declaration hashes gigglebitch `47a55e4d27104a09`, kinesys
  `826c49eb57ff7950`; consumer artifacts restamped (stamp/hash only
  outside vscode). remaining deviation: snippets json carries no
  in-file stamp (a stamp key would parse as a snippet) — drift
  check covers it byte for byte; kinesys extension remains
  unversioned in the canonical dsl tree (vscode/ excluded from
  vendoring), so its wiring has no commit, only the declaration +
  tables commits in kinesys-service.
- **llm prompts: gap closed 2026-12-15** (same hold, no prod
  deploys). generator 0.3.0 renders the full prompt from the
  declaration `prompt` section (§4.11): intro/guide/rules prose is
  declaration-carried with vocabulary expansions, prim/slot/blend/
  keyword descriptions render in full (no first-sentence truncation),
  and `llm-help.json` carries the dsl_help topic lookup. both
  builders serve the generated prompt + help topics; product policy
  stayed host-side (gigglebitch layer budget/reply shape, kinesys
  apply mode), live data is appended (custom palettes, system
  strategies). content parity: gigglebitch hand prompt ~32.2k chars
  → generated 32,054 (+ host policy); kinesys hand guide+prims
  ~9.5k → generated 15,611 (syntax prose and guide both carried,
  full prim descriptions/examples/defaults, enum/keyword name
  lists) + live strategies + apply mode. deliberate drops:
  none of substance — range strings normalize to the derived form
  (`0 and up`, not `0.0 and up (no cap)`; degrees live in the slot
  description), bool defaults spell `true`/`false`, section order
  is enums → prims → keywords → rules. declaration hashes
  gigglebitch `fcf7d562c3c6a128`, kinesys `1e8bc87ade2d652b`;
  consumer artifacts restamped everywhere (tables, cheat sheets,
  copilot, vscode grammars, ide tables).
- **gigglebitch `primitives.json`: gap closed 2026-12-15.** the
  registry payload is consumer-shaped via the declared projection
  (§4.12) and lands as `primitives.json` in the engine package —
  byte-identical payload to the hand file except range-string
  normalization, `0.0`→`0` default spelling, and the stamp fields.
  drift check covers it byte for byte (gigglebitch-core
  `test_bacchus_drift.py`); the %/range cross-check tests in core
  and api were deleted as tautologies (both sides generated from
  one declaration), engine-signature checks kept. the untracked
  repo-root copy in gigglebitch-api is deleted and both legacy
  fallbacks dropped; the frontend test reads a checked-in generated
  copy beside it via relative paths, hash-pinned to the ide tables
  (clean-checkout run: 647 passed). bot vendored copy refreshed;
  its cheat sheet stays hand (bot-specific sections the generated
  sheet does not carry). remaining deviation: kinesys `GET /prims`
  overlay (unit/range/default/duration phrasing) is still
  hand presentation data in kinesys-service `server.py` — the
  prompt examples/defaults moved to the declaration, the endpoint
  overlay did not; a kinesys `registry` projection is the fix when
  that endpoint is next touched.
- **ide editor-services swap: gap closed 2026-12-15** (same hold;
  preview/dev deploys only, no prod, no canonical flips). the
  generic driver was extended first, identically in go reference,
  js, and python, with no declaration change (hashes unchanged):
  composite continuations (prim/slot inserts with example value
  selected, keyword reopen flags, defined names by kind, blend →
  opacity offer, `<keyword>_mode` suffix-slot resolution,
  `matchText` prefix matching), structured docs-at-caret
  (label/list/listKind, prim arg lists, blend enum lists, slot
  docs, value-token → slot resolution, paren/`$` keyword mapping),
  `numberSpanAt` (exact rational, percent points, fraction step
  unit, string/comment/regex/hex exclusion, range-token both-ends),
  `stepNumberText` with host policy options (fixed vs written
  decimal precision, percent points, remembered fraction unit,
  reduce/integer fractions, range clamp), name-position graph
  (`nameUses`, rename restricted to name positions, name-first
  definitions), and did-you-mean `correction` (damerau–levenshtein,
  unique best). fixtures stayed 62 × 3 green (gigglebitch 28,
  kinesys 34); go tests pass; new ops parity-probed identical
  across the three implementations.
  gigglebitch ide swapped: slot continuations, docs-at-caret
  content, number stepping/spans, rename/find-uses/go-to-definition
  run the driver against the generated tables; old analysis
  machinery deleted (`isNameUse`, stepping arithmetic, number
  scan, offer generation, param/args/blend formatting). frontend
  tests 647 → 654 with driver call-counter pinning. line-start
  completion now also offers prims (bare effect lines are valid).
  kinesys ide swapped: correction, number span, and stepping
  arithmetic run the driver; ts `editDistance`/`spanFromParts`/
  `decimalText` deleted; span parity probed 431/431 carets against
  the old lexer span before the swap; typecheck green, probe tests
  17. preview deploys (deployment protection on, authed curl):
  gigglebitch `gigglebitch-fm8pkqj4o-ozmos.vercel.app` — generated
  tables serve with hash stamp `fcf7d562c3c6a128`, served driver
  byte-identical to the repo driver, node smoke of
  continuations/docs/nudge/rename against the served files;
  kinesys `kinesys-1aymb5t0t-ozmos.vercel.app` — playground bundle
  byte-identical to the local build, declaration hash
  `9edc2e1ab34105e4` in bundle. vercel rewrites do not shadow
  filesystem assets (proven on preview). both previews carry a
  hostname-gated `preview — under development` pill, bottom-right,
  absent on canonical domains. real-browser smoke is still owed
  (parent agent / oz device); proof level is authed curl + node.
  remaining declared deviations, missing capability named:
  gigglebitch — `classifyLine` role classification and slot
  context dispatch stay ide machinery (driver lacks paren-form,
  sub/alias argument, placeholder, `$args`, preset-name, and
  trailing-clause-after-`)` contexts); slider/text mirror is ide
  ui; validation authority is api + full local parser/mirror
  (driver diagnostics are vocabulary-level only); blend semantics
  sentence is ide prose, not declaration-carried; custom palettes
  splice from the live registry (host data); sub-argument rename
  stays ide machinery (driver lacks the signature/body/use-site
  sub-argument model). kinesys — completion state machines stay
  ts machinery (driver lacks statement-shape clause grammar,
  target grammar, link/create/use machines, block context,
  placeholder glue, workspace env names); diagnostics stay the
  full workspace parser; serializer and highlighting stay ts; the
  ide has no docs-at-caret strip or rename/find-uses surface for
  the driver services to swap into.
- **EASING_OUT easings: gap closed 2026-12-15** (same hold, no prod
  deploys; tacitus's interpretation of oz's directive, additive and
  reversible — the five existing spellings are untouched and existing
  examples parse identically, suites below). ease-in-cubic (p^3, the
  playground easeIn) and snap (1-(1-p)^6, the playground snap) are
  declared in the easings enum (descriptions carry the formulas),
  appended after the five so existing order is preserved. every
  surface derives or was extended: python parser (tables), ts parser
  `EASING_IN` (ease_in_cubic→easeIn, snap→snap), kinetic.py renderer
  functions in both copies (kinesys-service pipeline + canonical
  suno/lyric-video, numeric parity with prims.ts `ease()` pinned as
  literal sample values in test_easings.py and the ts probe),
  serializer `EASING_OUT` spellings now valid (DECISION NEEDED
  removed; the remaining lossy direction is inbound ease-out-quad →
  easeOut → ease-out-cubic), playground picker unchanged (already
  listed both), vscode grammar regenerated (easing alternation
  derives, --check green), cheat sheet/prompt/copilot/help/registry
  regenerated ({{enums:easings}} expansion and the declaration syntax
  prose both list seven), dsl-spec prose list updated and test-pinned,
  server/render_plan/builder derive as before, system strategies
  unchanged. fixtures: the snap/ease-in rejection pins flipped to
  valid, bare-snap and docs-snap pins added, caret completions offer
  both (kinesys corpus 32→34, all green go+python+js; serialize
  round-trip is pinned in the language suites, since the fixture
  corpus has no serialize op). declaration hash
  `9edc2e1ab34105e4`, copies byte-identical, consumers restamped.
  one pre-existing divergence surfaced, not changed: reference
  validate (go+drivers) rejects underscore spellings
  (`ease ease_in_cubic`) with a hyphen suggestion while both language
  parsers accept them — true for ease_out_back before this change;
  underscore-variants is grammar-only (§4.10).
- **kinesys python serializer: gap closed 2026-12-15** (was a
  declared deviation per §11.2 lean). re-examination: the thing to
  serialize is the AST, not the staging plan — plan JSON has
  defaults filled and layout/palette materialized, so plan→text
  would invent source. the AST carries everything the compiler
  emits, so `dsl/serializer.py` (canonical tree, vendored resync,
  28 files) implements `serialize_ast`/`serialize_source` + a
  `python -m dsl serialize` cli, additive only (compiler output
  shape untouched). contract, test-pinned in
  `dsl/tests/test_serializer.py` (11 tests): parse → serialize →
  reparse is the same AST modulo line numbers, compiles to identical
  JSON, and canonical text is a fixed point — over every example and
  system strategy plus kitchen-sink strategy/playbook sources
  covering palette/layout params/voices/output/all four background
  kinds/phrase-per-line/arc build/create forms/condition links/
  namespaces/content forms/all target kinds/stretch-fraction and
  the `0.35s stretch` corner. precise losses, all from what the AST
  does not carry (documented in the module, not silent): comments;
  statement order across categories (Body stores moves/directives/
  links/uses/groups/sections separately; canonical order meta →
  groups → uses → moves → directives → links → sections, within-
  category order preserved); clause order; written forms the parser
  normalizes (fractions except the exact stretch Fraction,
  stagger/dim %, ms, named colors, sugar, target-first, on-blocks,
  rotate alias, wordy clauses, bare-vs-quoted names);
  explicit-vs-default (create duration/lifetime, output fps,
  strategy version emitted explicitly; linear/zero-hold omitted).
  hand-built ASTs that cannot be written back (valueless prim,
  create offset without anchor, arc clauses off-arc, named link
  action) raise DSLError instead of dropping fields. remaining
  deviation, unchanged: ts serializer is playground-model→text, not
  AST→text, so the two serializers canonicalize differently (ts
  bakes links into starts); written-form preservation (§7.3) still
  needs the values layer in both.

### 14.4 open, needing oz

- prod deploys: kinesys-service `./deploy.sh` (namespace fix + slice-1
  tables), gigglebitch api deploy (engine reinstall + restart), ide
  prod deploys. generated assets serving under vercel rewrites is
  proven on preview (§14.3, gap 4); real-browser smoke of both ide
  previews is owed before/with the flip. all canonical flips are
  oz's.
- package distribution (§11.2) still open: sibling-checkout binary +
  checked-in artifacts carried slice 1; third consumer forces it.

## 15. gap-closure record + deploy readiness (2026-12-15)

oz held the prod deploy 2026-12-15 ~17:10 cst: "before we deploy
it we should make sure it supports all the things properly." no
prod deploys or canonical flips happened in this work. every §14.3
gap was closed wired-and-proven (§14.3 records each with evidence):
vscode grammars/snippets at hand parity, llm prompts wired at
content parity, gigglebitch `primitives.json` generated
consumer-shaped with clean-checkout frontend proof (647), ide
editor-services swapped where the driver covers (preview-deployed,
asset-serving under rewrites proven, browser smoke owed),
ease-in-cubic + snap supported end to end (additive, tacitus's
interpretation), kinesys python serializer built with round-trip
contract. housekeeping: tracked `__pycache__` untracked +
gitignored. package distribution remains open and genuinely
unforced: two consumers, sibling-checkout generator + checked-in
artifacts + drift tests carry it; a third consumer or an external
user forces packaging, neither exists yet.

### 15.1 derivation-table audit (§5, row by row, both languages)

- python driver: wired both (gigglebitch parser tables, kinesys
  parser constants/contexts/server tables). proven suites + drift.
- javascript/typescript driver: wired both ides (tables + editor
  services per §14.3 gap 4 inventory; declared deviations named
  there: gigglebitch context dispatch/sub-arg rename/diagnostics
  authority, kinesys completion machines/diagnostics).
- registry endpoint payload: gigglebitch wired
  (`GET /builder/primitives` serves generated consumer-shaped
  payload + custom-palette splice). kinesys `GET /prims` easings
  derive; prim overlay phrasing is still hand presentation data —
  declared deviation, fix is a kinesys `registry` projection.
- cheat sheet: generated + wired both (gigglebitch api; kinesys
  generated artifact; bot cheat sheet stays hand, bot-specific
  sections — declared).
- llm prompt + help: generated + wired both builders, content
  parity reported §14.3, drift-covered.
- vscode grammar + snippets: generated + wired both, hand parity
  proven, vsix repackaged (gigglebitch 0.1.2, kinesys 0.2.1;
  packaged vsix grammar stamp may lag declaration hash by one
  restamp, vocabulary identical — repackage on release).
- copilot instructions: generated both.
- docs-at-caret data: gigglebitch ide swapped to driver;
  kinesys ide has no docs strip surface (absence, not deviation).
- conformance fixtures: 62 cases (gigglebitch 28, kinesys 34)
  green on go reference + python driver + js driver.

local service proof (2026-12-15, uvicorn local, curl): gigglebitch
`POST /dsl/validate` valid + invalid (stable code `unknown-prim`,
did-you-mean) + `GET /builder/primitives` serve; kinesys
`POST /dsl/validate` `@oz/the slam` → valid + deferred-namespace
warning (namespace fix proven at http layer), `@system/` unknown
→ error listing library, snap easing validates, `GET /prims`
easings list seven. proof level: local http, not prod.

### 15.2 deploy checklist for oz (exact steps, in order)

preconditions: real-browser smoke of both ide previews (§14.3
gap 4 script; deployment protection on, sign into vercel first),
or accept node+curl proof level explicitly.

1. kinesys-service: `./deploy.sh` from `~/workspace/kinesys-service`
   (branch background-layer-0.9.8). changes live: namespace fix,
   generated tables, easings seven + renderer, serializer,
   generated prompt/help. verify: `GET /prims` easings = seven;
   validate `@oz/the slam` warns deferred; smoke render one job.
   rollback: redeploy previous commit (rsync + restart, no schema
   migration; staging-plan format unchanged, easings additive).
2. gigglebitch api: engine reinstall from gigglebitch-core main +
   api restart (existing deploy path). changes live: generated
   primitives/prompt/help/cheat sheet, stable diagnostic codes
   (additive), bot `/dsl` sheet from generated artifact (shorter).
   verify: `POST /dsl/validate` valid/invalid shapes unchanged +
   diagnostics codes; `GET /builder/primitives` hash fields
   present; builder session smoke. rollback: reinstall previous
   engine commit + restart; validate shape is backward compatible.
3. gigglebitch ide prod deploy (vercel-apps gigglebitch, prod
   target): driver editor services + generated tables live.
   verify on canonical domain: completion/docs/nudge/rename smoke,
   preview pill absent. rollback: vercel promote previous
   deployment.
4. kinesys ide prod deploy (vercel-apps kinesys, prod target):
   driver correction/span/stepping + seven easings live. verify
   playground smoke incl. snap/ease-in-cubic round-trip; pill
   absent. rollback: vercel promote previous deployment.
5. vscode extensions: publish/tag gigglebitch-vscode 0.1.2 +
   kinesys-dsl 0.2.1 when ready (release workflow packages on
   tag); not blocking service/ide flips.

known accepted deviations at flip time: §14.3 declared list
(driver capability gaps named per ide, kinesys /prims overlay,
bot cheat sheet hand sections, serializer written-form losses,
underscore-spelling reference-validate divergence, snippets
no in-file stamp, kinesys extension unversioned tree).

### 15.3 browser smoke failure + fix record (2026-12-15)

the §15.2 precondition ran 2026-12-15 18:10–18:21 cst and
failed substantially. gigglebitch preview loaded, diagnostics
and blend/alias docs worked, but autocomplete never appeared,
docs strip was empty on prim/param names, number nudging and
panel rename were no-ops. kinesys `/playground` rendered blank
(theme button + empty iframe only), editor unreachable.

one root cause for all of it, swap-caused, not pre-existing:
the vendored js driver ended with an unguarded node cli entry,
`if (import.meta.url === \`file://${process.argv[1]}\`)`.
browsers have no `process`, so module evaluation threw
`ReferenceError: process is not defined` before any swapped
service could answer. gigglebitch services hit their empty
paths silently; the kinesys bundle died before first render
(theme script, loaded separately, still worked — exactly the
observed dom). curl/node verification missed it because node
has a `process`; fixture parity was green while the browser
was broken. lesson recorded: driver artifacts need a
browser-host evaluation test (no `process` global), not only
node-host fixtures.

fixes, all pushed, previews only, prod untouched:
- bacchus-nauer `3e4a4d7`: js driver cli entry guarded
  (`typeof process !== "undefined"`), no algorithm change;
  62 fixtures still green js-vs-python.
- gigglebitch (vercel-apps): vendored driver refreshed
  byte-identical, `bacchus-ready` event revives half-typed
  completion/docs/spinner when the module lands, rename while
  loading says so; pre-existing main-row `+` ×10 bug fixed
  (shift is how `+` is typed; ×10 via +/− is numpad now).
  dom/event regression tests at the wiring seam: frontend
  harness 654 → 673/0. preview
  https://gigglebitch-1e3ykv1w9-ozmos.vercel.app, authed curl
  + node browser-sim proof (served driver/tables
  byte-identical, process-less load answers
  continuations/docs/step/rename).
- kinesys (vercel-apps): vendored driver refreshed
  byte-identical to canonical, playground rebuilt; bundle
  smoke test evaluates the built bundle browser-style
  (jsdom, `process` undefined) — renders, pill present, no
  throw — 11/11; editor-services tests 17 → 22/22. preview
  https://kinesys-evv60fkl1-ozmos.vercel.app, authed curl
  proof (`/playground` 200, bundle sha256 identical to local
  build, served bundle renders in jsdom harness). prod still
  serves the pre-swap bundle, verified after deploy.

deploy checklist §15.2 stands, with new preview urls above.
precondition now: real-browser re-smoke of both new previews
(gigglebitch completion/tab-accept, prim+param docs, nudge
0.35→0.36 / 35%→36% / fraction steps, panel rename;
kinesys playground renders + pill, correction, seven easing
completions, stepping incl. no-step in strings/comments), or
oz explicitly accepts tests+curl+node proof. no prod flips
until then.

re-smoke result, 2026-12-15 18:30–18:36 cst, real browser,
both previews: all checks pass. gigglebitch: pill, completion
dropdown + tab composite insert with focus kept, prim + param
docs strip, nudging 0.35→0.36 / 35%→36% / 1/8→1/4 / 1/4→1/2,
panel rename soft→mist rewriting definition + all uses.
kinesys: playground renders direct, reload, and via home link,
pill present; correction ease-out-bak→ease-out-back accepted;
exactly seven easing completions incl. ease-in-cubic + snap;
stepping 0.35s→0.36s, 50%→51%, 1/8→1/4→3/8, no stepping in
strings/comments. console itself not directly observed (harness
limit); no error overlays or blank states. precondition met;
deploy checklist §15.2 is oz's to flip.

### 15.4 prod deploy record (2026-12-15)

oz authorized the batch 2026-12-15 ~19:30 cst after the §15.3
re-smoke passed. checklist §15.2 executed in order; vscode
publish (item 5) not in this batch. proof level per surface:
live curl/service checks by the coordinator; prod browser smoke
of both ides remains the parent's step.

1. kinesys-service: `./deploy.sh` from branch
   background-layer-0.9.8 @ `0d55188`, exit 0, systemd active,
   health `{"ok":true,"version":"0.9.8","queue":0}` at
   https://api.casuconsulto.click:8001. pre-deploy backup tarball
   on box (`kinesys-pre-bacchus-20261215.tgz`). live verified:
   `GET /prims` easings seven (linear, ease_out_quad,
   ease_out_cubic, ease_in_out_cubic, ease_out_back,
   ease_in_cubic, snap; was five pre-deploy), 10 prims;
   `use "@oz/the slam"` validate → valid + deferred-namespace
   warning; `use "@system/nope-not-real"` → error listing the
   system library; snap and ease-in-cubic strategies validate
   with easing preserved in normalized plan. smoke render not
   run (nearest safe equivalent: validate + health; a render
   job is minutes-long and mutating). rollback available:
   backup tarball / redeploy previous commit, not needed.
2. gigglebitch api: file-copy deploy of gigglebitch-api main @
   `27ac4d8` to the box checkout (no driver registry entry for
   the api — readme-documented manual shape; data dir untouched),
   engine installed from gigglebitch-core main @ `8c66df8` via
   requirements, in-tree pre-bacchus engine + root primitives.json
   moved aside to `.bak` names, pre-deploy backup tarball on box
   (387mb). landmine hit and fixed: box venv script shebangs
   pointed at vm paths, uvicorn failed 203/EXEC on first restart;
   shebangs rewritten to the box venv python, service active.
   `PYTHONHASHSEED=0` confirmed in unit + health. live verified
   at https://api.casuconsulto.click: health ok (77 presets, 29
   effects, rust sidecar available); validate valid shape
   unchanged; invalid `channel_sh` → stable code `unknown-prim`
   + did-you-mean `channel_shift`; `GET /builder/primitives`
   serves generated payload, hash = declaration_hash =
   fcf7d562c3c6a128, 29 effects; `GET /dsl/cheat-sheet` serves
   generated sheet (bacchus-nauer 0.3.0 stamp, 31,745 bytes).
   discord bot restarted against new api, active (one discord
   429 on command sync during restart, retried by the library).
   honest note: `GET /builder/models` returned empty — harness
   tunnel at 127.0.0.1:18085 not answering from the box; not
   caused by this deploy as far as evidence shows, builder
   prompt/help serving verified via primitives/cheat-sheet.
   rollback available: backup tarball + `.bak` engine, not needed.
3. gigglebitch ide: prod content ships via ingest bundle (toggle
   shell architecture — canonical rewrites to ssr router, switch
   glitch = prod before and after). bundle
   51411bafc2b83d3e8b0691e4746b822fb248eb5da93279a701b4e1b633debe6e
   (113 files, commit ebd6553f) activated, driver token verified,
   previous bundle 4dd88c87 retained for rollback
   (`ingest.py rollback glitch`). canonical
   https://glitch.casuconsulto.click/ 200, `x-served-from: prod`,
   `x-ingest-bundle` = new bundle; served
   assets/bacchus-driver.mjs sha256 identical to repo; tables
   stamp declaration hash fcf7d562c3c6a128; preview pill is
   vercel.app-hostname-gated in code, absent on canonical.
   canonical `/.deploy-token` still serves the shell token
   (static shadows ssr token path, known toggle behavior);
   bundle token verified at ingest active path.
4. kinesys ide: same toggle/ingest shape, switch kinesys = prod
   before and after. bundle
   7ab2b1021cdb45b14583df475b6a520c66ca521f54bcbf56a97cec1f9ba1dc9e
   (56 files, commit 46e6dd4e) activated, driver token verified,
   previous bundle 92fe59af retained for rollback. canonical
   https://kinesys.casuconsulto.click/playground 200,
   `x-served-from: prod`, new bundle id; served
   playground/assets/index-AJI3VJAZ.js sha256 identical to local
   build; declaration hash 9edc2e1ab34105e4 present in served js;
   ease-in-cubic + snap present; pill vercel.app-gated, absent
   in served html on canonical.

no rollbacks executed; no surface needed a second attempt.
remaining: prod browser smoke of both canonical ides (parent),
vscode extension publish 0.1.2 + 0.2.1 (oz, non-blocking),
builder harness tunnel emptiness to investigate separately.

prod browser smoke, 2026-12-15 19:38–19:42 cst, canonical
urls, real browser: all 8 checks pass. glitch.casuconsulto.click:
renders, no preview pill, completion + tab composite insert,
prim + param docs, nudging 0.35→0.36 / 35%→36%, rename
soft→mist definition + uses. kinesys.casuconsulto.click/playground:
renders direct + reload, no pill, correction ease-out-bak→
ease-out-back, exactly seven easing completions, stepping
0.35s→0.36s / 50%→51% / 1/8→1/4→3/8, no stepping in
strings/comments. batch closed; remaining vscode publish
(oz) + builder harness tunnel investigation.

## 16. slice 2: clauses as first-class slots + definition-binding per shape (2026-12-15)

oz said "next" 2026-12-15 ~21:02 cst after the prod batch closed
(§15.4). this section is the design, written before the build;
§16.8 is the build record, filled in as it lands.

### 16.1 the problem, restated from evidence

hook budget (§14.2): gigglebitch 2/29 prims, kinesys 5/10,
combined 7/39, counted as prims carrying a `valueGrammar` hook
(§4.6) over total prims. kinesys sits at half not because its
vocabulary is exotic but because two surface facts have no
declaration home:

1. **the trailing clause list** on every prim line — duration
   (`0.35s fixed` | `stretch [1/2]` | `over …`), easing (bare name
   or `ease <name>`), `hold <d>`, `stagger <0..1>`, `on <target>`,
   `offset (x, y)`, `pair "av"` — any-order, comma-separated,
   shared by all prims. slice 1 declared it as prose in the
   `clause-list` shape docs and smuggled the easing in as a fake
   `ease` slot on every prim (the slot description says so).
   consequences recorded in §14.2: slot continuations insert
   registry field names that are not dsl, reference diagnostics
   cannot see clauses at all.
2. **bespoke value prefixes/alternatives** on five prims:
   position axis ranges (`x 0px -> 120px, y …`) or tuple range
   (`(0px, 28px) -> (0px, 0px)`), scale optional axes, rotation
   `pivot (50%, -120%),` prefix, kerning `pair "av",` prefix,
   content alternatives (`replace "old" with "new" [morph
   [chars]]` | `swap to "text"` | `swap to asset name`). each is
   a small fixed grammar over typed values — exactly what a
   declaration should be able to say, and exactly what a hook
   currently hides from completion, docs, and diagnostics.

### 16.2 clause declarations

a **clause** is a named, typed, optionally-led unit of surface
syntax that attaches to a statement shape or a prim, the way a
slot (§4.3) attaches to a prim. clauses are declared once in a
top-level `clauses` list and referenced by id, so a clause shared
by every prim is declared once, not copied per prim:

```json
{
  "id": "hold",
  "name": "hold",
  "description": "hold after the tween before the next move",
  "example": "hold 0.2s",
  "lead": ["hold"],
  "value": { "kind": "duration", "default": 0, "step": 0.05 },
  "cardinality": "optional",
  "position": "trailing",
  "contexts": ["strategy", "playbook", "section", "create", "build", "on-target"]
}
```

fields:

- `id`: stable reference name. `name`: display/docs name (usually
  the lead word; differs for value-led clauses like duration).
- `description`, `example`: required, same rule as slots —
  undocumented vocabulary rots; the schema refuses it.
- `lead`: literal word(s) that open the clause. multiple entries
  are synonyms (`ease`/`easing`); the first is preferred for
  completion inserts. empty/absent = value-led (the value's own
  spelling opens it: a bare duration, a bare easing name).
- `value`: a **value spec** (§16.3). absent = bare clause
  (`flip`, `stretch` with no fraction is value-optional, below).
- `cardinality`: `optional` (0..1, the default) | `required`
  (exactly 1) | `repeatable` (0..n) | `one-or-more`. duplicates of
  an `optional` clause are a diagnostic (`duplicate-clause`), not
  last-wins silence — where the host parser is last-wins today,
  reference diagnostics naming the duplicate is additive and the
  parser surface does not change.
- `position`: `trailing` (in the comma clause list after the
  value) | `prefix` (before the value, comma-terminated:
  `pivot (…),`) | `value` (the clause *is* a value alternative,
  §16.4). position is legality data: completion offers prefix
  clauses only before the value, trailing only after a comma.
- `contexts[]`: where the clause is legal, same meaning as
  keyword contexts (§4.5). absent = wherever its shape is legal.
- `prims[]`: optional restriction to named prims. declared only
  when the host parser actually rejects it elsewhere; a clause
  the parser accepts on any prim (kinesys trailing `pair`) is
  declared unrestricted, because the declaration describes the
  surface that exists, not the surface that would be tidier.
- ordering significance lives on the **clause set**, not the
  clause: a shape referencing clauses declares
  `clauseOrder: "any"` (kinesys trailing list; order carries no
  meaning, serializer may canonicalize) or `"declared"` (order is
  meaning; completion and diagnostics respect the declared
  sequence). prefix clauses are inherently before-value; multiple
  prefix clauses on one prim declare their relative order by list
  position in the prim's `clauses[]`.

attachment points, all by clause id reference:

- `statementShapes[].clauses[]`: clauses every statement of this
  shape may carry (the shared trailing list rides on
  `prim-colon` / `prim-target-first` / `definition-prim`).
- `prims[].clauses[]`: clauses specific to one prim (rotation's
  `pivot` prefix, kerning's `pair` prefix).
- a clause id referenced nowhere is a schema error (dead
  declaration), a reference to an undeclared id is a schema error.

### 16.3 value specs

a value spec is the typed grammar of one clause value or one prim
value. kinds, deliberately small and closed — a new kind is a
schema conversation, not an escape hatch:

- `scalar`: one slot-typed value, reusing §4.3 fields verbatim
  (`type`, `unit`, `range`, `percent`, `step`, `default`,
  `values`/`valuesRef`). `stagger` is scalar float 0..1 percent;
  `hold` is scalar duration.
- `enum`: a value from an enums kind, with `bare: true` when the
  value may stand without the lead (bare easing names). the
  easing clause is `lead: ["ease", "easing"]`, value enum
  easings, bare true — one declaration replacing ten fake slots.
- `duration-mode`: a duration with its mode grammar — bare
  `<d> [fixed|stretch]`, `stretch [fraction]`, `over <d>|fixed|
  stretch [fraction]`, bare `fixed` an error with a teaching
  message. this is kinesys-shaped and named as such; it is a kind
  because three spellings of one fact (value + mode + optional
  fraction) recur in every clause and cannot be a scalar. if a
  second language needs a different duration grammar, the kind
  splits then, with evidence.
- `coord-pair`: `(x, y)` of two scalar specs (offset, pivot).
  units per component (`px`|`%` for kinesys coordinates).
- `range`: `<scalar> -> <scalar>` (every kinesys prim value:
  opacity ratio, rotation deg, color, blur px).
- `tuple-range`: `(<scalar>, <scalar>) -> (<scalar>, <scalar>)`
  (position tuple form).
- `axis-ranges`: one or more `<axis> <range>` units,
  comma-separated, any order, each axis at most once
  (position/scale axes). axes are declared (`["x", "y"]`), the
  range scalar spec is shared.
- `sequence`: ordered parts, each a literal word, a value spec,
  or an optional part (`morph [chars|characters]`).
- `alternatives`: two or more value specs/sequences, first match
  wins, each with its own lead literals (content replace vs swap;
  position tuple-range vs axis-ranges; scale axis-ranges vs plain
  range).
- `string`, `regex-or-string`: quoted text; content's find term.
- `target`: an addressing expression (`word[3]`, `chars of
  word[2]`). the addressing grammar itself stays host-owned —
  it is one shared grammar per language, not per-prim vocabulary,
  and declaring it is the expression-core seam (§3.2), not this
  slice. the kind exists so clause legality/completion/docs see
  `on <target>` as a clause instead of a hole. this is the one
  named remainder, counted in §16.6, not hidden.

every value spec carries `default` where omission is legal, so
"omitted means what" stays declared (§4.3 rule). numeric specs
carry `step` so written-form nudging (§6.4) knows clause numbers
are steppable and by how much.

### 16.4 prim values

a prim may declare `value`: a value spec for its whole value
span, replacing `valueGrammar` when the span is clause-shaped.
rotation: prefix clause `pivot` + value `range` deg. kerning:
prefix clause `pair` + value `range` px. position: value
`alternatives` [tuple-range, axis-ranges]. scale: alternatives
[axis-ranges, range]. content: alternatives [replace sequence,
swap sequence]. the five non-hook prims declare plain `range`
values too, so the declaration finally says what every prim line
looks like, not only the awkward ones. `slots[]` remain the
internal model fields (playground pickers, registry projection);
`value` is the surface grammar. where both exist they must not
contradict on units — validator checks range/tuple/axis scalar
units against slot units when slot names follow the from/to
pattern, and stays silent otherwise rather than guessing.

`valueGrammar` hooks remain legal schema (§4.6 unchanged).
gigglebitch `palette-mode` (ascii/ghost_ascii) stays a hook this
slice: it is contextual sub-syntax after an enum value inside a
slot-pair shape, not a clause list, and forcing it into clause
shape to make the count prettier would be the overfit §13.1
warns about. hook budget after this slice is expected:
gigglebitch 2/29, kinesys 0/10, combined 2/39 — if the build
cannot reach that without contortion, §16.8 records where it
stopped and why (kill criterion: hooks for a large fraction of
clause vocabulary = stop and rethink, not push through).

### 16.5 definition-binding per shape

§14.2's second finding: `binds: "definition"` says a shape binds
*something* and nothing else — reference diagnostics guessed,
and `as` extraction polluted the definition graph. a shape may
now declare `binding`:

```json
"binding": {
  "kind": "prim",
  "nameForm": "quoted",
  "namePosition": "after-keyword",
  "scope": "body",
  "order": "forward-refs",
  "referencedBy": ["link-name", "when-name"]
}
```

- `kind`: what is bound (`prim`, `group`, `alias`, `sub`,
  `layer`, `invocation`, …) — open vocabulary, declared per
  language, because definition kinds are language facts.
- `nameForm`: `quoted` | `bare` | `sigil` — how the name is
  spelled at the binding site (`prim "drop" =`, `group hook =`).
- `namePosition`: `after-keyword` | `name-first` | `after-as`
  (invocation naming: `use "x" as "slam-1"` binds an invocation
  name on a reference shape).
- `scope`: `file` | `body` | `block` — where the name is visible;
  duplicate-definition diagnostics scope by this, not by guess.
- `order`: per-shape override of `definitions.order` when a kind
  differs (kinesys prims forward-ref; a language may mix).
- `referencedBy`: surface forms that reference this kind, so
  rename/find-uses (§6.5) know which name positions are uses of
  this kind and which are other kinds' names or plain words.
  this is the direct fix for `as` pollution: `as` binds an
  invocation only on reference shapes, and a prim name in a
  `when "drop"` is a use of kind prim, not a definition.

legacy `binds` string stays valid; `binding` supersedes it when
both present (validator errors if they disagree on kind).
gigglebitch shapes are not required to declare binding this
slice — additive means additive — but the schema must express
its alias/sub/layer binding without contortion, checked by
writing the declarations in a validator test fixture, not by
migrating the language.

### 16.6 what stays a hook, and what this deliberately does not cover

- gigglebitch `palette-mode`: stays (§16.4).
- target/addressing grammar: host-owned kind (§16.3), the
  expression-core seam. counted honestly: one shared grammar,
  not per-prim hooks, but not declared either.
- semantics: what a clause *does* (renderer, compiler) was never
  declaration territory (§5) and still is not.
- **poop-structures is not a consumer and must not become a
  template.** its surface (oz, 2026-12-15 evening: drums first —
  kick/snare skeleton in traditional slots, hats as an intricate
  rush/stutter lane, variation by dropping kicks, per-lane modes
  including programmatic, core sound/bass next, voice vocabulary
  distortion/waveform/adsr/fm/pwm) is design pressure only.
  checked against it: lane modes and voice parameters *could*
  spell as clauses, and nothing here forbids that; but streaming/
  process semantics, partial programs as the normal state,
  non-keyboard chunk input, and general control flow are outside
  the clause model and stay outside. a clause is a typed,
  named, cardinality-bounded attachment to a statement — if
  poop-structures needs unbounded or order-meaningful program
  structure, that is the expression/process layer (§3.2), and
  bending clauses to cover it would pre-decide its syntax, which
  §3.4 forbids. the one pressure accepted: `clauseOrder:
  "declared"` and `repeatable` exist because lane-like surfaces
  are ordered and repeated, and kinesys alone would not have
  forced either field.
- overfit guard, stated plainly: kinesys is one lineage (§13.1),
  and `duration-mode` is its fingerprint in the schema. it is
  admitted as a named kind rather than generalized into a
  mini-grammar language, because a general sequence/alternatives
  encoding of duration-mode was considered and rejected: it
  would need error-message and bare-value special cases threaded
  through every consumer to save one kind name. if no second
  language ever uses it, it is a documented kinesys-ism in a
  closed kind list, removable without touching clause machinery.

### 16.7 migration and versioning

- additive schema change: `bacchus` stays **1** (§4.9: additive
  fields do not bump). generator version bumps 0.3.0 → **0.4.0**;
  every generated artifact restamps, so consumer diffs this slice
  are stamp + clause tables, and a stamp-only diff is explained,
  not hidden.
- declarations without `clauses`/`value`/`binding` generate
  byte-identical artifacts except the generator-version stamp.
  gigglebitch is the proof: declaration untouched, regeneration
  diff is stamp-only or every non-stamp line is explained.
- kinesys declaration changes (clauses declared, fake `ease`
  slots deleted, prim values declared, bindings declared) change
  its declaration hash; hash-stamped artifacts restamp as usual,
  copies byte-identical between kinesys-service and this repo.
- drivers: clause tables ride in the same generated tables
  projection; driver runtimes gain clause continuations,
  docs-at-caret, correction, and clause diagnostics identically
  in go reference, python, and js. old tables without clauses
  must not crash new drivers (empty clause list = slice-1
  behavior), and new tables must not crash old drivers (unknown
  table keys ignored — tables are data, §5).
- browser-host evaluation test (no `process` global, §15.3
  lesson) covers the new driver code in both ides' harnesses.
- no language surface change: kinesys parsers (python canonical/
  vendored, ts playground) accept/reject identically, serializer
  round-trip holds, seven easings untouched. the declaration
  learns to describe the surface; the surface does not move.
- preview deploys only for ide-facing changes, pill visible,
  prod untouched; canonical flips are oz's call, not this slice.

### 16.8 build record

built 2026-12-15 evening, two lanes. kill criterion not
triggered: clause vocabulary needed zero hooks, in the kit and
in consumers.

- **hook budget recount** (§14.2 method: prims carrying
  `valueGrammar` over total prims, from consumer declarations,
  corroborated by grep and generated `HOOK_COUNT`): kinesys
  **5/10 → 0/10**, gigglebitch **2/29** unchanged
  (`palette-mode`, §16.4), combined **7/39 → 2/39**. the
  remaining named remainder is the target/addressing grammar
  (§16.3), one shared host grammar, not per-prim hooks.
- go core: clause/value-spec/binding schema + validator
  (`internal/decl/clause.go`), generators emit clause tables +
  cheat/prompt/help/registry clause docs + vscode `clauses`
  vocabulary source, generator 0.4.0, `bacchus` stays 1.
  clause-less declarations generate byte-identical artifacts
  except the stamp — gigglebitch proven stamp-only file by file,
  declaration untouched, hash `fcf7d562c3c6a128` unchanged.
  gigglebitch alias/sub/layer bindings expressed in a validator
  test fixture only (§16.5), language not migrated.
- editor services identical go + js + python: clause
  continuations (trailing leads + bare enum values after comma,
  prefix before value, present optional clauses excluded),
  docs-at-caret clause lead/value/prefix/prim-value parts,
  correction for clause leads + bare easings, diagnostics
  `unknown-clause` / `duplicate-clause` / `clause-out-of-range` /
  `unknown-enum-value` / `missing-clause-value`, clause-number
  nudging by declared step. js driver browser-host test
  (process undefined, §15.3) covers clause + old-table services.
  old tables don't crash new drivers; new tables don't crash
  old drivers.
- kinesys declaration: 9 clauses (trailing duration/ease/hold/
  stagger/on/offset/pair; prefix pivot, pair-prefix — pair is
  two clause ids sharing a lead, per parser behavior), prim
  values all 10, fake `ease` slots deleted (44 → 34 slots),
  bindings definition-prim/definition-group/reference, hash
  `9edc2e1ab34105e4` → `04694042ec8d7ce0`, copies byte-identical.
  no surface change, seven easings untouched.
- fixtures 62 → **103** (gigglebitch 28, kinesys 34 → 75), green
  on go reference + python + js each. four kinesys pins updated
  deliberately, all fake-slot surface, named in the commit.
- consumers: kinesys-service `14f40e4` (artifacts regenerated,
  canonical→vendored resync 28 files, `/prims` overlay untouched
  — slots pass through; `/prims` exposes 34 slots and does not
  yet expose clauses), kinesys ide `0479c2c2` (vendored
  tables+driver byte-identical, bundle rebuilt), gigglebitch-core
  `a5d4df2` stamp-only restamp. gigglebitch api/ide untouched by
  design: hash-pinned drift passes, artifacts keep 0.3.0 stamp,
  ide vendored driver is pre-clause and correct against
  clause-less tables. bacchus-nauer lane A `f163f88`..`570fe93`.
- suites: go decl/editor/gen + vet clean; kinesys pipeline 73 +
  vendored dsl 141 + canonical dsl 141 (serializer round-trip,
  namespaces, easings inside); kinesys ide typecheck clean,
  probe 35/35 (13 new clause checks), bundle smoke 11/11
  process-less, theme 11/11; gigglebitch core drift green,
  test_dsl_v2 98, paren 53, subs 114; api builder green
  untouched; ide frontend 673/673 untouched.
- preview only, prod untouched:
  https://kinesys-efy4wxul6-ozmos.vercel.app/playground —
  authed curl proof (served bundle sha256 byte-identical to
  committed build, declaration hash in bundle, pill gate in
  bundle, pill rendering by bundle smoke). real-browser smoke
  owed to parent/oz; deployment protection on.
- honest gaps: `clauseOrder: "declared"`, clause `contexts[]`,
  required/one-or-more missing-clause diagnosis, and
  `position: "value"` are schema/generator-supported but editor
  services don't enforce them yet (no consumer; accepted
  poop-structures pressure fields, §16.6, not yet exercised).
  kinesys ide popup still runs ts completion machines (§14.3
  deviation stands); driver clause continuations/docs are
  probe-proven, not wired into the popup. `/prims` clause
  exposure and gigglebitch api/ide 0.4.0 restamp are follow-ups,
  not blockers. vscode grammar/snippets regen lives only in
  unversioned canonical (vendored tree excludes `vscode/`).
- canonical flips (kinesys-service deploy, ide prod) are oz's
  call, not this slice.

slice 2 preview browser smoke, 2026-12-15 21:38–21:40 cst,
https://kinesys-efy4wxul6-ozmos.vercel.app/playground, real
browser: all checks pass. renders + pill; clause continuations
after `opacity: 0 -> 1, s` offer stagger/start/swap-at/stretch/
snap, snap accepts clean; bare ease-in-cubic in `ease-`
completions; correction ease-out-bak→ease-out-back; clause
number stepping stagger 1/8→1/4, hold 0.35s→0.36s, offset
50%→51% written-form preserved; pivot prefix completion inserts
`pivot (50%, 50%)` placeholder-selected; seven-easing regression
exact. canonical flips oz's call.
