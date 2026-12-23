package items

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
	usermodel "github.com/FreekingDean/gojellyfin/internal/store/user"
)

type playlistSeed struct {
	name    string
	owner   uuid.UUID
	open    bool
	shared  []uuid.UUID
	entries []uuid.UUID
}

func (f *fixture) user(t *testing.T, name string) uuid.UUID {
	t.Helper()

	record, err := f.client.User.Create().
		SetName(name).
		SetUsername(t.Name() + "-" + name + "-" + uuid.NewString()).
		SetPasswordHash("hash").
		Save(context.Background())
	if err != nil {
		t.Fatalf("failed to create %s: %v", name, err)
	}
	t.Cleanup(func() {
		if _, err := f.client.User.Delete().Where(usermodel.ID(record.ID)).Exec(context.Background()); err != nil {
			t.Errorf("failed to delete %s: %v", name, err)
		}
	})

	return record.ID
}

func (f *fixture) playlist(t *testing.T, seed playlistSeed) uuid.UUID {
	t.Helper()

	ctx := context.Background()
	item, err := f.client.Item.Create().
		SetKind(itemmodel.KindPlaylist).
		SetName(seed.name).
		SetSortName(seed.name).
		Save(ctx)
	if err != nil {
		t.Fatalf("failed to create %q: %v", seed.name, err)
	}
	t.Cleanup(func() {
		if err := f.client.Item.DeleteOneID(item.ID).Exec(context.Background()); err != nil {
			t.Errorf("failed to delete %q: %v", seed.name, err)
		}
	})

	playlist, err := f.client.Playlist.Create().
		SetItemID(item.ID).
		SetOwnerID(seed.owner).
		SetOpenAccess(seed.open).
		Save(ctx)
	if err != nil {
		t.Fatalf("failed to create the playlist %q: %v", seed.name, err)
	}
	for order, entry := range seed.entries {
		if err := f.client.PlaylistEntry.Create().
			SetPlaylistID(playlist.ID).
			SetItemID(entry).
			SetSortOrder(int32(order)).
			Exec(ctx); err != nil {
			t.Fatalf("failed to add to %q: %v", seed.name, err)
		}
	}
	for _, user := range seed.shared {
		if err := f.client.PlaylistShare.Create().SetPlaylistID(playlist.ID).SetUserID(user).SetCanEdit(false).Exec(ctx); err != nil {
			t.Fatalf("failed to share %q: %v", seed.name, err)
		}
	}

	return item.ID
}

func (f *fixture) playlistNames(t *testing.T, query ItemQuery) []string {
	t.Helper()

	query.Viewer = Viewer{Libraries: []uuid.UUID{f.libraryID}}
	query.Kinds = []Kind{itemmodel.KindPlaylist}
	records, _, err := f.service.QueryItems(context.Background(), query)
	if err != nil {
		t.Fatalf("failed to query the playlists: %v", err)
	}

	found := make([]string, 0, len(records))
	for _, record := range records {
		found = append(found, record.Name)
	}
	slices.Sort(found)

	return found
}

func TestService_QueryItemsPlaylists(t *testing.T) {
	fixture := newFixture(t)
	elsewhere := newFixture(t)

	owner, guest, stranger := fixture.user(t, "owner"), fixture.user(t, "guest"), fixture.user(t, "stranger")
	film := fixture.add(t, seed{kind: itemmodel.KindMovie, name: "Film"})
	other := elsewhere.add(t, seed{kind: itemmodel.KindMovie, name: "Other"})

	seeded := []uuid.UUID{
		fixture.playlist(t, playlistSeed{name: "Mine", owner: owner, entries: []uuid.UUID{film}}),
		fixture.playlist(t, playlistSeed{name: "Shared", owner: stranger, shared: []uuid.UUID{owner}, entries: []uuid.UUID{film}}),
		fixture.playlist(t, playlistSeed{name: "Open", owner: stranger, open: true, entries: []uuid.UUID{other}}),
		fixture.playlist(t, playlistSeed{name: "Private", owner: stranger, entries: []uuid.UUID{film}}),
	}

	cases := []struct {
		name  string
		query ItemQuery
		want  []string
	}{
		{"a user sees what they own, what is shared and what is open", ItemQuery{User: owner}, []string{"Mine", "Open", "Shared"}},
		{"a guest sees only what is open", ItemQuery{User: guest}, []string{"Open"}},
		{"a library lists the playlists holding its titles", ItemQuery{User: owner, PlaylistsFrom: &fixture.libraryID}, []string{"Mine", "Shared"}},
		{"another library lists the ones holding its own", ItemQuery{User: owner, PlaylistsFrom: &elsewhere.libraryID}, []string{"Open"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.query.IDs = seeded
			if got := fixture.playlistNames(t, tc.query); !slices.Equal(got, tc.want) {
				t.Errorf("playlists = %v, want %v", got, tc.want)
			}
		})
	}
}
