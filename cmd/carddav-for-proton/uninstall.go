package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// Uninstalling takes away what installation put in place, each system in
// its own way (the installer's Uninstall), and, only when asked, what the
// program keeps for the user (removeData). The contacts at Proton are
// never touched.

// removeData signs each book out at Proton, then forgets the program's
// own secrets and folders: sessions, local password, settings, index and
// trash. It returns notes on what did not go as it should without
// stopping the rest.
func removeData() ([]string, error) {
	e, err := newEngine()
	if err != nil {
		return nil, err
	}
	var notes []string
	if cfg, err := e.Config(); err == nil {
		for _, b := range cfg.Books {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			res, err := e.Logout(ctx, b.Slug)
			cancel()
			switch {
			case err != nil:
				notes = append(notes, i18n.T("book %s: %v", b.Slug, err))
				_ = e.Secrets.DeleteSession(b.Slug)
			case res.ProtonErr != nil:
				notes = append(notes, i18n.T("book %s: Proton did not confirm the sign-out (%v); the session will expire on its own.", b.Slug, res.ProtonErr))
			}
		}
	}
	if err := e.Secrets.DeleteLocalPassword(); err != nil {
		return notes, err
	}
	folders, err := dataFolders()
	if err != nil {
		return notes, err
	}
	for _, dir := range folders {
		if err := os.RemoveAll(dir); err != nil {
			return notes, err
		}
	}
	return notes, nil
}

// cmdUninstall removes the program, and with --data the user's data,
// after a confirmation typed in the terminal.
func cmdUninstall(args []string) error {
	withData := false
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--data":
		withData = true
	default:
		usage()
	}
	in, err := newInstaller()
	if err != nil {
		return err
	}
	if withData {
		fmt.Println(i18n.T("This signs every book out at Proton and removes, on this computer, the program's settings, the index and the trash: the copies of deleted contacts kept in the trash are lost. The contacts themselves stay at Proton, untouched."))
		fmt.Print(i18n.T("Type yes to go on: "))
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.ToLower(strings.TrimSpace(answer)) != strings.ToLower(i18n.T("yes")) {
			fmt.Println(i18n.T("Nothing was changed."))
			return nil
		}
	}
	notes, err := in.Uninstall(withData)
	for _, n := range notes {
		fmt.Fprintln(os.Stderr, i18n.T("warning: %s", n))
	}
	if err != nil {
		return err
	}
	fmt.Println(i18n.T("The program is uninstalled."))
	if withData {
		fmt.Println(i18n.T("Your data is removed."))
	} else {
		fmt.Println(i18n.T("Your Proton sessions, the settings and the trash are kept: installing the program again finds them."))
	}
	return nil
}
