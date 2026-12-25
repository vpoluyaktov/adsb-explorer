package online

import "math"

const (
	gridDegrees = 0.5
	// maxServiceRadius is the largest radius the service answers, in nm.
	maxServiceRadius = 250
	earthRadiusNM    = 3440.065
)

func distanceNM(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	h := math.Pow(math.Sin((lat2-lat1)*rad/2), 2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin((lon2-lon1)*rad/2), 2)
	return 2 * earthRadiusNM * math.Asin(math.Min(1, math.Sqrt(h)))
}

// coarse is the point and radius the service is asked for, instead of the
// receiver position. Both depend only on the grid cell the receiver is in: a
// radius computed from the position itself would give the position away. The
// radius covers the wanted circle around every position of the cell.
func coarse(lat, lon float64, radius int) (float64, float64, int) {
	// Adding 0 turns -0 into 0.
	gridLat := math.Round(lat/gridDegrees)*gridDegrees + 0
	gridLon := math.Round(lon/gridDegrees)*gridDegrees + 0
	margin := 0.0
	for _, dlat := range []float64{-gridDegrees / 2, gridDegrees / 2} {
		corner := math.Max(-90, math.Min(90, gridLat+dlat))
		margin = math.Max(margin, distanceNM(gridLat, gridLon, corner, gridLon+gridDegrees/2))
	}
	// Half a percent for the difference between a sphere and the real Earth.
	wide := int(math.Ceil((float64(radius) + margin) * 1.005))
	return gridLat, gridLon, min(wide, maxServiceRadius)
}
