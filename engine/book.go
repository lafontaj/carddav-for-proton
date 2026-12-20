package engine

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/ProtonMail/go-proton-api"
	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/cardfields"
	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/i18n"
)

// SessionError means the stored session of a book cannot be used: there
// is none, or Proton refused to resume it. Signing in again cures it,
// unless the cause, given by Unwrap, is the network.
type SessionError struct {
	msg string
	Err error
}

func (e *SessionError) Error() string { return e.msg }
func (e *SessionError) Unwrap() error { return e.Err }

// OpenBook opens the stored session of one book for a short use, such as
// one synchronisation on a phone. close releases the connections; the
// session stays open at Proton.
//
// The stored tokens are used as they are: Proton renews them only when it
// asks for it, and the renewed tokens are stored at once. Renewing them at
// every opening, as the service does once at its start, would let two
// openings at the same moment present the same refresh token; Proton
// refuses the second and closes the session. onDeauth, when set, is called
// if Proton refuses to renew the session.
func (e *Engine) OpenBook(ctx context.Context, slug string, onDeauth func()) (account *core.Account, email string, close func(), err error) {
	if e.OpenAccount != nil {
		a, mail, err := e.OpenAccount(ctx, slug)
		if err != nil {
			return nil, "", nil, err
		}
		return a, mail, func() {}, nil
	}

	sess, err := e.Secrets.Session(slug)
	if err != nil {
		return nil, "", nil, &SessionError{msg: i18n.T("no session in the keyring (%v); run: carddav-for-proton login %s", err, slug), Err: err}
	}

	m := e.newManager()
	c := m.NewClient(sess.UID, sess.AccessToken, sess.RefreshToken)
	release := func() {
		c.Close()
		m.Close()
	}
	c.AddAuthHandler(func(a proton.Auth) {
		if err := e.Secrets.UpdateTokens(slug, a.UID, a.AccessToken, a.RefreshToken); err != nil {
			e.logf("%s", i18n.T("book %s: could not store the renewed session: %v", slug, err))
		}
	})
	if onDeauth != nil {
		c.AddDeauthHandler(onDeauth)
	}

	keys, err := core.UnlockWithKeyPassword(ctx, c, sess.KeyPassword)
	if err != nil {
		release()
		return nil, "", nil, err
	}
	uctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	if user, err := c.GetUser(uctx); err == nil {
		email = user.Email
	}
	cancel()
	return core.NewAccount(c, keys), email, release, nil
}

// The writing of a phone. A phone sends the fields it stores (see
// cardfields), never a whole card: what it cannot show is kept from the
// card Proton holds.

// UpdateFromPhone writes a phone's version of a contact. etag is the
// version the phone last read. If the contact changed at Proton since,
// Proton's version wins: the phone's version is put in the trash, where
// it can be restored, and a core.Error with CodeConflict is returned.
func (e *Engine) UpdateFromPhone(ctx context.Context, a *core.Account, slug, id, etag string, c cardfields.Contact) (core.Entry, error) {
	cur, err := a.Get(ctx, id)
	if err != nil {
		return core.Entry{}, err
	}
	card := cardfields.Apply(cur.Card, c)
	if cur.ETag != etag {
		return core.Entry{}, e.keepPhoneVersion(slug, card)
	}
	entry, err := a.Update(ctx, id, etag, card)
	var ce *core.Error
	if errors.As(err, &ce) && ce.Code == core.CodeConflict {
		return core.Entry{}, e.keepPhoneVersion(slug, card)
	}
	return entry, err
}

// keepPhoneVersion puts the version a phone could not write in the trash.
func (e *Engine) keepPhoneVersion(slug string, card vcard.Card) error {
	if _, err := e.Trash.Save(slug, card, time.Now()); err != nil {
		return err
	}
	return &core.Error{Code: core.CodeConflict, Err: errors.New("contact changed at Proton and on the phone; the phone's version is in the trash")}
}

// CreateFromPhone stores a contact made on a phone.
func (e *Engine) CreateFromPhone(ctx context.Context, a *core.Account, c cardfields.Contact) (core.Entry, error) {
	return a.Create(ctx, cardfields.Apply(vcard.Card{}, c))
}

// DeleteFromPhone deletes a contact at Proton, after keeping a copy of it,
// as Proton holds it, in the trash. A contact already gone is not an
// error.
func (e *Engine) DeleteFromPhone(ctx context.Context, a *core.Account, slug, id string) error {
	cur, err := a.Get(ctx, id)
	if core.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	name := cur.Card.Value(vcard.FieldFormattedName)
	for _, p := range cur.Problems {
		if p.Code == core.CodeDecrypt || p.Code == core.CodeParse {
			return errors.New(i18n.T("book %s: contact %s not deleted: a card cannot be read", slug, name))
		}
	}
	path, err := e.Trash.Save(slug, cur.Card, time.Now())
	if err != nil {
		return errors.New(i18n.T("book %s: contact %s not deleted: no copy kept: %v", slug, name, err))
	}
	if err := a.Delete(ctx, id); err != nil && !core.IsNotFound(err) {
		_ = e.Trash.Discard(path)
		return err
	}
	return nil
}

// RestoreFromTrash creates again at Proton the contact a copy in the trash
// holds, then removes the copy.
func (e *Engine) RestoreFromTrash(ctx context.Context, a *core.Account, slug, id string) (core.Entry, error) {
	items, err := e.Trash.List(slug)
	if err != nil {
		return core.Entry{}, err
	}
	for _, it := range items {
		if it.ID != id {
			continue
		}
		f, err := os.Open(it.Path)
		if err != nil {
			return core.Entry{}, err
		}
		card, err := vcard.NewDecoder(f).Decode()
		f.Close()
		if err != nil {
			return core.Entry{}, err
		}
		entry, err := a.Create(ctx, card)
		if err != nil {
			return core.Entry{}, err
		}
		_ = e.Trash.Discard(it.Path)
		return entry, nil
	}
	return core.Entry{}, errors.New(i18n.T("%q does not name a copy in the trash", id))
}
