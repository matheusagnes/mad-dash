package places

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"app/engine/failure"
)

const (
	// MaxShapes is how many places a map of an organization has.
	MaxShapes = 1500
	// maxDrawn is what a clean map takes. It goes with each answer of a card.
	maxDrawn   = 400 << 10
	maxName    = 120
	ownWidth   = 1000
	maxTall    = 3 // times the width
	maxCorners = 1_000_000
)

type shape struct {
	name  string
	rings [][][2]float64
}

// Clean makes a drawing out of a GeoJSON file, with the names that are in one of the
// properties. Only outlines and names are left of what somebody sent.
func Clean(content []byte, property string) (*Region, error) {
	var file struct {
		Type     string `json:"type"`
		Features []struct {
			Properties map[string]any `json:"properties"`
			Geometry   *struct {
				Type        string `json:"type"`
				Coordinates any    `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(content, &file); err != nil || file.Type != "FeatureCollection" {
		return nil, wrong("type", "This is not a GeoJSON file with a FeatureCollection.")
	}
	if len(file.Features) == 0 || len(file.Features) > MaxShapes {
		return nil, wrong("count", fmt.Sprintf("A map has from 1 to %d places.", MaxShapes))
	}
	var shapes []*shape
	byName := map[string]*shape{}
	corners := 0
	for _, feature := range file.Features {
		if feature.Geometry == nil {
			continue
		}
		name := ""
		switch value := feature.Properties[property].(type) {
		case string:
			name = value
		case float64:
			name = strconv.FormatFloat(value, 'f', -1, 64)
		}
		if name = strings.Join(strings.Fields(name), " "); name == "" || len([]rune(name)) > maxName {
			return nil, wrong("name", fmt.Sprintf("Every place needs a name of up to %d characters in %q.", maxName, property))
		}
		var polygons []any
		switch coordinates, _ := feature.Geometry.Coordinates.([]any); feature.Geometry.Type {
		case "Polygon":
			polygons = []any{coordinates}
		case "MultiPolygon":
			polygons = coordinates
		default:
			return nil, wrong("shape", "Only outlines (Polygon and MultiPolygon) can be a map.")
		}
		// The parts of one place may come apart.
		one := byName[plain(name)]
		if one == nil {
			one = &shape{name: name}
			byName[plain(name)] = one
			shapes = append(shapes, one)
		}
		for _, polygon := range polygons {
			rings, _ := polygon.([]any)
			for _, written := range rings {
				ring, err := points(written)
				if err != nil {
					return nil, err
				}
				if corners += len(ring); corners > maxCorners {
					return nil, wrong("size", "This map has too many points. Simplify it first.")
				}
				one.rings = append(one.rings, ring)
			}
		}
	}

	return draw(shapes)
}

func points(written any) ([][2]float64, error) {
	list, _ := written.([]any)
	ring := make([][2]float64, 0, len(list))
	for _, item := range list {
		pair, _ := item.([]any)
		if len(pair) < 2 {
			return nil, wrong("shape", "An outline has something that is not a point.")
		}
		longitude, isNumber := pair[0].(float64)
		latitude, isToo := pair[1].(float64)
		if !isNumber || !isToo {
			return nil, wrong("shape", "An outline has something that is not a point.")
		}
		if math.Abs(longitude) > 180 || math.Abs(latitude) > 90 {
			return nil, wrong("projection", "The points must be longitude and latitude in degrees (WGS 84).")
		}
		ring = append(ring, [2]float64{longitude, latitude})
	}

	return ring, nil
}

func draw(shapes []*shape) (*Region, error) {
	west, east, south, north := 180.0, -180.0, 90.0, -90.0
	for _, one := range shapes {
		for _, ring := range one.rings {
			for _, point := range ring {
				west, east = min(west, point[0]), max(east, point[0])
				south, north = min(south, point[1]), max(north, point[1])
			}
		}
	}
	if east <= west || north <= south {
		return nil, wrong("shape", "There is no outline in this file.")
	}
	across := ownWidth / (east - west)
	down := across / max(0.1, math.Cos((south+north)/2*math.Pi/180))
	if tall := down * (north - south) / ownWidth; tall > maxTall {
		across, down = across*maxTall/tall, down*maxTall/tall
	}
	frame := Frame{math.Ceil(across * (east - west)), math.Ceil(down * (north - south)), [4]float64{across, -across * west, -down, down * north}}

	places := make([][]string, len(shapes))
	for i, one := range shapes {
		places[i] = []string{"s" + strconv.Itoa(i+1), one.name, frame.outline(one.rings)}
	}

	return drawing(frame, places)
}

func drawing(frame Frame, places [][]string) (*Region, error) {
	var content bytes.Buffer
	if err := json.MarshalWrite(&content, map[string]any{
		"view": fmt.Sprintf("0 0 %g %g", frame.Width, frame.Height), "at": frame.At, "places": places,
	}, json.Deterministic(true)); err != nil {
		return nil, fmt.Errorf("places: %w", err)
	}
	if content.Len() > maxDrawn {
		return nil, wrong("size", "This map has too many details. Simplify its outlines first.")
	}

	return Read(content.Bytes())
}

// outline is a path of whole units, without the points that fall in the same place or in the
// same line. A shape that is too small to be seen is a square.
func (f Frame) outline(rings [][][2]float64) string {
	var path strings.Builder
	var last [2]int
	for _, ring := range rings {
		var corners [][2]int
		for _, point := range ring {
			x, y, _ := f.Place(point[1], point[0])
			corner := [2]int{int(math.Round(x)), int(math.Round(y))}
			last = corner
			n := len(corners)
			if n > 0 && corners[n-1] == corner {
				continue
			}
			if n > 1 && straight(corners[n-2], corners[n-1], corner) {
				corners[n-1] = corner

				continue
			}
			corners = append(corners, corner)
		}
		if len(corners) > 1 && corners[0] == corners[len(corners)-1] {
			corners = corners[:len(corners)-1]
		}
		if len(corners) < 3 {
			continue
		}
		fmt.Fprintf(&path, "M%d %dl", corners[0][0], corners[0][1])
		for i := 1; i < len(corners); i++ {
			if i > 1 {
				path.WriteByte(' ')
			}
			fmt.Fprintf(&path, "%d %d", corners[i][0]-corners[i-1][0], corners[i][1]-corners[i-1][1])
		}
		path.WriteByte('z')
	}
	if path.Len() == 0 {
		return fmt.Sprintf("M%d %dh4v4h-4z", last[0]-2, last[1]-2)
	}

	return path.String()
}

func straight(a, b, c [2]int) bool {
	return (b[0]-a[0])*(c[1]-b[1]) == (b[1]-a[1])*(c[0]-b[0]) && (b[0]-a[0])*(c[0]-b[0]) >= 0 && (b[1]-a[1])*(c[1]-b[1]) >= 0
}

func wrong(reason, message string) error {
	return failure.New(failure.Invalid, message, failure.Details("field", "file", "reason", reason))
}

// path is what outline writes.
var path = regexp.MustCompile(`\A(M-?\d{1,5} -?\d{1,5}(l-?\d{1,5} -?\d{1,5}( -?\d{1,5} -?\d{1,5})*z|h4v4h-4z))+\z`)

// Drawn reads a drawing that Clean made and that somebody else kept, in a file for instance. It
// may have been changed there, so nothing but outlines and names is left of it either.
func Drawn(content []byte) (*Region, error) {
	var file struct {
		View   string     `json:"view"`
		At     [4]float64 `json:"at"`
		Places [][]string `json:"places"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, wrong("type", "This is not a drawing of a map.")
	}
	if len(file.Places) == 0 || len(file.Places) > MaxShapes {
		return nil, wrong("count", fmt.Sprintf("A map has from 1 to %d places.", MaxShapes))
	}
	var frame Frame
	if _, err := fmt.Sscanf(file.View, "0 0 %g %g", &frame.Width, &frame.Height); err != nil ||
		!(frame.Width >= 1 && frame.Width <= ownWidth+1 && frame.Height >= 1 && frame.Height <= ownWidth*maxTall+1) || file.At[0] <= 0 || file.At[2] >= 0 {
		return nil, wrong("shape", "This is not a drawing of a map.")
	}
	frame.At = file.At
	for i, place := range file.Places {
		if len(place) != 3 || strings.TrimSpace(place[1]) == "" || len([]rune(place[1])) > maxName || !path.MatchString(place[2]) {
			return nil, wrong("shape", "A place of this map has no name or no outline.")
		}
		place[0] = "s" + strconv.Itoa(i+1)
	}

	return drawing(frame, file.Places)
}
