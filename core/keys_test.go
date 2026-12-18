package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/go-proton-api/server"

	"github.com/lafontaj/carddav-for-proton/core"
)

// These tests use Proton's own fake server: it is faithful for sign-in
// and keys, which is all they exercise.

func loginToFakeServer(t *testing.T, password string) (*proton.Client, func()) {
	t.Helper()

	s := server.New()
	if _, _, err := s.CreateUser("user", []byte(password)); err != nil {
		s.Close()
		t.Fatal(err)
	}

	m := proton.New(
		proton.WithHostURL(s.GetHostURL()),
		proton.WithTransport(proton.InsecureTransport()),
	)

	c, _, err := m.NewClientWithLogin(context.Background(), "user", []byte(password))
	if err != nil {
		m.Close()
		s.Close()
		t.Fatal(err)
	}

	return c, func() {
		c.Close()
		m.Close()
		s.Close()
	}
}

func TestUnlockWithTheRightPassword(t *testing.T) {
	c, done := loginToFakeServer(t, "pass")
	defer done()

	keys, err := core.Unlock(context.Background(), c, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	if keys.User.CountDecryptionEntities() == 0 {
		t.Error("no user key unlocked")
	}
	if keys.Decrypt.CountDecryptionEntities() <= keys.User.CountDecryptionEntities() {
		t.Error("address keys missing from the decryption key ring")
	}
}

func TestUnlockWithAnAlreadyDerivedKeyPassword(t *testing.T) {
	c, done := loginToFakeServer(t, "pass")
	defer done()
	ctx := context.Background()

	// Derive the key password the way a browser sign-in would hand it over.
	user, err := c.GetUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	salts, err := c.GetSalts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	keyPass, err := salts.SaltForKey([]byte("pass"), user.Keys.Primary().ID)
	if err != nil {
		t.Fatal(err)
	}

	keys, err := core.UnlockWithKeyPassword(ctx, c, keyPass)
	if err != nil {
		t.Fatal(err)
	}
	if keys.User.CountDecryptionEntities() == 0 {
		t.Error("no user key unlocked")
	}

	// The account password itself is not a key password.
	_, err = core.UnlockWithKeyPassword(ctx, c, []byte("pass"))
	var coreErr *core.Error
	if !errors.As(err, &coreErr) || coreErr.Code != core.CodeUnlock {
		t.Fatalf("err = %v, want a core.Error with CodeUnlock", err)
	}
}

func TestUnlockWithAWrongPassword(t *testing.T) {
	c, done := loginToFakeServer(t, "pass")
	defer done()

	_, err := core.Unlock(context.Background(), c, []byte("wrong"))

	var coreErr *core.Error
	if !errors.As(err, &coreErr) || coreErr.Code != core.CodeUnlock {
		t.Fatalf("err = %v, want a core.Error with CodeUnlock", err)
	}
}
