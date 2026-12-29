package geo

const base32Alphabet = "0123456789bcdefghjkmnpqrstuvwxyz"

// EncodeGeohash encodes WGS84 lat/lon into a base32 geohash string of length precision (1..12).
func EncodeGeohash(lat, lon float64, precision int) string {
	if precision <= 0 {
		precision = 7
	}
	if precision > 12 {
		precision = 12
	}
	latMin, latMax := -90.0, 90.0
	lonMin, lonMax := -180.0, 180.0
	even := true
	bit := 0
	ch := 0
	out := make([]byte, 0, precision)

	for len(out) < precision {
		if even {
			mid := (lonMin + lonMax) / 2
			if lon >= mid {
				ch |= 1 << (4 - bit)
				lonMin = mid
			} else {
				lonMax = mid
			}
		} else {
			mid := (latMin + latMax) / 2
			if lat >= mid {
				ch |= 1 << (4 - bit)
				latMin = mid
			} else {
				latMax = mid
			}
		}
		even = !even
		if bit < 4 {
			bit++
		} else {
			out = append(out, base32Alphabet[ch])
			bit = 0
			ch = 0
		}
	}
	return string(out)
}
