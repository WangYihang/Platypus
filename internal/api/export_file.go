package api

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/httpgzip"
)

// exportFile is the file of an export that is read page by page (#561). It
// is kept compressed until it is complete: what the headers say is known
// only then, an error on the way is still an answer of its own, and nothing
// is read from the database while a slow client takes the file.
type exportFile[T any] struct {
	json bool
	row  func(*T) []string
	buf  bytes.Buffer
	zip  *gzip.Writer
	csv  *csv.Writer
	size int
	rows int
}

// newExportFile starts a file in format, json or csv. The rows are the list
// called list of a JSON file, its first field. Those of a CSV file come
// below head and are made by row.
func newExportFile[T any](format, list string, head []string, row func(*T) []string) *exportFile[T] {
	f := &exportFile[T]{json: format == "json", row: row}
	f.zip = gzip.NewWriter(&f.buf)
	f.csv = csv.NewWriter(f)
	if f.json {
		_, _ = f.Write([]byte(`{"` + list + `":[`))
	} else {
		_ = f.csv.Write(head)
	}
	return f
}

func (f *exportFile[T]) Write(p []byte) (int, error) {
	f.size += len(p)
	return f.zip.Write(p)
}

// add appends rows.
func (f *exportFile[T]) add(rows []T) error {
	for i := range rows {
		if !f.json {
			row := f.row(&rows[i])
			csvSafeRow(row)
			if err := f.csv.Write(row); err != nil {
				return err
			}
			continue
		}
		item, err := json.Marshal(&rows[i])
		if err != nil {
			return err
		}
		if f.rows++; f.rows > 1 {
			item = append([]byte(","), item...)
		}
		if _, err := f.Write(item); err != nil {
			return err
		}
	}
	f.csv.Flush()
	return f.csv.Error()
}

// send answers with the file. res, with an empty list, has the other fields
// of a JSON file.
func (f *exportFile[T]) send(c *gin.Context, res any) {
	contentType := "text/csv; charset=utf-8"
	if f.json {
		contentType = "application/json; charset=utf-8"
		whole, err := json.Marshal(res)
		if err != nil {
			writeCode(c, apierror.CodeInternal, "encode response: %s", err)
			return
		}
		_, _ = f.Write(whole[bytes.IndexByte(whole, '[')+1:])
		c.Header("Vary", "Accept-Encoding")
	}
	f.csv.Flush()
	_ = f.zip.Close()
	c.Header("Content-Type", contentType)
	if f.json && f.size >= inventoryGzipMin && httpgzip.Accepted(c.GetHeader("Accept-Encoding")) {
		c.Header("Content-Encoding", "gzip")
		c.Status(http.StatusOK)
		_, _ = f.buf.WriteTo(c.Writer)
		return
	}
	c.Status(http.StatusOK)
	if zr, err := gzip.NewReader(&f.buf); err == nil {
		_, _ = io.Copy(c.Writer, zr) //nolint:gosec // G110: compressed above
	}
}
