# gamedrop

[![CI](https://github.com/sergeyslonimsky/gamedrop/actions/workflows/ci.yml/badge.svg)](https://github.com/sergeyslonimsky/gamedrop/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sergeyslonimsky/gamedrop)](https://github.com/sergeyslonimsky/gamedrop/releases/latest)

Install Windows games from an ordinary `setup.exe` — GOG and the like — straight
into Steam on Linux.

gamedrop runs the installer in a Steam Proton prefix, puts the game next to your
other Steam games and adds it to the library as a non-Steam game. The game then
starts from Steam directly, through Proton, so Steam Input, the overlay and the
play-time counter all work.

```
$ gamedrop install ~/Downloads/setup_deus_ex_goty.exe
```

## Why

The usual routes each leave something behind:

- **Lutris** gives every game its own wine prefix. Launch the game from Steam
  later and Steam makes a second prefix; whatever went into the first one —
  vcredist, .NET, saves — stays behind.
- **Heroic** adds a `heroic://` launcher link to Steam instead of the game. The
  wrapper process exits at once, so Steam Input and the overlay do not work and
  Steam may consider the game closed a second after it starts.
- **By hand** it works — add the installer as a non-Steam game, install, switch
  the shortcut to the game's exe — but that is five steps and two Steam restarts.

gamedrop does the manual route for you, in one prefix: the one Steam uses.

## Requirements

- Linux with Steam installed natively (not the Flatpak)
- [umu-launcher](https://github.com/Open-Wine-Components/umu-launcher):
  `umu-run` in `PATH`. It ships with Bazzite and is packaged for most distros.
- A Proton build: official Proton from Steam, or a custom one such as GE-Proton
  in `compatibilitytools.d`
- Optional: `wl-copy` or `xclip`, so the install path lands on the clipboard

## Install

One command downloads the latest release for your machine and puts it in
`~/.local/bin`:

```sh
mkdir -p ~/.local/bin && curl -fsSL "https://github.com/sergeyslonimsky/gamedrop/releases/latest/download/gamedrop_linux_$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/').tar.gz" | tar xz -C ~/.local/bin gamedrop
```

To update later, run `gamedrop self-update` (or the same command again). Check
the version with `gamedrop version`.

`~/.local/bin` is in `PATH` on Bazzite, SteamOS, Fedora and Ubuntu. If the
shell says `gamedrop: command not found`, add it:

```sh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && source ~/.bashrc
```

The binary is static, so it runs on immutable systems without installing
anything else and needs no root. To remove it: `rm ~/.local/bin/gamedrop`.

Archives for each version, with checksums, are on the
[releases page](https://github.com/sergeyslonimsky/gamedrop/releases).

Or build it with Go:

```sh
go install github.com/sergeyslonimsky/gamedrop/cmd/gamedrop@latest
```

## Usage

```
gamedrop <command> [flags] [arguments]
```

Flags go before the arguments. Every command has `-h` with its flags and
examples, and `gamedrop help <command>` prints the same.

| Command | What it does |
|---|---|
| `install [flags] <setup.exe>` | install a game from its Windows setup program |
| `add [flags] <game.exe>` | add a game that is already on disk (portable, copied from Windows) |
| `list` | list the non-Steam shortcuts |
| `info [flags]` | show everything about one game |
| `remove [flags]` | remove a shortcut, and optionally the prefix and the files |
| `set-exe [flags]` | point a shortcut at a different executable |
| `patch [flags] <setup.exe>...` | install a patch or DLC into an installed game |
| `run [flags] [<program.exe>]` | run a game's launcher, settings tool or uninstaller in its prefix |
| `artwork [flags]` | download a game's cover, hero, logo and icon |
| `self-update` | replace gamedrop with the newest release |
| `version` | print the version |

Commands that act on a game already in the library — `info`, `remove`,
`set-exe`, `patch`, `run`, `artwork` — take it as `-game <appid|name>`. Leave it
out and a list to choose from opens. `gamedrop list` shows the appids.

gamedrop keeps no list of games of its own: `list` and `info` read Steam's
files and the `.gamedrop.json` in each game's directory, so they cannot drift
from what is actually there.

### Install a game

```sh
gamedrop install ~/Downloads/setup_torchlight_ii.exe
```

A form asks for the name (read from the installer when it can be), the Steam
library, the directory and the Proton build. Then:

1. the prefix is created in `steamapps/compatdata/<appid>`;
2. the installer runs with its own window. The install path is printed and put
   on the clipboard; for InnoSetup installers it is also filled in for you —
   check that the wizard shows it;
3. you pick the game's executable from what was installed;
4. the shortcut and the Proton assignment are written to Steam;
5. gamedrop offers to download the game's [artwork](#artwork).

Steam has to be closed for the last two steps, and gamedrop waits for you to close
it. If the install fails or you interrupt it, whatever it created is offered
for removal.

Without a terminal, or with `-yes`, nothing is asked: the name comes from
`-name` or the installer, the Proton build from `-proton` or the newest stable
one. Artwork is then downloaded only with `-artwork`.

```sh
gamedrop install -dry-run ~/Downloads/setup.exe          # show the plan only
gamedrop install -yes -name "Deus Ex GOTY" -proton proton_11 ~/Downloads/setup.exe
```

### DLC and patches

GOG ships DLC and patches as separate setup programs. They find the game
through the registry of the prefix it was installed into, so they have to run
in that same prefix — which is what `patch` does:

```sh
gamedrop patch -game "Torchlight II" ~/Downloads/setup_torchlight_ii_dlc_*.exe
```

Several setup programs run one after another. The Proton build is the one the
game uses. The game must not be running; Steam may stay open. `list` shows
`+N` next to a game with N patches or DLC installed.

### Launchers and settings tools

Some games keep their settings in a separate launcher — The Witcher 2's
`Launcher.exe` sets the resolution and the graphics. `run` starts such a
program in the game's prefix, with the game's Proton build:

```sh
gamedrop run -game "The Witcher 2" Launcher.exe
gamedrop run -game "The Witcher 2"               # choose from the game's exe files
```

The shortcut in Steam stays on the game, so it starts straight away and finds
the settings the launcher saved. A relative path is looked up in the game's
directory first; arguments for the program go after `--`. The same works for
configuration tools, uninstallers and mod managers.

### Artwork

A non-Steam game shows up in the library as a grey tile. `artwork` gives it the
vertical and horizontal covers, the hero, the logo and the icon. `install` and
`add` offer the same at the end; for a game already in the library:

```sh
gamedrop artwork -game "Torchlight II"
gamedrop artwork -game "Torchlight II" -only hero,logo -force   # replace these two
```

Official pictures from the Steam store and [SteamGridDB](https://www.steamgriddb.com)
go first; where there are none, SteamGridDB's best-ranked ones are used. Artwork
the game already has is kept unless `-force` is given.

SteamGridDB needs an API key. Release builds carry one, so there is nothing to
set up; a build from source (`go install`) needs yours. Create it for free in
your [profile](https://www.steamgriddb.com/profile/preferences) and put it in
`~/.config/gamedrop/steamgriddb.key` or in `$STEAMGRIDDB_API_KEY`. Your own key
always goes before the built-in one.

Steam has to be closed for the icon only; `-only capsule,wide,hero,logo` works
with Steam open.

### Other commands

```sh
gamedrop add -name "Quake" ~/Games/quake/quake.exe    # a game already on disk
gamedrop list
gamedrop info -game "Torchlight II"                   # paths, sizes, Proton, DLC
gamedrop set-exe -game "Hotline Miami"                # picked the wrong exe?
gamedrop remove -game "Torchlight II"                 # the shortcut only
gamedrop remove -all -game "Torchlight II"            # shortcut, prefix and files
```

## Where things go

```
<library>/steamapps/common/<slug>/                 the game's files
<library>/steamapps/common/<slug>/.gamedrop.json   marks what gamedrop installed
<steam>/steamapps/compatdata/<appid>/              the Proton prefix
```

The game lives outside the prefix on purpose. The standard fix for Proton
trouble is to delete `compatdata/<appid>` and let Proton build a fresh one;
that should cost the prefix, not the game. Saves are in the prefix, under
`drive_c/users/steamuser`.

`.gamedrop.json` records the appid, the installer and any patches. It is what
`remove -files` needs before it deletes a game directory: gamedrop never
deletes a directory it cannot prove it created.

## Safety

gamedrop edits two of Steam's files: `userdata/<id>/config/shortcuts.vdf` and
`config/config.vdf`. `artwork` also adds pictures to `userdata/<id>/config/grid/`.

- **Steam has to be closed.** Steam reads `shortcuts.vdf` on startup and
  rewrites it from memory on exit, so anything written into a running client is
  lost. gamedrop waits for Steam to close rather than killing it, and re-reads
  the file afterwards.
- **Every write is backed up** first. The copies go to
  `~/.local/share/gamedrop/backups/` (or `$XDG_DATA_HOME/gamedrop/backups/`),
  under the original file's path, and the last 20 of each file are kept. gamedrop
  prints where each copy went; to undo a change, close Steam and copy it back:

  ```sh
  cp ~/.local/share/gamedrop/backups/home/you/.local/share/Steam/userdata/123/config/shortcuts.vdf/shortcuts.vdf.20261216-143005.123 \
     ~/.local/share/Steam/userdata/123/config/shortcuts.vdf
  ```

  Builds before the first release left `*.bak.<time>` copies next to Steam's
  files instead; those can be deleted.
- **Writes are atomic**: a temporary file, then a rename, so an interrupted
  write never leaves a half-written file.

## Troubleshooting

- **The game does not start.** Check which dependencies the installer reported
  as failed at the end of the install; it prints a `protontricks <appid> <verb>`
  line for each. Try them only if the game does not start: some verbs,
  `dotnet35` above all, break a Proton prefix more often than they fix it.
- **The prefix is broken.** Delete `compatdata/<appid>`. Proton builds a fresh
  one on the next launch; the game's files are not in there.
- **The installer put the game somewhere else.** gamedrop notices an empty
  install directory and asks for the real path to the game's exe.
- **"this setup program calls … which wine does not implement".** The installer
  needs a function wine only stubs out. No Proton build will help; there is
  nothing gamedrop can do about it.

## Development

```sh
go test -race ./...
golangci-lint run ./...
```

Releases are built by [GoReleaser](https://goreleaser.com) when a `v*` tag is
pushed:

```sh
git tag v0.1.0
git push origin v0.1.0
```

## License

[MIT](LICENSE)
