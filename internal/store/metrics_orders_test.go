package store

import (
	"strings"
	"testing"

	"github.com/mataicurzon/cafe-contigo/internal/database"
)

func TestBuildOrderSummaryBoundsUnicodeAndKeepsSafeSuffix(t *testing.T) {
	items := []database.ListComplicatedOrderSummaryItemsRow{
		{MenuItemName: "  " + strings.Repeat("猫", 200) + "\n", Quantity: 2},
	}
	summary := buildOrderSummary(items, 3, true)
	if len([]rune(summary)) > maxOrderSummaryCharacters {
		t.Fatalf("summary has %d characters, want at most %d", len([]rune(summary)), maxOrderSummaryCharacters)
	}
	if !strings.HasPrefix(summary, "2× 猫") || !strings.HasSuffix(summary, "… · 3 choices · special note") {
		t.Fatalf("truncated summary lost item or safe suffix: %q", summary)
	}
	if strings.ContainsAny(summary, "\n\r\t") {
		t.Fatalf("summary contains control whitespace: %q", summary)
	}
}
