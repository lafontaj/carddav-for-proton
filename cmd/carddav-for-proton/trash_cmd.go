package main

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
)

// parseSelection reads 1-based item numbers, checks them against n items
// and returns them sorted, without repeats.
func parseSelection(args []string, n int) ([]int, error) {
	if len(args) == 0 {
		return nil, errors.New(i18n.T("no number given"))
	}
	seen := map[int]bool{}
	var out []int
	for _, a := range args {
		k, err := strconv.Atoi(a)
		if err != nil || k < 1 || k > n {
			return nil, errors.New(i18n.T("%q is not a number between 1 and %d", a, n))
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Ints(out)
	return out, nil
}

// cmdTrash handles: trash list <book> | trash remove <book> <n>... |
// trash empty <book> [days] | trash keep <days>.
func cmdTrash(e *engine.Engine, args []string) error {
	if len(args) == 0 {
		usage()
	}

	switch args[0] {
	case "list":
		if len(args) != 2 {
			usage()
		}
		items, err := e.TrashList(args[1])
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Println(i18n.T("The trash of %q is empty.", args[1]))
			return nil
		}
		for i, it := range items {
			fmt.Printf("%4d  %s  %s\n", i+1, it.DeletedAt.Format("2006-01-02 15:04"), it.Name)
		}
		fmt.Println(i18n.T("Folder: %s", e.Trash.BookDir(args[1])))
		fmt.Println(i18n.T("To restore a contact, import its file into the book in Thunderbird."))
		cfg, err := e.Config()
		if err != nil {
			return err
		}
		if days := cfg.TrashKeepDays(); days > 0 {
			fmt.Println(i18n.N("Copies are removed after %d day.", "Copies are removed after %d days.", days, days))
		} else {
			fmt.Println(i18n.T("Copies are kept until you remove them."))
		}

	case "remove":
		if len(args) < 3 {
			usage()
		}
		items, err := e.TrashList(args[1])
		if err != nil {
			return err
		}
		picked, err := parseSelection(args[2:], len(items))
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(picked))
		for _, k := range picked {
			ids = append(ids, items[k-1].ID)
		}
		removed, err := e.TrashRemove(args[1], ids)
		for _, it := range removed {
			fmt.Println(i18n.T("Removed: %s", it.Name))
		}
		if err != nil {
			return err
		}

	case "empty":
		if len(args) != 2 && len(args) != 3 {
			usage()
		}
		days := 0
		if len(args) == 3 {
			var err error
			if days, err = strconv.Atoi(args[2]); err != nil || days < 1 {
				return errors.New(i18n.T("%q is not a number of days", args[2]))
			}
		}
		n, err := e.TrashEmpty(args[1], days)
		if err != nil {
			return err
		}
		if days == 0 {
			fmt.Println(i18n.N("%d copy removed; the trash is empty.", "%d copies removed; the trash is empty.", n, n))
		} else {
			fmt.Println(i18n.N("%d copy older than %d days removed.", "%d copies older than %d days removed.", n, n, days))
		}

	case "keep":
		if len(args) != 2 {
			usage()
		}
		days, err := strconv.Atoi(args[1])
		if err != nil || days < 0 {
			return errors.New(i18n.T("%q is not a number of days", args[1]))
		}
		if err := e.SetTrashKeepDays(days); err != nil {
			return err
		}
		if days == 0 {
			fmt.Println(i18n.T("Copies are now kept until you remove them."))
		} else {
			fmt.Println(i18n.N("Copies are now removed after %d day.", "Copies are now removed after %d days.", days, days))
		}
		fmt.Println(i18n.T("Restart the service for the change to take effect."))

	default:
		usage()
	}
	return nil
}
