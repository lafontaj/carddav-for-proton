// Command probe-appversion checks which app identifiers Proton accepts.
//
// Proton validates the x-pm-appversion header against a list of known
// clients and a window of versions. This probe sends only the first step
// of a sign-in, auth/info: it carries a user name, no password, and opens
// no session. For each identifier it prints whether Proton accepted it.
//
// Usage:
//
//	probe-appversion [identifier ...]
//
// Without arguments it tries the project's own identifier. The user name
// is asked for on the terminal.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ProtonMail/go-proton-api"
)

// ownIdentifier is the identifier the project would send in production.
// It follows the form Proton accepts from third-party clients:
// external-<section>-<name>@<version>, the name written with underscores.
const ownIdentifier = "external-mail-carddav_for_proton@0.1.0-alpha"

func main() {
	identifiers := os.Args[1:]
	if len(identifiers) == 0 {
		identifiers = []string{ownIdentifier}
	}

	fmt.Print("Proton user name (no password is asked or sent): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "no user name read:", err)
		os.Exit(2)
	}
	username := strings.TrimSpace(line)
	if username == "" {
		fmt.Fprintln(os.Stderr, "empty user name")
		os.Exit(2)
	}

	accepted := false
	for _, id := range identifiers {
		ok, verdict := probe(username, id)
		fmt.Printf("%-40s %s\n", id, verdict)
		accepted = accepted || ok
	}

	if !accepted {
		os.Exit(1)
	}
}

// probe sends auth/info with one identifier and describes the answer.
func probe(username, identifier string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	m := proton.New(proton.WithAppVersion(identifier))
	defer m.Close()

	info, err := m.AuthInfo(ctx, proton.AuthInfoReq{Username: username})
	if err == nil {
		if info.Modulus == "" {
			return false, "answered, but without the data a sign-in needs"
		}
		return true, "ACCEPTED"
	}

	var apiErr *proton.APIError
	if errors.As(err, &apiErr) {
		return false, fmt.Sprintf("REFUSED  status %d, code %d: %s", apiErr.Status, apiErr.Code, apiErr.Message)
	}

	return false, "NO ANSWER  " + err.Error()
}
