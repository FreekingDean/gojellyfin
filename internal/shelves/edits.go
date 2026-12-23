package shelves

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/google/uuid"

	"github.com/FreekingDean/gojellyfin/internal/items"
	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
)

const (
	editsPrefix = "shelf-titles/"
	latestLimit = 20
)

var errProvider = errors.New("the provider's list could not be read")

type Edit struct {
	Added   []uuid.UUID `json:"added"`
	Removed []uuid.UUID `json:"removed"`
}

type Picked struct {
	ID      uuid.UUID
	Name    string
	Year    *int32
	Series  string
	Season  *int32
	Episode *int32
}

type Edited struct {
	Shown   []Picked
	Added   []Picked
	Removed []Picked
}

func (s *Service) edit(ctx context.Context, slug string) (Edit, error) {
	stored, err := s.settings.Configuration(ctx, editsPrefix+slug)
	if err != nil {
		return Edit{}, fmt.Errorf("failed to read the titles of the %s shelf: %w", slug, err)
	}

	var edit Edit
	if stored == nil {
		return edit, nil
	}
	if err := json.Unmarshal(stored, &edit); err != nil {
		return Edit{}, fmt.Errorf("failed to read the titles of the %s shelf: %w", slug, err)
	}

	return edit, nil
}

func (s *Service) Edits(ctx context.Context, slug string, userID uuid.UUID) (Edited, error) {
	entry, found := definitionFor(slug)
	if !found {
		return Edited{}, fmt.Errorf("%w: %q", ErrUnknown, slug)
	}

	edit, err := s.edit(ctx, slug)
	if err != nil {
		return Edited{}, err
	}

	shelf, _, err := s.resolve(ctx, entry, items.Everyone, userID)
	if err != nil {
		return Edited{}, err
	}
	latest, err := s.Latest(ctx, shelf, editedLimit, false)
	if err != nil {
		return Edited{}, err
	}

	named, err := s.catalogue.ItemsByIDs(ctx, items.Everyone, slices.Concat(edit.Added, edit.Removed))
	if err != nil {
		return Edited{}, err
	}

	records := make([]*items.Item, 0, len(latest)+len(named))
	for _, entry := range latest {
		records = append(records, entry.Item)
	}
	records = append(records, held(named, edit.Added)...)
	records = append(records, held(named, edit.Removed)...)
	series, err := s.seriesOf(ctx, records)
	if err != nil {
		return Edited{}, err
	}

	return Edited{
		Shown:   picked(series, records[:len(latest)]),
		Added:   picked(series, held(named, edit.Added)),
		Removed: picked(series, held(named, edit.Removed)),
	}, nil
}

func (s *Service) seriesOf(ctx context.Context, records []*items.Item) (map[uuid.UUID]string, error) {
	seasons, err := s.catalogue.ItemsByIDs(ctx, items.Everyone, episodeParents(records))
	if err != nil {
		return nil, err
	}
	seasonList := make([]*items.Item, 0, len(seasons))
	for _, season := range seasons {
		seasonList = append(seasonList, season)
	}
	shows, err := s.catalogue.ItemsByIDs(ctx, items.Everyone, parents(seasonList))
	if err != nil {
		return nil, err
	}

	names := make(map[uuid.UUID]string, len(records))
	for _, record := range records {
		if record.Kind != itemmodel.KindEpisode || record.ParentID == nil {
			continue
		}
		if season, ok := seasons[*record.ParentID]; ok && season.ParentID != nil {
			if show, ok := shows[*season.ParentID]; ok {
				names[record.ID] = show.Name
			}
		}
	}

	return names, nil
}

func episodeParents(records []*items.Item) []uuid.UUID {
	episodes := slices.DeleteFunc(slices.Clone(records), func(record *items.Item) bool { return record.Kind != itemmodel.KindEpisode })

	return parents(episodes)
}

func parents(records []*items.Item) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(records))
	for _, record := range records {
		if record.ParentID != nil {
			ids = append(ids, *record.ParentID)
		}
	}

	return distinct(ids)
}

