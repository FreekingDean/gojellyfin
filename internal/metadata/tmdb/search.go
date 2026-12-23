package tmdb

import (
	"context"
	"fmt"

	gotmdb "github.com/cyruzin/golang-tmdb"

	"github.com/FreekingDean/gojellyfin/internal/items"
	"github.com/FreekingDean/gojellyfin/internal/observability/tracing"
	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
)

func (c *Client) Search(ctx context.Context, kind items.Kind, term string) ([]items.Metadata, error) {
	ctx, span := tracing.Start(ctx, "tmdb Search")
	defer span.End()

	if kind != itemmodel.KindMovie && kind != itemmodel.KindSeries {
		return nil, fmt.Errorf("tmdb: nothing is searched for as %s", kind)
	}
	if err := c.ready(ctx); err != nil {
		return nil, err
	}

	found, err := c.matching(kind, term)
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

func (c *Client) matching(kind items.Kind, term string) ([]listed, error) {
	if kind == itemmodel.KindSeries {
		shows, err := c.api.GetSearchTVShow(term, nil)
		if err != nil {
			return nil, err
		}

		return showsListed(shows.Results), nil
	}

	movies, err := c.api.GetSearchMovies(term, nil)
	if err != nil {
		return nil, err
	}

	return moviesListed(movies.Results), nil
}

func showsListed(results []gotmdb.TVShowResult) []listed {
	found := make([]listed, 0, len(results))
	for _, result := range results {
		found = append(found, listed{
			id:       result.ID,
			name:     result.Name,
			overview: result.Overview,
			released: result.FirstAirDate,
			score:    result.VoteAverage,
			poster:   result.PosterPath,
			backdrop: result.BackdropPath,
		})
	}

	return found
}

func moviesListed(results []gotmdb.MovieResult) []listed {
	found := make([]listed, 0, len(results))
	for _, result := range results {
		found = append(found, listed{
			id:       result.ID,
			name:     result.Title,
			overview: result.Overview,
			released: result.ReleaseDate,
			score:    result.VoteAverage,
			poster:   result.PosterPath,
			backdrop: result.BackdropPath,
		})
	}

	return found
}
