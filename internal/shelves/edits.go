package shelves

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/FreekingDean/gojellyfin/internal/items"
)

const editsKey = "shelf-titles"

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

func (s *Service) edits(ctx context.Context) (map[string]Edit, error) {
	stored, err := s.settings.Configuration(ctx, editsKey)
	if err != nil {
		return nil, fmt.Errorf("failed to read the shelves' titles: %w", err)
	}

	edits := map[string]Edit{}
	if stored == nil {
		return edits, nil
	}
	if err := json.Unmarshal(stored, &edits); err != nil {
		return nil, fmt.Errorf("failed to read the shelves' titles: %w", err)
	}

	return edits, nil
}

func (s *Service) Edits(ctx context.Context, slug string, userID uuid.UUID) (Edited, error) {
	entry, found := definitionFor(slug)
	if !found {
		return Edited{}, fmt.Errorf("%w: %q", ErrUnknown, slug)
	}

	edits, err := s.edits(ctx)
	if err != nil {
		return Edited{}, err
	}
	edit := edits[slug]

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

	edits, err := s.edits(ctx)
	if err != nil {
		return err
	}

	added := distinct(edit.Added)
	removed := slices.DeleteFunc(distinct(edit.Removed), func(id uuid.UUID) bool { return slices.Contains(added, id) })
	if len(added) == 0 && len(removed) == 0 {
		delete(edits, slug)
	} else {
		edits[slug] = Edit{Added: added, Removed: removed}
	}

	value, err := json.Marshal(edits)
	if err != nil {
		return err
	}

	return s.settings.SetConfiguration(ctx, editsKey, value)
}

func (s *Service) edited(ctx context.Context, shelf Shelf, limit int, listed func(limit int) ([]items.Latest, error)) ([]items.Latest, error) {
	edits, err := s.edits(ctx)
	if err != nil {
		return nil, err
	}
	edit := edits[shelf.Slug]

	latest, err := listed(limit + len(edit.Removed) + len(edit.Added))
	if err != nil {
		return nil, err
	}
	added, err := s.catalogue.ItemsByIDs(ctx, shelf.query.Viewer, edit.Added)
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
		if slices.Contains(edit.Removed, entry.Item.ID) || slices.Contains(edit.Added, entry.Item.ID) {
			continue
		}
		shown = append(shown, entry)
	}

	return shown, nil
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
