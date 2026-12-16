package main

import (
	"errors"

	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

// confirmRemoval asks before deleting. Without a terminal there is no silent
// yes: scripts have -yes for that.
func confirmRemoval() (bool, error) {
	if !interactive(opts{}) {
		return false, errors.New("no terminal to confirm with: pass -yes if you are sure")
	}
	return tui.Confirm("Remove the above?")
}
