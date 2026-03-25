package track

import (
	"net/http"
	"os"
	"time"

	"github.com/labstack/echo/v5"
)

type Handler struct {
	tracks map[string]Track
}

func NewHandler(tracks []Track) *Handler {
	m := make(map[string]Track, len(tracks))
	for _, t := range tracks {
		m[t.ID] = t
	}

	return &Handler{tracks: m}
}

type trackResponse struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
}

func (h *Handler) List(c echo.Context) error {
	resp := make([]trackResponse, 0, len(h.tracks))
	for _, t := range h.tracks {
		resp = append(resp, trackResponse{
			ID:       t.ID,
			Filename: t.Filename,
			URL:      "/tracks/" + t.ID,
		})
	}

	return c.JSON(http.StatusOK, map[string]any{"tracks": resp})
}

func (h *Handler) Serve(c echo.Context) error {
	id := c.PathParam("id")
	t, ok := h.tracks[id]
	if !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "track not found"})
	}

	f, err := os.Open(t.AbsPath)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "could not open track"})
	}
	defer f.Close()

	c.Response().Header().Set("Content-Type", "audio/mpeg")
	http.ServeContent(c.Response(), c.Request(), t.Filename, time.Time{}, f)

	return nil
}
