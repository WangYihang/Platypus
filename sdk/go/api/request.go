package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
)

// request is one call, as the generated operations describe it.
type request struct {
	method, path string
	query        url.Values
	header       map[string]string
	body         any // JSON, or an io.Reader with the bytes of a file
}

// query makes the questions of a call from a struct with url tags, or nil,
// and from pairs of a name and a value. An empty field is not sent.
func query(optional any, required ...any) url.Values {
	values := url.Values{}
	for pair := range slices.Chunk(required, 2) {
		add(values, pair[0].(string), reflect.ValueOf(pair[1]))
	}
	tagged(optional, "url", func(name string, f reflect.Value) { add(values, name, f) })
	return values
}

// header makes the headers of a call from the header tags of that struct.
func header(optional any) map[string]string {
	headers := map[string]string{}
	tagged(optional, "header", func(name string, f reflect.Value) { headers[name] = f.String() })
	return headers
}

// tagged calls each for the fields of a struct with this tag that are set.
func tagged(optional any, tag string, each func(name string, f reflect.Value)) {
	v := reflect.ValueOf(optional)
	if !v.IsValid() || v.IsNil() {
		return
	}
	v = v.Elem()
	for i := range v.NumField() {
		if name := v.Type().Field(i).Tag.Get(tag); name != "" && !v.Field(i).IsZero() {
			each(name, v.Field(i))
		}
	}
}

func add(values url.Values, name string, v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v = v.Elem()
	case reflect.Slice:
		for i := range v.Len() {
			values.Add(name, fmt.Sprint(v.Index(i)))
		}
		return
	}
	values.Add(name, fmt.Sprint(v))
}

func (c *Client) newRequest(ctx context.Context, r request) (*http.Request, error) {
	body, file := r.body.(io.Reader)
	if !file && r.body != nil {
		raw, err := json.Marshal(r.body)
		if err != nil {
			return nil, err
		}
		if string(raw) != "null" { // a body that may be left out
			body = bytes.NewReader(raw)
		}
	}
	address := c.address + r.path
	if len(r.query) > 0 {
		address += "?" + r.query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, r.method, address, body)
	if err != nil {
		return nil, err
	}
	switch {
	case file:
		req.Header.Set("Content-Type", "application/octet-stream")
	case body != nil:
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range r.header {
		req.Header.Set(name, value)
	}
	req.Header.Set("User-Agent", c.userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return req, nil
}

// send returns the answer to r if it is a success; the caller closes its body.
// It repeats what is safe to repeat.
func (c *Client) send(ctx context.Context, r request) (*http.Response, error) {
	req, err := c.newRequest(ctx, r)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		res, err := c.once(req)
		if err == nil {
			return res, nil
		}
		pause, again := pauseBefore(attempt, r.method, err)
		if !again || attempt >= c.retries || !rewind(req) {
			return nil, err
		}
		if err := c.wait(ctx, pause); err != nil {
			return nil, err
		}
	}
}

func (c *Client) once(req *http.Request) (*http.Response, error) {
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 200 && res.StatusCode <= 299 {
		return res, nil
	}
	defer func() { _ = res.Body.Close() }()
	return nil, newError(res)
}

// rewind makes the body of req ready to be sent again; false for a stream that
// cannot be read twice.
func rewind(req *http.Request) bool {
	if req.Body == nil || req.Body == http.NoBody {
		return true
	}
	if req.GetBody == nil {
		return false
	}
	body, err := req.GetBody()
	req.Body = body
	return err == nil
}

// none is for an operation without an answer.
func (c *Client) none(ctx context.Context, r request) error {
	res, err := c.send(ctx, r)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// read puts the answer into what target gives for its status.
func (c *Client) read(ctx context.Context, r request, target func(status int) any) error {
	res, err := c.send(ctx, r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	into := target(res.StatusCode)
	if into == nil {
		return fmt.Errorf("%w: status %d", ErrNotPlatypus, res.StatusCode)
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%w: %w", ErrNotPlatypus, err)
	}
	return nil
}

func call[T any](ctx context.Context, c *Client, r request) (*T, error) {
	answer := new(T)
	if err := c.read(ctx, r, func(int) any { return answer }); err != nil {
		return nil, err
	}
	return answer, nil
}
