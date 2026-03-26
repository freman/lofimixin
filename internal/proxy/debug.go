package proxy

import (
	"log/slog"
	"net/http"
	"strings"
)

// headersAttr converts an http.Header to a slog group attribute.
// Reuse this anywhere in the proxy package to log request or response headers.
func headersAttr(name string, h http.Header) slog.Attr {
	attrs := make([]any, 0, len(h))
	for k, vs := range h {
		attrs = append(attrs, slog.String(k, strings.Join(vs, ", ")))
	}

	return slog.Group(name, attrs...)
}
