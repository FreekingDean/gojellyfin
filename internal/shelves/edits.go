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
	ID   uuid.UUID
	Name string
	Year *int32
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

	shown := make([]Picked, 0, len(latest))
	for _, entry := range latest {
		shown = append(shown, picked(entry.Item))
	}

	return Edited{Shown: shown, Added: pickedFrom(named, edit.Added), Removed: pickedFrom(named, edit.Removed)}, nil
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
	seasons := make([]uuid.UUID, 0, len(latest))
	for _, entry := range latest {
		if entry.Item.Kind == itemmodel.KindEpisode && entry.Item.ParentID != nil {
			seasons = append(seasons, *entry.Item.ParentID)
		}
	}
	parents, err := s.catalogue.ItemsByIDs(ctx, items.Everyone, seasons)
	if err != nil {
		return nil, err
	}

	groups := make(map[uuid.UUID][]uuid.UUID, len(latest))
	for _, entry := range latest {
		group := []uuid.UUID{entry.Item.ID}
		if entry.Item.ParentID != nil {
			if season, found := parents[*entry.Item.ParentID]; found && season.ParentID != nil {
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

func picked(record *items.Item) Picked {
	return Picked{ID: record.ID, Name: record.Name, Year: record.ProductionYear}
}

func pickedFrom(named map[uuid.UUID]*items.Item, ids []uuid.UUID) []Picked {
	found := make([]Picked, 0, len(ids))
	for _, id := range ids {
		if record, ok := named[id]; ok {
			found = append(found, picked(record))
		}
	}

	return found
}
