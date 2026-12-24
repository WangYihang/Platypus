package api

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/WangYihang/Platypus/docs"
)

func TestSwaggerDescriptionCompressed(t *testing.T) {
	r := CreateRESTfulAPIServer()
	RegisterSwaggerRoutes(r)
	get := func(accept string) (*httptest.ResponseRecorder, []byte) {
		req := httptest.NewRequest(http.MethodGet, "/swagger/doc.json", nil)
		req.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w, w.Body.Bytes()
	}
	_, plain := get("")
	w, small := get("gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || len(small)*5 > len(plain) {
		t.Fatalf("%d bytes of %d, headers %v", len(small), len(plain), w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil || string(got) != string(plain) || !json.Valid(got) {
		t.Fatalf("not the same description: %v", err)
	}
}
