package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// command describes one subcommand for both dispatch and help, so the two
// cannot drift apart. The flags are rendered from the same bind function the
// command itself parses with.
type command struct {
	name     string
	usage    string
	summary  string
	long     string
	examples []string
	bind     func(*flag.FlagSet)
	run      func(args []string) error
}

func commands() []command {
	return []command{
		{
			name:    "install",
			usage:   "gamedrop install [flags] <setup.exe>",
			summary: "install a game from its Windows setup program",
			bind:    func(fs *flag.FlagSet) { new(opts).bind(fs, false) },
			run:     func(args []string) error { return cmdInstall(args, false) },
			long: `Runs a Windows installer inside a Steam Proton prefix, puts the game next to
your other Steam games, and adds it to the library as a non-Steam game.

The game goes to <library>/steamapps/common/<slug>, not inside the prefix.
compatdata is treated as disposable — the usual advice for Proton trouble is to
delete it — so a game living in there would be deleted along with it. Keeping the
files outside means deleting the prefix costs nothing but the prefix.

The work happens in four phases:

  1. gather   name, Steam library, directory and Proton build. The name is read
              from the installer's resources when it is there.
  2. verify   umu-run present, the directory not claimed by a real Steam game,
              Steam closed. Everything that could block is checked here, before
              a long install rather than after it.
  3. install  the prefix is created, the installer runs with its UI visible, and
              you pick the game's executable from what was installed.
  4. write    shortcuts.vdf and config.vdf are updated, each with a timestamped
              backup. This is the only phase that touches Steam's files.

The install path is put on the clipboard and printed. For InnoSetup installers
it is also passed as an argument, so the wizard usually opens with it already
filled in — check that it did.

The Proton build can be chosen in the form, or with -proton. A name that does
not exist is refused with the installed builds listed.

Steam has to be closed: it reads shortcuts.vdf on startup and rewrites it from
memory on exit, so anything written into a running client is lost. gamedrop
waits for you to close it rather than killing anything.

If the install fails or you interrupt it, whatever was created is offered for
removal. Directories that already existed are never touched.

DLC and patches that come as separate setup programs go in afterwards, with
` + "`gamedrop patch`" + `.`,
			examples: []string{
				"gamedrop install ~/Downloads/setup_game.exe",
				"gamedrop install -name \"Deus Ex GOTY\" ~/Downloads/setup.exe",
				"gamedrop install -dry-run ~/Downloads/setup.exe   # show the plan, change nothing",
				"gamedrop install -yes -proton proton_11 ~/Downloads/setup.exe",
			},
		},
		{
			name:    "add",
			usage:   "gamedrop add [flags] <game.exe>",
			summary: "add a game that is already installed",
			bind:    func(fs *flag.FlagSet) { new(opts).bind(fs, true) },
			run:     func(args []string) error { return cmdInstall(args, true) },
			long: `Adds an already installed game — portable, unpacked, or carried over from
Windows — to the Steam library. No installer is run and nothing is moved: the
game stays where it is and the shortcut points at it.

The game still runs through Proton, with Steam Input, the overlay and the
play-time counter working. Its prefix is not created now: Proton creates it when
Steam first starts the game.

The name usually has to be given with -name. Game executables carry far less in
their resources than installers do: one of Hotline Miami's binaries has an empty
version block, another has none at all, and a third reports the launcher's own
name rather than the game's.

Since the game's directory is already decided, the library and directory are not
asked about.`,
			examples: []string{
				"gamedrop add -name \"Quake\" ~/Games/quake/quake.exe",
				"gamedrop add ~/Games/portable/game.exe",
			},
		},
		{
			name:    "list",
			usage:   "gamedrop list",
			summary: "list the non-Steam shortcuts",
			bind:    func(*flag.FlagSet) {},
			run:     cmdList,
			long: `Prints every non-Steam shortcut in the library, whoever created it.

Columns:

  ✓ / !   whether the executable the shortcut points at still exists
  •       gamedrop manages this game, i.e. it carries a .gamedrop.json marker
  +N      after the name: N patches or DLC installed with ` + "`patch`" + `; the
          marker lists which
  appid   the identifier Steam uses; it names the prefix directory in
          compatdata and is what protontricks wants
  tool    the Proton build assigned in config.vdf, or — when none is
          assigned and the game will start without Proton
  path    the executable the shortcut launches

The appid, or the name, is what -game takes in remove, set-exe and patch.

Games gamedrop installed that have lost their shortcut are listed after the
table. A shortcut can go missing while the game stays put: Steam rewrites
shortcuts.vdf from memory on exit, so a write into a running client is lost;
restoring an older backup drops whatever came after it; and ` + "`remove`" + ` without
-files leaves the game on disk deliberately. Such a game is gigabytes that
nothing points at, and the marker is the only thing that still knows what it is.

Reading does not need Steam to be closed.`,
		},
		{
			name:    "remove",
			usage:   "gamedrop remove [flags]",
			summary: "remove a shortcut, and optionally the prefix and the files",
			bind:    func(fs *flag.FlagSet) { new(removeOpts).bind(fs) },
			run:     cmdRemove,
			long: `Removes the shortcut from shortcuts.vdf and the Proton assignment from
config.vdf, both with timestamped backups. The prefix and the game files are
kept unless asked for.

The game is named with -game, by appid or by title; the title is matched
case-insensitively and by substring, and an exact match wins over partial ones.
An ambiguous name is refused with the candidates listed. Without -game the
shortcuts are listed to choose from — except with -yes: deleting without a
confirmation takes the game named outright.

What each flag takes with it:

  -prefix    the Proton prefix and the compiled shader cache. The prefix is
             also where a Windows game keeps its saves and settings, under
             drive_c/users/steamuser — those go too, and the plan says so
             before it asks.
  -files     the game's directory under steamapps/common, and only when
             gamedrop installed it (see below).
  -userdata  the artwork and library metadata Steam stores for this shortcut.
             Not saves: those are in the prefix. Kept by default, because
             covers may have been chosen by hand and Steam finds them again on
             its own if the game returns under the same appid.
  -all       all three.

Steam also keeps a shader hit cache under userdata, a few tens of kilobytes per
game buried in vendor and hash directories. gamedrop leaves it alone: sifting
through somebody's cache to delete files by name is a poor trade for the space
it would free, and Steam prunes it on its own.

Nothing else under userdata is touched either. The only file gamedrop writes
there is shortcuts.vdf, and always with a backup.

Deleting the game files takes positive proof that gamedrop installed them:

  - a .gamedrop.json marker with a matching appid, in the game's directory —
    or, written by an older gamedrop, next to the executable and naming that
    directory
  - the marker says the game was installed, not added — a game ` + "`add`" + ` merely
    pointed at was on disk first and its files are never gamedrop's to delete
  - the directory sits directly under steamapps/common
  - no appmanifest claims that directory, so it is not a Steam game's

Anything else is refused, with the reason given.

Directories go last, after the files in Steam are written: if anything fails
along the way, the backups still restore a working state.

Steam has to be closed, for the same reason as during an install.`,
			examples: []string{
				"gamedrop remove                                # choose from a list",
				"gamedrop remove -game \"Hotline Miami\"          # the shortcut only",
				"gamedrop remove -prefix -game 3776912264       # the shortcut and the prefix",
				"gamedrop remove -all -game \"Torchlight II\"     # every trace of it",
			},
		},
		{
			name:    "set-exe",
			usage:   "gamedrop set-exe [flags]",
			summary: "point a shortcut at a different executable",
			bind:    func(fs *flag.FlagSet) { new(setExeOpts).bind(fs) },
			run:     cmdSetExe,
			long: `Changes which executable a shortcut launches, for when the one picked during
the install turns out to be the wrong one. Games often ship several — a
launcher, a renderer variant, a crash reporter — and the largest is not always
the one that runs.

The game is named with -game, by appid or by title, as in remove. Without it
the shortcuts are listed to choose from; then the executables found in the
game's directory are. With -yes nothing is asked, so both -game and -exe have
to be given.

The appid never changes. It names the prefix directory, so recomputing it would
strand the prefix along with everything installed into it. Steam behaves the
same way when the path is edited by hand in its own interface.

For games under steamapps/common the whole game directory is searched, however
deep the current executable sits — a binary in Binaries/ or Bin/Win64/ does not
hide the rest of the game. Elsewhere only the current executable's own directory
is searched: there is no layout to lean on, and walking up on a hunch could
offer up an entire home directory.

Steam has to be closed.`,
			examples: []string{
				"gamedrop set-exe",
				"gamedrop set-exe -game \"Hotline Miami\"",
				"gamedrop set-exe -yes -game \"Hotline Miami\" -exe ~/.local/share/Steam/steamapps/common/hotline_miami/HotlineGL.exe",
			},
		},
		{
			name:    "patch",
			usage:   "gamedrop patch [flags] <setup.exe>...",
			summary: "install a patch or DLC into an installed game",
			bind:    func(fs *flag.FlagSet) { new(patchOpts).bind(fs) },
			run:     cmdPatch,
			long: `Runs more setup programs — patches, DLC, anything that installs on top of the
game — inside the game's own prefix and pointed at the game's own directory.

The prefix is the point. GOG's DLC and patch installers find the game through
the registry entry its installer left in the prefix; run in any other prefix,
they find nothing and offer to install into C:\GOG Games instead.

Several setup programs can be given at once; they run one after another, in the
order given, and the first failure stops the rest. The game's directory is put
on the clipboard in case one of them asks for it.

The Proton build is the one the prefix belongs to: the one assigned to the game
in Steam, or else the one recorded when gamedrop installed it. Running a setup
program on another build can upgrade the prefix under the game or break it.
-proton is for when neither is known; given against the assigned build, it is
obeyed with a warning.

Before anything runs, it checks that:

  - the game has a prefix. A game added with ` + "`add`" + ` gets one only when
    Steam first starts it, so start it once.
  - the game is not running. Two wine sessions on one prefix break it.

Steam itself may stay open: neither shortcuts.vdf nor config.vdf is written.

Nothing is rolled back on failure — the game and the prefix were there before.
A half-applied patch is undone by its own uninstaller or by reinstalling.`,
			examples: []string{
				"gamedrop patch ~/Downloads/setup_torchlight_ii_dlc.exe   # choose the game from a list",
				"gamedrop patch -game \"Torchlight II\" ~/Downloads/setup_*_dlc_*.exe",
				"gamedrop patch -game 3776912264 -dry-run ~/Downloads/patch_game_1.1_to_1.2.exe",
			},
		},
	}
}

