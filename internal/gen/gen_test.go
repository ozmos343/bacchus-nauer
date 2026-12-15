package gen

import (
	"strings"
	"testing"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

func loadGiggle(t *testing.T) *decl.Declaration {
	t.Helper()
	d, err := decl.Load("../../declarations/gigglebitch.json")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestArtifactsDeterministic(t *testing.T) {
	d := loadGiggle(t)
	a, err := Artifacts(d)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		b, _ := Artifacts(d)
		for name, content := range a {
			if b[name] != content {
				t.Fatalf("artifact %s nondeterministic", name)
			}
		}
	}
}

func TestPythonTablesCarryRanges(t *testing.T) {
	d := loadGiggle(t)
	arts, _ := Artifacts(d)
	if !strings.Contains(arts["tables.py"], `"voronoi_shatter": {"cells": (4.0, 20.0), "max_shift": (0.0, 1.0)}`) {
		t.Fatal("structured range missing from generated python tables")
	}
	if !strings.Contains(arts["tables.py"], "PERCENT_PARAMS") ||
		!strings.Contains(arts["tables.py"], "PX_PARAMS") {
		t.Fatal("percent/px tables missing")
	}
	if !strings.Contains(arts["cheat-sheet.md"], "scanline") ||
		!strings.Contains(arts["cheat-sheet.md"], d.Hash) {
		t.Fatal("cheat sheet missing vocabulary or hash stamp")
	}
}

const editorDecl = `{"bacchus":1,"language":{"name":"toy","version":"1","comment":"#"},
	"vocabulary":{"prims":[
		{"name":"scan","description":"s","slots":[{"name":"bands","type":"int","description":"b","default":1}]},
		{"name":"scanline","description":"s","slots":[{"name":"mode","type":"enum","description":"m","default":"a","values":["a","b"]}]}],
		"enums":{"easings":[{"name":"linear"},{"name":"ease-out-back"}]},
		"catalogs":[{"name":"treatments","resolution":"shipped","unknown":"error","entries":["line fade","flicker"]}]},
	"keywords":[{"name":"sub","description":"define"},{"name":"?","description":"hole"}],
	"definitions":{"order":"define-before-use","namespace":["single"],"shadowPrims":"warn"},
	"reuse":{"policy":"flat-copy"},"validate":{"unit":"layers","dryRun":"none"},
	"editor":{"scopeName":"source.toy","scopeSuffix":"toy",
		"rules":[
			{"id":"comment","builtin":"comment","scope":"comment.line.number-sign"},
			{"id":"definition","scope":"meta.definition","match":"\\b(sub)\\b\\s+([A-Za-z_][A-Za-z0-9_-]*)",
			 "captures":{"1":"keyword.control","2":"entity.name.function"}},
			{"id":"prim","vocabulary":"prims","scope":"entity.name.function"},
			{"id":"sugar","vocabulary":"catalog:treatments","form":"hyphen","lineStart":true,
			 "scope":"punctuation.whitespace","captures":{"2":"entity.name.function"}},
			{"id":"inner","repositoryOnly":true,"match":"@system/[^\\\"]*","scope":"entity.name.namespace"}],
		"snippets":[{"name":"prim line","prefix":"prim",
			"body":["${1|{{prims}}|}: ${2:0}, ${3|{{enums:easings}}|}"],
			"description":"a prim line"}]}}`

func TestEditorGrammarRepositoryCaptures(t *testing.T) {
	d, err := decl.Parse([]byte(editorDecl))
	if err != nil {
		t.Fatal(err)
	}
	arts, err := Artifacts(d)
	if err != nil {
		t.Fatal(err)
	}
	g := arts["vscode-grammar.json"]
	for _, want := range []string{
		`"scopeName": "source.toy"`,
		`"include": "#definition"`,
		`"entity.name.function.toy"`,    // capture scope, suffix appended
		`(scanline|scan)`,               // longest-first alternation
		`^(\\s*)(line-fade|flicker)\\b`, // hyphen form, line-start capture
		`"generatedBy"`,
	} {
		if !strings.Contains(g, want) {
			t.Fatalf("grammar missing %q:\n%s", want, g)
		}
	}
	if strings.Contains(g, `"include": "#inner"`) {
		t.Fatal("repositoryOnly rule leaked into top-level patterns")
	}
	s := arts["vscode-snippets.json"]
	if !strings.Contains(s, `${1|scan,scanline|}: ${2:0}, ${3|linear,ease-out-back|}`) {
		t.Fatalf("snippet expansions not rendered:\n%s", s)
	}
}

func TestSnippetUnknownExpansionIsError(t *testing.T) {
	bad := strings.Replace(editorDecl, "{{prims}}", "{{nope}}", 1)
	d, err := decl.Parse([]byte(bad))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Artifacts(d); err == nil {
		t.Fatal("unknown snippet expansion accepted")
	}
}

// TestRealDeclarationsGrammarCoverage pins the anti-lag contract for
// both built languages: every declared prim, word keyword, slot and
// enum entry is covered by the generated grammar alternations, and
// every snippet carries tabstops. this is the check whose absence let
// the hand kinesys grammar lag background/voices/output.
func TestRealDeclarationsGrammarCoverage(t *testing.T) {
	for _, lang := range []string{"gigglebitch", "kinesys"} {
		d, err := decl.Load("../../declarations/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		arts, err := Artifacts(d)
		if err != nil {
			t.Fatal(err)
		}
		grammar := arts["vscode-grammar.json"]
		var missing []string
		cover := func(name string) {
			if !strings.Contains(grammar, name) {
				missing = append(missing, name)
			}
		}
		for _, p := range d.Vocabulary.Prims {
			cover(p.Name)
			for _, a := range p.Aliases {
				cover(a)
			}
			// slot names are covered only where the language spells
			// them (gigglebitch name-value pairs); kinesys slot names
			// are internal model fields, never dsl tokens.
			if usesVocabulary(d, "slots") {
				for _, s := range p.Slots {
					cover(s.Name)
				}
			}
		}
		// a keyword an editor rule explicitly excludes (gigglebitch
		// "parens" is documentation, not a token) is a declared
		// decision, not lag.
		excluded := map[string]bool{}
		if d.Editor != nil {
			for _, r := range d.Editor.Rules {
				for _, n := range r.Exclude {
					excluded[n] = true
				}
			}
		}
		for _, k := range d.Keywords {
			if isWordName(k.Name) && !excluded[k.Name] {
				cover(k.Name)
			}
		}
		for _, entries := range d.Vocabulary.Enums {
			for _, e := range entries {
				cover(e.Name)
			}
		}
		if len(missing) > 0 {
			t.Fatalf("%s grammar missing vocabulary: %v", lang, missing)
		}
		if d.Editor == nil || len(d.Editor.Snippets) == 0 {
			t.Fatalf("%s declaration carries no editor snippets", lang)
		}
		for _, sn := range d.Editor.Snippets {
			body := strings.Join(sn.Body, "\n")
			if !strings.Contains(body, "${") && !strings.Contains(body, "$0") {
				t.Fatalf("%s snippet %q has no tabstops", lang, sn.Name)
			}
		}
		if !strings.Contains(grammar, `"repository"`) ||
			!strings.Contains(grammar, `"captures"`) {
			t.Fatalf("%s grammar is not repository/capture shaped", lang)
		}
	}
}

func usesVocabulary(d *decl.Declaration, source string) bool {
	if d.Editor == nil {
		return false
	}
	var walk func(rules []decl.EditorRule) bool
	walk = func(rules []decl.EditorRule) bool {
		for _, r := range rules {
			for _, src := range strings.Split(r.Vocabulary, "+") {
				if src == source {
					return true
				}
			}
			if walk(r.Patterns) {
				return true
			}
		}
		return false
	}
	return walk(d.Editor.Rules)
}
