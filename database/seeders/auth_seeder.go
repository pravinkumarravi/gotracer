package seeders

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/google/uuid"
	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/internal/auth"
	"app/models"
	"app/policies"
	"app/repositories"
	"app/services"
)

// seedDefaultFleet creates the initial development organization, owner account,
// and root group idempotently. Refuses to run in production.
func seedDefaultFleet(ctx context.Context) error {
	if strings.EqualFold(string(config.From(ctx).App.Env), "production") {
		return errors.New("refusing to run dev auth seeder in production")
	}

	pool := db.From(ctx).Pool()
	orgName := envOr("SEED_ORG_NAME", "Demo Fleet")
	orgSlug := envOr("SEED_ORG_SLUG", "demo-fleet")
	adminName := envOr("SEED_ADMIN_NAME", "Fleet Owner")
	adminEmail := strings.ToLower(envOr("SEED_ADMIN_EMAIL", "admin@traccar-go.local"))
	adminPassword := envOr("SEED_ADMIN_PASSWORD", "ChangeMeLocally123!")

	orgRepo := repositories.NewOrganizationRepo(pool)
	org, err := orgRepo.FindBySlug(ctx, orgSlug)
	if errors.Is(err, repositories.ErrNotFound) {
		org = &models.Organization{Name: orgName, Slug: orgSlug}
		if createErr := orgRepo.Create(ctx, org); createErr != nil {
			return createErr
		}
	} else if err != nil {
		return err
	}

	userRepo := repositories.NewUserRepo(pool)
	user, err := userRepo.FindByEmail(ctx, adminEmail)
	if errors.Is(err, repositories.ErrNotFound) {
		hash, hashErr := auth.HashPassword(adminPassword)
		if hashErr != nil {
			return hashErr
		}
		user = &models.User{
			OrganizationID: org.ID,
			Name:           adminName,
			Email:          adminEmail,
			PasswordHash:   hash,
			Role:           string(policies.RoleOwner),
		}
		if createErr := userRepo.Create(ctx, user); createErr != nil {
			if services.IsUniqueViolation(createErr) {
				return nil
			}
			return createErr
		}
	} else if err != nil {
		return err
	}

	groupRepo := repositories.NewGroupRepo(pool)
	existing, err := groupRepo.ListByOrg(ctx, org.ID)
	if err != nil {
		return err
	}
	var rootGroup *models.Group
	for i := range existing {
		if existing[i].ParentID == nil && existing[i].Name == "Default Fleet" {
			rootGroup = &existing[i]
			break
		}
	}
	if rootGroup == nil {
		rootGroup = &models.Group{
			OrganizationID: org.ID,
			Name:           "Default Fleet",
			Description:    "Default root fleet group",
		}
		if err := groupRepo.Create(ctx, rootGroup); err != nil {
			return err
		}
	}

	return groupRepo.ReplaceUserMemberships(ctx, org.ID, user.ID, []uuid.UUID{rootGroup.ID})
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
