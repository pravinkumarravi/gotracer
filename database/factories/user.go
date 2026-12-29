package factories

import (
	"github.com/google/uuid"
	"go.laravel.com/factory"

	"app/models"
)

var User = factory.New(func(fake *factory.Faker) models.User {
	return models.User{
		ID:              uuid.New(),
		Name:            fake.Name(),
		Email:           fake.Unique().Email(),
		EmailVerifiedAt: new(fake.Now()),
		PasswordHash:    fake.Password(),
		Role:            "viewer",
		AuthVersion:     1,
	}
})

func Unverified(_ *factory.Faker, user *models.User) {
	user.EmailVerifiedAt = nil
}
