// Command check-account signs in to one Proton account, reads every
// contact read-only, prints counts, and signs out.
//
// It writes nothing to Proton, stores nothing on disk, and prints no name,
// address or other contact data: only counts. The session it opens is
// closed at the end, so it does not stay in the account's list of
// sessions.
//
// Usage:
//
//	check-account <app-identifier>            sign in on the terminal
//	check-account --browser <app-identifier>  sign in on Proton's web page
//
// On the terminal, the user name, the password and, when needed, the
// two-factor code and the mailbox password are asked for; passwords are
// not echoed. With --browser, all of this happens on account.proton.me
// and this program never sees the passwords.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"
	"golang.org/x/term"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/weblogin"
)

var stdin = bufio.NewReader(os.Stdin)

func ask(prompt string) string {
	fmt.Print(prompt)
	line, _ := stdin.ReadString('\n')
	return strings.TrimSpace(line)
}

func askSecret(prompt string) ([]byte, error) {
	fmt.Print(prompt)
	secret, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Println()
	return secret, err
}

// fail stops the program. It is only called before a session exists:
// os.Exit skips the deferred sign-out.
func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\nSTOPPED: "+format+"\n", args...)
	os.Exit(1)
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: check-account [--browser] <app-identifier>")
	os.Exit(2)
}

func main() {
	args := os.Args[1:]
	browser := false
	if len(args) > 0 && args[0] == "--browser" {
		browser = true
		args = args[1:]
	}
	if len(args) != 1 || args[0] == "" {
		usage()
	}
	appVersion := args[0]

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	m := proton.New(proton.WithAppVersion(appVersion))
	defer m.Close()

	var (
		c       *proton.Client
		keyPass []byte
		err     error
	)
	if browser {
		c, keyPass = signInWithBrowser(ctx, m, appVersion)
	} else {
		c, keyPass = signInOnTerminal(ctx, m)
	}
	if c == nil {
		return
	}
	defer c.Close()

	// From here on a session exists: close it whatever happens.
	defer func() {
		if err := c.AuthDelete(context.Background()); err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: the session could not be closed (%v).\n"+
				"It will expire on its own; it can also be revoked from Proton's security settings.\n", err)
			return
		}
		fmt.Println("Session closed.")
	}()

	if keyPass == nil {
		return
	}

	var keys *core.Keys
	if browser {
		keys, err = core.UnlockWithKeyPassword(ctx, c, keyPass)
	} else {
		keys, err = core.Unlock(ctx, c, keyPass)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "keys not unlocked: %v\n", err)
		return
	}
	fmt.Printf("Keys unlocked: %d user key(s), %d key(s) in all.\n",
		keys.User.CountDecryptionEntities(), keys.Decrypt.CountDecryptionEntities())

	entries, err := core.NewAccount(c, keys).List(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contacts not listed: %v\n", err)
		return
	}
	fmt.Printf("Contacts listed: %d\n", len(entries))

	report(ctx, c, keys, entries)
}

// signInOnTerminal asks for the credentials and returns the client and
// the password that derives the key password. A nil client means no
// session was opened; a nil password with a client means the session
// must be closed without going further.
func signInOnTerminal(ctx context.Context, m *proton.Manager) (*proton.Client, []byte) {
	username := ask("Proton user name: ")
	password, err := askSecret("Password (not shown): ")
	if err != nil {
		fail("could not read from the terminal: %v", err)
	}

	c, auth, err := m.NewClientWithLogin(ctx, username, password)
	if err != nil {
		var apiErr *proton.APIError
		if errors.As(err, &apiErr) && apiErr.IsHVError() {
			fail("Proton asks for a human verification (captcha). Use --browser.")
		}
		fail("sign-in refused: %v", err)
	}
	fmt.Println("Signed in.")

	switch {
	case auth.TwoFA.Enabled&proton.HasTOTP != 0:
		code := ask("Two-factor code: ")
		if err := c.Auth2FA(ctx, proton.Auth2FAReq{TwoFactorCode: code}); err != nil {
			fmt.Fprintf(os.Stderr, "two-factor code refused: %v\n", err)
			return c, nil
		}
	case auth.TwoFA.Enabled != 0:
		fmt.Fprintln(os.Stderr, "This account uses a security key only. Use --browser.")
		return c, nil
	}

	if auth.PasswordMode == proton.TwoPasswordMode {
		mailbox, err := askSecret("Mailbox password (not shown): ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "could not read from the terminal: %v\n", err)
			return c, nil
		}
		return c, mailbox
	}

	return c, password
}