const editedLimit = 50

func (s *Service) SaveEdit(ctx context.Context, slug string, edit Edit) error {
	if _, found := definitionFor(slug); !found {
		return fmt.Errorf("%w: %q", ErrUnknown, slug)
	}

	added := distinct(edit.Added)
	removed := slices.DeleteFunc(distinct(edit.Removed), func(id uuid.UUID) bool { return slices.Contains(added, id) })

	value, err := json.Marshal(Edit{Added: added, Removed: removed})
	if err != nil {
		return err
	}

	return s.settings.SetConfiguration(ctx, editsPrefix+slug, value)
}

func (s *Service) edited(ctx context.Context, shelf Shelf, limit int, listed func(limit int) ([]items.Latest, error)) ([]items.Latest, error) {
	if limit <= 0 {
		limit = latestLimit
	}

	edit, err := s.edit(ctx, shelf.Slug)
	if err != nil {
		return nil, err
	}

	latest, err := listed(limit + len(edit.Removed) + len(edit.Added))
	if errors.Is(err, errProvider) {
		log.Printf("shelves: %s shows only its pinned titles, %v", shelf.Slug, err)
	} else if err != nil {
		return nil, err
	}

	added, err := s.catalogue.ItemsByIDs(ctx, shelf.query.Viewer, edit.Added)
	if err != nil {
		return nil, err
	}
	groups, err := s.groups(ctx, latest)
	if err != nil {
		return nil, err
	}

	shown := make([]items.Latest, 0, limit)
	for _, id := range edit.Added {
		if record, found := added[id]; found && len(shown) < limit {
			shown = append(shown, items.Latest{Item: record})
		}
	}
	for _, entry := range latest {
		if len(shown) == limit {
			break
		}
		group := groups[entry.Item.ID]
		if slices.ContainsFunc(group, func(id uuid.UUID) bool { return slices.Contains(edit.Removed, id) || slices.Contains(edit.Added, id) }) {
			continue
		}
		shown = append(shown, entry)
	}

	return shown, nil
}

func (s *Service) groups(ctx context.Context, latest []items.Latest) (map[uuid.UUID][]uuid.UUID, error) {
	records := make([]*items.Item, 0, len(latest))
	for _, entry := range latest {
		records = append(records, entry.Item)
	}
	seasons, err := s.catalogue.ItemsByIDs(ctx, items.Everyone, episodeParents(records))
	if err != nil {
		return nil, err
	}

	groups := make(map[uuid.UUID][]uuid.UUID, len(latest))
	for _, entry := range latest {
		group := []uuid.UUID{entry.Item.ID}
		if entry.Item.ParentID != nil {
			if season, found := seasons[*entry.Item.ParentID]; found && season.ParentID != nil {
				group = append(group, *season.ParentID)
			}
		}
		groups[entry.Item.ID] = group
	}

	return groups, nil
}

func definitionFor(slug string) (definition, bool) {
	index := slices.IndexFunc(definitions, func(entry definition) bool { return entry.slug == slug })
	if index < 0 {
		return definition{}, false
	}

	return definitions[index], true
}

func distinct(ids []uuid.UUID) []uuid.UUID {
	kept := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(kept, id) {
			kept = append(kept, id)
		}
	}

	return kept
}

func picked(series map[uuid.UUID]string, records []*items.Item) []Picked {
	titles := make([]Picked, len(records))
	for index, record := range records {
		titles[index] = Picked{ID: record.ID, Name: record.Name, Year: record.ProductionYear}
		if record.Kind == itemmodel.KindEpisode {
			titles[index].Series = series[record.ID]
			titles[index].Season = record.ParentIndexNumber
			titles[index].Episode = record.IndexNumber
		}
	}

	return titles
}

func held(named map[uuid.UUID]*items.Item, ids []uuid.UUID) []*items.Item {
	records := make([]*items.Item, 0, len(ids))
	for _, id := range ids {
		if record, ok := named[id]; ok {
			records = append(records, record)
		}
	}

	return records
}
