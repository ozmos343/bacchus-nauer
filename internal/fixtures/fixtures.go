// package fixtures is the conformance corpus runner (spec §8):
// cases as data, run against the go reference and both drivers.
// diagnostics match on code/span/suggestion; continuations as sets.
package fixtures

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/ozmos343/bacchus-nauer/internal/decl"
	"github.com/ozmos343/bacchus-nauer/internal/editor"
)

type Corpus struct {
	Language string `json:"language"`
	Cases    []Case `json:"cases"`
}

type Case struct {
	ID        string         `json:"id"`
	Op        string         `json:"op"`
	Input     string         `json:"input"`
	Caret     int            `json:"caret,omitempty"`
	Name      string         `json:"name,omitempty"`
	NewName   string         `json:"newName,omitempty"`
	Direction int            `json:"direction,omitempty"`
	Coarse    bool           `json:"coarse,omitempty"`
	Expect    map[string]any `json:"expect"`
}

func Load(path string) (*Corpus, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// QueryFunc runs one editor query and returns the result map. the go
// reference and each driver provide one; the corpus is the contract.
type QueryFunc func(q map[string]any) (map[string]any, error)

func GoQuery(d *decl.Declaration) QueryFunc {
	return func(q map[string]any) (map[string]any, error) {
		return editor.Query(d, q), nil
	}
}

type Result struct {
	Passed, Failed int
	Failures       []string
}

func Run(c *Corpus, query QueryFunc) Result {
	var r Result
	for _, tc := range c.Cases {
		q := map[string]any{"op": tc.Op, "input": tc.Input, "caret": float64(tc.Caret)}
		if tc.Name != "" {
			q["name"] = tc.Name
		}
		if tc.NewName != "" {
			q["newName"] = tc.NewName
		}
		if tc.Direction != 0 {
			q["direction"] = float64(tc.Direction)
		}
		if tc.Coarse {
			q["coarse"] = true
		}
		got, err := query(q)
		if err != nil {
			r.Failed++
			r.Failures = append(r.Failures, fmt.Sprintf("%s: query error %v", tc.ID, err))
			continue
		}
		if msg := check(tc, got); msg != "" {
			r.Failed++
			r.Failures = append(r.Failures, tc.ID+": "+msg)
		} else {
			r.Passed++
		}
	}
	return r
}

func check(tc Case, got map[string]any) string {
	exp := tc.Expect
	if v, ok := exp["valid"]; ok {
		if got["valid"] != v {
			return fmt.Sprintf("valid=%v want %v (got %v)", got["valid"], v, got)
		}
	}
	if raw, ok := exp["diagnostics"]; ok {
		want, _ := json.Marshal(raw)
		var wantDiags []map[string]any
		json.Unmarshal(want, &wantDiags)
		gotDiags := diagList(got["diagnostics"])
		for _, w := range wantDiags {
			found := false
			for _, g := range gotDiags {
				if g["code"] == w["code"] &&
					(w["line"] == nil || numEq(g["line"], w["line"])) &&
					(w["col"] == nil || numEq(g["col"], w["col"])) &&
					(w["severity"] == nil || g["severity"] == w["severity"]) &&
					(w["suggestion"] == nil || g["suggestion"] == w["suggestion"]) {
					found = true
				}
			}
			if !found {
				return fmt.Sprintf("missing diagnostic %v in %v", w, gotDiags)
			}
		}
	}
	if raw, ok := exp["diagnosticCodes"]; ok {
		want := strList(raw)
		var codes []string
		for _, g := range diagList(got["diagnostics"]) {
			codes = append(codes, fmt.Sprint(g["code"]))
		}
		if strings.Join(codes, ",") != strings.Join(want, ",") {
			return fmt.Sprintf("diagnostic codes %v want %v", codes, want)
		}
	}
	if raw, ok := exp["continuationsInclude"]; ok {
		names := continuationNames(got)
		for _, w := range strList(raw) {
			if !contains(names, w) {
				return fmt.Sprintf("continuations missing %q (have %v)", w, names)
			}
		}
	}
	if raw, ok := exp["continuationsExclude"]; ok {
		names := continuationNames(got)
		for _, w := range strList(raw) {
			if contains(names, w) {
				return fmt.Sprintf("continuations should exclude %q", w)
			}
		}
	}
	if v, ok := exp["docsContains"]; ok {
		docs, _ := got["docs"].(string)
		if !strings.Contains(strings.ToLower(docs), strings.ToLower(fmt.Sprint(v))) {
			return fmt.Sprintf("docs %q does not contain %q", docs, v)
		}
	}
	if v, ok := exp["suggestion"]; ok && got["suggestion"] != v {
		return fmt.Sprintf("suggestion=%v want %v", got["suggestion"], v)
	}
	if v, ok := exp["found"]; ok && got["found"] != v {
		return fmt.Sprintf("found=%v want %v", got["found"], v)
	}
	if v, ok := exp["replacement"]; ok && got["replacement"] != v {
		return fmt.Sprintf("replacement=%v want %v", got["replacement"], v)
	}
	if v, ok := exp["warningContains"]; ok {
		warn, _ := got["warning"].(string)
		if !strings.Contains(warn, fmt.Sprint(v)) {
			return fmt.Sprintf("warning %q does not contain %q", warn, v)
		}
	}
	if v, ok := exp["editCount"]; ok {
		raw, _ := json.Marshal(got["edits"])
		var edits []any
		json.Unmarshal(raw, &edits)
		if float64(len(edits)) != toFloat(v) {
			return fmt.Sprintf("editCount=%d want %v", len(edits), v)
		}
	}
	return ""
}

func diagList(v any) []map[string]any {
	raw, _ := json.Marshal(v)
	var out []map[string]any
	json.Unmarshal(raw, &out)
	return out
}

func continuationNames(got map[string]any) []string {
	raw, _ := json.Marshal(got["continuations"])
	var conts []map[string]any
	json.Unmarshal(raw, &conts)
	var names []string
	for _, c := range conts {
		names = append(names, fmt.Sprint(c["name"]))
	}
	return names
}

func strList(v any) []string {
	raw, _ := json.Marshal(v)
	var out []string
	json.Unmarshal(raw, &out)
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func toFloat(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func numEq(a, b any) bool { return toFloat(a) == toFloat(b) }
