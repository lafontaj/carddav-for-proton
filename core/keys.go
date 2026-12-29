package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/ProtonMail/gluon/async"
	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
)

// Keys holds the unlocked keys of one Proton account.
type Keys struct {
	// User holds the primary user key alone. Proton's web client signs
	// contacts with it and encrypts them to it alone, so the core writes
	// with this key only. An account with post-quantum protection has two
	// active user keys, the new one primary; Proton refuses a card
	// encrypted to both.
	User *crypto.KeyRing

	// Decrypt holds every unlocked key, user and address keys alike, so
	// that cards written by other clients still open and verify.
	Decrypt *crypto.KeyRing
}

// UnlockAPI is the part of the Proton API needed to unlock the keys.
// *proton.Client satisfies it.
type UnlockAPI interface {
	GetUser(ctx context.Context) (proton.User, error)
	GetAddresses(ctx context.Context) ([]proton.Address, error)
	GetSalts(ctx context.Context) (proton.Salts, error)
}

// Unlock derives the key password from the account password and unlocks
// the user and address keys.
func Unlock(ctx context.Context, api UnlockAPI, password []byte) (*Keys, error) {
	user, err := api.GetUser(ctx)
	if err != nil {
		return nil, &Error{Code: CodeAPI, Err: err}
	}

	addresses, err := api.GetAddresses(ctx)
	if err != nil {
		return nil, &Error{Code: CodeAPI, Err: err}
	}

	salts, err := api.GetSalts(ctx)
	if err != nil {
		return nil, &Error{Code: CodeAPI, Err: err}
	}

	keyPass, err := salts.SaltForKey(password, user.Keys.Primary().ID)
	if err != nil {
		return nil, &Error{Code: CodeUnlock, Err: err}
	}
	// SaltForKey returns (nil, nil) when the derivation itself fails.
	if len(keyPass) == 0 {
		return nil, &Error{Code: CodeUnlock, Err: errors.New("empty key password")}
	}

	return unlock(user, addresses, keyPass)
}

// UnlockWithKeyPassword unlocks the keys with a key password that is
// already derived, as a browser sign-in hands it over.
func UnlockWithKeyPassword(ctx context.Context, api UnlockAPI, keyPass []byte) (*Keys, error) {
	if len(keyPass) == 0 {
		return nil, &Error{Code: CodeUnlock, Err: errors.New("empty key password")}
	}

	user, err := api.GetUser(ctx)
	if err != nil {
		return nil, &Error{Code: CodeAPI, Err: err}
	}

	addresses, err := api.GetAddresses(ctx)
	if err != nil {
		return nil, &Error{Code: CodeAPI, Err: err}
	}

	return unlock(user, addresses, keyPass)
}

func unlock(user proton.User, addresses []proton.Address, keyPass []byte) (*Keys, error) {
	userKR, addrKRs, err := proton.Unlock(user, addresses, keyPass, async.NoopPanicHandler{})
	if err != nil {
		return nil, &Error{Code: CodeUnlock, Err: err}
	}

	primary, err := primaryUserKey(user, keyPass)
	if err != nil {
		return nil, err
	}

	all, err := crypto.NewKeyRing(nil)
	if err != nil {
		return nil, &Error{Code: CodeUnlock, Err: err}
	}

	rings := []*crypto.KeyRing{userKR}
	for _, kr := range addrKRs {
		rings = append(rings, kr)
	}

	for _, kr := range rings {
		for _, key := range kr.GetKeys() {
			if err := all.AddKey(key); err != nil {
				return nil, &Error{Code: CodeUnlock, Err: err}
			}
		}
	}

	return &Keys{User: primary, Decrypt: all}, nil
}

// primaryUserKey unlocks the primary user key alone.
func primaryUserKey(user proton.User, keyPass []byte) (*crypto.KeyRing, error) {
	for _, k := range user.Keys {
		if !bool(k.Primary) {
			continue
		}
		key, err := k.Unlock(keyPass, nil)
		if err != nil {
			return nil, &Error{Code: CodeUnlock, Err: fmt.Errorf("primary user key: %w", err)}
		}
		kr, err := crypto.NewKeyRing(key)
		if err != nil {
			return nil, &Error{Code: CodeUnlock, Err: err}
		}
		return kr, nil
	}
	return nil, &Error{Code: CodeUnlock, Err: errors.New("the account has no primary user key")}
}
