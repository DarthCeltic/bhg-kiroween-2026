package finance

import (
	"strings"
	"testing"
)

func TestValidPlaidItemIDAcceptsOpaqueCaseSensitiveProviderValues(t *testing.T) {
	for _, itemID := range []string{
		"AbC123Qw9",
		"item-synthetic-01",
		"item_synthetic-01",
	} {
		if !ValidPlaidItemID(itemID) {
			t.Errorf("ValidPlaidItemID(%q) = false, want true", itemID)
		}
	}
	for _, itemID := range []string{
		"",
		"bad/item",
		"contains space",
		"a\n",
		strings.Repeat("a", 129),
	} {
		if ValidPlaidItemID(itemID) {
			t.Errorf("ValidPlaidItemID(%q) = true, want false", itemID)
		}
	}
}
