package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// makeArchive builds a release archive the way goreleaser does: the binary
// beside README.md and LICENSE.
func makeArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// fakeGitHub serves one release the way github.com does.
func fakeGitHub(t *testing.T, tag string, archive []byte, sums string) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/o/r/releases/tag/"+tag, http.StatusFound)
	})
	mux.HandleFunc("/o/r/releases/download/"+tag+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sums))
	})
	mux.HandleFunc("/o/r/releases/download/"+tag+"/"+AssetName("amd64"), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLatest(t *testing.T) {
	t.Parallel()

	srv := fakeGitHub(t, "v0.3.0", nil, "")
	tag, err := Source{Repo: srv.URL + "/o/r"}.Latest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v0.3.0" {
		t.Errorf("tag = %q, want v0.3.0", tag)
	}

	_, err = Source{Repo: srv.URL + "/missing"}.Latest(t.Context())
	if err == nil || !strings.Contains(err.Error(), "no latest release") {
		t.Errorf("err = %v, want no latest release", err)
	}
}

func TestDownload(t *testing.T) {
	t.Parallel()

	const binary = "\x7fELF the new gamedrop"
	archive := makeArchive(t, map[string]string{"README.md": "readme", "gamedrop": binary, "LICENSE": "mit"})
	goodSums := fmt.Sprintf("%s  %s\n%s  gamedrop_linux_arm64.tar.gz\n",
		sha(archive), AssetName("amd64"), strings.Repeat("0", 64))

	t.Run("checks out", func(t *testing.T) {
		t.Parallel()

		srv := fakeGitHub(t, "v0.3.0", archive, goodSums)
		got, err := Source{Repo: srv.URL + "/o/r"}.Download(t.Context(), "v0.3.0", "amd64")
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != binary {
			t.Errorf("binary = %q", got)
		}
	})

	t.Run("checksum mismatch", func(t *testing.T) {
		t.Parallel()

		sums := strings.Repeat("a", 64) + "  " + AssetName("amd64") + "\n"
		srv := fakeGitHub(t, "v0.3.0", archive, sums)
		_, err := Source{Repo: srv.URL + "/o/r"}.Download(t.Context(), "v0.3.0", "amd64")
		if err == nil || !strings.Contains(err.Error(), "corrupt") {
			t.Errorf("err = %v, want a corrupt archive", err)
		}
	})

	t.Run("no build for the architecture", func(t *testing.T) {
		t.Parallel()

		srv := fakeGitHub(t, "v0.3.0", archive, goodSums)
		_, err := Source{Repo: srv.URL + "/o/r"}.Download(t.Context(), "v0.3.0", "riscv64")
		if err == nil || !strings.Contains(err.Error(), "no entry for") {
			t.Errorf("err = %v, want no entry", err)
		}
	})

	t.Run("archive without the binary", func(t *testing.T) {
		t.Parallel()

		empty := makeArchive(t, map[string]string{"README.md": "readme"})
		sums := sha(empty) + "  " + AssetName("amd64") + "\n"
		srv := fakeGitHub(t, "v0.3.0", empty, sums)
		_, err := Source{Repo: srv.URL + "/o/r"}.Download(t.Context(), "v0.3.0", "amd64")
		if err == nil || !strings.Contains(err.Error(), "no gamedrop") {
			t.Errorf("err = %v, want no gamedrop in the archive", err)
		}
	})
}

func TestNewer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		current, latest string
		want            bool
	}{
		{"0.1.1", "v0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"0.2.0", "v0.1.9", false},
		{"0.9.0", "v0.10.0", true},
		{"1.0.0", "v0.99.0", false},
		{"0.3.0-rc1", "v0.3.0", true},
		{"0.3.0", "v0.3.0-rc1", false},
		{"0.3.0-rc1", "v0.3.0-rc2", true},
		{"v0.2.1-0.20261216101010-abcdef123456", "v0.2.1", true}, // go install of a commit
	}
	for _, tt := range tests {
		got, err := Newer(tt.current, tt.latest)
		if err != nil {
			t.Errorf("Newer(%q, %q): %v", tt.current, tt.latest, err)
			continue
		}
		if got != tt.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tt.current, tt.latest, got, tt.want)
		}
	}

	if _, err := Newer("dev", "v0.2.0"); err == nil {
		t.Error("dev compared as a version")
	}
}
