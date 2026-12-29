package seeders

import (
	laravel "go.laravel.com"
)

var All = []laravel.Seeder{
	{Name: "auth", Run: seedDefaultFleet, WithoutEvents: true},
	{Name: "fleet", Run: seedSampleFleet, WithoutEvents: true},
}
