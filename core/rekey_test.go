package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
)

// A card written with a key the account did not have when its keys were
// unlocked, as after post-quantum protection is turned on at Proton.
func TestUnreadableCardReloadsTheKeysOnce(t *testing.T) {
	before := mustKeyRing(t, "before")
	after := mustKeyRing(t, "after")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned, identity(), after, nil),
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), after, after),
	})

	acc := core.NewAccount(fake, &core.Keys{User: before, Decrypt: before})
	calls := 0
	acc.SetRekey(func(context.Context) (*core.Keys, error) {
		calls++
		return &core.Keys{User: after, Decrypt: after}, nil
	})

	got, err := acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Problems) != 0 {
		t.Fatalf("problems after reloading the keys: %+v", got.Problems)
	}
	if calls != 1 {
		t.Fatalf("keys reloaded %d times, want 1", calls)
	}

	// The new keys are kept: the next read needs no reload.
	if _, err := acc.Get(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("keys reloaded %d times after a readable card, want 1", calls)
	}
}

func TestKeysAreNotReloadedAgainAtOnce(t *testing.T) {
	keys := mustKeyRing(t, "keys")
	stranger := mustKeyRing(t, "stranger")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), stranger, stranger),
	})

	acc := core.NewAccount(fake, &core.Keys{User: keys, Decrypt: keys})
	calls := 0
	acc.SetRekey(func(context.Context) (*core.Keys, error) {
		calls++
		return nil, errors.New("Proton unreachable")
	})

	for i := 0; i < 3; i++ {
		got, err := acc.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Problems) == 0 {
			t.Fatal("a card no key opens was read")
		}
	}
	if calls != 1 {
		t.Errorf("keys reloaded %d times in a row, want 1 within core.RekeyEvery", calls)
	}
}

// A write that finds a card it cannot read reloads the keys too, and is
// then not refused as unsafe.
func TestUpdateReloadsTheKeysBeforeRefusing(t *testing.T) {
	before := mustKeyRing(t, "before")
	after := mustKeyRing(t, "after")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned, identity(), after, nil),
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), after, after),
	})

	acc := core.NewAccount(fake, &core.Keys{User: before, Decrypt: before})
	acc.SetRekey(func(context.Context) (*core.Keys, error) {
		return &core.Keys{User: after, Decrypt: after}, nil
	})

	card := identity()
	card.SetValue("NOTE", "changed")
	if _, err := acc.Update(context.Background(), id, "", card); err != nil {
		t.Fatalf("update refused after reloading the keys: %v", err)
	}
	got, err := acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Card.Value("NOTE") != "changed" {
		t.Errorf("note = %q", got.Card.Value("NOTE"))
	}
}
