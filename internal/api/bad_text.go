package api

import (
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
