package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/sergeyslonimsky/gamedrop/internal/artwork"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

// artworkKeyEnv holds the SteamGridDB API key. There is no flag for it: a key
// on the command line ends up in the shell's history.
const artworkKeyEnv = "STEAMGRIDDB_API_KEY"

// builtinArtworkKey is gamedrop's own SteamGridDB key, set at release time like
// version. Builds from source have none. It can be read out of the binary, so it
// is no secret; it is kept out of the repository so that forks do not use it.
var builtinArtworkKey string

// artworkOpts holds the flags of `artwork`.
type artworkOpts struct {
	game   string
	only   string
	search string
	id     int
	force  bool
	yes    bool
}

func (o *artworkOpts) bind(fs *flag.FlagSet) {
	bindGame(fs, &o.game)
	fs.StringVar(&o.only, "only", "", "comma-separated `kinds`: capsule, wide, hero, logo, icon; default: all")
	fs.StringVar(&o.search, "search", "", "look for this `title` instead of the shortcut's name")
	fs.IntVar(&o.id, "id", 0, "the game's SteamGridDB `id`, skipping the search")
	fs.BoolVar(&o.force, "force", false, "replace the artwork the game already has")
	fs.BoolVar(&o.yes, "yes", false, "ask nothing; needs -game")
}

