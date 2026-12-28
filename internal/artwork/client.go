package artwork

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// KeyURL is where a SteamGridDB user creates an API key.
	KeyURL = "https://www.steamgriddb.com/profile/preferences"

	steamGridDBURL = "https://www.steamgriddb.com/api/v2"
	storeItemsURL  = "https://api.steampowered.com/IStoreBrowseService/GetItems/v1/"
	storeAssetsURL = "https://shared.steamstatic.com/store_item_assets/"
)

// maxDownload caps one response; the largest heroes are a few megabytes.
const maxDownload = 50 << 20

// errNotFound is HTTP 404: the service works and has no such thing.
var errNotFound = errors.New("not found")

// ErrBadKey reports that SteamGridDB refused the API key.
var ErrBadKey = errors.New("SteamGridDB rejected the API key")

// ErrLimited reports that the API key has made too many requests for now.
var ErrLimited = errors.New("SteamGridDB is limiting this API key: too many requests")

// Client talks to SteamGridDB and to the public Steam store.
type Client struct {
	// Key is the SteamGridDB API key. It is sent to SteamGridDB's API only.
	Key string
	// HTTP does the requests; nil means one with a sane timeout.
	HTTP *http.Client

	gridDB, items, assets string
}

// New returns a client for the real services.
func New(key string) *Client {
	return &Client{
		Key:    key,
		HTTP:   &http.Client{Timeout: time.Minute},
		gridDB: steamGridDBURL,
		items:  storeItemsURL,
		assets: storeAssetsURL,
	}
}

// Game is a game as SteamGridDB knows it.
type Game struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Released is a Unix time, zero when unknown.
	Released int64 `json:"release_date"`
}

// Label is the name with the release year, which tells remakes apart.
func (g Game) Label() string {
	if g.Released == 0 {
		return g.Name
	}
	return fmt.Sprintf("%s (%d)", g.Name, time.Unix(g.Released, 0).UTC().Year())
}

// Search looks games up by name, best match first.
func (c *Client) Search(ctx context.Context, name string) ([]Game, error) {
	var games []Game
	err := c.gridDBGet(ctx, "/search/autocomplete/"+url.PathEscape(name), nil, &games)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	return games, err
}

// GameByID returns the game with a SteamGridDB id.
func (c *Client) GameByID(ctx context.Context, id int) (Game, error) {
	var g Game
	err := c.gridDBGet(ctx, "/games/id/"+strconv.Itoa(id), nil, &g)
	if errors.Is(err, errNotFound) {
		return Game{}, fmt.Errorf("SteamGridDB has no game with id %d", id)
	}
	return g, err
}

// ExactMatches keeps the games whose name is the wanted one, ignoring case,
// punctuation and trademark signs.
func ExactMatches(games []Game, name string) []Game {
	want := normalize(name)
	var out []Game
	for _, g := range games {
		if normalize(g.Name) == want {
			out = append(out, g)
		}
	}
	return out
}

func normalize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// gridDBImage is one entry in a list of grids, heroes, logos or icons.
type gridDBImage struct {
	URL string `json:"url"`
}

// images lists SteamGridDB's pictures of one kind in its own order. An empty
// style means any.
func (c *Client) images(ctx context.Context, gameID int, k Kind, style string) ([]string, error) {
	q := url.Values{"types": {"static"}, "nsfw": {"false"}, "humor": {"false"}}
	var section string
	switch k {
	case Capsule:
		section = "grids"
		q.Set("dimensions", "600x900")
		q.Set("mimes", "image/png,image/jpeg")
	case Wide:
		section = "grids"
		q.Set("dimensions", "920x430,460x215")
		q.Set("mimes", "image/png,image/jpeg")
	case Hero:
		section = "heroes"
		q.Set("mimes", "image/png,image/jpeg")
	case Logo:
		section = "logos"
		q.Set("mimes", "image/png")
	case Icon:
		section = "icons"
		q.Set("mimes", "image/png,image/vnd.microsoft.icon")
	default:
		return nil, fmt.Errorf("artwork: unknown kind %q", k)
	}
	if style != "" {
		q.Set("styles", style)
	}

	var list []gridDBImage
	err := c.gridDBGet(ctx, fmt.Sprintf("/%s/game/%d", section, gameID), q, &list)
	if err != nil && !errors.Is(err, errNotFound) {
		return nil, err
	}
	urls := make([]string, 0, len(list))
	for _, img := range list {
		urls = append(urls, img.URL)
	}
	return urls, nil
}

// gridDBGet calls the API and decodes the data field of its envelope into out.
func (c *Client) gridDBGet(ctx context.Context, path string, q url.Values, out any) error {
	u := c.gridDB + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	body, err := c.get(ctx, u, c.Key)
	if err != nil {
		return err
	}
	var envelope struct {
		Success bool            `json:"success"`
		Errors  []string        `json:"errors"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("artwork: SteamGridDB's answer: %w", err)
	}
	if !envelope.Success {
		return fmt.Errorf("artwork: SteamGridDB: %s", strings.Join(envelope.Errors, "; "))
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return fmt.Errorf("artwork: SteamGridDB's answer: %w", err)
	}
	return nil
}

// get downloads u. key goes into the Authorization header; leave it empty for
// every host but SteamGridDB's API.
func (c *Client) get(ctx context.Context, u, key string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: time.Minute}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("artwork: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("artwork: %s: %w", req.URL.Host, errNotFound)
	case resp.StatusCode == http.StatusUnauthorized && key != "":
		return nil, ErrBadKey
	case resp.StatusCode == http.StatusTooManyRequests && key != "":
		return nil, ErrLimited
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("artwork: %s answered HTTP %d", req.URL.Host, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("artwork: reading from %s: %w", req.URL.Host, err)
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("artwork: a file on %s is larger than %d MB", req.URL.Host, maxDownload>>20)
	}
	return data, nil
}
