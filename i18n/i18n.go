// Package i18n marks the texts shown to the user, so that they can be
// translated later without touching the code again.
//
// Every message meant for a person goes through T, or N when it depends on
// a count. The English text is the message identifier, as in gettext:
// translation catalogs (.po and .mo files) will map it to other languages.
// Until the catalogs are added, T and N return the English text.
//
// Technical traces that no user is expected to read, such as the one-line
// record of each HTTP request, are left out on purpose.
package i18n

import "fmt"

// T returns the translation of msgid, formatted with args as by
// fmt.Sprintf. msgid must be a constant string so that it can be
// extracted.
func T(msgid string, args ...any) string {
	return fmt.Sprintf(msgid, args...)
}

// N is T for a message whose wording depends on the count n, such as
// "1 book" and "2 books". singular and plural must be constant strings.
func N(singular, plural string, n int, args ...any) string {
	if n == 1 {
		return fmt.Sprintf(singular, args...)
	}
	return fmt.Sprintf(plural, args...)
}