// signInWithBrowser runs the browser sign-in and returns the client and
// the already-derived key password.
func signInWithBrowser(ctx context.Context, m *proton.Manager, appVersion string) (*proton.Client, []byte) {
	wl := &weblogin.Client{AppVersion: appVersion}

	pending, err := wl.Start(ctx)
	if err != nil {
		fail("Proton refused to start a browser sign-in: %v", err)
	}

	fmt.Println("Sign in on Proton's page in your browser. Keep this terminal open.")
	fmt.Println("If the browser did not open, open this address (it also works from another device):")
	fmt.Println()
	fmt.Println(pending.SignInURL)
	fmt.Println()
	_ = exec.Command("xdg-open", pending.SignInURL).Start()

	session, err := pending.Wait(ctx)
	if err != nil {
		fail("browser sign-in not completed: %v", err)
	}
	fmt.Println("Signed in through the browser.")

	return m.NewClient(session.UID, session.AccessToken, session.RefreshToken), session.KeyPassword
}

// report reads every contact and prints counts only.
func report(ctx context.Context, c *proton.Client, keys *core.Keys, entries []core.Entry) {
	var (
		read, failed         int
		cardTypes            = map[proton.CardType]int{}
		problems             = map[core.Code]int{}
		contactsWithProblems int
		encrypted, userOpens int
		signed, userVerifies int

		// Field survey: names only, never values.
		fieldsByType = map[proton.CardType]map[string]int{}
		cardsOfType  = map[proton.CardType]int{}
		uidCount     = map[string]int{}
		withoutUID   int

		// Photo survey: the form of each photo, never its content.
		photos []string
	)

	for i, e := range entries {
		if (i+1)%50 == 0 {
			fmt.Printf("  ... %d / %d\n", i+1, len(entries))
		}

		// One request per contact: decode with the core, then look at the
		// same raw cards to learn which keys Proton used.
		contact, err := c.GetContact(ctx, e.ID)
		if err != nil {
			failed++
			continue
		}
		read++

		_, found := core.DecodeCards(contact.Cards, keys)
		if len(found) > 0 {
			contactsWithProblems++
		}
		for _, p := range found {
			problems[p.Code]++
		}

		uid := ""
		for _, card := range contact.Cards {
			cardTypes[card.Type]++
			data := card.Data
			readable := card.Type&proton.CardTypeEncrypted == 0

			if card.Type&proton.CardTypeEncrypted != 0 {
				encrypted++
				msg, err := crypto.NewPGPMessageFromArmored(card.Data)
				if err != nil {
					continue
				}
				plain, err := keys.User.Decrypt(msg, nil, crypto.GetUnixTime())
				if err != nil {
					continue
				}
				userOpens++
				data = plain.GetString()
				readable = true
			}

			if readable {
				surveyFields(card.Type, data, fieldsByType, cardsOfType, &uid, &photos)
			}

			if card.Type&proton.CardTypeSigned != 0 {
				signed++
				sig, err := crypto.NewPGPSignatureFromArmored(card.Signature)
				if err != nil {
					continue
				}
				if keys.User.VerifyDetached(crypto.NewPlainMessageFromString(data), sig, crypto.GetUnixTime()) == nil {
					userVerifies++
				}
			}
		}

		if uid == "" {
			withoutUID++
		} else {
			uidCount[uid]++
		}
	}

	fmt.Println()
	fmt.Println("=== Result (counts only) ===")
	fmt.Printf("Contacts read: %d, failed: %d\n", read, failed)
	fmt.Printf("Contacts with at least one problem: %d\n", contactsWithProblems)

	codes := make([]string, 0, len(problems))
	for code := range problems {
		codes = append(codes, string(code))
	}
	sort.Strings(codes)
	for _, code := range codes {
		fmt.Printf("  problem %-10s %d\n", code, problems[core.Code(code)])
	}

	types := make([]int, 0, len(cardTypes))
	for t := range cardTypes {
		types = append(types, int(t))
	}
	sort.Ints(types)
	fmt.Println("Cards by type (0 clear, 1 encrypted, 2 signed, 3 encrypted+signed):")
	for _, t := range types {
		fmt.Printf("  type %d: %d\n", t, cardTypes[proton.CardType(t)])
	}

	fmt.Printf("Encrypted cards opened with the user key alone: %d / %d\n", userOpens, encrypted)
	fmt.Printf("Signed cards verified with the user key alone: %d / %d\n", userVerifies, signed)

	printSurvey(fieldsByType, cardsOfType)
	printPhotos(photos)

	duplicates := 0
	for _, n := range uidCount {
		if n > 1 {
			duplicates += n
		}
	}
	fmt.Println()
	fmt.Printf("Contacts with a UID: %d, without: %d, distinct UIDs: %d, contacts sharing a UID: %d\n",
		len(entries)-withoutUID-failed, withoutUID, len(uidCount), duplicates)
}

