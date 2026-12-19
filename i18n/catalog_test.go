package i18n_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// The rules every catalog follows, as in the other projects of the
// author: everything translated, nothing fuzzy or obsolete, the same
// placeholders in the same order, the same line breaks, no emoji
// variation selector.

// poEntry is one message of a .po or .pot file.
type poEntry struct {
	id, plural string
	strs       []string
	fuzzy      bool
}

// readPO reads the entries of a PO file; the header is left out.
func readPO(t *testing.T, path string) (map[string]poEntry, bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]poEntry{}
	obsolete := false
	var cur poEntry
	var field *string
	inEntry := false
	flush := func() {
		if inEntry && cur.id != "" {
			entries[cur.id] = cur
		}
		cur, field, inEntry = poEntry{}, nil, false
	}
	unquote := func(s string) string {
		u, err := strconv.Unquote(s)
		if err != nil {
			t.Fatalf("%s: bad string %s", path, s)
		}
		return u
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			flush()
		case strings.HasPrefix(line, "#~"):
			obsolete = true
		case strings.HasPrefix(line, "#,"):
			if strings.Contains(line, "fuzzy") {
				cur.fuzzy = true
			}
		case strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "msgid_plural "):
			field = &cur.plural
			*field = unquote(strings.TrimPrefix(line, "msgid_plural "))
		case strings.HasPrefix(line, "msgid "):
			if inEntry && cur.id != "" {
				flush()
			}
			inEntry = true
			field = &cur.id
			*field = unquote(strings.TrimPrefix(line, "msgid "))
		case strings.HasPrefix(line, "msgstr["):
			i := strings.Index(line, "] ")
			cur.strs = append(cur.strs, unquote(line[i+2:]))
			field = &cur.strs[len(cur.strs)-1]
		case strings.HasPrefix(line, "msgstr "):
			cur.strs = append(cur.strs, unquote(strings.TrimPrefix(line, "msgstr ")))
			field = &cur.strs[len(cur.strs)-1]
		case strings.HasPrefix(line, `"`):
			if field == nil {
				t.Fatalf("%s: continuation without a field: %s", path, line)
			}
			*field += unquote(line)
		}
	}
	flush()
	return entries, obsolete
}

var verb = regexp.MustCompile(`%[-+# 0]*[0-9]*(?:\.[0-9]+)?[a-zA-Z%]`)

func verbs(s string) []string { return verb.FindAllString(s, -1) }

func TestCatalogs(t *testing.T) {
	template, _ := readPO(t, filepath.Join("locale", "carddav-for-proton.pot"))
	if len(template) == 0 {
		t.Fatal("empty template")
	}
	files, _ := filepath.Glob(filepath.Join("locale", "*.po"))
	if len(files) == 0 {
		t.Fatal("no catalog")
	}
	for _, file := range files {
		cat, obsolete := readPO(t, file)
		if obsolete {
			t.Errorf("%s: obsolete entries", file)
		}
		for id := range cat {
			if _, ok := template[id]; !ok {
				t.Errorf("%s: %q is not in the template", file, id)
			}
		}
		for id, want := range template {
			got, ok := cat[id]
			if !ok {
				t.Errorf("%s: %q is missing", file, id)
				continue
			}
			if got.fuzzy {
				t.Errorf("%s: %q is fuzzy", file, id)
			}
			if got.plural != want.plural {
				t.Errorf("%s: %q has another plural", file, id)
			}
			if len(got.strs) == 0 {
				t.Errorf("%s: %q has no translation", file, id)
			}
			for i, s := range got.strs {
				src := id
				if i > 0 && want.plural != "" {
					src = want.plural
				}
				if s == "" {
					t.Errorf("%s: %q not translated", file, id)
					continue
				}
				// Go's formatting prints a missing or extra argument
				// as an error in the text: every form keeps every
				// placeholder, the singular too.
				if strings.Join(verbs(s), " ") != strings.Join(verbs(src), " ") {
					t.Errorf("%s: %q: placeholders %v, want %v", file, id, verbs(s), verbs(src))
				}
				if strings.Count(s, "\n") != strings.Count(src, "\n") {
					t.Errorf("%s: %q: %d line breaks, want %d", file, id, strings.Count(s, "\n"), strings.Count(src, "\n"))
				}
				if strings.ContainsRune(s, '\uFE0F') {
					t.Errorf("%s: %q holds U+FE0F", file, id)
				}
			}
		}
	}
}

// Every language offered in the list has its catalog, and every catalog
// is offered.
func TestEveryLanguageHasItsCatalog(t *testing.T) {
	offered := map[string]bool{}
	for _, l := range i18n.Languages {
		if l.Code == "en" {
			continue
		}
		offered[l.Code] = true
		if _, err := os.Stat(filepath.Join("locale", l.Code+".po")); err != nil {
			t.Errorf("%s is offered but has no catalog", l.Code)
		}
	}
	files, _ := filepath.Glob(filepath.Join("locale", "*.po"))
	for _, f := range files {
		code := strings.TrimSuffix(filepath.Base(f), ".po")
		if !offered[code] {
			t.Errorf("%s has a catalog but is not offered", code)
		}
	}
}
