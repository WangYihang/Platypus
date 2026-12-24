package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// byteRangeKind tells serveFsReadRange how to translate the parsed
// Range header into a concrete (offset, length) pair on the agent
// side. We model the three single-range forms separately because
// only the suffix form needs to peek the file size first.
type byteRangeKind int

const (
	rangeKindBoth      byteRangeKind = iota // bytes=A-B
	rangeKindOpenEnded                      // bytes=A-
	rangeKindSuffix                         // bytes=-N (last N bytes)
)

// byteRangeSpec is a Range header with one range; for rangeKindSuffix only n
// counts. multipart/byteranges is not implemented: the parser returns ok=false
// and the caller sends the whole file.
type byteRangeSpec struct {
	kind  byteRangeKind
	start int64
	end   int64 // inclusive; only valid for rangeKindBoth
	n     int64 // only valid for rangeKindSuffix
}

// parseSingleByteRange parses `bytes=A-B`, `bytes=A-` or `bytes=-N`. For
// anything else, also several ranges, ok is false and the caller sends the
// whole file with 200: such a request is valid, only not supported.
func parseSingleByteRange(h string) (byteRangeSpec, bool) {
	const prefix = "bytes="
	if !strings.HasPrefix(h, prefix) {
		return byteRangeSpec{}, false
	}
	v := strings.TrimPrefix(h, prefix)
	if strings.Contains(v, ",") {
		// Multi-range: don't try to serve as multipart/byteranges.
		return byteRangeSpec{}, false
	}
	dash := strings.IndexByte(v, '-')
	if dash < 0 {
		return byteRangeSpec{}, false
	}
	left, right := v[:dash], v[dash+1:]
	if left == "" {
		// Suffix range: bytes=-N.
		if right == "" {
			return byteRangeSpec{}, false
		}
		n, err := strconv.ParseInt(right, 10, 64)
		if err != nil || n <= 0 {
			return byteRangeSpec{}, false
		}
		return byteRangeSpec{kind: rangeKindSuffix, n: n}, true
	}
	start, err := strconv.ParseInt(left, 10, 64)
	if err != nil || start < 0 {
		return byteRangeSpec{}, false
	}
	if right == "" {
		return byteRangeSpec{kind: rangeKindOpenEnded, start: start}, true
	}
	end, err := strconv.ParseInt(right, 10, 64)
	if err != nil || end < start {
		return byteRangeSpec{}, false
	}
	return byteRangeSpec{kind: rangeKindBoth, start: start, end: end}, true
}

// serveFsReadRange answers a request for one range: 206 with the slice, or 416
// with the real size when it begins past the end (RFC 7233). It is not listed
// as a transfer, as a media player asks for dozens; the activity log has one
// row for them.
func serveFsReadRange(
	c *gin.Context,
	deps FileArchiveDeps,
	files *operations.HostFiles,
	path string,
	spec byteRangeSpec,
) {
	agentID := c.Param("agent_id")
	// Suffix range needs the file size before we can compute the
	// request offset, so peek with a one-byte read whose only purpose
	// is the FileReadResponse header. The agent ships the header as
	// the first frame regardless of the data payload.
	if spec.kind == rangeKindSuffix {
		peek, err := openFileRead(c.Request.Context(), files, path, "fs-read-peek-"+agentID, 0, 1)
		if err != nil {
			refuseRead(c, deps, files, path, err)
			return
		}
		peek.close()
		size := peek.size
		if size <= 0 {
			c.Header("Content-Range", fmt.Sprintf("bytes */%d", size))
			writeCode(c, apierror.CodeRangeNotSatisfiable, "the file has %d bytes", size)
			return
		}
		n := spec.n
		if n > size {
			n = size
		}
		spec = byteRangeSpec{
			kind:  rangeKindBoth,
			start: size - n,
			end:   size - 1,
		}
	}

	// Translate the (possibly canonicalised) spec into the agent's
	// (offset, length) shape. Open-ended ranges map to length=0
	// because the agent treats Length=0 as "read to EOF".
	offset := spec.start
	var length int64
	if spec.kind == rangeKindBoth {
		length = spec.end - spec.start + 1
	}

	file, err := openFileRead(c.Request.Context(), files, path, "fs-read-range-"+agentID, offset, length)
	if err != nil {
		refuseRead(c, deps, files, path, err)
		return
	}
	defer file.close()

	size := file.size
	if offset >= size {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", size))
		writeCode(c, apierror.CodeRangeNotSatisfiable, "the file has %d bytes", size)
		return
	}

	// Clamp the inclusive end to the last real byte. This handles
	// `bytes=A-` (we picked up the file size from the header) AND
	// `bytes=A-B` where B exceeds the file (RFC 7233 says clients
	// MAY ask for one and the server clamps).
	var end int64
	if spec.kind == rangeKindBoth {
		end = spec.end
		if end >= size {
			end = size - 1
		}
	} else { // rangeKindOpenEnded
		end = size - 1
	}
	contentLen := end - offset + 1
	contentRange := fmt.Sprintf("bytes %d-%d/%d", offset, end, size)
	deps.Activity.PartRead(files.Host, path, contentRange)

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fileAttachment(path))
	c.Header("Accept-Ranges", "bytes")
	c.Header("Content-Range", contentRange)
	c.Header("Content-Length", fmt.Sprintf("%d", contentLen))
	c.Status(http.StatusPartialContent)

	for {
		data, err := file.next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				breakResponse(c)
			}
			return
		}
		if _, werr := c.Writer.Write(data); werr != nil {
			return
		}
		c.Writer.Flush()
	}
}
