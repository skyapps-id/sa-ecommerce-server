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
