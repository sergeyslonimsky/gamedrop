// Command gamedrop installs a Windows game from an ordinary setup program
// straight into a Steam prefix and adds it to the library as a non-Steam game.
//
// One file per command (install.go, list.go, info.go, remove.go, setexe.go,
// patch.go, run.go, artwork.go, selfupdate.go);
// what they share lives in session.go (the Steam installation and the chosen
// game), args.go (flags), prompt.go (talking to the user) and paths.go.
package main

import (
	"errors"
	"fmt"
	"os"
	"runtime/debug"
)

// version is set at release time: goreleaser passes -X main.version=<tag>.
var version = "dev"

// versionString reports the release version, or for `go install …@v1.2.3` the
// module version Go records in the binary. A plain `go build` stays "dev".
func versionString() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

func main() {
	err := run(os.Args[1:])
	switch {
	case err == nil:
		return
	case errors.Is(err, errSilent):
		// Help was asked for and printed. Asking for help is not a failure, so
		// the exit status must not say it was.
		return
	default:
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(overviewText())
		return nil
	}

	switch args[0] {
	case "help", "-h", "--help":
		return cmdHelp(args[1:])
	case "version", "--version":
		fmt.Println("gamedrop", versionString())
		return nil
	}

	c, ok := lookupCommand(args[0])
	if !ok {
		fmt.Fprint(os.Stderr, overviewText())
		return fmt.Errorf("unknown command %q", args[0])
	}
	return c.run(args[1:])
}
