//go:build !windows

package i18n

// systemLanguage is the language when no variable of the environment
// names one: English. Only Windows keeps it elsewhere.
func systemLanguage() string { return "en" }
