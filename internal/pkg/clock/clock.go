// Package clock is the server's single source of "now"; tests may replace it.
package clock

import (
	"sync/atomic"
	"time"
)

var override atomic.Pointer[func() time.Time]

// Now returns the current time in UTC.
func Now() time.Time {
	if fn := override.Load(); fn != nil {
		return (*fn)().UTC()
	}
	return time.Now().UTC()
}

// Set replaces the clock; nil restores the wall clock.
func Set(fn func() time.Time) {
	if fn == nil {
		override.Store(nil)
		return
	}
	override.Store(&fn)
}
