package reports

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSegmentTripsAndStopsAndSummary(t *testing.T) {
	devID := uuid.New()
	base := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)

	pts := []PositionPoint{
		// Stop for 4 minutes
		{DeviceID: devID, FixTime: base, Latitude: 13.0827, Longitude: 80.2707, SpeedKPH: 0, HoursMS: 1000},
		{DeviceID: devID, FixTime: base.Add(2 * time.Minute), Latitude: 13.0827, Longitude: 80.2707, SpeedKPH: 0, HoursMS: 1000},
		{DeviceID: devID, FixTime: base.Add(4 * time.Minute), Latitude: 13.0827, Longitude: 80.2707, SpeedKPH: 0, HoursMS: 1000},
		// Trip for 3 minutes moving ~3km
		{DeviceID: devID, FixTime: base.Add(5 * time.Minute), Latitude: 13.0850, Longitude: 80.2730, SpeedKPH: 40, HoursMS: 61000},
		{DeviceID: devID, FixTime: base.Add(6 * time.Minute), Latitude: 13.0950, Longitude: 80.2830, SpeedKPH: 60, HoursMS: 121000},
		{DeviceID: devID, FixTime: base.Add(8 * time.Minute), Latitude: 13.1050, Longitude: 80.2930, SpeedKPH: 50, HoursMS: 241000},
	}

	trips, stops := SegmentTripsAndStops(pts, DefaultSegmentConfig())
	require.Len(t, stops, 1)
	assert.Equal(t, int64(240), stops[0].DurationSec)
	require.Len(t, trips, 1)
	assert.Greater(t, trips[0].DistanceM, 1000.0)
	assert.Equal(t, 60.0, trips[0].MaxSpeedKPH)

	summary := BuildSummary(devID, "Truck 1", pts, 2, 5)
	assert.Equal(t, 60.0, summary.MaxSpeedKPH)
	assert.Equal(t, int64(240000), summary.EngineHoursMS)
	assert.Equal(t, int64(2), summary.OverspeedCount)
	assert.Equal(t, int64(5), summary.EventsCount)
}

func TestCSVFormulaInjectionAndValidXLSX(t *testing.T) {
	assert.Equal(t, "'=SUM(A1:A2)", SanitizeCSVCell("=SUM(A1:A2)"))
	assert.Equal(t, "'+cmd", SanitizeCSVCell("+cmd"))
	assert.Equal(t, "'-1", SanitizeCSVCell("-1"))
	assert.Equal(t, "'@evil", SanitizeCSVCell("@evil"))
	assert.Equal(t, "Safe Address", SanitizeCSVCell("Safe Address"))

	var csvBuf bytes.Buffer
	require.NoError(t, WriteRouteCSV(&csvBuf, []PositionPoint{
		{FixTime: time.Now().UTC(), Latitude: 13.08, Longitude: 80.27, SpeedKPH: 45, Valid: true, Address: "=HYPERLINK(\"http://bad\")"},
	}))
	assert.True(t, strings.Contains(csvBuf.String(), "'=HYPERLINK"))

	var xlsxBuf bytes.Buffer
	require.NoError(t, WriteSummaryXLSX(&xlsxBuf, []Summary{
		{DeviceID: uuid.New(), DeviceName: "Van-1", DistanceM: 12500, MaxSpeedKPH: 82, AvgSpeedKPH: 44, EngineHoursMS: 7200000, OverspeedCount: 1, EventsCount: 3, PointsCount: 50},
	}))
	zr, err := zip.NewReader(bytes.NewReader(xlsxBuf.Bytes()), int64(xlsxBuf.Len()))
	require.NoError(t, err)
	names := make(map[string]bool)
	for _, f := range zr.File {
		names[f.Name] = true
	}
	assert.True(t, names["[Content_Types].xml"])
	assert.True(t, names["xl/workbook.xml"])
	assert.True(t, names["xl/worksheets/sheet1.xml"])
}
