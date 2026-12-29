package geo

import "context"

// ReverseGeocoder resolves WGS84 coordinates into a human-readable street address.
type ReverseGeocoder interface {
	Reverse(ctx context.Context, lat, lon float64) (string, error)
}
