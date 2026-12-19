package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/lafontaj/carddav-for-proton/cardfields"
	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
)

func phoneSetup(t *testing.T) (*Engine, *core.Account) {
	t.Helper()
	kr, err := coretest.NewKeyRing("user")
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{Trash: &FileTrash{Dir: t.TempDir()}}
	return e, core.NewAccount(coretest.NewFakeContacts(), &core.Keys{User: kr, Decrypt: kr})
}

func TestPhoneCreateUpdateDeleteRestore(t *testing.T) {
	ctx := context.Background()
	e, a := phoneSetup(t)

	c := cardfields.Contact{
		Name:   cardfields.Name{Given: "Anne", Family: "Exemple"},
		Phones: []cardfields.Typed{{Value: "555 0101", Kind: "mobile"}},
		Emails: []cardfields.Typed{{Value: "anne@example.com", Kind: "home"}},
	}
	created, err := e.CreateFromPhone(ctx, a, c)
	if err != nil {
		t.Fatal(err)
	}

	got, err := a.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	c = cardfields.From(got.Card)
	c.Phones = append(c.Phones, cardfields.Typed{Value: "555 0102", Kind: "work"})
	updated, err := e.UpdateFromPhone(ctx, a, "b", created.ID, created.ETag, c)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ETag == created.ETag {
		t.Error("the version did not change")
	}
	got, _ = a.Get(ctx, created.ID)
	if n := len(cardfields.From(got.Card).Phones); n != 2 {
		t.Fatalf("%d phones at Proton, want 2", n)
	}

	if err := e.DeleteFromPhone(ctx, a, "b", created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Get(ctx, created.ID); !core.IsNotFound(err) {
		t.Fatalf("the contact is still at Proton: %v", err)
	}
	items, _ := e.Trash.List("b")
	if len(items) != 1 || items[0].Name != "Anne Exemple" {
		t.Fatalf("trash: %+v", items)
	}
	// Deleting what is already gone is not an error.
	if err := e.DeleteFromPhone(ctx, a, "b", created.ID); err != nil {
		t.Fatalf("second delete: %v", err)
	}

	restored, err := e.RestoreFromTrash(ctx, a, "b", items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err = a.Get(ctx, restored.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(cardfields.From(got.Card).Phones); n != 2 {
		t.Errorf("restored contact has %d phones, want 2", n)
	}
	if items, _ := e.Trash.List("b"); len(items) != 0 {
		t.Errorf("the copy is still in the trash: %+v", items)
	}
}

func TestPhoneConflictKeepsProtonAndTrashesThePhone(t *testing.T) {
	ctx := context.Background()
	e, a := phoneSetup(t)

	created, err := e.CreateFromPhone(ctx, a, cardfields.Contact{Name: cardfields.Name{Given: "Bob"}})
	if err != nil {
		t.Fatal(err)
	}
	// Changed at Proton...
	got, _ := a.Get(ctx, created.ID)
	atProton := cardfields.From(got.Card)
	atProton.Note = "changed at Proton"
	if _, err := e.UpdateFromPhone(ctx, a, "b", created.ID, created.ETag, atProton); err != nil {
		t.Fatal(err)
	}
	// ...and on the phone, from the older version.
	onPhone := cardfields.From(got.Card)
	onPhone.Note = "changed on the phone"
	_, err = e.UpdateFromPhone(ctx, a, "b", created.ID, created.ETag, onPhone)
	var ce *core.Error
	if !errors.As(err, &ce) || ce.Code != core.CodeConflict {
		t.Fatalf("err = %v, want a conflict", err)
	}

	got, _ = a.Get(ctx, created.ID)
	if note := cardfields.From(got.Card).Note; note != "changed at Proton" {
		t.Errorf("Proton holds %q", note)
	}
	if items, _ := e.Trash.List("b"); len(items) != 1 {
		t.Errorf("trash holds %d copies, want the phone's version", len(items))
	}
}
