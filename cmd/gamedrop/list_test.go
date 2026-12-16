package main

import "testing"

func TestListName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		patches int
		width   int
		want    string
	}{
		{"Torchlight II", 0, 28, "Torchlight II"},
		{"Torchlight II", 3, 28, "Torchlight II +3"},
		// The count survives; the name gives way.
		{"The Witcher 3: Wild Hunt GOTY", 12, 20, "The Witcher 3: … +12"},
		{"A very long game name indeed", 0, 10, "A very lo…"},
	}
	for _, tt := range tests {
		if got := listName(tt.name, tt.patches, tt.width); got != tt.want {
			t.Errorf("listName(%q, %d, %d) = %q, want %q", tt.name, tt.patches, tt.width, got, tt.want)
		}
		if n := len([]rune(listName(tt.name, tt.patches, tt.width))); n > tt.width {
			t.Errorf("listName(%q, %d, %d) is %d runes wide, over the column", tt.name, tt.patches, tt.width, n)
		}
	}
}
