package handlers

import (
	"slices"
	"testing"

	"fb-multipage-crm/internal/config"
)

func TestFacebookPublishingScope(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		h := NewAuthHandler(nil, &config.Config{FacebookPublishingEnabled: enabled})
		if got := slices.Contains(h.FBOAuth.Scopes, "pages_manage_posts"); got != enabled {
			t.Fatalf("pages_manage_posts = %v, want %v", got, enabled)
		}
		if !slices.Contains(h.FBOAuth.Scopes, "pages_messaging") {
			t.Fatal("mất quyền Messenger hiện có")
		}
	}
}
