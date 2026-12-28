package artwork

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// StorePage is a game's page in the Steam store, with its library pictures.
type StorePage struct {
	AppID  int
	images map[Kind][]string
}

// StorePage finds the game in the Steam store; nil when the store has no
// pictures of it.
//
// The appid comes from SteamGridDB rather than from the store's own search,
// which goes by name, mixes up namesakes and leaves out games no longer sold:
// searching for The Outer Worlds finds only its sequel and a re-release.
func (c *Client) StorePage(ctx context.Context, g Game) (*StorePage, error) {
	var known struct {
		Platforms struct {
			Steam []struct {
				ID string `json:"id"`
			} `json:"steam"`
		} `json:"external_platform_data"`
	}
	err := c.gridDBGet(ctx, "/games/id/"+strconv.Itoa(g.ID), url.Values{"platformdata": {"steam"}}, &known)
	if err != nil {
		return nil, err
	}
	for _, app := range known.Platforms.Steam {
		appID, err := strconv.Atoi(app.ID)
		if err != nil {
			continue
		}
		page, err := c.storeImages(ctx, appID)
		if err != nil {
			return nil, err
		}
		if page != nil {
			return page, nil
		}
	}
	return nil, nil
}

// storeImages asks the store for the pictures' addresses; nil when it has none.
// They cannot be built from the appid: newer games keep theirs under a hash.
func (c *Client) storeImages(ctx context.Context, appID int) (*StorePage, error) {
	input, err := json.Marshal(map[string]any{
		"ids":          []map[string]int{{"appid": appID}},
		"context":      map[string]string{"language": "english", "country_code": "US"},
		"data_request": map[string]bool{"include_assets": true},
	})
	if err != nil {
		return nil, err
	}
	body, err := c.get(ctx, c.items+"?"+url.Values{"input_json": {string(input)}}.Encode(), "")
	if err != nil {
		return nil, err
	}
	var answer struct {
		Response struct {
			Items []struct {
				Assets struct {
					Format    string `json:"asset_url_format"`
					Header    string `json:"header"`
					Header2x  string `json:"header_2x"`
					Capsule   string `json:"library_capsule"`
					Capsule2x string `json:"library_capsule_2x"`
					Hero      string `json:"library_hero"`
					Hero2x    string `json:"library_hero_2x"`
				} `json:"assets"`
			} `json:"store_items"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("artwork: the Steam store's answer: %w", err)
	}

	if len(answer.Response.Items) == 0 {
		return nil, nil
	}
	a := answer.Response.Items[0].Assets
	if !strings.Contains(a.Format, "${FILENAME}") {
		return nil, nil
	}
	page := &StorePage{AppID: appID, images: map[Kind][]string{}}
	add := func(k Kind, files ...string) {
		for _, f := range files {
			if f != "" {
				page.images[k] = append(page.images[k], c.assets+strings.Replace(a.Format, "${FILENAME}", f, 1))
			}
		}
	}
	add(Capsule, a.Capsule2x, a.Capsule)
	add(Wide, a.Header2x, a.Header)
	add(Hero, a.Hero2x, a.Hero)
	// The answer does not list the logo; older games have it under this name.
	add(Logo, "logo.png")
	return page, nil
}
