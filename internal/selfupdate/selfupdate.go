// Package selfupdate replaces the running gamedrop with the newest release from
// GitHub.
//
// It talks to github.com itself, not to the API: the newest release is where
// /releases/latest redirects, and the files are release assets with fixed
// names. No token, no JSON, and no API rate limit to run into.
package selfupdate

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// DefaultRepo is where releases come from.
const DefaultRepo = "https://github.com/sergeyslonimsky/gamedrop"

// binaryName is the file inside the release archive.
const binaryName = "gamedrop"

// maxDownload caps what is read from the network: the archive is a few
// megabytes, so anything near this is not a gamedrop release.
const maxDownload = 100 << 20

// Source is a GitHub repository with releases built by goreleaser.
type Source struct {
	// Repo is the repository's web URL, without a trailing slash.
	Repo string
	// Client does the requests; nil means one with a sane timeout.
	Client *http.Client
}

// New returns the source gamedrop's own releases come from.
func New() Source {
	return Source{Repo: DefaultRepo}
}

func (s Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

// Latest returns the tag of the newest release, such as "v0.2.0".
//
// GitHub answers /releases/latest with a redirect to /releases/tag/<tag>; the
// redirect is read rather than followed.
func (s Source) Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.Repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	c := *s.client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	resp, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("selfupdate: asking for the latest release: %w", err)
	}
	_ = resp.Body.Close() // a HEAD response has no body worth an error

	loc := resp.Header.Get("Location")
	if resp.StatusCode < 300 || resp.StatusCode >= 400 || loc == "" {
		return "", fmt.Errorf("selfupdate: no latest release at %s (HTTP %d)", s.Repo, resp.StatusCode)
	}
	u, err := url.Parse(loc)
	if err != nil {
		return "", fmt.Errorf("selfupdate: odd redirect %q: %w", loc, err)
	}
	dir, tag := path.Split(u.Path)
	if !strings.HasSuffix(dir, "/releases/tag/") || tag == "" {
		return "", fmt.Errorf("selfupdate: odd redirect %q: expected …/releases/tag/<tag>", loc)
	}
	return tag, nil
}

// AssetName is the archive goreleaser builds for an architecture.
func AssetName(goarch string) string {
	return fmt.Sprintf("%s_linux_%s.tar.gz", binaryName, goarch)
}

// Download fetches the binary of release tag for goarch and returns its bytes,
// after checking the archive against the release's checksums.txt.
//
// The tag is pinned rather than going through /releases/latest/download: a
// release published between the two requests would otherwise pair one
// version's checksums with another's archive.
func (s Source) Download(ctx context.Context, tag, goarch string) ([]byte, error) {
	asset := AssetName(goarch)
	base := s.Repo + "/releases/download/" + url.PathEscape(tag) + "/"

	sums, err := s.get(ctx, base+"checksums.txt")
	if err != nil {
		return nil, err
	}
	want, err := checksumFor(sums, asset)
	if err != nil {
		return nil, err
	}

	archive, err := s.get(ctx, base+asset)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, fmt.Errorf("selfupdate: %s is corrupt: sha256 %s, checksums.txt says %s", asset, got, want)
	}
	return extract(archive)
}

func (s Source) get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: downloading %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("selfupdate: downloading %s: HTTP %d", u, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("selfupdate: downloading %s: %w", u, err)
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("selfupdate: %s is larger than %d MB — not a gamedrop release", u, maxDownload>>20)
	}
	return data, nil
}

// checksumFor finds a file's sha256 in a checksums.txt: "<hex>  <name>" lines.
func checksumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("selfupdate: checksums.txt has no entry for %s — no build for this architecture?", name)
}

// extract pulls the binary out of a release archive.
func extract(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("selfupdate: the archive: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("selfupdate: the archive has no %s in it", binaryName)
		}
		if err != nil {
			return nil, fmt.Errorf("selfupdate: the archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg || path.Clean(h.Name) != binaryName {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxDownload+1))
		if err != nil {
			return nil, fmt.Errorf("selfupdate: the archive: %w", err)
		}
		if len(data) > maxDownload || len(data) == 0 {
			return nil, fmt.Errorf("selfupdate: %s in the archive has an odd size: %d bytes", binaryName, len(data))
		}
		return data, nil
	}
}

// Newer reports whether release version latest is newer than current. Both may
// carry a leading v. A pre-release (v1.2.0-rc1) is older than its release.
func Newer(current, latest string) (bool, error) {
	c, err := parse(current)
	if err != nil {
		return false, err
	}
	l, err := parse(latest)
	if err != nil {
		return false, err
	}
	for i := range c.nums {
		if l.nums[i] != c.nums[i] {
			return l.nums[i] > c.nums[i], nil
		}
	}
	switch {
	case c.pre == l.pre:
		return false, nil
	case l.pre == "":
		return true, nil // the release after its own pre-release
	case c.pre == "":
		return false, nil
	default:
		return l.pre > c.pre, nil
	}
}

type version struct {
	nums [3]int
	pre  string
}

func parse(s string) (version, error) {
	var v version
	core, pre, _ := strings.Cut(strings.TrimPrefix(s, "v"), "-")
	core, _, _ = strings.Cut(core, "+") // build metadata does not order
	v.pre = pre
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("selfupdate: %q is not a version like 1.2.3", s)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, fmt.Errorf("selfupdate: %q is not a version like 1.2.3", s)
		}
		v.nums[i] = n
	}
	return v, nil
}
