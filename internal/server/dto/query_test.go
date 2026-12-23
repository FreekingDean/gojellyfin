package dto

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/FreekingDean/gojellyfin/internal/items"
	"github.com/FreekingDean/gojellyfin/internal/libraries"
	"github.com/FreekingDean/gojellyfin/internal/server/api"
	"github.com/FreekingDean/gojellyfin/internal/server/apiutil"
	librarymodel "github.com/FreekingDean/gojellyfin/internal/store/library"
	"github.com/FreekingDean/gojellyfin/internal/storetest"
)

func TestFilter(t *testing.T) {
	user := uuid.New()

	for _, test := range []struct {
		name   string
		params api.GetItemsParams
		want   items.ItemQuery
	}{
		{
			name:   "the favourites tab asks by filter",
			params: api.GetItemsParams{Filters: &[]api.ItemFilter{api.ItemFilterIsFavorite}},
			want:   items.ItemQuery{User: user, Favorite: apiutil.Ptr(true)},
		},
		{
			name:   "unplayed and resumable ride together",
			params: api.GetItemsParams{Filters: &[]api.ItemFilter{api.ItemFilterIsUnplayed, api.ItemFilterIsResumable}},
			want:   items.ItemQuery{User: user, Played: apiutil.Ptr(false), Resumable: true},
		},
		{
			name:   "the boolean parameters are read too",
			params: api.GetItemsParams{IsPlayed: apiutil.Ptr(true), IsFavorite: apiutil.Ptr(false)},
			want:   items.ItemQuery{User: user, Played: apiutil.Ptr(true), Favorite: apiutil.Ptr(false)},
		},
		{
			name:   "not folder narrows to what plays",
			params: api.GetItemsParams{Filters: &[]api.ItemFilter{api.ItemFilterIsNotFolder}},
			want:   items.ItemQuery{User: user, Folder: apiutil.Ptr(false)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var got items.ItemQuery
			filter(&got, user, test.params)

			if got.User != test.want.User ||
				apiutil.Deref(got.Played) != apiutil.Deref(test.want.Played) || (got.Played == nil) != (test.want.Played == nil) ||
				apiutil.Deref(got.Favorite) != apiutil.Deref(test.want.Favorite) || (got.Favorite == nil) != (test.want.Favorite == nil) ||
				apiutil.Deref(got.Folder) != apiutil.Deref(test.want.Folder) || (got.Folder == nil) != (test.want.Folder == nil) ||
				got.Resumable != test.want.Resumable {
				t.Errorf("query = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestItemQuery_Parent(t *testing.T) {
	client := storetest.Client(t)
	library := storetest.Library(t, client, librarymodel.CollectionTypeMovies)
	collections := libraries.New(client)
	other := uuid.New()
	playlists := &[]api.BaseItemKind{api.BaseItemKindPlaylist}

	for _, test := range []struct {
		name      string
		params    api.GetItemsParams
		playlists *uuid.UUID
		library   *uuid.UUID
		parent    *uuid.UUID
	}{
		{
			name:      "a library's playlists tab asks for the playlists holding its titles",
			params:    api.GetItemsParams{ParentId: &library.ID, IncludeItemTypes: playlists, Recursive: apiutil.Ptr(true)},
			playlists: &library.ID,
		},
		{
			name:    "a library asked for its titles stays a library",
			params:  api.GetItemsParams{ParentId: &library.ID, IncludeItemTypes: &[]api.BaseItemKind{api.BaseItemKindMovie}, Recursive: apiutil.Ptr(true)},
			library: &library.ID,
		},
		{
			name:    "playlists beside another kind stay a library",
			params:  api.GetItemsParams{ParentId: &library.ID, IncludeItemTypes: &[]api.BaseItemKind{api.BaseItemKindPlaylist, api.BaseItemKindMovie}},
			library: &library.ID,
		},
		{
			name:   "a parent that is not a library is a parent",
			params: api.GetItemsParams{ParentId: &other, IncludeItemTypes: playlists},
			parent: &other,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := ItemQuery(context.Background(), collections, items.Everyone, test.params)

			if !samePointee(got.PlaylistsFrom, test.playlists) || !samePointee(got.LibraryID, test.library) || !samePointee(got.ParentID, test.parent) {
				t.Errorf("playlists = %v, library = %v, parent = %v; want %v, %v, %v",
					got.PlaylistsFrom, got.LibraryID, got.ParentID, test.playlists, test.library, test.parent)
			}
		})
	}
}

func samePointee(got, want *uuid.UUID) bool {
	return (got == nil) == (want == nil) && (got == nil || *got == *want)
}
