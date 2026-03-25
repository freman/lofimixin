package proxy

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/freman/lofimixin/internal/channel"
)

type StreamHandler struct {
	registry channel.Registry
	manager  *Manager
}

func NewStreamHandler(registry channel.Registry, manager *Manager) *StreamHandler {
	return &StreamHandler{registry: registry, manager: manager}
}

// passThroughHeaders copies browser headers that help upstream servers
// identify the request as legitimate (User-Agent, Referer, etc.).
// Sensitive headers (Authorization, Cookie, X-*) are excluded.
func passThroughHeaders(r *http.Request) http.Header {
	h := make(http.Header)
	for _, name := range []string{"User-Agent", "Accept", "Accept-Language", "Referer", "Origin"} {
		if v := r.Header.Get(name); v != "" {
			h.Set(name, v)
		}
	}

	return h
}

func (h *StreamHandler) Proxy(c echo.Context) error {
	id := c.PathParam("id")
	if _, ok := h.registry[id]; !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "channel not found"})
	}

	broadcaster, cl, err := h.manager.Subscribe(c.Request().Context(), id, passThroughHeaders(c.Request()))

	if err != nil {
		return c.JSON(http.StatusBadGateway, map[string]string{"error": err.Error()})
	}
	defer h.manager.Unsubscribe(id, cl)

	w := c.Response()
	w.Header().Set("Content-Type", broadcaster.upstreamContentType)
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.WriteHeader(http.StatusOK)
	w.Flush()

	for {
		select {
		case chunk, ok := <-cl.ch:
			if !ok {
				return nil
			}
			if _, err := w.Write(chunk); err != nil {
				return nil
			}
			w.Flush()
		case <-cl.done:
			return nil
		case <-c.Request().Context().Done():
			return nil
		}
	}
}
