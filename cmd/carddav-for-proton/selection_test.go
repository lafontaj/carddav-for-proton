package main

import "testing"

func TestParseSelection(t *testing.T) {
	got, err := parseSelection([]string{"3", "1", "3"}, 4)
	if err != nil || len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range [][]string{{"0"}, {"5"}, {"x"}, {}} {
		if _, err := parseSelection(bad, 4); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
