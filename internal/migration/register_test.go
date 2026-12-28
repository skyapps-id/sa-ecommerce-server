package migration

import (
	"regexp"
	"testing"
)

func TestMigrationsOrderedAndUnique(t *testing.T) {
	m := NewMigrator(nil)
	RegisterAll(m)

	version := regexp.MustCompile(`^\d{10}$`)
	prev := ""
	for _, mig := range m.migrations {
		if !version.MatchString(mig.Version) {
			t.Errorf("version %q is not YYYYMMDDNN", mig.Version)
		}
		if mig.Version <= prev {
			t.Errorf("version %s registered after %s", mig.Version, prev)
		}
		if mig.Up == nil || mig.Down == nil || mig.Description == "" {
			t.Errorf("migration %s is incomplete", mig.Version)
		}
		prev = mig.Version
	}
}

func TestRegionsDataParses(t *testing.T) {
	rows, err := parseRegions(regionsData)
	if err != nil {
		t.Fatal(err)
	}
	levels := map[int]int{}
	seen := map[string]bool{}
	for _, r := range rows {
		levels[r.level]++
		if r.parent != "" && !seen[r.parent] {
			t.Fatalf("%s comes before its parent %s", r.code, r.parent)
		}
		seen[r.code] = true
		if r.level == 4 && r.postal == nil {
			t.Errorf("village %s has no postal code", r.code)
		}
	}
	if levels[1] < 30 || levels[2] < 500 || levels[3] < 7000 || levels[4] < 80000 {
		t.Errorf("unexpected region counts %v", levels)
	}
}
