package entity

import "regexp"

// Region levels (RFC 0007): the code carries the hierarchy, e.g. 11, 11.01,
// 11.01.01, 11.01.01.2001.
const (
	RegionProvince = 1
	RegionCity     = 2
	RegionDistrict = 3
	RegionVillage  = 4
)

// Region is an administrative region from the Kepmendagri list. PostalCode is
// set on villages; Latitude and Longitude on provinces and cities.
type Region struct {
	Code       string
	ParentCode string
	Level      int
	Name       string
	PostalCode string
	Latitude   *float64
	Longitude  *float64
}

var regionCode = regexp.MustCompile(`^\d{2}(\.\d{2}(\.\d{2}(\.\d{4})?)?)?$`)

// RegionLevel is the level a code would have, or 0 when it is malformed.
func RegionLevel(code string) int {
	if !regionCode.MatchString(code) {
		return 0
	}
	level := 1
	for _, r := range code {
		if r == '.' {
			level++
		}
	}
	return level
}

// RegionPath is the code and its ancestors, province first.
func RegionPath(code string) []string {
	level := RegionLevel(code)
	if level == 0 {
		return nil
	}
	ends := []int{2, 5, 8, 13}
	out := make([]string, level)
	for i := range out {
		out[i] = code[:ends[i]]
	}
	return out
}
