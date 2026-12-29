package core

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"
)

// An account with post-quantum protection has two active user keys: the
// new one, a version 6 key with ML-DSA and ML-KEM, primary, and the old
// one. These tests build such an account.

const testKeyPass = "key password"

func lockedKey(t *testing.T, key *crypto.Key) []byte {
	t.Helper()
	locked, err := key.Lock([]byte(testKeyPass))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := locked.Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func pqcKey(t *testing.T) *crypto.Key {
	t.Helper()
	// Created an hour ago, as a real key is older than what it signs:
	// gopenpgp's clock may run a moment behind the one that dates the key.
	cfg := &packet.Config{
		V6Keys:    true,
		Algorithm: packet.PubKeyAlgoMldsa65Ed25519,
		Time:      func() time.Time { return time.Now().Add(-time.Hour) },
	}
	e, err := openpgp.NewEntity("pqc", "", "pqc@example.com", cfg)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.SerializePrivate(&buf, cfg); err != nil {
		t.Fatal(err)
	}
	key, err := crypto.NewKey(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func twoKeyUser(t *testing.T) (proton.User, *crypto.Key, *crypto.Key) {
	t.Helper()
	old, err := crypto.GenerateKey("old", "old@example.com", "x25519", 0)
	if err != nil {
		t.Fatal(err)
	}
	pqc := pqcKey(t)
	user := proton.User{Keys: proton.Keys{
		{ID: "old", PrivateKey: lockedKey(t, old), Active: true},
		{ID: "pqc", PrivateKey: lockedKey(t, pqc), Active: true, Primary: true},
	}}
	return user, old, pqc
}

func TestPrimaryUserKeyIsThePrimaryAlone(t *testing.T) {
	user, _, pqc := twoKeyUser(t)

	kr, err := primaryUserKey(user, []byte(testKeyPass))
	if err != nil {
		t.Fatal(err)
	}
	keys := kr.GetKeys()
	if len(keys) != 1 {
		t.Fatalf("%d keys, want the primary alone", len(keys))
	}
	if keys[0].GetFingerprint() != pqc.GetFingerprint() {
		t.Error("the key is not the primary one")
	}
}

func TestPrimaryUserKeyRequiresAPrimary(t *testing.T) {
	user, _, _ := twoKeyUser(t)
	user.Keys[1].Primary = false
	if _, err := primaryUserKey(user, []byte(testKeyPass)); err == nil {
		t.Fatal("no error without a primary key")
	}
}

// packetsOf lists the packets of an armored message or signature.
func packetsOf(t *testing.T, armored string) []packet.Packet {
	t.Helper()
	block, err := armor.Decode(bytes.NewReader([]byte(armored)))
	if err != nil {
		t.Fatal(err)
	}
	var out []packet.Packet
	r := packet.NewReader(block.Body)
	for {
		p, err := r.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
		if _, ok := p.(*packet.SymmetricallyEncrypted); ok {
			return out
		}
	}
}

// Proton refuses a card encrypted to both user keys (code 2060); its web
// client encrypts to the primary key alone and signs with it.
func TestCardsAreWrittenWithThePrimaryKeyAlone(t *testing.T) {
	user, old, pqc := twoKeyUser(t)
	primary, err := primaryUserKey(user, []byte(testKeyPass))
	if err != nil {
		t.Fatal(err)
	}
	all, err := crypto.NewKeyRing(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []*crypto.Key{old, pqc} {
		if err := all.AddKey(k); err != nil {
			t.Fatal(err)
		}
	}
	keys := &Keys{User: primary, Decrypt: all}

	card := make(vcard.Card)
	card.SetValue(vcard.FieldUID, "uid-1")
	card.SetValue(vcard.FieldFormattedName, "Ada Example")
	card.SetValue(vcard.FieldNote, "a note")
	signed, encrypted, clear := SplitCard(card)
	cards, err := EncodeCards(signed, encrypted, clear, keys)
	if err != nil {
		t.Fatal(err)
	}

	sawEncrypted := false
	for _, c := range cards {
		if c.Type&proton.CardTypeEncrypted != 0 {
			sawEncrypted = true
			var recipients []packet.PublicKeyAlgorithm
			for _, p := range packetsOf(t, c.Data) {
				if ek, ok := p.(*packet.EncryptedKey); ok {
					recipients = append(recipients, ek.Algo)
				}
			}
			if len(recipients) != 1 || recipients[0] != packet.PubKeyAlgoMlkem768X25519 {
				t.Errorf("encrypted to %v, want the primary key's ML-KEM subkey alone", recipients)
			}
		}
		if c.Signature != "" {
			for _, p := range packetsOf(t, c.Signature) {
				if s, ok := p.(*packet.Signature); ok && s.PubKeyAlgo != packet.PubKeyAlgoMldsa65Ed25519 {
					t.Errorf("signed with algorithm %d, want the primary key", s.PubKeyAlgo)
				}
			}
		}
	}
	if !sawEncrypted {
		t.Fatal("no encrypted card: the test card needs a private field")
	}

	got, problems := DecodeCards(cards, keys)
	if len(problems) != 0 {
		t.Fatalf("problems when reading back: %+v", problems)
	}
	if got.Value(vcard.FieldNote) != "a note" {
		t.Errorf("note = %q after reading back", got.Value(vcard.FieldNote))
	}
}