func lookupCommand(name string) (command, bool) {
	for _, c := range commands() {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// newFlagSet builds a flag set that stays quiet on its own: -h and parse errors
// are turned into our own help rather than Go's default dump.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// flagError turns a parse failure into either the command's help (for -h) or a
// message that says which flag was wrong and where to read about it.
func flagError(name string, err error) error {
	if errors.Is(err, flag.ErrHelp) {
		if c, ok := lookupCommand(name); ok {
			fmt.Print(commandHelpText(c))
			return errSilent
		}
	}
	return fmt.Errorf("%w\nrun `gamedrop help %s` for the flags this command takes", err, name)
}

// errSilent ends the process with success and no further output: help was
// already printed.
var errSilent = errors.New("")

// oneArg checks for the single path install and add take. Go's flag parsing
// stops at the first argument, so a flag written after the path lands among
// the arguments; say that, rather than complain about the count.
func oneArg(fs *flag.FlagSet, name string) error {
	switch {
	case fs.NArg() == 1:
		return nil
	case fs.NArg() == 0:
		return errors.New("expected the path to an exe")
	}
	for _, a := range fs.Args()[1:] {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("%q comes after the path: flags go first — gamedrop %s [flags] <exe>", a, name)
		}
	}
	return fmt.Errorf("expected one path to an exe, got %d; quote a path that has spaces in it", fs.NArg())
}

// bindGame defines -game, the one way every command that acts on an existing
// game is told which. A flag rather than a positional argument: it reads the
// same in every command, and leaving it out is unambiguous — the picker opens.
func bindGame(fs *flag.FlagSet, game *string) {
	fs.StringVar(game, "game", "", "the game, by `appid or name`; default: choose from a list")
}

// noArgs rejects positional arguments in commands that take none. The likely
// cause is the game written the old way, so the message says how to write it.
func noArgs(fs *flag.FlagSet) error {
	if fs.NArg() == 0 {
		return nil
	}
	return fmt.Errorf("unexpected argument %q: name the game with -game, and put flags before it", fs.Arg(0))
}

// overviewText is the top-level help. It is built as a string so the callers
// decide where it goes, and a write error has one place to surface, not ten.
func overviewText() string {
	var b strings.Builder
	b.WriteString(`gamedrop — install Windows games into a Steam prefix

Takes an ordinary Windows setup program, runs it in a Steam Proton prefix, puts
the game beside your other Steam games and adds it to the library as a non-Steam
game. The game then launches from Steam directly, so Steam Input, the overlay
and the play-time counter all work.

Usage:
  gamedrop <command> [flags] [arguments]

Flags go before the arguments.

Commands:
`)
	for _, c := range commands() {
		fmt.Fprintf(&b, "  %-9s %s\n", c.name, c.summary)
	}

	b.WriteString(`
  help      show this text, or ` + "`gamedrop help <command>`" + ` for one command

Where things go:

  <library>/steamapps/common/<slug>/     the game's files, beside Steam's own
  <steam>/steamapps/compatdata/<appid>/  the Proton prefix, disposable
  <library>/steamapps/common/<slug>/.gamedrop.json
                                         marks what gamedrop installed

Keeping the game outside the prefix is the point: the standard advice for Proton
trouble is to delete compatdata, and that must not take the game with it.

Before changing Steam's files, gamedrop waits for Steam to be closed — Steam
rewrites shortcuts.vdf from memory on exit, so a write into a running client is
lost. Every write is preceded by a timestamped backup next to the file.

Commands that act on a game already in the library — remove, set-exe, patch —
take it as -game <appid|name>. Without -game they show a list to choose from.
` + "`gamedrop list`" + ` shows the appids.

Run any command with -h for its flags and examples.
`)
	return b.String()
}

func commandHelpText(c command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %s\n\n", c.name, c.summary)
	fmt.Fprintf(&b, "Usage:\n  %s\n\n", c.usage)

	if c.long != "" {
		b.WriteString(c.long + "\n")
	}

	if flags := renderFlags(c); flags != "" {
		b.WriteString("\nFlags:\n" + flags)
	}

	if len(c.examples) > 0 {
		b.WriteString("\nExamples:\n")
		for _, e := range c.examples {
			fmt.Fprintf(&b, "  %s\n", e)
		}
	}
	return b.String()
}

// renderFlags lists a command's flags by asking its own bind function, so the
// help can never describe a flag the command does not have.
func renderFlags(c command) string {
	fs := newFlagSet(c.name)
	c.bind(fs)

	type row struct{ left, help string }
	var rows []row
	width := 0
	fs.VisitAll(func(f *flag.Flag) {
		name, usage := flag.UnquoteUsage(f)
		left := "-" + f.Name
		if name != "" {
			left += " <" + name + ">"
		}
		if len(left) > width {
			width = len(left)
		}
		if f.DefValue != "" && f.DefValue != "false" {
			usage += fmt.Sprintf(" (default %s)", f.DefValue)
		}
		rows = append(rows, row{left, usage})
	})

	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, r.left, r.help)
	}
	return b.String()
}

func cmdHelp(args []string) error {
	if len(args) == 0 {
		fmt.Print(overviewText())
		return nil
	}
	c, ok := lookupCommand(args[0])
	if !ok {
		fmt.Print(overviewText())
		return fmt.Errorf("unknown command %q", args[0])
	}
	fmt.Print(commandHelpText(c))
	return nil
}
