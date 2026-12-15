package decl

import "testing"

func TestParseValidAndHash(t *testing.T) {
	d, err := Parse([]byte(`{"bacchus":1,"language":{"name":"x","version":"1"},
		"vocabulary":{"prims":[{"name":"blur","description":"blur it","slots":[
		{"name":"radius","type":"float","description":"r","default":8,
		 "range":{"min":0},"unit":"px"}]}]},
		"definitions":{"order":"define-before-use","namespace":["single"],"shadowPrims":"warn"},
		"reuse":{"policy":"flat-copy"},"validate":{"unit":"layers","dryRun":"render"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.Hash == "" || d.PrimByName("blur") == nil {
		t.Fatal("hash/prim lookup broken")
	}
}

func TestUnknownFieldIsError(t *testing.T) {
	_, err := Parse([]byte(`{"bacchus":1,"bogus":true}`))
	if err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestSlotNeedsDefaultOrRequired(t *testing.T) {
	_, err := Parse([]byte(`{"bacchus":1,"language":{"name":"x","version":"1"},
		"vocabulary":{"prims":[{"name":"blur","description":"b","slots":[
		{"name":"radius","type":"float","description":"r"}]}]},
		"definitions":{"order":"define-before-use","namespace":["single"],"shadowPrims":"warn"},
		"reuse":{"policy":"flat-copy"},"validate":{"unit":"layers","dryRun":"none"}}`))
	if err == nil {
		t.Fatal("slot without default/required accepted")
	}
}

func TestRangeStringDerived(t *testing.T) {
	lo, hi := 4.0, 20.0
	if got := RangeString(&Range{Min: &lo, Max: &hi}); got != "4 to 20" {
		t.Fatal(got)
	}
	if got := RangeString(&Range{Min: &lo}); got != "4 and up" {
		t.Fatal(got)
	}
}
