# bacchus-nauer

a library for making dsls — not a parser generator. the name is oz's typo
for Backus-Naur form, kept as infrastructure.

we keep building the same language machinery around different vocabularies:
a registry of prims and slots, written-form-preserving values, teaching
errors, slot-aware autocomplete, docs-at-caret, a validate endpoint, a
cheat sheet, an llm prompt. gigglebitch and kinesys each implemented that
machinery twice (python canonical, js/ts ide fork) with the vocabulary
declared in three to six places, and the copies are already drifting.
bacchus-nauer is the extraction: declare the vocabulary once, as data, and
derive everything else from that one declaration.

the core is go (oz's call): schema validation, code generation, and the
reference implementation, generating python and javascript drivers that
are fixture-verified against it. slice 1 is registry + editor services
only. the full design, the audit
evidence behind it, the layer map for what comes later, and the migration
proof that defines "done" are in [SPEC.md](SPEC.md).

status: slice 1 building (2026-12-15) — go core, drivers, fixtures, and the gigglebitch/kinesys migration proof in progress. spec remains the authority.

## using it

```sh
# build the generator (go 1.27+)
go build -o bacchus ./cmd/bacchus

./bacchus validate declarations/gigglebitch.json
./bacchus generate declarations/gigglebitch.json generated/gigglebitch
./bacchus check declarations/gigglebitch.json generated/gigglebitch   # drift check
./bacchus fixtures declarations/gigglebitch.json fixtures/gigglebitch.json --drivers
./bacchus hooks declarations/gigglebitch.json
echo '{"op":"diagnostics","input":"layer scanlien bands 12"}' | ./bacchus query declarations/gigglebitch.json
```

a language definition is one json declaration (spec §4). the generator
produces python/js driver tables, cheat sheet, llm prompt + help
topics, vscode grammar/snippets, registry payload, and copilot
instructions into an
output directory; consumers check those artifacts in and run the drift
check in tests. editor services (continuations, docs-at-caret, nudging,
diagnostics, rename) are pure functions in the go reference and in the
small generic python/js driver runtimes under `drivers/`, kept honest by
the conformance fixture corpus under `fixtures/`.
