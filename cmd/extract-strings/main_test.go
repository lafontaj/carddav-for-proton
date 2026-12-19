package main

import (
	"os"
	"testing"
)

// The template must be extracted again after every change of a text:
// this fails until it is.
func TestTemplateIsCurrent(t *testing.T) {
	pot, _, problems, err := extract("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	saved, err := os.ReadFile("../../i18n/locale/carddav-for-proton.pot")
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != pot {
		t.Fatal("i18n/locale/carddav-for-proton.pot is out of date: run go run ./cmd/extract-strings > i18n/locale/carddav-for-proton.pot")
	}
}
