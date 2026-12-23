package library

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/FreekingDean/gojellyfin/internal/storetest"

	"github.com/google/uuid"

	"github.com/FreekingDean/gojellyfin/internal/activity"
	"github.com/FreekingDean/gojellyfin/internal/auth"
	"github.com/FreekingDean/gojellyfin/internal/cards"
	settings "github.com/FreekingDean/gojellyfin/internal/config"
	"github.com/FreekingDean/gojellyfin/internal/discover"
	"github.com/FreekingDean/gojellyfin/internal/env"
	"github.com/FreekingDean/gojellyfin/internal/filesystem"
	"github.com/FreekingDean/gojellyfin/internal/items"
	"github.com/FreekingDean/gojellyfin/internal/jobs"
	"github.com/FreekingDean/gojellyfin/internal/libraries"
	"github.com/FreekingDean/gojellyfin/internal/observability/tracing"
	"github.com/FreekingDean/gojellyfin/internal/reports"
	"github.com/FreekingDean/gojellyfin/internal/server/api"
	"github.com/FreekingDean/gojellyfin/internal/sessions"
	"github.com/FreekingDean/gojellyfin/internal/shelves"
	"github.com/FreekingDean/gojellyfin/internal/store"
	devicemodel "github.com/FreekingDean/gojellyfin/internal/store/device"
	imagemodel "github.com/FreekingDean/gojellyfin/internal/store/image"
	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
	librarymodel "github.com/FreekingDean/gojellyfin/internal/store/library"
	librarymembership "github.com/FreekingDean/gojellyfin/internal/store/libraryitem"
	optionsmodel "github.com/FreekingDean/gojellyfin/internal/store/libraryoptions"
	reportmodel "github.com/FreekingDean/gojellyfin/internal/store/report"
	sessionmodel "github.com/FreekingDean/gojellyfin/internal/store/session"
	sourcemodel "github.com/FreekingDean/gojellyfin/internal/store/source"
	usermodel "github.com/FreekingDean/gojellyfin/internal/store/user"
	configurationmodel "github.com/FreekingDean/gojellyfin/internal/store/userconfiguration"
	datamodel "github.com/FreekingDean/gojellyfin/internal/store/useritemdata"
	policymodel "github.com/FreekingDean/gojellyfin/internal/store/userpolicy"
	"github.com/FreekingDean/gojellyfin/internal/users"
)

type fixture struct {
	server     *Server
	client     *store.Client
	libraryID  uuid.UUID
	prefix     string
	downloader uuid.UUID
}

type seed struct {
	kind     items.Kind
	name     string
	parentID *uuid.UUID
	path     string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	connection := storetest.Open(t)

	ctx := context.Background()
	client := connection.Client()
	prefix := t.Name() + "-" + uuid.NewString()

	library, err := libraries.New(client).CreateLibrary(ctx, prefix, librarymodel.CollectionTypeMovies, []string{"/media/" + prefix})
	if err != nil {
		t.Fatalf("failed to create the library: %v", err)
	}

	t.Cleanup(newFixtureCleanup(t, client, library, ctx, prefix))

	server := New(items.New(client), libraries.New(client), users.New(client), filesystem.New(env.Config{MediaDirectories: []string{filesystem.Root}}), jobs.NewService(disconnected(t), jobs.NewRegistry()), drawn(client), reports.New(client, nil))

	downloader, err := client.Source.Create().
		SetName(t.Name() + "-" + uuid.NewString()).
		SetURL("http://" + uuid.NewString() + ".invalid").
		SetAPIKeyVariable("SOURCE_API_KEY_TEST").
		SetKind(sourcemodel.KindRadarr).
		Save(context.Background())
	if err != nil {
		t.Fatalf("failed to create the source: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Source.DeleteOne(downloader).Exec(context.Background()); err != nil {
			t.Errorf("failed to delete the source: %v", err)
		}
	})

	return &fixture{
		downloader: downloader.ID, server: server, client: client, libraryID: library.ID, prefix: prefix}
}

