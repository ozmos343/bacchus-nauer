package gen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

const clauseGenDecl = `{"bacchus":1,"language":{"name":"toy","version":"1","comment":"#"},
	"vocabulary":{"prims":[
		{"name":"spin","description":"spin it","clauses":["pivot"],
		 "value":{"kind":"range","example":"-38deg -> 0deg",
		  "scalar":{"kind":"scalar","type":"float","unit":"deg","default":-38}},
		 "slots":[{"name":"a0","type":"float","description":"from","default":-38,"unit":"deg"},
		          {"name":"a1","type":"float","description":"to","default":0,"unit":"deg"}]}],
		"enums":{"easings":[{"name":"linear"},{"name":"snap"}]}},
	"clauses":[
		{"id":"ease","name":"ease","description":"easing clause",
		 "example":"ease snap","lead":["ease","easing"],
		 "value":{"kind":"enum","valuesRef":"easings","bare":true,"default":"linear"}},
		{"id":"hold","name":"hold","description":"hold after the tween",
		 "example":"hold 0.2s","lead":["hold"],
		 "value":{"kind":"scalar","type":"duration","unit":"s","default":0,"step":0.05}},
		{"id":"pivot","name":"pivot","description":"pivot point",
		 "example":"pivot (50%, -120%),","lead":["pivot"],"position":"prefix",
		 "prims":["spin"],
		 "value":{"kind":"coord-pair","components":[
		  {"kind":"scalar","type":"float","units":["px","%"],"default":50},
		  {"kind":"scalar","type":"float","units":["px","%"],"default":50}]}}],
	"keywords":[{"name":"hold","description":"hold keyword","usage":"hold 0.2s"}],
	"statementShapes":[
		{"id":"prim-line","spelling":{"leading":"prim","slotPairs":"clause-list"},
		 "clauses":["ease","hold"],"clauseOrder":"any",
		 "docs":{"description":"prim line","example":"spin: -38deg -> 0deg, hold 0.2s"}},
		{"id":"definition-prim","spelling":{"leading":"keyword:prim"},
		 "binds":"definition",
		 "binding":{"kind":"prim","nameForm":"quoted","namePosition":"after-keyword",
		  "scope":"body","order":"forward-refs","referencedBy":["link-name"]},
		 "clauses":["ease","hold"],"clauseOrder":"any",
		 "docs":{"description":"named prim","example":"prim \"drop\" = spin: -38deg -> 0deg"}}],
	"definitions":{"order":"forward-refs","namespace":["scoped"],"shadowPrims":"warn"},
	"reuse":{"policy":"deferred-reference"},"validate":{"unit":"sections","dryRun":"resolve"},
	"editor":{"scopeName":"source.toy","scopeSuffix":"toy","rules":[
		{"id":"comment","builtin":"comment","scope":"comment.line.number-sign"},
		{"id":"clause","vocabulary":"clauses","scope":"keyword.control.clause"},
		{"id":"number","builtin":"number","scope":"constant.numeric",
		 "number":{"sign":true,"fraction":true,"guard":true}}],
		"snippets":[{"name":"prim line","prefix":"prim",
		 "body":["spin: ${1:-38deg} -> ${2:0deg}, ${3|{{clauses}}|}"],
		 "description":"a prim line"}]}}`

func TestClauseArtifacts(t *testing.T) {
	d, err := decl.Parse([]byte(clauseGenDecl))
	if err != nil {
		t.Fatal(err)
	}
	arts, err := Artifacts(d)
	if err != nil {
		t.Fatal(err)
	}
	// deterministic, clause tables included
	again, _ := Artifacts(d)
	for name, content := range arts {
		if again[name] != content {
			t.Fatalf("artifact %s nondeterministic", name)
		}
	}
	for _, want := range []string{`"clauses"`, `"id": "hold"`, "CLAUSES", "CLAUSE_SPECS"} {
		if !strings.Contains(arts["tables.py"], want) {
			t.Fatalf("tables.py missing %q", want)
		}
	}
	for _, want := range []string{`"clauses"`, "export const CLAUSES", `"value"`, `"binding"`} {
		if !strings.Contains(arts["tables.mjs"], want) {
			t.Fatalf("tables.mjs missing %q", want)
		}
	}
	cheat := arts["cheat-sheet.md"]
	for _, want := range []string{"## clauses", "`hold` (trailing, optional)",
		"hold after the tween", "value: range:", "clauses (any order): ease, hold",
		"binds: prim, quoted name", "value-grammar hooks: 0 of 1 prims"} {
		if !strings.Contains(cheat, want) {
			t.Fatalf("cheat sheet missing %q:\n%s", want, cheat)
		}
	}
	prompt := arts["llm-prompt.txt"]
	for _, want := range []string{"CLAUSES", "- hold (trailing, optional)",
		"Value: range:", "Clause pivot (prefix)"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	var help struct {
		Topics map[string]string `json:"topics"`
	}
	if err := json.Unmarshal([]byte(arts["llm-help.json"]), &help); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(help.Topics["clause:hold"], "hold after the tween") {
		t.Fatalf("help clause:hold = %q", help.Topics["clause:hold"])
	}
	if !strings.Contains(help.Topics["hold"], "hold keyword") {
		t.Fatalf("help hold should keep keyword topic, got %q", help.Topics["hold"])
	}
	var reg map[string]any
	if err := json.Unmarshal([]byte(arts["registry.json"]), &reg); err != nil {
		t.Fatal(err)
	}
	if reg["hookCount"] != float64(0) || reg["clauseCount"] != float64(3) ||
		len(reg["clauses"].([]any)) != 3 {
		t.Fatalf("registry clause projection wrong: %v", reg)
	}
	grammar := arts["vscode-grammar.json"]
	for _, want := range []string{"hold", "pivot", "easing"} {
		if !strings.Contains(grammar, want) {
			t.Fatalf("grammar missing clause lead %q", want)
		}
	}
	if !strings.Contains(arts["vscode-snippets.json"], "ease,hold,pivot") {
		t.Fatalf("snippet clauses expansion missing: %s", arts["vscode-snippets.json"])
	}
}

// TestClauseLessArtifactsCarryNoClauseKeys pins the §16.7 additive
// contract at the generator level: gigglebitch (no clauses) tables
// and docs carry no clause keys/sections, so its regeneration diff
// is the generator-version stamp only.
func TestClauseLessArtifactsCarryNoClauseKeys(t *testing.T) {
	d := loadGiggle(t)
	arts, err := Artifacts(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(arts["tables.py"], `"clauses"`) ||
		strings.Contains(arts["tables.mjs"], "CLAUSES") {
		t.Fatal("clause-less tables carry clause keys")
	}
	if strings.Contains(arts["cheat-sheet.md"], "## clauses") ||
		strings.Contains(arts["llm-prompt.txt"], "CLAUSES") {
		t.Fatal("clause-less docs carry clause sections")
	}
	var reg map[string]any
	if err := json.Unmarshal([]byte(arts["registry.json"]), &reg); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg["clauses"]; ok {
		t.Fatal("clause-less registry carries clauses")
	}
	if !strings.Contains(arts["cheat-sheet.md"], "bacchus-nauer 0.4.0") {
		t.Fatal("generator version stamp not bumped to 0.4.0")
	}
}
