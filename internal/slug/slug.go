// Package slug turns a game's name into a directory name.
//
// One rule covers every case, with no special cases: predictability matters
// more than making individual names look nice. The slug becomes a directory in
// steamapps/common, so it has to be filesystem-safe and, ideally, distinct from
// Steam's own convention — Steam writes "Deus Ex GOTY", we write "deus_ex_goty"
// — which keeps collisions with real Steam games rare.
package slug

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// MaxLen is the limit on a directory name in most Linux filesystems.
const MaxLen = 255

// ErrEmpty reports that nothing usable survived the cleanup: the name was made
// entirely of punctuation, or of scripts we cannot transliterate. The user then
// has to type a directory name themselves.
var ErrEmpty = errors.New("slug: nothing usable left in the name")

// Make builds a slug from a game name.
//
//	Deus Ex                             -> deus_ex
//	The Elder Scrolls III: Morrowind    -> the_elder_scrolls_iii_morrowind
//	S.T.A.L.K.E.R.: Shadow of Chernobyl -> s_t_a_l_k_e_r_shadow_of_chernobyl
//	Command & Conquer                   -> command_conquer
//	Tom Clancy's Splinter Cell          -> tom_clancy_s_splinter_cell
//	Ведьмак                             -> vedmak
//	Bäst                                -> bast
func Make(name string) (string, error) {
	s := strings.ToLower(name)
	s = translit(s)

	// Strip diacritics: NFD splits "ä" into "a" plus a combining mark, and the
	// combining marks are then dropped.
	stripped, _, err := transform.String(
		transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC),
		s,
	)
	if err == nil {
		s = stripped
	}

	var b strings.Builder
	b.Grow(len(s))
	prevUnderscore := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevUnderscore = false
		default:
			// Everything else — spaces, colons, apostrophes, `&` — becomes an
			// underscore, and runs of them collapse.
			if !prevUnderscore {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
	}

	out := strings.Trim(b.String(), "_")
	if len(out) > MaxLen {
		out = strings.Trim(out[:MaxLen], "_")
	}
	if out == "" {
		return "", fmt.Errorf("%w: %q", ErrEmpty, name)
	}
	return out, nil
}

// cyrillic is the transliteration table. NFKD does not latinise Cyrillic — "в"
// stays "в" — so without this table every Russian name would collapse to an
// empty slug. The input is already lower-cased by the caller.
var cyrillic = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",

	// Ukrainian, Belarusian and Serbian letters, worth the four extra lines.
	'і': "i", 'ї': "i", 'є': "e", 'ґ': "g", 'ў': "u", 'ђ': "d", 'ј': "j",
}

func translit(s string) string {
	// Fast path: the vast majority of names contain no Cyrillic at all.
	hasCyrillic := false
	for _, r := range s {
		if _, ok := cyrillic[r]; ok {
			hasCyrillic = true
			break
		}
	}
	if !hasCyrillic {
		return s
	}

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if repl, ok := cyrillic[r]; ok {
			b.WriteString(repl)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
