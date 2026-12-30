package mail

import "strings"

// Reserved: a domain nobody has (RFC 2606). Sending there only bounces, and
// bounces cost the sender its reputation.
func Reserved(email string) bool {
	domain := strings.ToLower(email[strings.LastIndex(email, "@")+1:])
	for _, d := range []string{"test", "example", "invalid", "localhost", "example.com", "example.net", "example.org"} {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}
