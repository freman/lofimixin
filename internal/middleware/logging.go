package middleware

import (
	"log/slog"
	"time"

	"github.com/labstack/echo/v5"
)

func RequestLogger(logger *slog.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			err := next(c)
			duration := time.Since(start)

			req := c.Request()
			res := c.Response()

			args := []any{
				"method", req.Method,
				"path", req.RequestURI,
				"status", res.Status,
				"latency_ms", float64(duration.Nanoseconds()) / 1e6,
				"bytes", res.Size,
				"remote_addr", req.RemoteAddr,
			}

			if req.URL != nil && len(req.URL.Path) > 8 && req.URL.Path[:8] == "/stream/" {
				args = append(args, "channel_id", c.PathParam("id"))
			}

			logger.Info("request", args...)

			return err
		}
	}
}
