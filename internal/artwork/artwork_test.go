package artwork

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	png  = "\x89PNG\r\n\x1a\n"
	jpeg = "\xff\xd8\xff"
	ico  = "\x00\x00\x01\x00"
)

// fakeServices answers for SteamGridDB, the store and both file hosts. routes
// maps a path, or a path with "?styles=…", to a body; anything else is a 404.
func fakeServices(t *testing.T, routes map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api := strings.HasPrefix(r.URL.Path, "/api/")
		auth := r.Header.Get("Authorization")
		switch {
		case api && auth != "Bearer secret":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case !api && auth != "":
			t.Errorf("the API key was sent to %s", r.URL.Path)
		}
		key := r.URL.Path
		if s := r.URL.Query().Get("styles"); s != "" {
			key += "?styles=" + s
		}
		body, ok := routes[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(strings.ReplaceAll(body, "{host}", "http://"+r.Host)))
	}))
	t.Cleanup(srv.Close)
	return &Client{
		Key: "secret", HTTP: srv.Client(),
		gridDB: srv.URL + "/api", items: srv.URL + "/items", assets: srv.URL + "/assets/",
	}
}

func list(files ...string) string {
	var urls []string
	for _, f := range files {
		urls = append(urls, `{"url":"{host}/files/`+f+`"}`)
	}
	return `{"success":true,"data":[` + strings.Join(urls, ",") + `]}`
}

func TestFindPrefersOfficial(t *testing.T) {
	t.Parallel()

	c := fakeServices(t, map[string]string{
		"/api/games/id/7":                   `{"success":true,"data":{"id":7,"external_platform_data":{"steam":[{"id":"2","metadata":{}}]}}}`,
		"/items":                            `{"response":{"store_items":[{"assets":{"asset_url_format":"apps/2/${FILENAME}?t=1","header":"header.jpg","library_capsule":"h/600.jpg","library_capsule_2x":"h/600_2x.jpg"}}]}}`,
		"/assets/apps/2/h/600_2x.jpg":       jpeg + "store capsule",
		"/assets/apps/2/header.jpg":         jpeg + "store header",
		"/assets/apps/2/logo.png":           png + "store logo",
		"/api/grids/game/7":                 list("grid.png"),
		"/api/heroes/game/7":                list("hero.png"),
		"/api/logos/game/7?styles=official": list("logo.png"),
		"/api/icons/game/7":                 list("a.ico", "b.png"),
		"/files/grid.png":                   png + "community grid",
		"/files/hero.png":                   png + "community hero",
		"/files/logo.png":                   png + "official logo",
		"/files/a.ico":                      ico,
		"/files/b.png":                      png + "community icon",
	})
	game := Game{ID: 7, Name: "Prey"}
	page, err := c.StorePage(t.Context(), game)
	if err != nil {
		t.Fatal(err)
	}
	if page == nil || page.AppID != 2 {
		t.Fatalf("store page = %+v, want appid 2", page)
	}

	for k, want := range map[Kind]struct{ data, source string }{
		Capsule: {jpeg + "store capsule", sourceStore},
		Wide:    {jpeg + "store header", sourceStore},
		Hero:    {png + "community hero", sourceAny}, // the store has none
		Logo:    {png + "official logo", sourceOfficial},
		Icon:    {png + "community icon", sourceAny}, // PNG over ICO
	} {
		p, err := c.Find(t.Context(), game, page, k)
		if err != nil {
			t.Errorf("%s: %v", k, err)
			continue
		}
		if string(p.Data) != want.data || p.Source != want.source {
			t.Errorf("%s = %q from %q, want %q from %q", k, p.Data, p.Source, want.data, want.source)
		}
	}
}

func TestFindWithoutStorePage(t *testing.T) {
	t.Parallel()

	c := fakeServices(t, map[string]string{
		"/api/games/id/7":   `{"success":true,"data":{"id":7}}`,
		"/api/grids/game/7": list("broken.png", "good.jpg"),
		"/files/broken.png": "<html>error page</html>",
		"/files/good.jpg":   jpeg,
		"/api/logos/game/7": list(),
	})
	game := Game{ID: 7, Name: "Quake"}
	page, err := c.StorePage(t.Context(), game)
	if err != nil || page != nil {
		t.Fatalf("StorePage = %v, %v; want nothing", page, err)
	}
	p, err := c.Find(t.Context(), game, page, Capsule)
	if err != nil || p.Ext != ".jpg" {
		t.Errorf("capsule = %q, %v; want the second picture", p.Ext, err)
	}
	if _, err := c.Find(t.Context(), game, page, Logo); !errors.Is(err, ErrNone) {
		t.Errorf("no logo anywhere gave %v, want ErrNone", err)
	}
}

func TestBadKey(t *testing.T) {
	t.Parallel()

	c := fakeServices(t, nil)
	c.Key = "wrong"
	if _, err := c.Search(t.Context(), "Quake"); !errors.Is(err, ErrBadKey) {
		t.Errorf("a refused key gave %v", err)
	}
}

func TestSearchEscapesTheName(t *testing.T) {
	t.Parallel()

	c := fakeServices(t, map[string]string{
		"/api/search/autocomplete/Fate/stay night?": `{"success":true,"data":[{"id":1,"name":"Fate/stay night"}]}`,
	})
	games, err := c.Search(t.Context(), "Fate/stay night?")
	if err != nil || len(games) != 1 {
		t.Errorf("Search = %v, %v", games, err)
	}
}

func TestExactMatches(t *testing.T) {
	t.Parallel()

	games := []Game{{ID: 1, Name: "DARK SOULS™: III"}, {ID: 2, Name: "Dark Souls II"}}
	got := ExactMatches(games, "Dark Souls III")
	if len(got) != 1 || got[0].ID != 1 {
		t.Errorf("ExactMatches = %v", got)
	}
}

func TestParseKinds(t *testing.T) {
	t.Parallel()

	if got, err := ParseKinds(""); err != nil || !slices.Equal(got, Kinds()) {
		t.Errorf("empty = %v, %v", got, err)
	}
	if got, err := ParseKinds("hero, Logo,hero"); err != nil || !slices.Equal(got, []Kind{Hero, Logo}) {
		t.Errorf("list = %v, %v", got, err)
	}
	if _, err := ParseKinds("background"); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

// A replaced picture must not stay behind under its old extension, and nothing
// else in the directory may go with it.
func TestSaveReplacesOtherExtensions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	others := []string{"42.json", "42p.jpg", "42_hero.jpg", "421.jpg"}
	for _, name := range append([]string{"42.jpg"}, others...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path, err := Save(dir, 42, Wide, Picture{Data: []byte(png), Ext: ".png"})
	if err != nil {
		t.Fatal(err)
	}
	if got := Existing(dir, 42, Wide); !slices.Equal(got, []string{path}) {
		t.Errorf("wide pictures = %v, want only %s", got, path)
	}
	for _, name := range others {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was removed too", name)
		}
	}
}