// surveyFields records which field names a card holds. A grouped field
// such as "item1.EMAIL" is counted as "EMAIL (grouped)". Values are never
// kept. The first UID met is returned through uid, for the uniqueness
// count only; it is not printed.
func surveyFields(t proton.CardType, data string, byType map[proton.CardType]map[string]int, cards map[proton.CardType]int, uid *string, photos *[]string) {
	card, err := vcard.NewDecoder(strings.NewReader(data)).Decode()
	if err != nil {
		return
	}
	cards[t]++
	if byType[t] == nil {
		byType[t] = map[string]int{}
	}

	seen := map[string]bool{}
	for name, fields := range card {
		for _, f := range fields {
			label := name
			if f.Group != "" {
				label += " (grouped)"
			}
			if !seen[label] {
				seen[label] = true
				byType[t][label]++
			}
		}
	}

	if *uid == "" {
		*uid = card.Value(vcard.FieldUID)
	}

	for _, f := range card[vcard.FieldPhoto] {
		*photos = append(*photos, describePhoto(t, f))
	}
}

// describePhoto words the form of a photo: the card that holds it, its
// parameters, whether the value is an image in the card or an address,
// its size, and for an image its format and dimensions, read from its
// header. Neither the image nor an address is printed.
func describePhoto(t proton.CardType, f *vcard.Field) string {
	var params []string
	for _, name := range []string{"ENCODING", "TYPE", "VALUE", "MEDIATYPE"} {
		if v := f.Params.Get(name); v != "" {
			params = append(params, name+"="+v)
		}
	}
	if len(params) == 0 {
		params = append(params, "no parameters")
	}

	value := f.Value
	var form, payload string
	switch {
	case strings.HasPrefix(value, "data:"):
		head, rest, _ := strings.Cut(value, ",")
		form = "data URI (" + strings.TrimPrefix(head, "data:") + ")"
		payload = rest
	case strings.HasPrefix(value, "http://"), strings.HasPrefix(value, "https://"):
		scheme, _, _ := strings.Cut(value, ":")
		return fmt.Sprintf("card type %d, %s, address (%s), %d characters",
			t, strings.Join(params, " "), scheme, len(value))
	default:
		form = "raw base64"
		payload = value
	}

	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, payload)
	raw, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(clean)
	}
	if err != nil {
		return fmt.Sprintf("card type %d, %s, %s, %d characters, not base64",
			t, strings.Join(params, " "), form, len(value))
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return fmt.Sprintf("card type %d, %s, %s, %d bytes, image not recognised",
			t, strings.Join(params, " "), form, len(raw))
	}
	return fmt.Sprintf("card type %d, %s, %s, %d bytes, %s %dx%d",
		t, strings.Join(params, " "), form, len(raw), format, cfg.Width, cfg.Height)
}

func printPhotos(photos []string) {
	fmt.Println()
	fmt.Printf("=== Photos (%d; form only, no content) ===\n", len(photos))
	sort.Strings(photos)
	for _, p := range photos {
		fmt.Println("  " + p)
	}
}

func printSurvey(byType map[proton.CardType]map[string]int, cards map[proton.CardType]int) {
	types := make([]int, 0, len(byType))
	for t := range byType {
		types = append(types, int(t))
	}
	sort.Ints(types)

	fmt.Println()
	fmt.Println("=== Field names per card type (how many cards hold each; no values) ===")
	for _, ti := range types {
		t := proton.CardType(ti)
		fmt.Printf("Type %d (%d cards read):\n", ti, cards[t])
		names := make([]string, 0, len(byType[t]))
		for n := range byType[t] {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Printf("  %-28s %d\n", n, byType[t][n])
		}
	}
}
