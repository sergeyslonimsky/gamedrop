package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/artwork"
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

Once the game is in the library, gamedrop offers to download its covers, hero,
logo and icon, as ` + "`gamedrop artwork`" + ` does. -artwork does it without asking;
with -yes alone the step is skipped.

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
asked about. At the end gamedrop offers to download the game's artwork, as after
an install; -artwork does it without asking.`,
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

The appid, or the name, is what -game takes in info, remove, set-exe, patch,
run and artwork.

Games gamedrop installed that have lost their shortcut are listed after the
table. A shortcut can go missing while the game stays put: Steam rewrites
shortcuts.vdf from memory on exit, so a write into a running client is lost;
restoring an older backup drops whatever came after it; and ` + "`remove`" + ` without
-files leaves the game on disk deliberately. Such a game is gigabytes that
nothing points at, and the marker is the only thing that still knows what it is.

Reading does not need Steam to be closed.`,
		},
		{
			name:    "info",
			usage:   "gamedrop info [flags]",
			summary: "show everything about one game",
			bind:    func(fs *flag.FlagSet) { new(infoOpts).bind(fs) },
			run:     cmdInfo,
			long: `Shows one game in full: the executable its shortcut launches, the game's
directory and the prefix with their sizes, the Proton build Steam starts it with,
and — for a game gamedrop manages — where it came from and the patches and DLC
installed on top, with dates.

Everything is read from where it already lives: the shortcut and the Proton
assignment in Steam's files, the directories on disk, the .gamedrop.json marker
in the game's directory. gamedrop keeps no list of its own that could drift
from them.

It also points out what would keep the game from starting: an executable that
is gone, a Proton build that is assigned but not installed (Steam then starts
the game without Proton, silently), a prefix in use by a running game.

The game is named with -game, by appid or by title; without it the shortcuts
are listed to choose from. Reading does not need Steam to be closed.`,
			examples: []string{
				"gamedrop info",
				"gamedrop info -game \"Torchlight II\"",
			},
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

Nothing else under userdata is touched either. gamedrop writes only two things
there: shortcuts.vdf, always with a backup, and the pictures ` + "`artwork`" + `
downloads.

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
		{
			name:    "run",
			usage:   "gamedrop " + runUsage,
			summary: "run a program in a game's prefix: a launcher, a settings tool",
			bind:    func(fs *flag.FlagSet) { new(runOpts).bind(fs) },
			run:     cmdRun,
			long: `Starts a program inside the game's own prefix, with the Proton build the game
runs on, and waits for it to exit.

It is for the other programs a game ships with. Some games keep their settings
in a separate launcher — The Witcher 2's Launcher.exe sets the resolution and
the graphics — and others come with a configuration tool, an uninstaller or a
mod manager. The shortcut in Steam stays on the game itself, so the game starts
straight away; whatever the launcher saves lands in the prefix or in the game's
directory, where the game finds it.

The program is named after the flags. A relative path is looked up in the
game's directory first, then in the current one, so ` + "`run Launcher.exe`" + ` works
from anywhere. Without a program the executables in the game's directory are
listed to choose from. Arguments for the program go after --.

The Proton build and the checks are the same as for ` + "`patch`" + `: the build the
prefix belongs to, a prefix that exists, and the game not running — two wine
sessions on one prefix break it. Steam may stay open; nothing is written to it.`,
			examples: []string{
				"gamedrop run -game \"The Witcher 2\"                 # choose the program from a list",
				"gamedrop run -game \"The Witcher 2\" Launcher.exe",
				"gamedrop run -game \"Torchlight II\" ModLauncher.exe -- -nolauncher",
			},
		},
		{
			name:    "artwork",
			usage:   "gamedrop artwork [flags]",
			summary: "download a game's cover, hero, logo and icon",
			bind:    func(fs *flag.FlagSet) { new(artworkOpts).bind(fs) },
			run:     cmdArtwork,
			long: `Finds the pictures Steam shows for a game and sets them on the shortcut:

  capsule  the vertical cover in the library
  wide     the horizontal cover
  hero     the background of the game's page
  logo     the title drawn over the hero
  icon     the small picture in the list

Official pictures go first. Covers and heroes come from the game's page in the
Steam store; logos and icons from the ones SteamGridDB marks as official, then
from the store. Where there is nothing official — the game is not sold on
Steam, say — the first picture in SteamGridDB's own ranking is taken. Animated,
adult and joke pictures are left out.

The game is looked up on SteamGridDB by the shortcut's name. A single exact
match is taken as is; otherwise the candidates are listed to choose from, or,
with -yes, printed with their ids for -id. -search looks for another title.

Pictures the game already has are kept, since they may have been chosen by
hand. -force replaces them, with no copy of the old ones.

SteamGridDB needs an API key. Release builds of gamedrop carry one; a build from
source does not. A key of your own goes first: create one, for free, at
` + artwork.KeyURL + ` and put it in
~/.config/gamedrop/steamgriddb.key, or in $` + artworkKeyEnv + `. The key is
sent to SteamGridDB only.

Steam has to be closed for the icon, which is a field in shortcuts.vdf. The
other pictures are files of their own and can be added while Steam runs; it may
need a restart to show them.`,
			examples: []string{
				"gamedrop artwork",
				"gamedrop artwork -game \"Torchlight II\"",
				"gamedrop artwork -game \"Torchlight II\" -only hero,logo -force",
				"gamedrop artwork -game 3776912264 -search \"Hotline Miami\"",
			},
		},
		{
			name:    "self-update",
			usage:   "gamedrop self-update [flags]",
			summary: "replace gamedrop with the newest release",
			bind:    func(fs *flag.FlagSet) { new(selfUpdateOpts).bind(fs) },
			run:     cmdSelfUpdate,
			long: `Downloads the newest release from GitHub and puts it in place of the gamedrop
that is running, wherever that was installed — ~/.local/bin or anywhere else.

The archive is checked against the release's checksums.txt before anything is
replaced, and the replacement is atomic: a temporary file beside the binary,
then a rename. An interrupted update leaves the old binary as it was.

A build made from source reports itself as "dev" and has no release to compare
with, so it is replaced only with -force. A gamedrop a package manager installed
into a system directory is not writable; update it the way it was installed.`,
			examples: []string{
				"gamedrop self-update",
				"gamedrop self-update -check",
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
		fmt.Fprintf(&b, "  %-12s %s\n", c.name, c.summary)
	}

	b.WriteString(`
  help         show this text, or ` + "`gamedrop help <command>`" + ` for one command
  version      print the version

Where things go:

  <library>/steamapps/common/<slug>/     the game's files, beside Steam's own
  <steam>/steamapps/compatdata/<appid>/  the Proton prefix, disposable
  <library>/steamapps/common/<slug>/.gamedrop.json
                                         marks what gamedrop installed

Keeping the game outside the prefix is the point: the standard advice for Proton
trouble is to delete compatdata, and that must not take the game with it.

Before changing Steam's files, gamedrop waits for Steam to be closed — Steam
rewrites shortcuts.vdf from memory on exit, so a write into a running client is
lost. Every write is preceded by a copy of the file into
~/.local/share/gamedrop/backups/; the last 20 copies of each file are kept.

Commands that act on a game already in the library — info, remove, set-exe,
patch, run, artwork — take it as -game <appid|name>. Without -game they show a
list to choose from.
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
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" {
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
