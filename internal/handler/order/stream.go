package order

import (
	"io"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
)

const (
	// pingEvery keeps proxies from closing a quiet stream.
	pingEvery = 25 * time.Second
	// streamFor ends a stream now and then, so the browser reconnects and its
	// access is checked again.
	streamFor = 30 * time.Minute
)

// streamChanges writes a "change" event for every signal until the reader
// leaves, the channel closes or streamFor passes.
func streamChanges(c echo.Context, changes <-chan struct{}) error {
	// An event without a data line is never delivered.
	return stream(c, changes, func(struct{}) string { return "event: change\ndata: {}\n\n" })
}

// stream writes what render makes of every signal.
func stream[T any](c echo.Context, changes <-chan T, render func(T) string) error {
	w := c.Response()
	w.Header().Set(echo.HeaderContentType, "text/event-stream")
	w.Header().Set(echo.HeaderCacheControl, "private, no-store")
	// nginx: pass events on at once.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(s string) bool {
		if _, err := io.WriteString(w, s); err != nil {
			return false
		}
		return http.NewResponseController(w).Flush() == nil
	}
	if !send("retry: 3000\n\n") {
		return nil
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	end := time.NewTimer(streamFor)
	defer end.Stop()
	for {
		select {
		case <-c.Request().Context().Done():
			return nil
		case <-end.C:
			return nil
		case <-ping.C:
			if !send(": ping\n\n") {
				return nil
			}
		case v, ok := <-changes:
			if !ok || !send(render(v)) {
				return nil
			}
		}
	}
}
