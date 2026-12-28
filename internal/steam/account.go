package steam

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// Account is the Steam account whose shortcuts we edit.
type Account struct {
	// SteamID64 is the full identifier from loginusers.vdf.
	SteamID64 uint64
	// ID names the directory under userdata. It is the low 32 bits of
	// SteamID64, not a separate identifier. Verified on the live machine:
	// 76561198075753976 & 0xFFFFFFFF = 115488248.
	ID uint32
	// Name is the login (AccountName), used to cross-check registry.vdf and to
	// show the user.
	Name string
}

// UserDataDir is the account's directory inside the installation.
func (i *Install) UserDataDir(a Account) string {
	return filepath.Join(i.Root, "userdata", strconv.FormatUint(uint64(a.ID), 10))
}

// ShortcutsPath is the account's shortcuts.vdf. The file may not exist yet if
// there are no non-Steam games.
func (i *Install) ShortcutsPath(a Account) string {
	return filepath.Join(i.UserDataDir(a), "config", "shortcuts.vdf")
}

// GridDir is where Steam looks for the account's custom artwork. It may not
// exist yet.
func (i *Install) GridDir(a Account) string {
	return filepath.Join(i.UserDataDir(a), "config", "grid")
}

// UserDataPaths lists everything under userdata that belongs to one shortcut:
// the artwork Steam and its plugins store, the library metadata cache, and the
// per-game directory if Steam made one.
//
// None of it is deleted by default. Covers may have been chosen by hand, and
// Steam finds them again on its own if the game comes back under the same
// appid. Game saves are not here at all — a Windows game keeps those inside the
// prefix, under drive_c/users/steamuser.
func (i *Install) UserDataPaths(a Account, appID uint32) []string {
	base := i.UserDataDir(a)
	id := strconv.FormatUint(uint64(appID), 10)

	var out []string
	for _, dir := range []string{
		i.GridDir(a),
		filepath.Join(base, "config", "librarycache"),
	} {
		matches, err := filepath.Glob(filepath.Join(dir, id+"*"))
		if err != nil {
			continue
		}
		for _, m := range matches {
			if belongsToAppID(filepath.Base(m), id) {
				out = append(out, m)
			}
		}
	}

	// Steam keeps per-game user files in a directory named after the appid.
	// Non-Steam shortcuts rarely get one, but nothing says they cannot.
	if own := filepath.Join(base, id); dirExists(own) {
		out = append(out, own)
	}
	return out
}

// belongsToAppID guards against a glob on "3776912264*" also matching the files
// of appid 37769122640. The id has to be followed by something that is not a
// digit, or by nothing at all.
func belongsToAppID(name, id string) bool {
	if !strings.HasPrefix(name, id) {
		return false
	}
	rest := name[len(id):]
	if rest == "" {
		return true
	}
	return rest[0] < '0' || rest[0] > '9'
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// ActiveAccount works out which account the user is signed in as: the entry
// marked AutoLogin, and the most recent one by Timestamp when that is
// ambiguous.
//
// Asking the user which of the userdata directories is theirs is usually
// unnecessary — this is the same answer without the question.
func (i *Install) ActiveAccount() (Account, error) {
	accounts, err := i.Accounts()
	if err != nil {
		return Account{}, err
	}
	if len(accounts) == 0 {
		return Account{}, fmt.Errorf("steam: %s lists no accounts", i.loginUsersPath())
	}
	return accounts[0], nil
}

func (i *Install) loginUsersPath() string {
	return filepath.Join(i.Root, "config", "loginusers.vdf")
}

// Accounts returns every account from loginusers.vdf, sorted so the most likely
// active one comes first: AutoLogin wins, and Timestamp breaks the tie.
func (i *Install) Accounts() ([]Account, error) {
	path := i.loginUsersPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("steam: cannot read %s: %w", path, err)
	}
	parsed, err := vdf.ParseText(data)
	if err != nil {
		return nil, fmt.Errorf("steam: parsing %s: %w", path, err)
	}
	users, ok := parsed.Path("users")
	if !ok {
		return nil, fmt.Errorf("steam: %s has no users key", path)
	}

	type scored struct {
		Account
		key int64
	}

	var out []scored
	for key, user := range users.Maps() {
		id64, err := strconv.ParseUint(key, 10, 64)
		if err != nil {
			continue
		}
		a := scored{Account: Account{
			SteamID64: id64,
			ID:        uint32(id64 & 0xFFFFFFFF),
		}}
		a.Name, _ = user.Get[string]("AccountName")
		if ts, ok := user.Get[string]("Timestamp"); ok {
			if v, err := strconv.ParseInt(ts, 10, 64); err == nil {
				a.key = v
			}
		}
		// AutoLogin outweighs any Timestamp: it is Steam stating outright which
		// account it signs in as.
		if al, _ := user.Get[string]("AutoLogin"); al == "1" {
			a.key += 1 << 40
		}
		out = append(out, a)
	}

	slices.SortStableFunc(out, func(x, y scored) int { return cmp.Compare(y.key, x.key) })

	accounts := make([]Account, len(out))
	for i, a := range out {
		accounts[i] = a.Account
	}
	return accounts, nil
}
