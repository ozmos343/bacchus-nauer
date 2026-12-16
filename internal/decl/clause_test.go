package decl

import (
	"strings"
	"testing"
)

// clauseDecl is a toy clause-list language: shared trailing clauses
// on a shape, a prefix clause on one prim, prim values, bindings.
const clauseDecl = `{"bacchus":1,"language":{"name":"toy","version":"1","comment":"#"},
	"vocabulary":{"prims":[
		{"name":"spin","description":"spin it","clauses":["pivot"],
		 "value":{"kind":"range","example":"-38deg -> 0deg",
		  "scalar":{"kind":"scalar","type":"float","unit":"deg","default":-38,
		   "range":{"min":-720,"max":720},"step":1}},
		 "slots":[{"name":"a0","type":"float","description":"from","default":-38,"unit":"deg"},
		          {"name":"a1","type":"float","description":"to","default":0,"unit":"deg"}]},
		{"name":"fade","description":"fade it",
		 "value":{"kind":"range","example":"0 -> 1",
		  "scalar":{"kind":"scalar","type":"float","unit":"ratio","default":0,
		   "range":{"min":0,"max":1},"step":0.05}},
		 "slots":[{"name":"o0","type":"float","description":"from","default":0,"unit":"ratio"},
		          {"name":"o1","type":"float","description":"to","default":1,"unit":"ratio"}]}],
		"enums":{"easings":[{"name":"linear"},{"name":"snap"}]}},
	"clauses":[
		{"id":"duration","name":"duration","description":"how long",
		 "example":"0.35s fixed","lead":["over","stretch"],
		 "value":{"kind":"duration-mode","default":"stretch","step":0.05,"unit":"s"},
		 "cardinality":"optional","position":"trailing","contexts":["body"]},
		{"id":"ease","name":"ease","description":"easing clause",
		 "example":"ease snap","lead":["ease","easing"],
		 "value":{"kind":"enum","valuesRef":"easings","bare":true,"default":"linear"},
		 "position":"trailing"},
		{"id":"hold","name":"hold","description":"hold after",
		 "example":"hold 0.2s","lead":["hold"],
		 "value":{"kind":"scalar","type":"duration","unit":"s","default":0,
		  "range":{"min":0},"step":0.05}},
		{"id":"pivot","name":"pivot","description":"pivot point",
		 "example":"pivot (50%, -120%),","lead":["pivot"],"position":"prefix",
		 "prims":["spin"],
		 "value":{"kind":"coord-pair","components":[
		  {"kind":"scalar","type":"float","units":["px","%"],"default":50,"step":1},
		  {"kind":"scalar","type":"float","units":["px","%"],"default":50,"step":1}]}}],
	"contexts":{"body":{"statements":["prim-line"],"prims":"all"}},
	"statementShapes":[
		{"id":"prim-line","spelling":{"leading":"prim","slotPairs":"clause-list"},
		 "clauses":["duration","ease","hold"],"clauseOrder":"any",
		 "contexts":["body"],"docs":{"description":"prim line","example":"fade: 0 -> 1, stretch"}},
		{"id":"definition-prim","spelling":{"leading":"keyword:prim"},
		 "binds":"definition",
		 "binding":{"kind":"prim","nameForm":"quoted","namePosition":"after-keyword",
		  "scope":"body","order":"forward-refs","referencedBy":["link-name"]},
		 "clauses":["duration","ease","hold"],"clauseOrder":"any"}],
	"definitions":{"order":"forward-refs","namespace":["scoped"],"shadowPrims":"warn"},
	"reuse":{"policy":"deferred-reference"},"validate":{"unit":"sections","dryRun":"resolve"}}`

func TestClauseDeclarationParses(t *testing.T) {
	d, err := Parse([]byte(clauseDecl))
	if err != nil {
		t.Fatal(err)
	}
	if d.ClauseByID("hold") == nil || d.ClauseByID("nope") != nil {
		t.Fatal("clause lookup broken")
	}
	if got := d.RenderValueSpec(d.ClauseByID("ease").Value); !strings.Contains(got, "linear, snap") ||
		!strings.Contains(got, "bare") {
		t.Fatalf("enum render: %q", got)
	}
	if got := d.ClauseDoc(d.ClauseByID("hold")); !strings.Contains(got, "hold 0.2s") {
		t.Fatalf("clause doc: %q", got)
	}
}

