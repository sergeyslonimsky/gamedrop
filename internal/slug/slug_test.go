package slug

import (
	"errors"
	"strings"
	"testing"
)

func TestMake(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		// Real game titles: punctuation, roman numerals, colons.
		"Deus Ex":                             "deus_ex",
		"The Elder Scrolls III: Morrowind":    "the_elder_scrolls_iii_morrowind",
		"S.T.A.L.K.E.R.: Shadow of Chernobyl": "s_t_a_l_k_e_r_shadow_of_chernobyl",
		"Command & Conquer":                   "command_conquer",
		"Tom Clancy's Splinter Cell":          "tom_clancy_s_splinter_cell",
		"Ведьмак":                             "vedmak",

		// Diacritics come off through normalisation, not the table.
		"Bäst":       "bast",
		"Pokémon":    "pokemon",
		"Crème":      "creme",
		"Œuvre":      "uvre", // a ligature is not a combining mark and drops out
		"Süper Gamé": "super_game",

		// Cyrillic: ж, ц, ч, ш, щ expand to several letters; ь and ъ vanish.
		"Тяжёлый щит":  "tyazhelyy_schit",
		"Царь":         "tsar",
		"Подъезд":      "podezd",
		"Гра Відьмака": "gra_vidmaka",

		// Edges and repeats collapse.
		"  Deus   Ex  ":    "deus_ex",
		"!!!Doom!!!":       "doom",
		"Half-Life 2":      "half_life_2",
		"FEZ":              "fez",
		"Q.U.B.E.":         "q_u_b_e",
		"Rocksmith® 2014":  "rocksmith_2014",
		"Torchlight II":    "torchlight_ii",
		"X":                "x",  // one- and two-letter titles exist
		"S4":               "s4", // there is no minimum length
		"Deus Ex_GOTY":     "deus_ex_goty",
		"Deus  Ex\tGOTY\n": "deus_ex_goty",
		"日本語 Game":         "game", // untranslatable parts drop, the rest is usable
	}

	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := Make(name)
			if err != nil {
				t.Fatalf("Make(%q): %v", name, err)
			}
			if got != want {
				t.Errorf("Make(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

// The slug becomes a directory name and, through the placeholder Exe, feeds the
// appid, so it must contain only safe characters.
func TestMakeProducesSafeNames(t *testing.T) {
	t.Parallel()

	inputs := []string{
		"../../etc/passwd",
		"/absolute/path",
		"con", // reserved on Windows; our directory is on Linux
		"game\x00name",
		"a/b\\c:d*e?f\"g<h>i|j",
		"название с пробелами и — тире",
	}
	for _, in := range inputs {
		got, err := Make(in)
		if err != nil {
			continue // an empty result is a legitimate outcome, tested separately
		}
		for _, r := range got {
			ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
			if !ok {
				t.Errorf("Make(%q) = %q contains the unsafe character %q", in, got, r)
			}
		}
		if strings.HasPrefix(got, "_") || strings.HasSuffix(got, "_") {
			t.Errorf("Make(%q) = %q has an underscore on the edge", in, got)
		}
		if strings.Contains(got, "__") {
			t.Errorf("Make(%q) = %q has repeated underscores", in, got)
		}
	}
}

func TestMakeRejectsEmptyResult(t *testing.T) {
	t.Parallel()

	for _, in := range []string{"", "   ", "!!!", "。。。", "日本語"} {
		if got, err := Make(in); !errors.Is(err, ErrEmpty) {
			t.Errorf("Make(%q) = %q, err=%v; want ErrEmpty", in, got, err)
		}
	}
}

func TestMakeTruncates(t *testing.T) {
	t.Parallel()

	got, err := Make(strings.Repeat("ab ", 200))
	if err != nil {
		t.Fatalf("Make: %v", err)
	}
	if len(got) > MaxLen {
		t.Errorf("length %d exceeds the limit of %d", len(got), MaxLen)
	}
	if strings.HasSuffix(got, "_") {
		t.Errorf("truncation left a trailing separator: %q", got)
	}
}

// The same name has to produce the same slug: the directory path depends on it
// and, through the placeholder, so does the appid. If it drifted, a second run
// would create a duplicate instead of updating the entry.
func TestMakeIsDeterministic(t *testing.T) {
	t.Parallel()

	const name = "The Elder Scrolls III: Morrowind"
	first, err := Make(name)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		got, err := Make(name)
		if err != nil || got != first {
			t.Fatalf("run %d produced %q (err %v), first was %q", i, got, err, first)
		}
	}
}
