package discover

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"github.com/FreekingDean/gojellyfin/internal/items"
	itemmodel "github.com/FreekingDean/gojellyfin/internal/store/item"
)

const (
	trendingFor    = time.Hour
	trendingPages  = 5
	keywordedFor   = 24 * time.Hour
	keywordedPages = 20
	detailFor      = 24 * time.Hour
	detailLimit    = 4096
	providerKey    = "Tmdb"
)

type Provider interface {
	Enabled() bool
	Movie(ctx context.Context, tmdbID int) (items.Metadata, bool, error)
	Series(ctx context.Context, tmdbID int) (items.Metadata, bool, error)
	Trending(ctx context.Context, kind items.Kind, page int) ([]items.Metadata, error)
	Keyworded(ctx context.Context, kind items.Kind, keyword int, page int) ([]items.Metadata, error)
	Search(ctx context.Context, kind items.Kind, term string) ([]items.Metadata, error)
}

type Library interface {
	HeldKeys(ctx context.Context, keys []string) ([]string, error)
}

type Title struct {
	ID       uuid.UUID
	Kind     items.Kind
	TmdbID   uint32
	Key      string
	Metadata items.Metadata
}

type List struct {
	Kind    items.Kind
	Keyword int
}

func (l List) String() string {
	if l.Keyword == 0 {
		return "trending " + string(l.Kind)
	}

	return fmt.Sprintf("%s keyworded %d", l.Kind, l.Keyword)
}

func (l List) keptFor() time.Duration {
	if l.Keyword == 0 {
		return trendingFor
	}

	return keywordedFor
}

func (l List) depth() int {
	if l.Keyword == 0 {
		return trendingPages
	}

	return keywordedPages
}

type listing struct {
	titles  []Title
	fetched time.Time
}

type detail struct {
	title    Title
	complete bool
	fetched  time.Time
}

type Service struct {
	provider Provider
	library  Library
	now      func() time.Time

	refreshes singleflight.Group
	mutex     sync.Mutex
	lists     map[List]listing
	details   map[uuid.UUID]detail
}

func New(provider Provider, library *items.Service) *Service {
	return newService(provider, library, time.Now)
}

func newService(provider Provider, library Library, now func() time.Time) *Service {
	return &Service{
		provider: provider,
		library:  library,
		now:      now,
		lists:    map[List]listing{},
		details:  map[uuid.UUID]detail{},
	}
}

func (s *Service) Enabled() bool {
	return s.provider.Enabled()
}

func (s *Service) Trending(ctx context.Context, kind items.Kind) ([]Title, error) {
	return s.Listed(ctx, List{Kind: kind})
}

func (s *Service) Search(ctx context.Context, kind items.Kind, term string, limit int) ([]Title, error) {
	if !s.provider.Enabled() || strings.TrimSpace(term) == "" {
		return nil, nil
	}

	answered, err := s.provider.Search(ctx, kind, term)
	if err != nil {
		return nil, fmt.Errorf("failed to search the provider for %q: %w", term, err)
	}

	s.mutex.Lock()
	found := s.summarised(kind, answered)
	s.mutex.Unlock()

	return s.unowned(ctx, found, limit)
}

func (s *Service) unowned(ctx context.Context, listed []Title, limit int) ([]Title, error) {
	keys := make([]string, 0, len(listed))
	for _, title := range listed {
		keys = append(keys, title.Key)
	}

	held, err := s.library.HeldKeys(ctx, keys)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]bool, len(held))
	for _, key := range held {
		owned[key] = true
	}

	unowned := make([]Title, 0, len(listed))
	for _, title := range listed {
		if owned[title.Key] {
			continue
		}
		if limit > 0 && len(unowned) == limit {
			break
		}
		unowned = append(unowned, title)
	}

	return unowned, nil
}

func (s *Service) summarised(kind items.Kind, answered []items.Metadata) []Title {
	titles := make([]Title, 0, len(answered))
	for _, metadata := range answered {
		title, ok := titled(kind, metadata)
		if !ok {
			continue
		}
		titles = append(titles, title)
		if known, seen := s.details[title.ID]; !seen || !known.complete {
			s.remember(title, false)
		}
	}

	return titles
}

