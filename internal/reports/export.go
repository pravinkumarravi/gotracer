package reports

import (
	"archive/zip"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// SanitizeCSVCell neutralizes spreadsheet formula injection by prefixing risky leading characters.
func SanitizeCSVCell(raw string) string {
	if raw == "" {
		return ""
	}
	switch raw[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + raw
	default:
		return raw
	}
}

// WriteRouteCSV streams positions as RFC-4180 CSV with formula-injection neutralization.
func WriteRouteCSV(w io.Writer, positions []PositionPoint) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"fix_time_utc", "latitude", "longitude", "altitude_m", "speed_kph", "course", "valid", "address"}); err != nil {
		return err
	}
	for _, p := range positions {
		row := []string{
			p.FixTime.UTC().Format(time.RFC3339),
			strconv.FormatFloat(p.Latitude, 'f', 6, 64),
			strconv.FormatFloat(p.Longitude, 'f', 6, 64),
			strconv.FormatFloat(p.AltitudeM, 'f', 1, 64),
			strconv.FormatFloat(p.SpeedKPH, 'f', 2, 64),
			strconv.FormatFloat(p.Course, 'f', 1, 64),
			strconv.FormatBool(p.Valid),
			SanitizeCSVCell(p.Address),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteTripsCSV streams trips as RFC-4180 CSV with formula-injection neutralization.
func WriteTripsCSV(w io.Writer, trips []Trip) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"start_time_utc", "end_time_utc", "duration_sec", "distance_m", "avg_speed_kph", "max_speed_kph", "start_address", "end_address"}); err != nil {
		return err
	}
	for _, t := range trips {
		row := []string{
			t.StartTime.UTC().Format(time.RFC3339),
			t.EndTime.UTC().Format(time.RFC3339),
			strconv.FormatInt(t.DurationSec, 10),
			strconv.FormatFloat(t.DistanceM, 'f', 1, 64),
			strconv.FormatFloat(t.AvgSpeedKPH, 'f', 2, 64),
			strconv.FormatFloat(t.MaxSpeedKPH, 'f', 2, 64),
			SanitizeCSVCell(t.StartAddress),
			SanitizeCSVCell(t.EndAddress),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteSummaryXLSX emits a minimal, valid OOXML .xlsx workbook using only Go stdlib.
func WriteSummaryXLSX(w io.Writer, summaries []Summary) error {
	zw := zip.NewWriter(w)

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets><sheet name="Summary" sheetId="1" r:id="rId1"/></sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`,
		"xl/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>
  <fills count="1"><fill><patternFill patternType="none"/></fill></fills>
  <borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
  <cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" applyFont="1"/></cellXfs>
</styleSheet>`,
		"xl/worksheets/sheet1.xml": buildSummarySheetXML(summaries),
	}

	for name, content := range files {
		fw, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(fw, content); err != nil {
			return err
		}
	}
	return zw.Close()
}

func buildSummarySheetXML(summaries []Summary) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)

	headers := []string{"Device ID", "Device Name", "Distance (km)", "Max Speed (kph)", "Avg Speed (kph)", "Engine Hours", "Overspeed Events", "Total Events", "Points"}
	b.WriteString(`<row r="1">`)
	for i, h := range headers {
		col := string(rune('A' + i))
		fmt.Fprintf(&b, `<c r="%s1" t="inlineStr" s="1"><is><t>%s</t></is></c>`, col, xmlEscape(h))
	}
	b.WriteString(`</row>`)

	for idx, s := range summaries {
		r := idx + 2
		fmt.Fprintf(&b, `<row r="%d">`, r)
		fmt.Fprintf(&b, `<c r="A%d" t="inlineStr"><is><t>%s</t></is></c>`, r, xmlEscape(s.DeviceID.String()))
		fmt.Fprintf(&b, `<c r="B%d" t="inlineStr"><is><t>%s</t></is></c>`, r, xmlEscape(SanitizeCSVCell(s.DeviceName)))
		fmt.Fprintf(&b, `<c r="C%d"><v>%.3f</v></c>`, r, s.DistanceM/1000.0)
		fmt.Fprintf(&b, `<c r="D%d"><v>%.2f</v></c>`, r, s.MaxSpeedKPH)
		fmt.Fprintf(&b, `<c r="E%d"><v>%.2f</v></c>`, r, s.AvgSpeedKPH)
		fmt.Fprintf(&b, `<c r="F%d"><v>%.2f</v></c>`, r, float64(s.EngineHoursMS)/3600000.0)
		fmt.Fprintf(&b, `<c r="G%d"><v>%d</v></c>`, r, s.OverspeedCount)
		fmt.Fprintf(&b, `<c r="H%d"><v>%d</v></c>`, r, s.EventsCount)
		fmt.Fprintf(&b, `<c r="I%d"><v>%d</v></c>`, r, s.PointsCount)
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
