package core

import (
	"strings"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"
)

// Problem records a card that could not be fully read or trusted.
type Problem struct {
	CardIndex int
	Code      Code
	Err       error
}

// DecodeCards opens every card of a contact and merges their fields into
// a single vCard.
//
// A card that fails to decrypt or parse is skipped and reported. A card
// whose signature does not verify is kept and reported: a bad signature
// must not make a contact lose its data.
func DecodeCards(cards proton.Cards, keys *Keys) (vcard.Card, []Problem) {
	merged := make(vcard.Card)
	var problems []Problem

	for i, c := range cards {
		data := c.Data

		if c.Type&proton.CardTypeEncrypted != 0 {
			msg, err := crypto.NewPGPMessageFromArmored(c.Data)
			if err != nil {
				problems = append(problems, Problem{CardIndex: i, Code: CodeDecrypt, Err: err})
				continue
			}

			plain, err := keys.Decrypt.Decrypt(msg, nil, crypto.GetUnixTime())
			if err != nil {
				problems = append(problems, Problem{CardIndex: i, Code: CodeDecrypt, Err: err})
				continue
			}

			data = plain.GetString()
		}

		if c.Type&proton.CardTypeSigned != 0 {
			sig, err := crypto.NewPGPSignatureFromArmored(c.Signature)
			if err == nil {
				err = keys.Decrypt.VerifyDetached(crypto.NewPlainMessageFromString(data), sig, crypto.GetUnixTime())
			}
			if err != nil {
				problems = append(problems, Problem{CardIndex: i, Code: CodeSignature, Err: err})
			}
		}

		decoded, err := vcard.NewDecoder(strings.NewReader(data)).Decode()
		if err != nil {
			problems = append(problems, Problem{CardIndex: i, Code: CodeParse, Err: err})
			continue
		}

		for name, fields := range decoded {
			// Each card carries its own VERSION; the merged card gets one.
			if name == vcard.FieldVersion {
				continue
			}
			for _, field := range fields {
				merged.Add(name, field)
			}
		}
	}

	merged.SetValue(vcard.FieldVersion, "4.0")

	return merged, problems
}
