package resolution

import (
	"context"
	"encoding/json"
	"testing"
)

type settings struct{ stored json.RawMessage }

func (s *settings) Configuration(context.Context, string) (json.RawMessage, error) {
	return s.stored, nil
}

func (s *settings) SetConfiguration(_ context.Context, _ string, value json.RawMessage) error {
	s.stored = value

	return nil
}

func TestService_HDOnly(t *testing.T) {
	ctx := context.Background()
	service := newService(&settings{})

	if on, err := service.HDOnly(ctx); err != nil || on {
		t.Fatalf("fresh install = %v, %v, want off", on, err)
	}
	if err := service.SetHDOnly(ctx, true); err != nil {
		t.Fatalf("failed to turn it on: %v", err)
	}
	if on, err := service.HDOnly(ctx); err != nil || !on {
		t.Fatalf("after turning on = %v, %v, want on", on, err)
	}
	if err := service.SetHDOnly(ctx, false); err != nil {
		t.Fatalf("failed to turn it off: %v", err)
	}
	if on, err := service.HDOnly(ctx); err != nil || on {
		t.Fatalf("after turning off = %v, %v, want off", on, err)
	}
}
