// Command demo-screens takes the screenshots of the documentation.
//
// It runs the real window and the real service, but the service reads
// made-up contacts instead of reaching Proton, and every path is under
// /home/myuser. Nothing personal can therefore appear in the images.
//
// It refuses to run unless HOME is /home/myuser: it writes the settings,
// the trash and the cache of the program in HOME. scripts/screenshots.sh
// gives it such a home without touching the real one, then calls it once
// per language.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/control"
	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/ui"
	"github.com/lafontaj/carddav-for-proton/version"
)

// demoHome is the only home this program accepts.
const demoHome = "/home/myuser"

// tabs name the images, in the order of the tabs, and give each the
// height that shows the whole tab without empty space below.
var tabs = []struct {
	name   string
	height float32
}{
	{"books", 470},
	{"trash", 640},
	{"thunderbird", 360},
	{"state", 520},
	{"settings", 790},
}

func main() {
	lang := flag.String("lang", "en", "language of the screenshots")
	out := flag.String("out", "", "folder that receives the images")
	flag.Parse()
	if err := run(*lang, *out); err != nil {
		fmt.Fprintln(os.Stderr, "demo-screens:", err)
		os.Exit(1)
	}
}

func run(lang, out string) error {
	if os.Getenv("HOME") != demoHome {
		return errors.New("HOME must be " + demoHome + ": run scripts/screenshots.sh")
	}
	if out == "" {
		return errors.New("-out is required")
	}
	if !i18n.Known(lang) || lang == i18n.Auto {
		return fmt.Errorf("unknown language %q", lang)
	}
	i18n.SetLanguage(lang)

	e := &engine.Engine{
		ConfigPath: filepath.Join(demoHome, ".config", "carddav-for-proton", "config.json"),
		Secrets:    &engine.Secrets{Store: engine.NewMemoryStore()},
		Trash:      &engine.FileTrash{Dir: filepath.Join(demoHome, ".local", "share", "carddav-for-proton", "trash")},
		Index:      &engine.FileIndexStore{Dir: filepath.Join(demoHome, ".cache", "carddav-for-proton")},
	}
	// Start from nothing: a previous run leaves its trash and settings.
	for _, dir := range []string{".config", ".local", ".cache"} {
		if err := os.RemoveAll(filepath.Join(demoHome, dir)); err != nil {
			return err
		}
	}
	for _, slug := range []string{"personal", "family"} {
		if err := e.Secrets.SaveSession(slug, &engine.StoredSession{UID: "demo-" + slug}); err != nil {
			return err
		}
	}

	days := 30
	cfg := &engine.Config{
		Listen:    engine.DefaultListen,
		TrashDays: &days,
		Language:  lang,
		Books: []engine.BookConfig{
			{Slug: "personal", Name: bookName(lang, "personal"), Account: "user1@example.com", Writable: true},
			{Slug: "family", Name: bookName(lang, "family"), Account: "user2@example.com"},
		},
	}
	if err := cfg.Save(e.ConfigPath); err != nil {
		return err
	}
	if err := fillTrash(e.Trash); err != nil {
		return err
	}

	kr, err := coretest.NewKeyRing("myuser")
	if err != nil {
		return err
	}
	keys := &core.Keys{User: kr, Decrypt: kr}
	books := map[string]*coretest.FakeContacts{
		"personal": contacts(kr, personal),
		"family":   contacts(kr, family),
	}
	emails := map[string]string{"personal": "user1@example.com", "family": "user2@example.com"}
	e.OpenAccount = func(_ context.Context, slug string) (*core.Account, string, error) {
		f, ok := books[slug]
		if !ok {
			return nil, "", fmt.Errorf("no book %q", slug)
		}
		return core.NewAccount(f, keys), emails[slug], nil
	}

	logs := control.NewLogBuffer(500)
	e.Logf = logs.Printf

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		if err := e.Serve(ctx); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "demo-screens: service:", err)
		}
	}()

	sock := filepath.Join(demoHome, ".demo-control.sock")
	os.Remove(sock)
	l, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	go http.Serve(l, control.NewServer(e, logs).Handler())
	client := control.NewClient(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	})

	var shotErr error
	ui.Run(ui.Options{
		Client:    client,
		Installer: installer{},
		Shots: func(s ui.Shooter) {
			shotErr = shoot(s, e, lang, out)
			s.Quit()
		},
	})
	return shotErr
}

// shoot waits for the books to be served, then takes one image per tab.
func shoot(s ui.Shooter, e *engine.Engine, lang, out string) error {
	// The books are read in a few hundred milliseconds; the window asks
	// the service every second.
	time.Sleep(4 * time.Second)
	e.Logf("%s", i18n.T("book %s: contact %s changed", "personal", "3f2a9c1e-5b7d-4e8a-9c21-7d4e1b6a0f53"))
	e.Logf("%s", i18n.T("book %s: contact %s deleted, copy kept in %s", "personal", "8c1d0e72-a4f9-4b36-b2e5-91c7f3d58a04",
		filepath.Join(e.Trash.BookDir("personal"), "Olivia-Martin.vcf")))
	time.Sleep(2 * time.Second)

	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if n := s.Tabs(); n != len(tabs) {
		return fmt.Errorf("%d tabs, expected %d", n, len(tabs))
	}
	s.ChooseTrashBook(0)
	for i, tab := range tabs {
		s.ShowTab(i)
		s.Resize(900, tab.height)
		time.Sleep(700 * time.Millisecond)
		if err := save(s, filepath.Join(out, tab.name+"-"+lang+".png")); err != nil {
			return err
		}
	}
	return nil
}

