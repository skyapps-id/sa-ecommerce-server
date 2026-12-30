package kiriminaja

import "sync"

// areaCache keeps the villages looked up so far: they do not change, and the
// API allows few calls a minute. It holds at most every village (about 84 thousand).
type areaCache struct{ m sync.Map }

func (c *areaCache) get(code string) (area, bool) {
	if code == "" {
		return area{}, false
	}
	v, ok := c.m.Load(code)
	if !ok {
		return area{}, false
	}
	return v.(area), true
}

func (c *areaCache) put(code string, a area) {
	if code != "" {
		c.m.Store(code, a)
	}
}