// cmdArtwork downloads a game's library pictures and gives them to Steam.
func cmdArtwork(args []string) error {
	var o artworkOpts
	fs := newFlagSet("artwork")
	o.bind(fs)
	if err := fs.Parse(args); err != nil {
		return flagError("artwork", err)
	}
	if err := noArgs(fs); err != nil {
		return err
	}
	kinds, err := artwork.ParseKinds(o.only)
	if err != nil {
		return err
	}

	ses, err := openSession()
	if err != nil {
		return err
	}
	target, err := ses.pickGame(o.game, o.yes)
	if err != nil {
		return err
	}
	fmt.Printf("%s (appid %d)\n", target.Name, target.AppID)

	dir := ses.inst.GridDir(ses.account)
	plan := planArtwork(dir, target.AppID, shortcut.IconPath(ses.tree, target.AppID), kinds, o.force)
	for _, k := range plan.kept {
		fmt.Printf("  %-8s kept, already there (-force replaces it)\n", k)
	}
	if len(plan.fetch) == 0 && plan.icon == "" {
		fmt.Println("Nothing to do.")
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pictures, failed, err := fetchArtwork(ctx, o, target.Name, plan.fetch)
	if err != nil {
		return err
	}
	if len(pictures) == 0 && plan.icon == "" {
		if failed > 0 {
			return fmt.Errorf("%d picture(s) could not be downloaded", failed)
		}
		fmt.Println("Nothing found; nothing was changed.")
		return nil
	}

	// Only the icon lives in shortcuts.vdf; the rest are files Steam merely
	// reads. Waiting comes before the first write, so that giving up here leaves
	// everything as it was.
	_, newIcon := pictures[artwork.Icon]
	if newIcon || plan.icon != "" {
		if err := ses.waitSteamClosed(o.yes); err != nil {
			return fmt.Errorf("%w\nonly the icon needs that: -only capsule,wide,hero,logo works with Steam open", err)
		}
	}

	icon := plan.icon
	for _, k := range artwork.Kinds() {
		p, ok := pictures[k]
		if !ok {
			continue
		}
		path, err := artwork.Save(dir, target.AppID, k, p)
		if err != nil {
			return err
		}
		if k == artwork.Icon {
			icon = path
		}
	}
	if len(pictures) > 0 {
		fmt.Printf("\n%d picture(s) saved in %s\n", len(pictures), dir)
	}

	if icon != "" {
		if !shortcut.SetIcon(ses.tree, target.AppID, icon) {
			return fmt.Errorf("shortcut with appid %d is gone from shortcuts.vdf — removed in Steam meanwhile?", target.AppID)
		}
		backup, err := ses.saveShortcuts()
		if err != nil {
			return err
		}
		fmt.Printf("shortcuts.vdf: icon updated%s\n", backupNote(backup))
	}

	if steam.CheckRunning(ses.home).Running {
		fmt.Println("Restart Steam if the new artwork does not show up.")
	}
	if failed > 0 {
		return fmt.Errorf("%d picture(s) could not be downloaded; run the command again to retry", failed)
	}
	fmt.Println("\n✓ Done.")
	return nil
}

// artworkPlan is what has to be done for one game.
type artworkPlan struct {
	fetch []artwork.Kind
	kept  []artwork.Kind
	// icon is an icon file that is already there but that the shortcut does not
	// point at, left by a run that did not get to shortcuts.vdf.
	icon string
}

// planArtwork leaves alone what the game already has: covers may have been
// chosen by hand. iconPath is the shortcut's icon field.
func planArtwork(dir string, appID uint32, iconPath string, kinds []artwork.Kind, force bool) artworkPlan {
	var plan artworkPlan
	for _, k := range kinds {
		existing := artwork.Existing(dir, appID, k)
		switch {
		case force:
			plan.fetch = append(plan.fetch, k)
		case k == artwork.Icon && iconPath != "" && fileExists(iconPath):
			plan.kept = append(plan.kept, k)
		case k == artwork.Icon && len(existing) > 0:
			plan.icon = existing[0]
		case len(existing) > 0:
			plan.kept = append(plan.kept, k)
		default:
			plan.fetch = append(plan.fetch, k)
		}
	}
	return plan
}

// fetchArtwork downloads the pictures without writing any. failed counts those
// that exist but could not be downloaded.
func fetchArtwork(ctx context.Context, o artworkOpts, name string, kinds []artwork.Kind) (pictures map[artwork.Kind]artwork.Picture, failed int, err error) {
	if len(kinds) == 0 {
		return nil, 0, nil
	}
	key, err := artworkKey()
	if err != nil {
		return nil, 0, err
	}
	client := artwork.New(key)

	found, err := findArtworkGame(ctx, client, o, name)
	if err != nil {
		return nil, 0, explainKey(err)
	}
	fmt.Printf("SteamGridDB: %s, id %d\n", found.Label(), found.ID)

	page, err := client.StorePage(ctx, found)
	switch {
	case ctx.Err() != nil:
		return nil, 0, ctx.Err()
	case err != nil:
		// Official covers are a preference, not a requirement.
		fmt.Printf("Steam store: not available (%v)\n", err)
	case page == nil:
		fmt.Println("Steam store: no pictures for this game")
	default:
		fmt.Printf("Steam store: appid %d\n", page.AppID)
	}

	pictures = map[artwork.Kind]artwork.Picture{}
	for _, k := range kinds {
		p, err := client.Find(ctx, found, page, k)
		switch {
		case ctx.Err() != nil:
			return nil, 0, ctx.Err()
		case errors.Is(err, artwork.ErrBadKey), errors.Is(err, artwork.ErrLimited):
			return nil, 0, explainKey(err)
		case errors.Is(err, artwork.ErrNone):
			fmt.Printf("  %-8s none found\n", k)
		case err != nil:
			failed++
			fmt.Printf("  %-8s failed: %v\n", k, err)
		default:
			pictures[k] = p
			fmt.Printf("  %-8s %s\n", k, p.Source)
		}
	}
	return pictures, failed, nil
}

// findArtworkGame settles which game on SteamGridDB the shortcut is. Only a
// single exact match is taken without asking: a near miss would dress the game
// up as another one.
func findArtworkGame(ctx context.Context, client *artwork.Client, o artworkOpts, name string) (artwork.Game, error) {
	if o.id != 0 {
		return client.GameByID(ctx, o.id)
	}
	if o.search != "" {
		name = o.search
	}
	games, err := client.Search(ctx, name)
	if err != nil {
		return artwork.Game{}, err
	}
	if len(games) == 0 {
		return artwork.Game{}, fmt.Errorf("SteamGridDB has nothing for %q: try another title with -search", name)
	}
	if exact := artwork.ExactMatches(games, name); len(exact) == 1 {
		return exact[0], nil
	} else if len(exact) > 1 {
		games = exact
	}

	if !interactive(o.yes) {
		var b strings.Builder
		for _, g := range games {
			fmt.Fprintf(&b, "\n  -id %-8d %s", g.ID, g.Label())
		}
		return artwork.Game{}, fmt.Errorf("no single exact match for %q on SteamGridDB, name the game with -id:%s", name, b.String())
	}
	labels := make([]string, len(games))
	for i, g := range games {
		labels[i] = g.Label()
	}
	idx, err := tui.PickOne(fmt.Sprintf("Which game is %q on SteamGridDB?", name), labels)
	if errors.Is(err, tui.ErrCanceled) {
		return artwork.Game{}, errors.New("cancelled")
	}
	if err != nil {
		return artwork.Game{}, err
	}
	return games[idx], nil
}

// artworkKeyFile is where the API key can be kept, ~/.config/gamedrop/ unless
// XDG_CONFIG_HOME says otherwise.
func artworkKeyFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "gamedrop", "steamgriddb.key"), nil
}

// artworkKey reads the API key from the environment or from its file, and falls
// back to the one built in.
func artworkKey() (string, error) {
	if key := strings.TrimSpace(os.Getenv(artworkKeyEnv)); key != "" {
		return key, nil
	}
	path, err := artworkKeyFile()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("cannot read the SteamGridDB key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		if builtinArtworkKey != "" {
			return builtinArtworkKey, nil
		}
		return "", fmt.Errorf("a SteamGridDB API key is needed, it is free:\n  1. create one at %s\n  2. put it in %s, or in $%s",
			artwork.KeyURL, path, artworkKeyEnv)
	}
	if slices.ContainsFunc([]rune(key), func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", fmt.Errorf("%s does not look like an API key: expected one word and nothing else", path)
	}
	return key, nil
}

// explainKey adds how to use another key when the one in use was refused, which
// may well be the built-in one.
func explainKey(err error) error {
	if errors.Is(err, artwork.ErrBadKey) || errors.Is(err, artwork.ErrLimited) {
		return fmt.Errorf("%w\nto use a key of your own, create one at %s and put it in $%s", err, artwork.KeyURL, artworkKeyEnv)
	}
	return err
}
