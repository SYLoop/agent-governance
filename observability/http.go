package observability

import (
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
)

// Wrap starts a server span for each request. The span records the method,
// the path, and the status code. Headers, the query string, and the body
// are not recorded. The request context carries the span so a downstream
// client can propagate it.
func Wrap(component string, next http.Handler) http.Handler {
	if next == nil {
		next = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		name := component + " " + r.Method + " " + r.URL.Path
		ctx, span := Start(ctx, name,
			attribute.String("governance.component", component),
			attribute.String("http.request.method", r.Method),
			attribute.String("url.path", r.URL.Path),
		)
		defer span.End()
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r.WithContext(ctx))
		span.SetAttributes(attribute.Int("http.response.status_code", sw.code))
	})
}

// Transport returns a round tripper that injects traceparent and records
// the method, path, and status. base nil uses http.DefaultTransport.
func Transport(component string, base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &roundTripper{component: component, base: base}
}

type roundTripper struct {
	component string
	base      http.RoundTripper
}

func (t *roundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	path := ""
	if r.URL != nil {
		path = r.URL.Path
	}
	ctx, span := Start(r.Context(), t.component+" "+r.Method+" "+path,
		attribute.String("governance.component", t.component),
		attribute.String("http.request.method", r.Method),
		attribute.String("url.path", path),
	)
	defer span.End()
	r = r.Clone(ctx)
	Inject(ctx, r.Header)
	res, err := t.base.RoundTrip(r)
	if err != nil {
		span.RecordError(err)
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", res.StatusCode))
	return res, nil
}

type statusWriter struct {
	http.ResponseWriter
	code  int
	wrote bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}
