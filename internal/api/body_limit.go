package api

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/operations"
)

const (
	// defaultBodyLimit bounds the body of a request to every route that
	// bodyRules does not name, unless --max-request-size says otherwise.
	// The largest ones, a bulk operation on
	// hundreds of hosts or an archive of thousands of paths, stay well
	// below it.
	defaultBodyLimit = 1 << 20
	// signInBodyLimit is for the routes that answer without a session.
	signInBodyLimit = 16 << 10
	// pluginBodyLimit fits the largest module an agent takes
	// (pluginbundle.MaxWasmBytes, 64 MiB) as base64, with its manifest.
	pluginBodyLimit = 96 << 20
	// defaultBodyTimeout is how long a client may take to send a body.
	defaultBodyTimeout = 30 * time.Second
)

// maxRequestSize is --max-request-size in bytes, 0 while it is not set.
var maxRequestSize atomic.Int64

// SetMaxRequestSize replaces the default limit. The server calls it with
// its option before it takes requests.
func SetMaxRequestSize(bytes int64) { maxRequestSize.Store(bytes) }

// bodyRule is what a route takes instead of the default.
type bodyRule struct {
	limit int64
	// slow routes take large bodies, so the client has no deadline.
	slow bool
	// streamed routes pass the body on as it comes and keep none of it:
	// its size has no limit, or that of limit for its declared length, and
	// the handler ends a client that is silent.
	streamed bool
	// sealed bodies are encrypted, so any bytes are right. All other ones that
	// are not streamed are JSON.
	sealed bool
}

// bodyRules names, by method and route, what does not take the default
// limit. TestEveryRouteLimitsItsBody holds it to the routes of the server.
var bodyRules = map[string]bodyRule{
	"POST /api/v1/auth/login":              {limit: signInBodyLimit},
	"POST /api/v1/auth/passkey":            {limit: signInBodyLimit},
	"POST /api/v1/auth/passkey/options":    {limit: signInBodyLimit},
	"POST /api/v1/auth/bootstrap":          {limit: signInBodyLimit},
	"POST /api/v1/auth/refresh":            {limit: signInBodyLimit},
	"POST /api/v1/auth/cli-codes/exchange": {limit: signInBodyLimit},
	"POST /api/v1/auth/link":               {limit: signInBodyLimit},
	"POST /api/v1/auth/link/account":       {limit: signInBodyLimit},
	"POST /api/v1/auth/link/password":      {limit: signInBodyLimit},
	"POST /api/v1/agents/enroll":           {limit: maxEnrollRequestBytes, sealed: true},
	"POST /api/v1/setup/restore":           {limit: signInBodyLimit},
	"POST /api/v1/setup/restore/unlock":    {limit: signInBodyLimit},
	"POST /api/v1/setup/restore/confirm":   {limit: signInBodyLimit},
	// One part of the file; the key is checked before it is read.
	"PUT /api/v1/setup/restore/part": {limit: backup.PartSize, slow: true},

	"POST /api/v1/projects/:pid/agents/:agent_id/plugins":   {limit: pluginBodyLimit, slow: true},
	"POST /api/v1/projects/:pid/agents/bulk/install_plugin": {limit: pluginBodyLimit, slow: true},

	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/write":  {streamed: true},
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/upload": {streamed: true},
	// Kept as it comes, encrypted; the handler refuses more without a length.
	"POST /api/v1/projects/:pid/files/held": {streamed: true, limit: operations.MaxHeldFile},
	// One part; a request without a length is refused as one of the wrong length.
	"PUT /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id": {streamed: true, limit: operations.UploadPartSize},
}

// limitBodies bounds the size of every request body, and the time a client
// takes to send it, before a handler or the check of a token reads it.
func limitBodies(timeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		req := c.Request
		rule, named := bodyRules[req.Method+" "+c.FullPath()]
		if !named {
			rule.limit = cmp.Or(maxRequestSize.Load(), defaultBodyLimit)
		}
		if req.Body == nil || req.Body == http.NoBody {
			return
		}
		if rule.limit > 0 && req.ContentLength > rule.limit {
			refuseBody(c, apierror.CodeTooLarge, named, rule.limit)
			return
		}
		if rule.streamed {
			c.Next()
			// The server sends the answer to a refusal only after the rest of
			// the body, which may never come.
			_ = http.NewResponseController(c.Writer).SetReadDeadline(time.Now().Add(timeout))
			return
		}
		body := &limitedBody{ReadCloser: http.MaxBytesReader(c.Writer, req.Body, rule.limit), left: req.ContentLength, sealed: rule.sealed}
		if !rule.slow {
			// Not every ResponseWriter has deadlines (tests); the size is
			// bounded all the same.
			if rc := http.NewResponseController(c.Writer); rc.SetReadDeadline(time.Now().Add(timeout)) == nil {
				body.done = func() { _ = rc.SetReadDeadline(time.Time{}) }
			}
		}
		req.Body = body
		defer answerBodyFailure(c, named, rule.limit)
		c.Next()
	}
}

// answerBodyFailure, deferred, answers a bodyFailure.
func answerBodyFailure(c *gin.Context, named bool, limit int64) {
	switch failure := recover().(type) {
	case nil:
	case bodyFailure:
		refuseBody(c, apierror.Code(failure), named, limit)
	default:
		panic(failure)
	}
}

// refuseBody is the one answer to a body that is too large, too slow or holds
// a NUL. It names the option of the limit, unless the route is named in bodyRules.
func refuseBody(c *gin.Context, code apierror.Code, named bool, limit int64) {
	msg := "request body too large"
	switch {
	case code == apierror.CodeInvalidArgument:
		msg = `the JSON body holds a NUL (\u0000)`
	case code == apierror.CodeRequestTimeout:
		msg = "request body took too long"
	case !named:
		msg = fmt.Sprintf("request body too large: this server takes %d MiB (--max-request-size)", limit>>20)
	}
	if !c.Writer.Written() {
		c.Header("Connection", "close")
	}
	writeCode(c, code, "%s", msg)
}

// bodyFailure is the error code of a body that went over its limit or holds a
// NUL. Reading
// such a body panics with it, back to limitBodies: some handlers take a
// body that they cannot parse for one that was left out, and the others
// would each have to tell this from a syntax error.
type bodyFailure apierror.Code

type limitedBody struct {
	io.ReadCloser
	// left is how much of the declared length is still to come; negative
	// from the start when none was declared.
	left int64
	// done takes the deadline off the connection, so that it bounds the
	// body and not the answer.
	done func()

	sealed bool
	nul    nulEscape
}

func (b *limitedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		panic(bodyFailure(apierror.CodeTooLarge))
	case errors.Is(err, os.ErrDeadlineExceeded):
		panic(bodyFailure(apierror.CodeRequestTimeout))
	case !b.sealed && b.nul.in(p[:n]):
		panic(bodyFailure(apierror.CodeInvalidArgument))
	}
	declared := b.left > 0
	b.left -= int64(n)
	if b.done != nil && (err != nil || declared && b.left <= 0) {
		b.done()
		b.done = nil
	}
	return n, err
}
