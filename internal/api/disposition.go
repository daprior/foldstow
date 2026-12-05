package api

import (
	"fmt"
	"strings"
	"unicode"
)

// contentDisposition builds an RFC 6266 header value with an ASCII fallback
// and a UTF-8 "filename*" parameter for non-ASCII names.
func contentDisposition(kind, filename string) string {
	ascii := true
	var fallback strings.Builder
	for _, r := range filename {
		switch {
		case r > unicode.MaxASCII:
			ascii = false
			fallback.WriteByte('_')
		case r == '"' || r == '\\' || r < 0x20 || r == 0x7f:
			fallback.WriteByte('_')
		default:
			fallback.WriteRune(r)
		}
	}
	v := kind + `; filename="` + fallback.String() + `"`
	if !ascii {
		v += "; filename*=UTF-8''" + rfc5987Encode(filename)
	}
	return v
}

// rfc5987Encode percent-encodes everything outside the attr-char set.
func rfc5987Encode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if isAttrChar(c) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isAttrChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", c) >= 0
}