func newFixtureCleanup(t *testing.T, client *store.Client, library *libraries.Library, ctx context.Context, prefix string) func() {
	t.Helper()

	return func() {
		if _, err := client.Image.Delete().
			Where(imagemodel.HasItemWith(itemmodel.HasLibrariesWith(librarymembership.LibraryID(library.ID)))).
			Exec(ctx); err != nil {
			t.Errorf("failed to delete the images: %v", err)
		}
		if _, err := client.UserItemData.Delete().
			Where(datamodel.HasItemWith(itemmodel.HasLibrariesWith(librarymembership.LibraryID(library.ID)))).
			Exec(ctx); err != nil {
			t.Errorf("failed to delete the user item data: %v", err)
		}
		if _, err := client.Item.Delete().Where(itemmodel.HasLibrariesWith(librarymembership.LibraryID(library.ID))).Exec(ctx); err != nil {
			t.Errorf("failed to delete the items: %v", err)
		}
		if _, err := client.Session.Delete().
			Where(sessionmodel.HasUserWith(usermodel.UsernameHasPrefix(prefix))).
			Exec(ctx); err != nil {
			t.Errorf("failed to delete the sessions: %v", err)
		}
		if _, err := client.Device.Delete().Where(devicemodel.ClientIDHasPrefix(prefix)).Exec(ctx); err != nil {
			t.Errorf("failed to delete the devices: %v", err)
		}
		if _, err := client.UserPolicy.Delete().
			Where(policymodel.HasUserWith(usermodel.UsernameHasPrefix(prefix))).
			Exec(ctx); err != nil {
			t.Errorf("failed to delete the user policies: %v", err)
		}
		if _, err := client.UserConfiguration.Delete().
			Where(configurationmodel.HasUserWith(usermodel.UsernameHasPrefix(prefix))).
			Exec(ctx); err != nil {
			t.Errorf("failed to delete the user configurations: %v", err)
		}
		if _, err := client.User.Delete().Where(usermodel.UsernameHasPrefix(prefix)).Exec(ctx); err != nil {
			t.Errorf("failed to delete the users: %v", err)
		}
		if _, err := client.LibraryOptions.Delete().
			Where(optionsmodel.HasLibraryWith(librarymodel.NameHasPrefix(prefix))).
			Exec(ctx); err != nil {
			t.Errorf("failed to delete the library options: %v", err)
		}
		if _, err := client.Library.Delete().Where(librarymodel.NameHasPrefix(prefix)).Exec(ctx); err != nil {
			t.Errorf("failed to delete the libraries: %v", err)
		}
	}
}

func (f *fixture) add(t *testing.T, item seed) uuid.UUID {
	t.Helper()

	record, err := f.client.Item.Create().
		SetKind(item.kind).
		SetKey(f.prefix + ":" + item.name).
		SetName(item.name).
		SetSortName(item.name).
		SetNillableParentID(item.parentID).
		Save(context.Background())
	if err != nil {
		t.Fatalf("failed to create %q: %v", item.name, err)
	}

	if err := f.client.LibraryItem.Create().
		SetLibraryID(f.libraryID).
		SetSourceID(f.downloader).
		SetItemID(record.ID).
		Exec(context.Background()); err != nil {
		t.Fatalf("failed to place %q in the library: %v", item.name, err)
	}

	if item.path != "" {
		err := f.client.ItemSource.Create().
			SetItemID(record.ID).
			SetSourceID(f.downloader).
			SetName(filepath.Base(item.path)).
			SetPath(item.path).
			Exec(context.Background())
		if err != nil {
			t.Fatalf("failed to create the source of %q: %v", item.name, err)
		}
	}

	return record.ID
}

func (f *fixture) signIn(t *testing.T, name string, administrator bool) context.Context {
	t.Helper()

	ctx := context.Background()
	user, err := users.New(f.client).CreateUser(ctx, f.prefix+name, "hash", administrator)
	if err != nil {
		t.Fatalf("failed to create the user: %v", err)
	}

	device, err := f.client.Device.Create().
		SetClientID(f.prefix + name).
		SetName("Test").
		SetAppName("Jellyfin Web").
		SetAppVersion("10.10.0").
		SetSupportsMediaControl(false).
		SetSupportsPersistentIdentifier(false).
		Save(ctx)
	if err != nil {
		t.Fatalf("failed to create the device: %v", err)
	}

	token := uuid.NewString()
	if _, err := f.client.Session.Create().
		SetUserID(user.ID).
		SetDeviceID(device.ID).
		SetAccessToken(token).
		Save(ctx); err != nil {
		t.Fatalf("failed to create the session: %v", err)
	}

	authenticated, err := auth.New(sessions.New(f.client, activity.New(f.client))).Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("failed to authenticate: %v", err)
	}

	return authenticated
}

