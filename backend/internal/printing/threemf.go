package printing

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// What the slicer wrote into a Bambu 3MF (Metadata/slice_info.config): per plate
// the predicted time, the weight, every filament, plus the plate's preview.

type SlicedFilament struct {
	ID     int     `json:"id"` // slicer's filament number, 1 = first
	Type   string  `json:"type"`
	Color  string  `json:"color"` // #rrggbb
	Grams  float64 `json:"grams"`
	Meters float64 `json:"meters"`
}

type SlicedPlate struct {
	Index             int
	PredictionSeconds *float64
	WeightGrams       *float64
	Filaments         []SlicedFilament
	Thumbnail         []byte
	// GcodeMD5 of Metadata/plate_<n>.gcode (P2S/H2 want it in project_file); "" without G-code.
	GcodeMD5 string
	// ProjectFilaments: how many filaments the whole project has (the AMS mapping must be this long on P2S/H2).
	ProjectFilaments int
}

var filamentColourRe = regexp.MustCompile(`(?m)^; filament_colour = (.*)$`)
var filamentIDsRe = regexp.MustCompile(`(?m)^; filament_ids = (.*)$`)

// projectFilaments counts the ';'-separated entries of the "; filament_colour =" header in the G-code.
func projectFilaments(gcode []byte) int {
	head := gcode
	if len(head) > 32<<10 {
		head = head[:32<<10]
	}
	for _, re := range []*regexp.Regexp{filamentColourRe, filamentIDsRe} {
		if m := re.FindSubmatch(head); m != nil {
			n := 0
			for _, part := range strings.Split(string(m[1]), ";") {
				if strings.TrimSpace(part) != "" {
					n++
				}
			}
			if n > 0 {
				return n
			}
		}
	}
	return 0
}

var (
	plateRe    = regexp.MustCompile(`(?s)<plate>(.*?)</plate>`)
	filamentRe = regexp.MustCompile(`<filament\b[^>]*/?>`)
	plateOfRe  = regexp.MustCompile(`plate_(\d+)\.gcode`)
)

func xmlAttr(tag, name string) string {
	m := regexp.MustCompile(`\b` + name + `="([^"]*)"`).FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return m[1]
}

func metadata(block, key string) string {
	m := regexp.MustCompile(`<metadata\s+key="` + key + `"\s+value="([^"]*)"`).FindStringSubmatch(block)
	if m == nil {
		return ""
	}
	return m[1]
}

func fnum(s string) *float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &f
}

const maxZipEntry = 64 << 20

func readZipFile(r *zip.Reader, name string) []byte {
	for _, f := range r.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			defer rc.Close()
			b, _ := io.ReadAll(io.LimitReader(rc, maxZipEntry))
			return b
		}
	}
	return nil
}

// readThreeMf returns all plates of a sliced 3MF.
func readThreeMf(file []byte) ([]SlicedPlate, error) {
	zr, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, fmt.Errorf("kein 3MF: %w", err)
	}
	info := string(readZipFile(zr, "Metadata/slice_info.config"))
	plates := []SlicedPlate{}
	for _, m := range plateRe.FindAllStringSubmatch(info, -1) {
		block := m[1]
		idx := 1
		if v := fnum(metadata(block, "index")); v != nil {
			idx = int(*v)
		}
		p := SlicedPlate{Index: idx, PredictionSeconds: fnum(metadata(block, "prediction")), WeightGrams: fnum(metadata(block, "weight")), Filaments: []SlicedFilament{}}
		for _, tag := range filamentRe.FindAllString(block, -1) {
			f := SlicedFilament{Type: xmlAttr(tag, "type"), Color: strings.ToLower(trunc(xmlAttr(tag, "color"), 7))}
			if v := fnum(xmlAttr(tag, "id")); v != nil {
				f.ID = int(*v)
			}
			if v := fnum(xmlAttr(tag, "used_g")); v != nil {
				f.Grams = *v
			}
			if v := fnum(xmlAttr(tag, "used_m")); v != nil {
				f.Meters = *v
			}
			// the slicer numbers at most 32 filaments; the AMS mapping makes an array of the highest
			if f.ID >= 1 && f.ID <= 32 {
				p.Filaments = append(p.Filaments, f)
			}
		}
		p.Thumbnail = readZipFile(zr, fmt.Sprintf("Metadata/plate_%d.png", idx))
		if g := readZipFile(zr, fmt.Sprintf("Metadata/plate_%d.gcode", idx)); g != nil {
			p.GcodeMD5 = fmt.Sprintf("%x", md5.Sum(g))
			p.ProjectFilaments = projectFilaments(g)
		}
		plates = append(plates, p)
	}
	return plates, nil
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// plateOf: "/data/Metadata/plate_2.gcode" → 2; the first plate when not said.
func plateOf(gcodeFile string) int {
	if m := plateOfRe.FindStringSubmatch(gcodeFile); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 1
}
