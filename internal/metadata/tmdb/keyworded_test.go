package tmdb

import (
	"context"
	"slices"
	"testing"

	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
)

func TestClient_Keyworded(t *testing.T) {
	ctx := context.Background()

	t.Run("movies are discovered by the keyword, a page at a time", func(t *testing.T) {
		stubbing := newStub(t)
		titles, err := stubbing.client.Keyworded(ctx, itemmodel.KindMovie, 1000, 2)
		if err != nil {
			t.Fatalf("failed to discover by keyword: %v", err)
		}
		if len(titles) != 2 || *titles[0].Name != "The Matrix" {
			t.Fatalf("titles = %+v", titles)
		}
		if !slices.Contains(stubbing.requests(), "/3/discover/movie") || !slices.Contains(stubbing.keywordPages(), "1000 2") {
			t.Errorf("asked = %v with %v, want the keyword's second page of movies", stubbing.requests(), stubbing.keywordPages())
		}
	})

	t.Run("a series is discovered from the tv list", func(t *testing.T) {
		titles, err := stub(t).Keyworded(ctx, itemmodel.KindSeries, 1000, 1)
		if err != nil {
			t.Fatalf("failed to discover by keyword: %v", err)
		}
		if len(titles) != 1 || *titles[0].Name != "Breaking Bad" {
			t.Fatalf("titles = %+v", titles)
		}
	})

	t.Run("an episode is refused before a request", func(t *testing.T) {
		stubbing := newStub(t)
		if _, err := stubbing.client.Keyworded(ctx, itemmodel.KindEpisode, 1000, 1); err == nil {
			t.Error("episodes were discovered")
		}
		if asked := stubbing.requests(); len(asked) != 0 {
			t.Errorf("asked = %v, want nothing", asked)
		}
	})
}
