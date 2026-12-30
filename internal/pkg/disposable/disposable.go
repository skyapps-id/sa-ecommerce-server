// Package disposable knows the throwaway email services (YOPmail, Mailinator,
// temp-mail, …) whose inboxes anyone can open without signing in.
package disposable

import (
	"strings"
	"sync"
)

var domains = sync.OnceValue(func() map[string]struct{} {
	lines := strings.Fields(domainList)
	m := make(map[string]struct{}, len(lines))
	for _, d := range lines {
		m[d] = struct{}{}
	}
	return m
})

// Email reports whether a normalized address belongs to such a service. A
// subdomain counts as well: they hand those out too.
func Email(email string) bool {
	d := strings.TrimSuffix(email[strings.LastIndexByte(email, '@')+1:], ".")
	for {
		if _, ok := domains()[d]; ok {
			return true
		}
		_, parent, ok := strings.Cut(d, ".")
		if !ok {
			return false
		}
		d = parent
	}
}
