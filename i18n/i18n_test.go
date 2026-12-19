package i18n_test

import (
	"testing"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

func TestEnglishIsTheSourceText(t *testing.T) {
	i18n.SetLanguage("en")
	if got := i18n.T("Book %q added.", "personal"); got != `Book "personal" added.` {
		t.Errorf("T = %q", got)
	}
	if got := i18n.T("Books"); got != "Books" {
		t.Errorf("T without arguments = %q", got)
	}
	if got := i18n.N("%d contact", "%d contacts", 1, 1); got != "1 contact" {
		t.Errorf("N(1) = %q", got)
	}
	if got := i18n.N("%d contact", "%d contacts", 0, 0); got != "0 contacts" {
		t.Errorf("N(0) = %q", got)
	}
}

func TestSessionLanguage(t *testing.T) {
	for _, tc := range []struct {
		language, lcAll, lang, want string
	}{
		{"", "", "fr_CA.UTF-8", "fr"},
		{"de:en", "", "fr_CA.UTF-8", "de"},
		{"", "C", "fr_CA.UTF-8", "en"},
		{"", "", "ja_JP.UTF-8", "en"},
		{"", "", "", "en"},
		{"xx:es", "", "", "es"},
	} {
		t.Setenv("LANGUAGE", tc.language)
		t.Setenv("LC_ALL", tc.lcAll)
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", tc.lang)
		if got := i18n.SessionLanguage(); got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
	}
}

func TestFrenchIsSpoken(t *testing.T) {
	defer i18n.SetLanguage("en")
	if got := i18n.SetLanguage("fr"); got != "fr" {
		t.Fatalf("language %q", got)
	}
	if got := i18n.T("Books"); got == "Books" {
		t.Fatal("not translated")
	}
	// French uses the singular for 0 and 1.
	if got, want := i18n.N("%d copy removed.", "%d copies removed.", 0, 0), i18n.N("%d copy removed.", "%d copies removed.", 1, 0); got != want {
		t.Errorf("0: %q, singular %q", got, want)
	}
}

func TestUnknownLanguageFallsBack(t *testing.T) {
	defer i18n.SetLanguage("en")
	t.Setenv("LANGUAGE", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "")
	if got := i18n.SetLanguage("xx"); got != "en" {
		t.Fatalf("language %q", got)
	}
	if i18n.Known("xx") || !i18n.Known(i18n.Auto) || !i18n.Known("fr") {
		t.Fatal("Known is wrong")
	}
}
