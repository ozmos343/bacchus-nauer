package editor

import (
	"strings"
	"testing"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

const clauseEditorDecl = `{"bacchus":1,"language":{"name":"toy","version":"1","comment":"#"},
	"vocabulary":{"prims":[
		{"name":"spin","description":"spin it","clauses":["pivot"],
		 "value":{"kind":"range","example":"-38deg -> 0deg",
		  "scalar":{"kind":"scalar","type":"float","unit":"deg","default":-38,
		   "range":{"min":-720,"max":720},"step":1}},
		 "slots":[{"name":"a0","type":"float","description":"from","default":-38,"unit":"deg"},
		          {"name":"a1","type":"float","description":"to","default":0,"unit":"deg"}]}],
		"enums":{"easings":[{"name":"linear","description":"steady"},
			{"name":"ease-out-back","description":"overshoots"},
			{"name":"snap","description":"sextic snap"}]}},
	"clauses":[
		{"id":"duration","name":"duration","description":"how long",
		 "example":"0.35s fixed","lead":["over","stretch"],
		 "value":{"kind":"duration-mode","default":"stretch","step":0.05,"unit":"s"}},
		{"id":"ease","name":"ease","description":"easing clause",
		 "example":"ease ease-out-back","lead":["ease","easing"],
		 "value":{"kind":"enum","valuesRef":"easings","bare":true,"default":"linear"}},
		{"id":"hold","name":"hold","description":"hold after the tween",
		 "example":"hold 0.2s","lead":["hold"],
		 "value":{"kind":"scalar","type":"duration","unit":"s","default":0,
		  "range":{"min":0},"step":0.05}},
		{"id":"stagger","name":"stagger","description":"stagger fraction",
		 "example":"stagger 35%","lead":["stagger"],
		 "value":{"kind":"scalar","type":"float","percent":true,"default":0,
		  "range":{"min":0,"max":1},"step":0.05}},
		{"id":"pivot","name":"pivot","description":"pivot point",
		 "example":"pivot (50%, -120%),","lead":["pivot"],"position":"prefix",
		 "prims":["spin"],
		 "value":{"kind":"coord-pair","components":[
		  {"kind":"scalar","type":"float","units":["px","%"],"default":50,"step":1},
		  {"kind":"scalar","type":"float","units":["px","%"],"default":50,"step":1}]}}],
	"statementShapes":[
		{"id":"prim-line","spelling":{"leading":"prim","slotPairs":"clause-list"},
		 "clauses":["duration","ease","hold","stagger"],"clauseOrder":"any",
		 "docs":{"description":"prim line","example":"spin: -38deg -> 0deg, stretch"}}],
	"definitions":{"order":"forward-refs","namespace":["scoped"],"shadowPrims":"warn"},
	"reuse":{"policy":"deferred-reference"},"validate":{"unit":"sections","dryRun":"resolve"}}`

func loadClauseDecl(t *testing.T) *decl.Declaration {
	t.Helper()
	d, err := decl.Parse([]byte(clauseEditorDecl))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func contNames(conts []Continuation) map[string]bool {
	names := map[string]bool{}
	for _, c := range conts {
		names[c.Name] = true
	}
	return names
}

func TestClauseContinuations(t *testing.T) {
	d := loadClauseDecl(t)
	// after a comma: trailing leads + bare easings, no slot names
	text := "spin: -38deg -> 0deg, "
	names := contNames(Continuations(d, text, len(text)))
	for _, want := range []string{"duration", "stretch", "ease", "hold",
		"stagger", "linear", "ease-out-back", "snap"} {
		if !names[want] {
			t.Fatalf("after comma missing %q in %v", want, names)
		}
	}
	for _, banned := range []string{"a0", "a1", "pivot"} {
		if names[banned] {
			t.Fatalf("after comma should not offer %q", banned)
		}
	}
	// already-present optional clauses excluded, easings with them
	text = "spin: -38deg -> 0deg, hold 0.2s, ease-out-back, "
	names = contNames(Continuations(d, text, len(text)))
	if names["hold"] || names["ease"] || names["snap"] {
		t.Fatalf("present clauses re-offered: %v", names)
	}
	if !names["stagger"] || !names["duration"] {
		t.Fatalf("absent clauses missing: %v", names)
	}
	// before the value: prefix clause + value example, no slots
	text = "spin: "
	names = contNames(Continuations(d, text, len(text)))
	if !names["pivot"] || !names["-38deg -> 0deg"] || names["a0"] {
		t.Fatalf("before value: %v", names)
	}
	// after the prefix clause comma: value, not trailing clauses
	text = "spin: pivot (50%, -120%), "
	names = contNames(Continuations(d, text, len(text)))
	if !names["-38deg -> 0deg"] || names["hold"] || names["pivot"] {
		t.Fatalf("after prefix: %v", names)
	}
	// clause lead typed: its values
	text = "spin: -38deg -> 0deg, ease "
	names = contNames(Continuations(d, text, len(text)))
	if !names["snap"] || names["hold"] {
		t.Fatalf("after ease lead: %v", names)
	}
}

func TestClauseDocsAndDiagnostics(t *testing.T) {
	d := loadClauseDecl(t)
	docs := DocsAtCaret(d, "spin: -38deg -> 0deg, hold 0.2s", 24)
	if docs["found"] != true || !strings.Contains(docs["docs"].(string), "hold after") {
		t.Fatalf("hold lead docs: %v", docs)
	}
	docs = DocsAtCaret(d, "spin: -38deg -> 0deg, hold 0.2s", 29)
	if docs["found"] != true || docs["kind"] != "clause" {
		t.Fatalf("hold value docs: %v", docs)
	}
	docs = DocsAtCaret(d, "spin: pivot (50%, -120%), -38deg -> 0deg", 8)
	if docs["found"] != true || !strings.Contains(docs["docs"].(string), "pivot point") {
		t.Fatalf("pivot docs: %v", docs)
	}
	codes := func(text string) []Diagnostic { return Diagnostics(d, text) }
	cases := []struct{ text, code, suggestion string }{
		{"spin: -38deg -> 0deg, hld 0.2s", "unknown-clause", "hold"},
		{"spin: -38deg -> 0deg, hold 0.2s, hold 0.3s", "duplicate-clause", ""},
		{"spin: -38deg -> 0deg, stagger 150%", "clause-out-of-range", ""},
		{"spin: -38deg -> 0deg, ease-out-bak", "unknown-enum-value", "ease-out-back"},
		{"spin: -38deg -> 0deg, ease bogus", "unknown-enum-value", ""},
		{"spin: -38deg -> 0deg, hold", "missing-clause-value", ""},
		{"spin: -38deg -> 0deg, fixed", "missing-clause-value", ""},
		{"spin: -800deg -> 0deg, stretch", "out-of-range", ""},
	}
	for _, tc := range cases {
		diags := codes(tc.text)
		found := false
		for _, dg := range diags {
			if dg.Code == tc.code &&
				(tc.suggestion == "" || dg.Suggestion == tc.suggestion) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q: want %s/%q in %v", tc.text, tc.code, tc.suggestion, diags)
		}
	}
	if diags := codes("spin: pivot (50%, -120%), -38deg -> 0deg, 0.35s fixed, snap, stagger 35%"); len(diags) != 0 {
		t.Fatalf("valid clause line diagnosed: %v", diags)
	}
}

func TestClauseNudgeAndCorrection(t *testing.T) {
	d := loadClauseDecl(t)
	if got := Nudge(d, "spin: -38deg -> 0deg, hold 0.2s", 29, 1, false); got["replacement"] != "0.3s" {
		t.Fatalf("hold nudge: %v", got)
	}
	if got := Nudge(d, "spin: -38deg -> 0deg, stagger 35%", 32, 1, false); got["replacement"] != "36%" {
		t.Fatalf("stagger nudge: %v", got)
	}
	if got := Nudge(d, "spin: -38deg -> 0deg, stagger 100%", 33, 1, false); got["replacement"] != "100%" {
		t.Fatalf("stagger clamp: %v", got)
	}
	q := Query(d, map[string]any{"op": "correction", "name": "ease-out-bak"})
	if q["suggestion"] != "ease-out-back" {
		t.Fatalf("correction bare easing: %v", q)
	}
	q = Query(d, map[string]any{"op": "correction", "name": "hld"})
	if q["suggestion"] != "hold" {
		t.Fatalf("correction clause lead: %v", q)
	}
}