func names(dtos []api.BaseItemDto) []string {
	found := make([]string, 0, len(dtos))
	for _, dto := range dtos {
		found = append(found, *dto.Name)
	}

	return found
}

func TestServer_GetPhysicalPaths(t *testing.T) {
	fixture := newFixture(t)
	ctx := context.Background()

	shared := "/media/" + fixture.prefix
	_, err := libraries.New(fixture.client).
		CreateLibrary(ctx, fixture.prefix+"-second", librarymodel.CollectionTypeTvshows, []string{shared, shared + "-shows"})
	if err != nil {
		t.Fatalf("failed to create the second library: %v", err)
	}

	response, err := fixture.server.GetPhysicalPaths(ctx, api.GetPhysicalPathsRequestObject{})
	if err != nil {
		t.Fatalf("failed to get the physical paths: %v", err)
	}

	paths, ok := response.(api.GetPhysicalPaths200JSONResponse)
	if !ok {
		t.Fatalf("response = %T, want api.GetPhysicalPaths200JSONResponse", response)
	}

	mine := []string{}
	for _, path := range paths {
		if path == shared || path == shared+"-shows" {
			mine = append(mine, path)
		}
	}
	if want := []string{shared, shared + "-shows"}; !slices.Equal(mine, want) {
		t.Errorf("paths = %v, want %v once each", mine, want)
	}
}

func TestServer_GetAncestors(t *testing.T) {
	fixture := newFixture(t)
	ctx := context.Background()

	series := fixture.add(t, seed{kind: itemmodel.KindSeries, name: "Series"})
	season := fixture.add(t, seed{kind: itemmodel.KindSeason, name: "Season 1", parentID: &series})
	episode := fixture.add(t, seed{kind: itemmodel.KindEpisode, name: "S01E01", parentID: &season})

	t.Run("walks up to the library and the root folder", func(t *testing.T) {
		response, err := fixture.server.GetAncestors(ctx, api.GetAncestorsRequestObject{ItemId: episode})
		if err != nil {
			t.Fatalf("failed to get the ancestors: %v", err)
		}

		dtos, ok := response.(api.GetAncestors200JSONResponse)
		if !ok {
			t.Fatalf("response = %T, want api.GetAncestors200JSONResponse", response)
		}

		want := []string{"Season 1", "Series", fixture.prefix, "Media Folders"}
		if got := names(dtos); !slices.Equal(got, want) {
			t.Errorf("ancestors = %v, want %v", got, want)
		}
		if *dtos[0].Id != season || *dtos[1].Id != series {
			t.Errorf("ancestor ids = %v, %v, want %v, %v", *dtos[0].Id, *dtos[1].Id, season, series)
		}
		if *dtos[2].Type != api.BaseItemKindCollectionFolder {
			t.Errorf("library type = %q, want CollectionFolder", *dtos[2].Type)
		}
	})

	t.Run("places a title the library lacks under the root folder alone", func(t *testing.T) {
		response, err := fixture.server.GetAncestors(ctx, api.GetAncestorsRequestObject{ItemId: discover.ID(itemmodel.KindMovie, 603)})
		if err != nil {
			t.Fatalf("failed to get the ancestors: %v", err)
		}

		dtos, ok := response.(api.GetAncestors200JSONResponse)
		if !ok {
			t.Fatalf("response = %T, want api.GetAncestors200JSONResponse", response)
		}
		if got := names(dtos); !slices.Equal(got, []string{"Media Folders"}) {
			t.Errorf("ancestors = %v, want the root folder alone", got)
		}
	})

	t.Run("reports an unknown item as missing", func(t *testing.T) {
		response, err := fixture.server.GetAncestors(ctx, api.GetAncestorsRequestObject{ItemId: uuid.New()})
		if err != nil {
			t.Fatalf("failed to get the ancestors: %v", err)
		}
		if _, ok := response.(api.GetAncestors404JSONResponse); !ok {
			t.Fatalf("response = %T, want api.GetAncestors404JSONResponse", response)
		}
	})
}

