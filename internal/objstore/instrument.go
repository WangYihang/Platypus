package objstore

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/telemetry"
)

// Operation names, the op label of the metrics and the span suffix.
const (
	OpPut    = "put"
	OpGet    = "get"
	OpStat   = "stat"
	OpDelete = "delete"
	OpList   = "list"
)

// Results, the result label of platypus_objects_operations_total.
const (
	resultOK       = "ok"
	resultNotFound = "not_found"
	resultError    = "error"
)

var (
	opsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "platypus", Subsystem: "objects", Name: "operations_total",
		Help: "Object store operations by backend (local, s3), op (put, get, stat, delete, list) and result (ok, not_found, error).",
	}, []string{"backend", "op", "result"})
	opDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "platypus", Subsystem: "objects", Name: "operation_duration_seconds",
		Help:    "Object store operation latency by backend and op. Put and get cover the whole transfer, up to the reader's Close for get.",
		Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 300},
	}, []string{"backend", "op"})
	bytesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "platypus", Subsystem: "objects", Name: "bytes_total",
		Help: "Bytes moved through the object store by backend and op (put: written, get: read).",
	}, []string{"backend", "op"})
)

// Collectors are the object store metric families, for the server's
// registry.
func Collectors() []prometheus.Collector {
	return []prometheus.Collector{opsTotal, opDuration, bytesTotal}
}

// Instrument wraps s with metrics and tracing spans (objects.<op>). The
// wrapper keeps s's Presigner, when it has one.
func Instrument(s Store) Store {
	if Unwrap(s) != s {
		return s
	}
	in := &instrumented{Store: s, backend: s.Backend()}
	for _, name := range []string{OpPut, OpGet, OpStat, OpDelete, OpList} {
		opsTotal.WithLabelValues(in.backend, name, resultOK)
		opsTotal.WithLabelValues(in.backend, name, resultError)
	}
	if p, ok := s.(Presigner); ok {
		return &instrumentedPresigner{instrumented: in, p: p}
	}
	return in
}

// Unwrap returns the store Instrument wrapped, or s.
func Unwrap(s Store) Store {
	switch w := s.(type) {
	case *instrumented:
		return w.Store
	case *instrumentedPresigner:
		return w.Store
	}
	return s
}

type instrumented struct {
	Store
	backend string
}

type instrumentedPresigner struct {
	*instrumented
	p Presigner
}

func (i *instrumentedPresigner) PresignGet(ctx context.Context, key string, ttl time.Duration, filename string) (string, error) {
	return i.p.PresignGet(ctx, key, ttl, filename)
}

// op is one in-flight observed operation.
type op struct {
	backend, name string
	start         time.Time
	span          trace.Span
	once          sync.Once
}

func (i *instrumented) begin(ctx context.Context, name, key string) (context.Context, *op) {
	ctx, span := telemetry.Tracer().Start(ctx, "objects."+name, trace.WithAttributes(
		attribute.String("objects.backend", i.backend),
		attribute.String("objects.key", key),
	))
	return ctx, &op{backend: i.backend, name: name, start: time.Now(), span: span}
}

func (o *op) end(n int64, err error) {
	o.once.Do(func() {
		result := resultOK
		switch {
		case errors.Is(err, ErrNotExist):
			result = resultNotFound
		case err != nil:
			result = resultError
			o.span.RecordError(err)
			o.span.SetStatus(codes.Error, err.Error())
		}
		opsTotal.WithLabelValues(o.backend, o.name, result).Inc()
		opDuration.WithLabelValues(o.backend, o.name).Observe(time.Since(o.start).Seconds())
		if n > 0 {
			bytesTotal.WithLabelValues(o.backend, o.name).Add(float64(n))
			o.span.SetAttributes(attribute.Int64("objects.bytes", n))
		}
		o.span.End()
	})
}

func (i *instrumented) Put(ctx context.Context, key string, r io.Reader, size int64, opts PutOptions) (Info, error) {
	ctx, o := i.begin(ctx, OpPut, key)
	if size >= 0 {
		o.span.SetAttributes(attribute.Int64("objects.size", size))
	}
	info, err := i.Store.Put(ctx, key, r, size, opts)
	o.end(info.Size, err)
	return info, err
}

func (i *instrumented) Get(ctx context.Context, key string, rng *Range) (io.ReadCloser, Info, error) {
	ctx, o := i.begin(ctx, OpGet, key)
	if rng != nil {
		o.span.SetAttributes(attribute.Int64("objects.range_offset", rng.Offset), attribute.Int64("objects.range_length", rng.Length))
	}
	r, info, err := i.Store.Get(ctx, key, rng)
	if err != nil {
		o.end(0, err)
		return nil, info, err
	}
	return &countingReader{r: r, op: o}, info, nil
}

func (i *instrumented) Stat(ctx context.Context, key string) (Info, error) {
	ctx, o := i.begin(ctx, OpStat, key)
	info, err := i.Store.Stat(ctx, key)
	o.end(0, err)
	return info, err
}

func (i *instrumented) Delete(ctx context.Context, key string) error {
	ctx, o := i.begin(ctx, OpDelete, key)
	err := i.Store.Delete(ctx, key)
	o.end(0, err)
	return err
}

func (i *instrumented) List(ctx context.Context, prefix string, fn func(Info) error) error {
	ctx, o := i.begin(ctx, OpList, prefix)
	err := i.Store.List(ctx, prefix, fn)
	o.end(0, err)
	return err
}

// countingReader ends the get operation on Close (or the first error
// other than EOF), counting the bytes read.
type countingReader struct {
	r  io.ReadCloser
	op *op
	n  int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		c.op.end(c.n, err)
	}
	return n, err
}

func (c *countingReader) Close() error {
	err := c.r.Close()
	c.op.end(c.n, nil)
	return err
}
