package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/internal/auth"
	appconfig "app/internal/config"
)

type Services struct {
	Config *appconfig.Config
	Hasher auth.PasswordHasher
}

func New(env *config.Env, _ *laravel.App) Services {
	cfg, err := appconfig.LoadFrom(env.Lookup)
	if err != nil {
		// Options.Register already validates config before Services runs;
		// keep a safe zero-fallback only if invoked directly in tests.
		cfg = &appconfig.Config{
			AppName:           "Traccar Go",
			Role:              "all",
			PasswordMinLength: 12,
			LoginRateLimit:    10,
			MaxTokensPerUser:  20,
		}
	}
	return Services{
		Config: cfg,
		Hasher: auth.Argon2idHasher{},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