func TestServer_DeleteItem(t *testing.T) {
	fixture := newFixture(t)

	directory := t.TempDir()
	seriesPath := filepath.Join(directory, "Series")
	episodePath := filepath.Join(seriesPath, "S01E01.mkv")
	if err := os.MkdirAll(seriesPath, 0o755); err != nil {
		t.Fatalf("failed to create the series directory: %v", err)
	}
	if err := os.WriteFile(episodePath, []byte("media"), 0o600); err != nil {
		t.Fatalf("failed to create the episode: %v", err)
	}

	series := fixture.add(t, seed{kind: itemmodel.KindSeries, name: "Series"})
	episode := fixture.add(t, seed{kind: itemmodel.KindEpisode, name: "S01E01", parentID: &series, path: episodePath})

	t.Run("refuses a user without the deletion policy", func(t *testing.T) {
		ctx := fixture.signIn(t, "viewer", false)

		response, err := fixture.server.DeleteItem(ctx, api.DeleteItemRequestObject{ItemId: series})
		if err != nil {
			t.Fatalf("failed to delete the item: %v", err)
		}
		if _, ok := response.(api.DeleteItem403Response); !ok {
			t.Fatalf("response = %T, want api.DeleteItem403Response", response)
		}
		if _, err := os.Stat(episodePath); err != nil {
			t.Errorf("the episode was removed for a user that may not delete: %v", err)
		}
	})

	t.Run("refuses while the filesystem cannot remove media", refusesWhileTheFilesystemCannotRemoveMedia(fixture, series, episodePath, episode))

	t.Run("a title is reported broken rather than deleted", aTitleIsReportedBrokenRatherThanDeleted(fixture, episode, episodePath))

	t.Run("an item that is already gone is already deleted", func(t *testing.T) {
		ctx := fixture.signIn(t, "second-admin", true)

		response, err := fixture.server.DeleteItem(ctx, api.DeleteItemRequestObject{ItemId: uuid.New()})
		if err != nil {
			t.Fatalf("failed to delete the item: %v", err)
		}
		if _, ok := response.(api.DeleteItem204Response); !ok {
			t.Fatalf("response = %T, want api.DeleteItem204Response", response)
		}
	})
}

func refusesWhileTheFilesystemCannotRemoveMedia(fixture *fixture, series uuid.UUID, episodePath string, episode uuid.UUID) func(*testing.T) {
	return func(t *testing.T) {
		ctx := fixture.signIn(t, "admin", true)

		response, err := fixture.server.DeleteItem(ctx, api.DeleteItemRequestObject{ItemId: series})
		if err != nil {
			t.Fatalf("failed to delete the item: %v", err)
		}
		if _, ok := response.(api.DeleteItem403Response); !ok {
			t.Fatalf("response = %T, want api.DeleteItem403Response", response)
		}

		if _, err := os.Stat(episodePath); err != nil {
			t.Errorf("the media was removed even though the delete was refused: %v", err)
		}

		remaining, err := fixture.client.Item.Query().
			Where(itemmodel.IDIn(series, episode)).
			Count(context.Background())
		if err != nil {
			t.Fatalf("failed to count the remaining items: %v", err)
		}
		if remaining != 2 {
			t.Errorf("remaining items = %d, want 2; a refused delete must not orphan rows", remaining)
		}
	}
}

func aTitleIsReportedBrokenRatherThanDeleted(fixture *fixture, episode uuid.UUID, episodePath string) func(*testing.T) {
	return func(t *testing.T) {
		ctx := fixture.signIn(t, "reporter", false)

		for range 2 {
			response, err := fixture.server.DeleteItem(ctx, api.DeleteItemRequestObject{ItemId: episode})
			if err != nil {
				t.Fatalf("failed to report the episode: %v", err)
			}
			if _, ok := response.(api.DeleteItem204Response); !ok {
				t.Fatalf("response = %T, want api.DeleteItem204Response", response)
			}
		}

		if _, err := os.Stat(episodePath); err != nil {
			t.Errorf("the reported episode was removed: %v", err)
		}

		filed, err := fixture.client.Report.Query().Where(reportmodel.ItemID(episode)).AllModels(context.Background())
		if err != nil {
			t.Fatalf("failed to query the reports: %v", err)
		}
		if len(filed) != 1 {
			t.Fatalf("got %d reports, want the one both presses share", len(filed))
		}
		if filed[0].Origin != reports.OriginDelete || filed[0].Kind != reports.KindUnplayable || filed[0].UserID == nil {
			t.Errorf("got a %s report of %s from %v, want Delete, Unplayable and the user", filed[0].Origin, filed[0].Kind, filed[0].UserID)
		}
	}
}

