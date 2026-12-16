package main

import (
	"flag"
	"strings"
	"testing"
)

// Help is rendered from the command table and dispatch reads the same table, so
// a command can never be documented without existing or exist undocumented.
func TestEveryCommandIsUsable(t *testing.T) {
	t.Parallel()

	for _, c := range commands() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			if c.run == nil {
				t.Error("no run function")
			}
			if c.bind == nil {
				t.Error("no bind function: help cannot list its flags")
			}
			if c.summary == "" {
				t.Error("no summary for the overview")
			}
			if c.long == "" {
				t.Error("no description")
			}
			if !strings.HasPrefix(c.usage, "gamedrop "+c.name) {
				t.Errorf("usage %q does not start with the command's own name", c.usage)
			}

			got, ok := lookupCommand(c.name)
			if !ok || got.name != c.name {
				t.Error("the command is not reachable through lookupCommand")
			}
		})
	}
}

// The flag list comes from the command's own bind function, so every flag the
// command accepts is described and nothing else is.
func TestHelpListsEveryFlag(t *testing.T) {
	t.Parallel()

	for _, c := range commands() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			fs := newFlagSet(c.name)
			c.bind(fs)

			rendered := renderFlags(c)
			var count int
			fs.VisitAll(func(f *flag.Flag) {
				count++
				if !strings.Contains(rendered, "-"+f.Name) {
					t.Errorf("flag -%s is missing from the help", f.Name)
				}
				if f.Usage == "" {
					t.Errorf("flag -%s has no description", f.Name)
				}
			})
			if count == 0 && rendered != "" {
				t.Error("flags were rendered for a command that has none")
			}
		})
	}
}

// Asking for help is not a failure, and the caller has to be able to tell that
// the text was already printed.
func TestHelpFlagIsNotAnError(t *testing.T) {
	t.Parallel()

	err := flagError("install", flag.ErrHelp)
	if err != errSilent {
		t.Errorf("-h produced %v, want the silent sentinel", err)
	}
}

// A wrong flag says which command to read about, rather than dumping Go's
// default usage.
func TestFlagErrorPointsAtHelp(t *testing.T) {
	t.Parallel()

	fs := newFlagSet("remove")
	new(removeOpts).bind(fs)
	parseErr := fs.Parse([]string{"-nosuchflag"})
	if parseErr == nil {
		t.Fatal("an unknown flag parsed without error")
	}

	err := flagError("remove", parseErr)
	if err == nil || err == errSilent {
		t.Fatalf("a bad flag produced %v", err)
	}
	if !strings.Contains(err.Error(), "gamedrop help remove") {
		t.Errorf("the error does not point at the help: %v", err)
	}
}

func TestUnknownCommandIsRejected(t *testing.T) {
	t.Parallel()

	if _, ok := lookupCommand("definitely-not-a-command"); ok {
		t.Error("an unknown command was found in the table")
	}
	if err := run([]string{"definitely-not-a-command"}); err == nil {
		t.Error("an unknown command ran without error")
	}
}

// The overview has to name every command, otherwise a feature exists that
// nobody can discover.
func TestOverviewMentionsEveryCommand(t *testing.T) {
	t.Parallel()

	text := overviewText()

	for _, c := range commands() {
		if !strings.Contains(text, c.name) {
			t.Errorf("the overview does not mention %q", c.name)
		}
		if !strings.Contains(text, c.summary) {
			t.Errorf("the overview does not carry the summary of %q", c.name)
		}
	}
}

func TestCommandHelpCarriesExamples(t *testing.T) {
	t.Parallel()

	for _, c := range commands() {
		if len(c.examples) == 0 {
			continue
		}
		text := commandHelpText(c)
		for _, e := range c.examples {
			if !strings.Contains(text, e) {
				t.Errorf("%s: example %q is missing from the help", c.name, e)
			}
		}
	}
}
