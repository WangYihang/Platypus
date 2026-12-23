package api

import (
	"encoding/csv"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// csvWriter writes the rows of a CSV export. Every CSV the server writes
// goes through it: a cell that a spreadsheet would evaluate as a formula is
// prefixed with a quote, since names, commands and values come from hosts
// and users, not from the person who opens the file.
type csvWriter struct{ w *csv.Writer }

func newCSVWriter(w io.Writer) *csvWriter { return &csvWriter{w: csv.NewWriter(w)} }

func (w *csvWriter) Write(row []string) error {
	safe := make([]string, len(row))
	for i, cell := range row {
		safe[i] = csvSafe(cell)
	}
	return w.w.Write(safe)
}

func (w *csvWriter) Flush() { w.w.Flush() }

func (w *csvWriter) Error() error { return w.w.Error() }

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// writeCSV answers with rows as text/csv.
func writeCSV(c *gin.Context, rows [][]string) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Status(http.StatusOK)
	w := newCSVWriter(c.Writer)
	for _, row := range rows {
		_ = w.Write(row)
	}
	w.Flush()
}
