package main

import (
	"strings"
	"testing"
)

func TestNeedsUpdate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		current, latest string
		force           bool
		want            bool
		wantErr         string
	}{
		{name: "older release", current: "0.1.1", latest: "v0.2.0", want: true},
		{name: "same release", current: "0.2.0", latest: "v0.2.0", want: false},
		{name: "go install of the tag", current: "v0.2.0", latest: "v0.2.0", want: false},
		{name: "dev build", current: "dev", latest: "v0.2.0", wantErr: "-force"},
		{name: "dev build forced", current: "dev", latest: "v0.2.0", force: true, want: true},
		{name: "same release forced", current: "0.2.0", latest: "v0.2.0", force: true, want: true},
		{name: "odd tag", current: "0.2.0", latest: "nightly", wantErr: "-force"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := needsUpdate(tt.current, tt.latest, tt.force)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("needsUpdate = %v, want %v", got, tt.want)
			}
		})
	}
}