func (s *Service) Listed(ctx context.Context, list List) ([]Title, error) {
	s.mutex.Lock()
	held, cached := s.lists[list]
	s.mutex.Unlock()
	if cached && s.now().Sub(held.fetched) < list.keptFor() {
		return held.titles, nil
	}

	refreshed, err, _ := s.refreshes.Do(list.String(), func() (any, error) {
		return s.refresh(ctx, list)
	})
	if err != nil {
		if cached {
			log.Printf("discover: serving the last %s list, the provider did not answer: %v", list, err)

			return held.titles, nil
		}

		return nil, err
	}

	return refreshed.([]Title), nil
}

func (s *Service) refresh(ctx context.Context, list List) ([]Title, error) {
	answered, err := s.pages(ctx, list)
	if err != nil {
		return nil, fmt.Errorf("failed to read the %s list: %w", list, err)
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	titles := s.summarised(list.Kind, answered)
	s.lists[list] = listing{titles: titles, fetched: s.now()}

	return titles, nil
}

func (s *Service) page(ctx context.Context, list List, page int) ([]items.Metadata, error) {
	if list.Keyword == 0 {
		return s.provider.Trending(ctx, list.Kind, page)
	}

	return s.provider.Keyworded(ctx, list.Kind, list.Keyword, page)
}

func (s *Service) pages(ctx context.Context, list List) ([]items.Metadata, error) {
	var answered []items.Metadata
	for page := 1; page <= list.depth(); page++ {
		listed, err := s.page(ctx, list, page)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			log.Printf("discover: keeping %d pages of %s, page %d did not answer: %v", page-1, list, page, err)

			break
		}
		if len(listed) == 0 {
			break
		}
		answered = append(answered, listed...)
	}

	return answered, nil
}

func titled(kind items.Kind, metadata items.Metadata) (Title, bool) {
	if metadata.ProviderIds == nil {
		return Title{}, false
	}

	parsed, err := strconv.ParseUint((*metadata.ProviderIds)[providerKey], 10, 31)
	if err != nil || parsed == 0 {
		return Title{}, false
	}
	tmdbID := uint32(parsed)

	return Title{ID: ID(kind, tmdbID), Kind: kind, TmdbID: tmdbID, Key: Key(kind, tmdbID), Metadata: metadata}, true
}

func (s *Service) remember(title Title, complete bool) {
	if len(s.details) >= detailLimit {
		s.details = map[uuid.UUID]detail{}
	}
	s.details[title.ID] = detail{title: title, complete: complete, fetched: s.now()}
}

func (s *Service) Summary(ctx context.Context, id uuid.UUID) (Title, bool, error) {
	return s.title(ctx, id, false)
}

func (s *Service) Title(ctx context.Context, id uuid.UUID) (Title, bool, error) {
	return s.title(ctx, id, true)
}

func (s *Service) title(ctx context.Context, id uuid.UUID, complete bool) (Title, bool, error) {
	kind, tmdbID, ok := Parse(id)
	if !ok || !s.provider.Enabled() {
		return Title{}, false, nil
	}

	s.mutex.Lock()
	known, cached := s.details[id]
	s.mutex.Unlock()
	if cached && (known.complete || !complete) && s.now().Sub(known.fetched) < detailFor {
		return known.title, true, nil
	}

	lookup := s.provider.Movie
	if kind == itemmodel.KindSeries {
		lookup = s.provider.Series
	}

	metadata, found, err := lookup(ctx, int(tmdbID))
	if err != nil {
		if cached {
			return known.title, true, nil
		}

		return Title{}, false, fmt.Errorf("failed to read %s: %w", Key(kind, tmdbID), err)
	}
	if !found {
		return Title{}, false, nil
	}

	title := Title{ID: id, Kind: kind, TmdbID: tmdbID, Key: Key(kind, tmdbID), Metadata: metadata}
	s.mutex.Lock()
	s.remember(title, true)
	s.mutex.Unlock()

	return title, true, nil
}

func (t Title) Image(kind items.ImageKind) (string, bool) {
	for _, image := range t.Metadata.Images {
		if image.Kind == kind {
			return image.URL, true
		}
	}

	return "", false
}

func Tag(url string) string {
	sum := sha1.Sum([]byte(url))

	return hex.EncodeToString(sum[:])
}
