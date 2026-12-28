package entity

import (
	"reflect"
	"testing"
)

func TestRegionLevelAndPath(t *testing.T) {
	cases := []struct {
		code  string
		level int
		path  []string
	}{
		{"31", 1, []string{"31"}},
		{"31.71", 2, []string{"31", "31.71"}},
		{"31.71.01", 3, []string{"31", "31.71", "31.71.01"}},
		{"31.71.01.1001", 4, []string{"31", "31.71", "31.71.01", "31.71.01.1001"}},
		{"", 0, nil},
		{"3", 0, nil},
		{"31.7", 0, nil},
		{"31.71.01.100", 0, nil},
		{"31.71.01.1001.1", 0, nil},
		{"ab", 0, nil},
	}
	for _, tc := range cases {
		if got := RegionLevel(tc.code); got != tc.level {
			t.Errorf("RegionLevel(%q) = %d, want %d", tc.code, got, tc.level)
		}
		if got := RegionPath(tc.code); !reflect.DeepEqual(got, tc.path) {
			t.Errorf("RegionPath(%q) = %v, want %v", tc.code, got, tc.path)
		}
	}
}
