// Package barcode recognises retail product barcodes (GTIN): EAN-8, UPC-A,
// EAN-13 and ITF-14.
package barcode

// Is reports whether s has the format of a product barcode: 8, 12, 13 or 14
// digits. The check digit is not verified, so in-store codes are accepted.
func Is(s string) bool {
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Forms returns the ways a scanner may read the same barcode: a UPC-A code is
// also an EAN-13 code with a leading zero.
func Forms(s string) []string {
	switch {
	case len(s) == 12:
		return []string{s, "0" + s}
	case len(s) == 13 && s[0] == '0':
		return []string{s, s[1:]}
	}
	return []string{s}
}
