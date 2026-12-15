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

status: spec (2026-12-15). no implementation yet — spec first, by design.
