// Package i18n translates the texts shown to the user.
//
// Every message meant for a person goes through T, or N when it depends on
// a count. The English text is the message identifier, as in gettext: the
// catalogs in locale/ (one .po file per language, built into the program)
// map it to the other languages. The template locale/carddav-for-proton.pot
// is extracted from the code by cmd/extract-strings, never written by hand.
//
// Technical traces that no user is expected to read, such as the one-line
// record of each HTTP request, are left out on purpose.
package i18n

import (
	"embed"
	"fmt"
	"os"
	"strings"
	"sync/atomic"

	"github.com/leonelquinteros/gotext"
)

//go:embed locale/*.po
var catalogs embed.FS

// Auto follows the language of the session.
const Auto = "auto"

// Language is a language the program speaks.
type Language struct {
	Code string // two letters, such as "fr"
	Name string // its own name, such as "Français"
}

// Languages lists the languages, English first: it is the language of the
// code and needs no catalog.
var Languages = []Language{
	{"en", "English"},
	{"fr", "Français"},
	{"de", "Deutsch"},
	{"es", "Español"},
	{"it", "Italiano"},
	{"pt", "Português"},
}

// current is the catalog in use; nil speaks English.
var current atomic.Pointer[gotext.Po]

// currentCode is the language in use.
var currentCode atomic.Value

func init() {
	currentCode.Store("en")
}

// Known reports whether code is Auto, empty (meaning Auto) or a language
// of the program.
func Known(code string) bool {
	if code == Auto || code == "" {
		return true
	}
	for _, l := range Languages {
		if l.Code == code {
			return true
		}
	}
	return false
}

// SessionLanguage returns the language of the session, read as gettext
// does from LANGUAGE, LC_ALL, LC_MESSAGES then LANG; when none of them is
// set, from the system's settings (on Windows, where they are never set);
// English when the session's language is not one of the program's.
func SessionLanguage() string {
	for _, name := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		v := os.Getenv(name)
		if v == "" {
			continue
		}
		// LANGUAGE may list several languages, such as "fr:en".
		for _, part := range strings.Split(v, ":") {
			code := part
			if i := strings.IndexAny(code, "_.@"); i >= 0 {
				code = code[:i]
			}
			code = strings.ToLower(code)
			if code == "c" || code == "posix" {
				return "en"
			}
			if code != "" && code != Auto && Known(code) {
				return code
			}
		}
		if name != "LANGUAGE" {
			return "en"
		}
	}
	return systemLanguage()
}

// SetLanguage speaks code, or the language of the session for Auto or an
// empty code, and returns the language now in use. A language without a
// catalog falls back to English.
func SetLanguage(code string) string {
	if code == "" || code == Auto || !Known(code) {
		code = SessionLanguage()
	}
	if code == "en" {
		current.Store(nil)
		currentCode.Store("en")
		return "en"
	}
	data, err := catalogs.ReadFile("locale/" + code + ".po")
	if err != nil {
		current.Store(nil)
		currentCode.Store("en")
		return "en"
	}
	po := gotext.NewPo()
	po.Parse(data)
	current.Store(po)
	currentCode.Store(code)
	return code
}

// Current returns the language in use.
func Current() string {
	return currentCode.Load().(string)
}

// T returns the translation of msgid, formatted with args as by
// fmt.Sprintf. msgid must be a constant string so that it can be
// extracted.
func T(msgid string, args ...any) string {
	if po := current.Load(); po != nil {
		return po.Get(msgid, args...)
	}
	if len(args) == 0 {
		return msgid
	}
	return fmt.Sprintf(msgid, args...)
}

// N is T for a message whose wording depends on the count n, such as
// "1 book" and "2 books". singular and plural must be constant strings.
func N(singular, plural string, n int, args ...any) string {
	if po := current.Load(); po != nil {
		return po.GetN(singular, plural, n, args...)
	}
	s := plural
	if n == 1 {
		s = singular
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}
