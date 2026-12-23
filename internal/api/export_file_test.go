package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type exportRow struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

type exportResult struct {
	Rows []exportRow `json:"rows"`
	Next string      `json:"next,omitempty"`
}

// The file has the same bytes as one that is made in one go.
func TestExportFile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	serve := func(encoding string, write func(*gin.Context)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Request.Header.Set("Accept-Encoding", encoding)
		write(c)
		return w
	}
	head, cells := []string{"n", "text"}, func(r *exportRow) []string { return []string{strconv.Itoa(r.N), r.Text} }
	for _, n := range []int{0, 1, 3, 500} {
		rows := []exportRow{}
		table := [][]string{head}
		for i := range n {
			rows = append(rows, exportRow{i, `=1+1 <b>[ "x"` + "\n,é"})
			table = append(table, cells(&rows[i]))
		}
		for _, format := range []string{"json", "csv"} {
			for _, encoding := range []string{"gzip", "identity"} {
				want := serve(encoding, func(c *gin.Context) {
					if format == "csv" {
						writeCSV(c, table)
						return
					}
					writeInventoryJSON(c, &exportResult{rows, "[2"})
				})
				got := serve(encoding, func(c *gin.Context) {
					f := newExportFile(format, "rows", head, cells)
					for i := 0; i < n; i += 7 {
						if err := f.add(rows[i:min(i+7, n)]); err != nil {
							t.Fatal(err)
						}
					}
					f.send(c, &exportResult{[]exportRow{}, "[2"})
				})
				if text := plainBody(t, got); text != plainBody(t, want) {
					t.Errorf("%d rows, %s, %s: %.200s", n, format, encoding, text)
				}
				for _, h := range []string{"Content-Type", "Content-Encoding", "Vary"} {
					if got.Header().Get(h) != want.Header().Get(h) {
						t.Errorf("%d rows, %s, %s: %s %q; want %q", n, format, encoding, h, got.Header().Get(h), want.Header().Get(h))
					}
				}
			}
		}
	}
}

func plainBody(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var r io.Reader = w.Body
	if w.Header().Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(r)
		if err != nil {
			t.Fatal(err)
		}
		r = zr
	}
	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(string(body), "{") && !json.Valid(body) {
		t.Errorf("not JSON: %.200s", body)
	}
	return string(body)
}
