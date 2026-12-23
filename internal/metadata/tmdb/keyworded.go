package tmdb

import (
	"context"
	"fmt"
	"strconv"

	"github.com/FreekingDean/gojellyfin/internal/items"
	"github.com/FreekingDean/gojellyfin/internal/observability/tracing"
	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
)

func (c *Client) Keyworded(ctx context.Context, kind items.Kind, keyword int, page int) ([]items.Metadata, error) {
	ctx, span := tracing.Start(ctx, "tmdb Keyworded")
	defer span.End()

	if kind != itemmodel.KindMovie && kind != itemmodel.KindSeries {
		return nil, fmt.Errorf("tmdb: nothing is discovered as %s", kind)
	}
	if err := c.ready(ctx); err != nil {
		return nil, err
	}

	found, err := c.discovered(kind, map[string]string{
		"with_keywords": strconv.Itoa(keyword),
		"sort_by":       "vote_count.desc",
		"page":          strconv.Itoa(page),
	})
	if err != nil {
		return nil, err
	}

	base := c.images(ctx)
	titles := make([]items.Metadata, 0, len(found))
	for _, title := range found {
		titles = append(titles, summary(base, title))
	}

	return titles, nil
}

func (c *Client) discovered(kind items.Kind, options map[string]string) ([]listed, error) {
	if kind == itemmodel.KindSeries {
		shows, err := c.api.GetDiscoverTV(options)
		if err != nil {
			return nil, err
		}

		return showsListed(shows.Results), nil
	}

	movies, err := c.api.GetDiscoverMovie(options)
	if err != nil {
		return nil, err
	}

	return moviesListed(movies.Results), nil
}
