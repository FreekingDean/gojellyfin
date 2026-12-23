package stream

import (
	"testing"

	"github.com/google/uuid"

	"github.com/FreekingDean/gojellyfin/internal/items"
)

func TestSourceNamed(t *testing.T) {
	itemID := uuid.New()
	small := &items.MediaSource{ID: uuid.New(), Size: new(int64(10))}
	large := &items.MediaSource{ID: uuid.New(), Size: new(int64(1000))}
	sources := []*items.MediaSource{small, large}

	cases := []struct {
		name    string
		asked   string
		planned *uuid.UUID
		want    *items.MediaSource
	}{
		{"a file's own id is that file", small.ID.String(), nil, small},
		{"the item's id is the file the session was planned", itemID.String(), &small.ID, small},
		{"the item's id with no plan is the best file", itemID.String(), nil, items.BestSource(sources)},
		{"the item's id with a plan for another item is the best file", itemID.String(), new(uuid.New()), items.BestSource(sources)},
		{"an id naming nothing here is nothing", uuid.NewString(), &small.ID, nil},
		{"no id at all is the best file", "", nil, items.BestSource(sources)},
	}

	for _, c := range cases {
		if got := sourceNamed(c.asked, itemID, c.planned, sources); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