// TestGigglebitchBindingsExpressible is the §16.5 check: the schema
// expresses gigglebitch's alias/sub/layer binding without migrating
// the language — test-only declarations, shapes as gigglebitch
// spells them (alias <name> <effect> ?, sub <name>(args) { },
// layer <effect> as <name>).
func TestGigglebitchBindingsExpressible(t *testing.T) {
	decl := `{"bacchus":1,"language":{"name":"giggle-toy","version":"2","comment":"#"},
		"vocabulary":{"prims":[{"name":"blur","description":"blur it","slots":[
			{"name":"radius","type":"float","description":"r","default":8}]}]},
		"statementShapes":[
			{"id":"definition-alias","spelling":{"leading":"keyword:alias"},
			 "binds":"alias",
			 "binding":{"kind":"alias","nameForm":"bare","namePosition":"after-keyword",
			  "scope":"file","order":"define-before-use",
			  "referencedBy":["bare-name","layer-name"]},
			 "docs":{"description":"alias <name> <effect> ... ?","example":"alias softblur blur radius ?"}},
			{"id":"definition-sub","spelling":{"leading":"keyword:sub","slotPairs":"paren"},
			 "binds":"sub",
			 "binding":{"kind":"sub","nameForm":"bare","namePosition":"after-keyword",
			  "scope":"file","order":"define-before-use",
			  "referencedBy":["bare-name"]},
			 "docs":{"description":"sub <name>(args) { ... }","example":"sub celshade(edge: 0.3) { ... }"}},
			{"id":"definition-layer","spelling":{"leading":"keyword:layer"},
			 "binds":"layer",
			 "binding":{"kind":"layer","nameForm":"bare","namePosition":"after-as",
			  "scope":"file","order":"define-before-use",
			  "referencedBy":["use-name","bare-name"]},
			 "docs":{"description":"layer <effect> as <name>","example":"layer noise as dither"}}],
		"definitions":{"order":"define-before-use","namespace":["single"],"shadowPrims":"warn"},
		"reuse":{"policy":"flat-copy"},"validate":{"unit":"layers","dryRun":"render"}}`
	if _, err := Parse([]byte(decl)); err != nil {
		t.Fatal(err)
	}
}

func TestClauseValidatorRejects(t *testing.T) {
	cases := []struct{ name, mutate, want string }{
		{"dead clause", `"clauses":["duration","ease","hold"],"clauseOrder":"any",
		 "contexts"`, "dead declaration"},
		{"dangling ref", `"clauses":["duration","ease","hold","nope"]`, "is not declared"},
		{"missing description", `"description":"hold after"`, "description required"},
		{"missing example", `"example":"hold 0.2s"`, "example required"},
		{"bad cardinality", `"cardinality":"optional"`, "cardinality"},
		{"bad position", `"position":"trailing","contexts"`, "position"},
		{"bad clauseOrder", `"clauseOrder":"any",
		 "contexts"`, "clauseOrder"},
		{"unknown value kind", `"kind":"duration-mode"`, "unknown value kind"},
		{"enum valuesRef missing", `"valuesRef":"easings"`, "not in vocabulary.enums"},
		{"binding kind disagreement", `"binds":"definition"`, "disagrees"},
		{"binding nameForm", `"nameForm":"quoted"`, "nameForm"},
		{"unit contradiction", `"unit":"deg","default":-38`, "contradicts slot units"},
		{"unknown clause field", `"id":"hold","name":"hold"`, "unknown field"},
	}
	replacements := map[string][2]string{
		"dead clause":               {`"clauses":["pivot"]`, `"clauses":[]`},
		"dangling ref":              {`"clauses":["duration","ease","hold"],"clauseOrder":"any",` + "\n\t\t \"contexts\"", `"clauses":["duration","ease","hold","nope"],"clauseOrder":"any",` + "\n\t\t \"contexts\""},
		"missing description":       {`"description":"hold after",`, ``},
		"missing example":           {`"example":"hold 0.2s",`, ``},
		"bad cardinality":           {`"cardinality":"optional"`, `"cardinality":"sometimes"`},
		"bad position":              {`"position":"trailing","contexts"`, `"position":"sideways","contexts"`},
		"bad clauseOrder":           {`"clauseOrder":"any",` + "\n\t\t \"contexts\"", `"clauseOrder":"random",` + "\n\t\t \"contexts\""},
		"unknown value kind":        {`"kind":"duration-mode"`, `"kind":"whenever"`},
		"enum valuesRef missing":    {`"valuesRef":"easings"`, `"valuesRef":"nope"`},
		"binding kind disagreement": {`"binds":"definition"`, `"binds":"group"`},
		"binding nameForm":          {`"nameForm":"quoted"`, `"nameForm":"shouted"`},
		"unit contradiction":        {`"unit":"deg","default":-38`, `"unit":"px","default":-38`},
		"unknown clause field":      {`"id":"hold","name":"hold"`, `"id":"hold","name":"hold","bogus":true`},
	}
	for _, tc := range cases {
		rep := replacements[tc.name]
		bad := strings.Replace(clauseDecl, rep[0], rep[1], 1)
		if bad == clauseDecl {
			t.Fatalf("%s: mutation did not apply", tc.name)
		}
		_, err := Parse([]byte(bad))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err=%v, want containing %q", tc.name, err, tc.want)
		}
	}
}

