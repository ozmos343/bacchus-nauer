package gen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
)

const promptDecl = `{"bacchus":1,"language":{"name":"toy","version":"2","comment":"#"},
	"vocabulary":{"prims":[
		{"name":"scanline","description":"rolls bands. second sentence stays.","slots":[
			{"name":"bands","type":"int","description":"how many bands","default":12,"range":{"min":1,"max":100}},
			{"name":"amount","type":"float","description":"how far","default":0.5,"range":{"min":0,"max":1},"percent":true}]}],
		"enums":{"blends":[{"name":"screen","description":"lightens"}],
			"detectors":[{"name":"edges"}]},
		"catalogs":[{"name":"palettes","resolution":"store","unknown":"warning","entries":["dense","sparse"]}]},
	"keywords":[{"name":"sub","description":"define a sub","usage":"sub x { }"}],
	"definitions":{"order":"define-before-use","namespace":["single"],"shadowPrims":"warn"},
	"reuse":{"policy":"flat-copy"},"validate":{"unit":"layers","dryRun":"none"},
	"docs":{"syntax":"one line = one layer."},
	"prompt":{"intro":"You build toy presets (v{{version}}).",
		"guide":"layouts: {{enums:blends:pipe}}; palettes: {{catalog:palettes}}",
		"rules":"RULES: only {{prims}} exist.",
		"keywords":"full","enums":"full",
		"primExamples":{"scanline":"layer scanline bands 12"}},
	"registry":{"primsKey":"effects","slotsKey":"params",
		"enums":{"blends":{"key":"blends","form":"entries"},
			"detectors":{"key":"detectors","form":"names"}},
		"catalogs":{"palettes":{"key":"palettes"}},
		"keywordsKey":"keywords","syntaxKey":"dsl_syntax",
		"versionKey":"version","versionForm":"int"}}`

func TestPromptCarriesFullDescriptions(t *testing.T) {
	d, err := decl.Parse([]byte(promptDecl))
	if err != nil {
		t.Fatal(err)
	}
	arts, err := Artifacts(d)
	if err != nil {
		t.Fatal(err)
	}
	prompt := arts["llm-prompt.txt"]
	for _, want := range []string{
		"You build toy presets (v2).",
		"one line = one layer.",
		"layouts: screen; palettes: dense, sparse",
		"second sentence stays.", // full prim description, not first sentence
		"bands (default 12, 1 to 100) — how many bands",
		"amount (default 0.5, 0 to 1, accepts % (60% = 0.6, checked against the range)) — how far",
		"- screen: lightens",
		"detectors: edges",
		"- sub: define a sub e.g. sub x { }",
		"e.g. layer scanline bands 12",
		"RULES: only scanline exist.",
		d.Hash,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	var help struct {
		Topics map[string]string `json:"topics"`
		Hash   string            `json:"declaration_hash"`
	}
	if err := json.Unmarshal([]byte(arts["llm-help.json"]), &help); err != nil {
		t.Fatal(err)
	}
	if help.Hash != d.Hash {
		t.Fatal("help data not hash-stamped")
	}
	for topic, want := range map[string]string{
		"scanline": "how many bands",
		"screen":   "blends screen: lightens",
		"edges":    "detectors edges",
		"sub":      "define a sub",
		"palettes": "dense, sparse",
	} {
		if !strings.Contains(help.Topics[topic], want) {
			t.Fatalf("help topic %q = %q, want containing %q",
				topic, help.Topics[topic], want)
		}
	}
}

func TestPromptUnknownExpansionIsError(t *testing.T) {
	bad := strings.Replace(promptDecl, "{{prims}}", "{{enums:nope}}", 1)
	d, err := decl.Parse([]byte(bad))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Artifacts(d); err == nil {
		t.Fatal("unknown prompt expansion accepted")
	}
}

func TestRegistryProjectionConsumerShape(t *testing.T) {
	d, err := decl.Parse([]byte(promptDecl))
	if err != nil {
		t.Fatal(err)
	}
	arts, err := Artifacts(d)
	if err != nil {
		t.Fatal(err)
	}
	var reg map[string]any
	if err := json.Unmarshal([]byte(arts["registry.json"]), &reg); err != nil {
		t.Fatal(err)
	}
	if reg["version"] != float64(2) || reg["dsl_syntax"] != "one line = one layer." {
		t.Fatalf("version/syntax projection wrong: %v", reg)
	}
	if reg["declaration_hash"] != d.Hash {
		t.Fatal("registry payload not hash-stamped")
	}
	effects := reg["effects"].([]any)
	params := effects[0].(map[string]any)["params"].([]any)
	bands := params[0].(map[string]any)
	if bands["range"] != "1 to 100" || bands["default"] != float64(12) {
		t.Fatalf("slot projection wrong: %v", bands)
	}
	if _, ok := bands["percent"]; ok {
		t.Fatal("percent:false projected; absent facts must stay absent")
	}
	amount := params[1].(map[string]any)
	if amount["percent"] != true {
		t.Fatalf("percent marker lost: %v", amount)
	}
	if got := reg["detectors"].([]any); len(got) != 1 || got[0] != "edges" {
		t.Fatalf("detectors names form wrong: %v", got)
	}
	if got := reg["palettes"].([]any); len(got) != 2 {
		t.Fatalf("palettes catalog projection wrong: %v", got)
	}
}

// TestRealDeclarationsPromptRichness pins the §14.3 gap closed:
// both real prompts carry full descriptions and declared rules,
// and gigglebitch's registry payload is consumer-shaped.
func TestRealDeclarationsPromptRichness(t *testing.T) {
	for _, lang := range []string{"gigglebitch", "kinesys"} {
		d, err := decl.Load("../../declarations/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if d.Prompt == nil || d.Prompt.Rules == "" && d.Prompt.Guide == "" {
			t.Fatalf("%s declaration carries no prompt section", lang)
		}
		arts, err := Artifacts(d)
		if err != nil {
			t.Fatal(err)
		}
		prompt := arts["llm-prompt.txt"]
		for _, p := range d.Vocabulary.Prims {
			if !strings.Contains(prompt, p.Description) {
				t.Fatalf("%s prompt truncates prim %q description", lang, p.Name)
			}
		}
		if d.Prompt.PrimStyle != "prose" {
			for _, p := range d.Vocabulary.Prims {
				for _, s := range p.Slots {
					if !strings.Contains(prompt, s.Description) {
						t.Fatalf("%s prompt drops slot %q.%q description",
							lang, p.Name, s.Name)
					}
				}
			}
		}
	}
	d := loadGiggle(t)
	arts, _ := Artifacts(d)
	var reg map[string]any
	if err := json.Unmarshal([]byte(arts["registry.json"]), &reg); err != nil {
		t.Fatal(err)
	}
	if len(reg["effects"].([]any)) != 29 || len(reg["blends"].([]any)) != 20 ||
		len(reg["palettes"].([]any)) != 16 || reg["version"] != float64(2) {
		t.Fatal("gigglebitch registry payload is not consumer-shaped")
	}
}
