// browser-host evaluation test (spec §15.3 lesson): the js driver
// is vendored into browser ides, where `process` does not exist.
// an unguarded reference throws at module evaluation and kills
// every editor service importing it — node-host fixtures cannot
// catch that, because node has a process. this test evaluates the
// driver source in a vm context with no process global and runs
// clause + slot services against toy tables (new clause tables
// and old clause-less tables alike).
//
// run: node drivers/js/browser-host.test.mjs
import { readFileSync } from "node:fs";
import vm from "node:vm";
import assert from "node:assert/strict";

const source = readFileSync(new URL("./bacchus-driver.mjs", import.meta.url),
                            "utf8");

// the only process references allowed are inside the guarded cli
// entry at the end of the file.
const guardAt = source.indexOf('typeof process !== "undefined"');
assert.ok(guardAt > 0, "guarded cli entry not found");
const beforeGuard = source.slice(0, guardAt)
  .replace(/\/\*[\s\S]*?\*\//g, "").replace(/\/\/.*$/gm, "");
assert.ok(!/\bprocess\b/.test(beforeGuard),
          "process referenced outside the guarded cli entry");

// evaluate process-less: strip export keywords, neutralize the
// import.meta syntax (unavailable outside a module; the guard
// short-circuits before it would be read), wrap the top-level
// await in an async function.
const body = source
  .replace(/^export /gm, "")
  .replace(/import\.meta\.url/g, '"file:///bacchus-driver.mjs"');
const context = vm.createContext({ console });
assert.equal(vm.runInContext("typeof process", context), "undefined");
const driver = await vm.runInContext(
  `(async () => { ${body}\nreturn { query, continuations, docsAtCaret,
     diagnostics, correction }; })()`, context);

const clauseTables = {
  language: { name: "toy", version: "1", comment: "#" },
  prims: [{
    name: "spin", description: "spin it", clauses: ["pivot"],
    value: { kind: "range", example: "-38deg -> 0deg",
             scalar: { kind: "scalar", type: "float", unit: "deg",
                       range: { min: -720, max: 720 }, step: 1 } },
    slots: [{ name: "a0", type: "float", description: "from",
              default: -38, unit: "deg" }],
  }],
  enums: { easings: [{ name: "linear", description: "steady" },
                     { name: "ease-out-back", description: "overshoots" },
                     { name: "snap", description: "sextic snap" }] },
  keywords: [{ name: "hold", description: "hold keyword" }],
  statementShapes: [{ id: "prim-line",
                      clauses: ["duration", "ease", "hold", "stagger"],
                      clauseOrder: "any" }],
  clauses: [
    { id: "duration", name: "duration", description: "how long",
      example: "0.35s fixed", lead: ["over", "stretch"],
      value: { kind: "duration-mode", default: "stretch", step: 0.05,
               unit: "s" } },
    { id: "ease", name: "ease", description: "easing clause",
      example: "ease ease-out-back", lead: ["ease", "easing"],
      value: { kind: "enum", valuesRef: "easings", bare: true,
               default: "linear" } },
    { id: "hold", name: "hold", description: "hold after the tween",
      example: "hold 0.2s", lead: ["hold"],
      value: { kind: "scalar", type: "duration", unit: "s", default: 0,
               range: { min: 0 }, step: 0.05 } },
    { id: "stagger", name: "stagger", description: "stagger fraction",
      example: "stagger 35%", lead: ["stagger"],
      value: { kind: "scalar", type: "float", percent: true, default: 0,
               range: { min: 0, max: 1 }, step: 0.05 } },
    { id: "pivot", name: "pivot", description: "pivot point",
      example: "pivot (50%, -120%),", lead: ["pivot"], position: "prefix",
      prims: ["spin"],
      value: { kind: "coord-pair", components: [
        { kind: "scalar", type: "float", units: ["px", "%"], default: 50 },
        { kind: "scalar", type: "float", units: ["px", "%"], default: 50 }] } },
  ],
  definitions: { order: "forward-refs", shadowPrims: "warn" },
  reuse: { policy: "deferred-reference" },
};

const names = (conts) => conts.map((c) => c.name);
let text = "spin: -38deg -> 0deg, ";
let conts = names(driver.continuations(clauseTables, text, text.length));
for (const want of ["duration", "stretch", "ease", "hold", "stagger",
                    "snap", "ease-out-back"])
  assert.ok(conts.includes(want), `after comma missing ${want}: ${conts}`);
assert.ok(!conts.includes("a0"), "slot name offered on clause line");

text = "spin: ";
conts = names(driver.continuations(clauseTables, text, text.length));
assert.ok(conts.includes("pivot"), `prefix clause missing: ${conts}`);

const docs = driver.docsAtCaret(
  clauseTables, "spin: -38deg -> 0deg, hold 0.2s", 24);
assert.equal(docs.found, true);
assert.match(docs.docs, /hold after/);

const diags = driver.diagnostics(
  clauseTables, "spin: -38deg -> 0deg, ease-out-bak");
assert.equal(diags[0].code, "unknown-enum-value");
assert.equal(diags[0].suggestion, "ease-out-back");

assert.equal(driver.query(clauseTables,
  { op: "correction", name: "hld" }).suggestion, "hold");
assert.equal(driver.query(clauseTables,
  { op: "nudge", input: "spin: -38deg -> 0deg, stagger 35%",
    caret: 32, direction: 1 }).replacement, "36%");

// old tables without clauses must not crash the new driver
const oldTables = {
  language: { name: "old", version: "1", comment: "#" },
  prims: [{ name: "blur", description: "blur it",
            slots: [{ name: "radius", type: "float", description: "r",
                      default: 8 }] }],
  enums: {}, keywords: [{ name: "layer", description: "a layer" }],
  definitions: { shadowPrims: "warn" }, reuse: { policy: "flat-copy" },
};
text = "layer blur ";
conts = names(driver.continuations(oldTables, text, text.length));
assert.ok(conts.includes("radius"), `old tables slot missing: ${conts}`);
assert.equal(driver.diagnostics(oldTables, "layer blur radius 8").length, 0);

console.log("browser-host: driver evaluates process-less, " +
            "clause + old-table services answer");
