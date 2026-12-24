package api

import (
	"bytes"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// refuseBadText answers 400 to a request whose path or query holds a NUL
// or is not UTF-8. No name, id or filter does, and neither a PostgreSQL
// text nor a message to an agent can carry them.
func refuseBadText() gin.HandlerFunc {
	return func(c *gin.Context) {
		ok := goodText(c.Request.URL.Path)
		if ok && c.Request.URL.RawQuery != "" {
			// What does not parse is left out, as it is for the handlers.
			query, _ := url.ParseQuery(c.Request.URL.RawQuery)
			for name, values := range query {
				ok = ok && goodText(name)
				for _, v := range values {
					ok = ok && goodText(v)
				}
			}
		}
		if !ok {
			badRequest(c, "the path or query holds a NUL or is not UTF-8")
		}
	}
}

func goodText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

// cleanUserAgent keeps a User-Agent that is not UTF-8 storable: it is the one
// header that is stored, with a session and in the activity log. It is no
// reason to refuse a request.
func cleanUserAgent(c *gin.Context) {
	if ua := c.Request.UserAgent(); !utf8.ValidString(ua) {
		c.Request.Header.Set("User-Agent", strings.ToValidUTF8(ua, "\uFFFD"))
	}
}

// nulEscape finds the escape \u0000 in a JSON text that comes in parts: how
// much of it the last part ended with. PostgreSQL stores no NUL, and a plain
// one is no JSON.
type nulEscape int

func (e *nulEscape) in(part []byte) bool {
	const escape = `\u0000`
	for len(part) > 0 {
		if *e == 0 {
			at := bytes.IndexByte(part, '\\')
			if at < 0 {
				return false
			}
			part, *e = part[at+1:], 1
			continue
		}
		b := part[0]
		part = part[1:]
		switch {
		case b == escape[*e]:
			if *e++; int(*e) == len(escape) {
				return true
			}
		case b == '\\' && *e > 1:
			*e = 1
		default: // also the second of two backslashes
			*e = 0
		}
	}
	return false
}