// save photographs the window with ImageMagick's import. Fyne's own
// capture of a window gives a black image under Xvfb.
func save(s ui.Shooter, path string) error {
	cmd := exec.Command("import", "-window", s.Title(), path)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("import: %v: %s", err, out)
	}
	return nil
}

// bookName names a book as a user of that language would.
func bookName(lang, slug string) string {
	names := map[string]map[string]string{
		"fr": {"personal": "Proton personnel", "family": "Proton famille"},
	}
	if n, ok := names[lang][slug]; ok {
		return n
	}
	return map[string]string{"personal": "Proton personal", "family": "Proton family"}[slug]
}

// person is a made-up contact.
type person struct{ name, email, phone string }

var personal = []person{
	{"Alice Bernard", "alice.bernard@example.com", "+1 555 0101"},
	{"Bruno Costa", "bruno.costa@example.org", "+1 555 0102"},
	{"Chloé Dubois", "chloe.dubois@example.net", ""},
	{"Daniel Evans", "daniel.evans@example.com", "+1 555 0104"},
	{"Emma Fischer", "emma.fischer@example.org", ""},
	{"Farid Haddad", "farid.haddad@example.com", "+1 555 0106"},
	{"Grace Ito", "grace.ito@example.net", ""},
	{"Hugo Laurent", "hugo.laurent@example.com", "+1 555 0108"},
	{"Inès Moreau", "ines.moreau@example.org", ""},
	{"Jonas Nielsen", "jonas.nielsen@example.com", "+1 555 0110"},
	{"Karin Olsen", "karin.olsen@example.net", ""},
	{"Lucas Petit", "lucas.petit@example.com", "+1 555 0112"},
}

var family = []person{
	{"Marie Roy", "marie.roy@example.com", "+1 555 0201"},
	{"Paul Roy", "paul.roy@example.com", "+1 555 0202"},
	{"Sophie Tremblay", "sophie.tremblay@example.org", ""},
}

// contacts makes a fake address book holding these people, each as a
// signed card and an encrypted one, as Proton keeps them.
func contacts(kr *crypto.KeyRing, people []person) *coretest.FakeContacts {
	f := coretest.NewFakeContacts()
	for i, p := range people {
		signed := make(vcard.Card)
		signed.SetValue(vcard.FieldVersion, "4.0")
		signed.SetValue(vcard.FieldUID, fmt.Sprintf("demo-%02d-%s", i, p.email))
		signed.SetValue(vcard.FieldFormattedName, p.name)
		signed.AddValue(vcard.FieldEmail, p.email)
		cards := proton.Cards{mustCard(proton.CardTypeSigned, signed, kr, nil)}
		if p.phone != "" {
			private := make(vcard.Card)
			private.SetValue(vcard.FieldVersion, "4.0")
			private.AddValue(vcard.FieldTelephone, p.phone)
			cards = append(cards, mustCard(proton.CardTypeSigned|proton.CardTypeEncrypted, private, kr, kr))
		}
		f.Add(cards)
	}
	return f
}

func mustCard(t proton.CardType, c vcard.Card, sign, enc *crypto.KeyRing) *proton.Card {
	card, err := coretest.MakeCard(t, c, sign, enc)
	if err != nil {
		panic(err)
	}
	return card
}

// fillTrash puts copies of three deleted contacts in the trash of the
// personal book.
func fillTrash(t *engine.FileTrash) error {
	now := time.Now()
	for i, name := range []string{"Olivia Martin", "Nathan Girard", "Zoé Lambert"} {
		c := make(vcard.Card)
		c.SetValue(vcard.FieldVersion, "4.0")
		c.SetValue(vcard.FieldUID, fmt.Sprintf("demo-trash-%d", i))
		c.SetValue(vcard.FieldFormattedName, name)
		if _, err := t.Save("personal", c, now.Add(-time.Duration(i*9+1)*24*time.Hour)); err != nil {
			return err
		}
	}
	return nil
}

// installer stands for a program installed in the usual place, with
// the service, the menu entry and the icon turned on.
type installer struct{}

func (installer) State() ui.InstallState {
	return ui.InstallState{
		ProgramPath:      filepath.Join(demoHome, ".local", "bin", "carddav-for-proton"),
		ProgramInstalled: true,
		ProgramCurrent:   true,
		ProgramVersion:   version.String(),
		Service:          true,
		ServiceActive:    true,
		Linger:           true,
		LingerKnown:      true,
		LingerCommand:    "sudo loginctl enable-linger myuser",
		Autostart:        true,
		Menu:             true,
		Desktop:          false,
	}
}

func (installer) InstallProgram() error            { return nil }
func (installer) SetService(bool) error            { return nil }
func (installer) StartService() error              { return nil }
func (installer) RestartService() error            { return nil }
func (installer) SetAutostart(bool) error          { return nil }
func (installer) SetMenu(bool) error               { return nil }
func (installer) SetDesktop(bool) error            { return nil }
func (installer) Uninstall(bool) ([]string, error) { return nil, nil }
