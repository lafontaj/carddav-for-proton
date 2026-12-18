package i18n_test

import (
	"testing"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

func TestSourceTextIsReturnedUntilCatalogsExist(t *testing.T) {
	if got := i18n.T("Book %q added.", "personal"); got != `Book "personal" added.` {
		t.Errorf("T = %q", got)
	}
	if got := i18n.N("%d contact", "%d contacts", 1, 1); got != "1 contact" {
		t.Errorf("N(1) = %q", got)
	}
	if got := i18n.N("%d contact", "%d contacts", 3, 3); got != "3 contacts" {
		t.Errorf("N(3) = %q", got)
	}
	if got := i18n.N("%d contact", "%d contacts", 0, 0); got != "0 contacts" {
		t.Errorf("N(0) = %q", got)
	}
}
