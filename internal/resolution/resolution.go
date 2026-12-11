package resolution

import (
	"context"
	"encoding/json"
	"fmt"
)

const key = "resolution"

type Settings interface {
	Configuration(ctx context.Context, key string) (json.RawMessage, error)
	SetConfiguration(ctx context.Context, key string, value json.RawMessage) error
}

type stored struct {
	HDOnly bool `json:"hd_only"`
}

type Service struct {
	settings Settings
}

func newService(settings Settings) *Service {
	return &Service{settings: settings}
}

func (s *Service) HDOnly(ctx context.Context) (bool, error) {
	raw, err := s.settings.Configuration(ctx, key)
	if err != nil {
		return false, fmt.Errorf("failed to read the resolution limit: %w", err)
	}
	if raw == nil {
		return false, nil
	}

	var limit stored
	if err := json.Unmarshal(raw, &limit); err != nil {
		return false, fmt.Errorf("failed to decode the resolution limit: %w", err)
	}

	return limit.HDOnly, nil
}

func (s *Service) SetHDOnly(ctx context.Context, on bool) error {
	encoded, err := json.Marshal(stored{HDOnly: on})
	if err != nil {
		return err
	}

	return s.settings.SetConfiguration(ctx, key, encoded)
}
