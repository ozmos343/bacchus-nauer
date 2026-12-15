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