func TestServer_GetDownload(t *testing.T) {
	fixture := newFixture(t)

	path := filepath.Join(t.TempDir(), "Movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatalf("failed to create the movie: %v", err)
	}
	movie := fixture.add(t, seed{kind: itemmodel.KindMovie, name: "Movie", path: path})

	t.Run("streams the file back", streamsTheFileBack(fixture, movie))

	t.Run("refuses a user without the downloading policy", func(t *testing.T) {
		ctx := fixture.signIn(t, "restricted", false)
		err := users.New(fixture.client).SavePolicy(context.Background(), auth.UserID(ctx), func(policy *users.Policy) {
			policy.EnableContentDownloading = false
		})
		if err != nil {
			t.Fatalf("failed to update the policy: %v", err)
		}

		response, err := fixture.server.GetDownload(ctx, api.GetDownloadRequestObject{ItemId: movie})
		if err != nil {
			t.Fatalf("failed to download the item: %v", err)
		}
		if _, ok := response.(api.GetDownload403Response); !ok {
			t.Fatalf("response = %T, want api.GetDownload403Response", response)
		}
	})

	t.Run("reports a missing file", func(t *testing.T) {
		ctx := fixture.signIn(t, "reader", false)
		gone := fixture.add(t, seed{kind: itemmodel.KindMovie, name: "Gone", path: filepath.Join(t.TempDir(), "gone.mkv")})

		response, err := fixture.server.GetFile(ctx, api.GetFileRequestObject{ItemId: gone})
		if err != nil {
			t.Fatalf("failed to get the file: %v", err)
		}
		if _, ok := response.(api.GetFile404JSONResponse); !ok {
			t.Fatalf("response = %T, want api.GetFile404JSONResponse", response)
		}
	})
}

func streamsTheFileBack(fixture *fixture, movie uuid.UUID) func(*testing.T) {
	return func(t *testing.T) {
		ctx := fixture.signIn(t, "viewer", false)

		response, err := fixture.server.GetDownload(ctx, api.GetDownloadRequestObject{ItemId: movie})
		if err != nil {
			t.Fatalf("failed to download the item: %v", err)
		}

		download, ok := response.(api.GetDownload200VideoResponse)
		if !ok {
			t.Fatalf("response = %T, want api.GetDownload200VideoResponse", response)
		}

		body, err := io.ReadAll(download.Body)
		if err != nil {
			t.Fatalf("failed to read the body: %v", err)
		}
		if string(body) != "media" {
			t.Errorf("body = %q, want %q", body, "media")
		}
		if download.ContentLength != int64(len("media")) {
			t.Errorf("ContentLength = %d, want %d", download.ContentLength, len("media"))
		}
	}
}

func disconnected(t *testing.T) *jobs.Client {
	t.Helper()

	client, err := jobs.NewClient(env.Config{}, &tracing.Tracing{})
	if err != nil {
		t.Fatalf("failed to build the temporal client: %v", err)
	}

	return client
}

func TestServer_GetItemCollections(t *testing.T) {
	server := &Server{}

	response, err := server.GetItemCollections(context.Background(), api.GetItemCollectionsRequestObject{ItemId: uuid.New()})
	if err != nil {
		t.Fatalf("failed to get the collections: %v", err)
	}

	result, ok := response.(api.GetItemCollections200JSONResponse)
	if !ok {
		t.Fatalf("response = %T, want api.GetItemCollections200JSONResponse", response)
	}
	if result.Items == nil || len(*result.Items) != 0 {
		t.Errorf("items = %v, want an empty list", result.Items)
	}
}

type noProvider struct{}

func (noProvider) Enabled() bool { return false }

func (noProvider) Movie(context.Context, int) (items.Metadata, bool, error) {
	return items.Metadata{}, false, nil
}

func (noProvider) Series(context.Context, int) (items.Metadata, bool, error) {
	return items.Metadata{}, false, nil
}

func (noProvider) Trending(context.Context, items.Kind, int) ([]items.Metadata, error) {
	return nil, nil
}

func (noProvider) Keyworded(context.Context, items.Kind, int, int) ([]items.Metadata, error) {
	return nil, nil
}

func (noProvider) Search(context.Context, items.Kind, string) ([]items.Metadata, error) {
	return nil, nil
}

func drawn(client *store.Client) *cards.Service {
	catalogue := items.New(client)

	return cards.New(catalogue, libraries.New(client), shelves.New(catalogue, discover.New(noProvider{}, catalogue), settings.New(client)), users.New(client))
}
