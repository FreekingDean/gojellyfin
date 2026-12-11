package resolution

import (
	"go.uber.org/fx"

	"github.com/FreekingDean/gojellyfin/internal/config"
)

var Module = fx.Module(
	"resolution",
	fx.Provide(
		New,
	),
)

func New(settings *config.Service) *Service {
	return newService(settings)
}