func TestValueSpecShapesReject(t *testing.T) {
	base := `{"bacchus":1,"language":{"name":"toy","version":"1"},
		"vocabulary":{"prims":[{"name":"p","description":"p","value":VALUE}]},
		"definitions":{"order":"define-before-use","namespace":["single"],"shadowPrims":"warn"},
		"reuse":{"policy":"flat-copy"},"validate":{"unit":"x","dryRun":"none"}}`
	cases := []struct{ name, value, want string }{
		{"coord-pair arity", `{"kind":"coord-pair","components":[{"kind":"scalar","type":"float"}]}`,
			"exactly two"},
		{"alternatives arity", `{"kind":"alternatives","alternatives":[{"kind":"string"}]}`,
			"at least two"},
		{"axis duplicate", `{"kind":"axis-ranges","axes":["x","x"],
			"scalar":{"kind":"scalar","type":"float"}}`, "bad axis"},
		{"sequence part both", `{"kind":"sequence","parts":[
			{"literal":"with","value":{"kind":"string"}}]}`, "exactly one"},
		{"range scalar missing", `{"kind":"range"}`, "needs a scalar"},
		{"scalar nested fields", `{"kind":"scalar","type":"float",
			"parts":[{"literal":"x"}]}`, "nested-spec fields"},
		{"enum default outside set", `{"kind":"enum","values":["a"],"default":"b"}`,
			"not one of"},
	}
	for _, tc := range cases {
		_, err := Parse([]byte(strings.Replace(base, "VALUE", tc.value, 1)))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err=%v, want containing %q", tc.name, err, tc.want)
		}
	}
	// and the content-shaped sequence/alternatives parse clean
	good := `{"kind":"alternatives","alternatives":[
		{"kind":"sequence","name":"replace","lead":["replace"],"parts":[
			{"literal":"replace"},{"value":{"kind":"regex-or-string"}},
			{"literal":"with"},{"value":{"kind":"string"}},
			{"literal":"morph","choices":["chars","characters"],"optional":true}]},
		{"kind":"sequence","name":"swap","lead":["swap"],"parts":[
			{"literal":"swap"},{"literal":"to"},
			{"value":{"kind":"alternatives","alternatives":[
				{"kind":"string"},
				{"kind":"sequence","parts":[{"literal":"asset"},
					{"value":{"kind":"string","bare":true}}]}]}}]}]}`
	if _, err := Parse([]byte(strings.Replace(base, "VALUE", good, 1))); err != nil {
		t.Fatal(err)
	}
}
