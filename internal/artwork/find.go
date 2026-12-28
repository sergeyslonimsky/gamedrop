package artwork

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
)

// maxAttempts is how many pictures of one source are tried before moving on.
const maxAttempts = 3

// Where a picture came from, as shown to the user.
const (
	sourceStore    = "official, Steam store"
	sourceOfficial = "official, SteamGridDB"
	sourceAny      = "SteamGridDB"
)

// ErrNone reports that no source has a picture of this kind.
var ErrNone = errors.New("none found")

// Find downloads the best picture of one kind: an official one if there is any,
// otherwise the first in SteamGridDB's own ranking. page may be nil.
func (c *Client) Find(ctx context.Context, g Game, page *StorePage, k Kind) (Picture, error) {
	type source struct {
		name string
		urls func() ([]string, error)
	}
	gridDB := func(style string) func() ([]string, error) {
		return func() ([]string, error) { return c.images(ctx, g.ID, k, style) }
	}

	var sources []source
	if k == Logo || k == Icon {
		// The only two kinds SteamGridDB has an official style for.
		sources = append(sources, source{sourceOfficial, gridDB("official")})
	}
	if page != nil {
		sources = append(sources, source{sourceStore, func() ([]string, error) { return page.images[k], nil }})
	}
	sources = append(sources, source{sourceAny, gridDB("")})

	var lastErr error
	for _, s := range sources {
		urls, err := s.urls()
		if err != nil {
			return Picture{}, err
		}
		if k == Icon {
			preferPNG(urls)
		}
		for _, u := range urls[:min(len(urls), maxAttempts)] {
			p, err := c.download(ctx, u, k)
			if err == nil {
				p.Source = s.name
				return p, nil
			}
			if ctx.Err() != nil {
				return Picture{}, ctx.Err()
			}
			if !errors.Is(err, errNotFound) {
				lastErr = err
			}
		}
	}
	if lastErr != nil {
		return Picture{}, lastErr
	}
	return Picture{}, ErrNone
}

func (c *Client) download(ctx context.Context, u string, k Kind) (Picture, error) {
	data, err := c.get(ctx, u, "")
	if err != nil {
		return Picture{}, err
	}
	ext, err := extensionOf(data, k)
	if err != nil {
		return Picture{}, fmt.Errorf("artwork: %s: %w", u, err)
	}
	return Picture{Data: data, Ext: ext}, nil
}

// preferPNG moves PNG icons ahead of ICO ones, keeping the order otherwise.
func preferPNG(urls []string) {
	rank := func(raw string) int {
		if u, err := url.Parse(raw); err == nil && strings.EqualFold(path.Ext(u.Path), ".png") {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(urls, func(a, b string) int { return rank(a) - rank(b) })
}
