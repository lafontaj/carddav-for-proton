package i18n

import (
	"strings"

	"golang.org/x/sys/windows"
)

// systemLanguage returns the first of the display languages chosen in
// Windows that the program speaks, English otherwise. Windows keeps them
// in its settings, not in variables of the environment.
func systemLanguage() string {
	langs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return "en"
	}
	for _, l := range langs {
		code := strings.ToLower(l)
		if i := strings.IndexByte(code, '-'); i >= 0 {
			code = code[:i]
		}
		if code != "" && code != Auto && Known(code) {
			return code
		}
	}
	return "en"
}
