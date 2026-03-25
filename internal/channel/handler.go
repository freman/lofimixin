package channel

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

type Handler struct {
	registry Registry
}

func NewHandler(r Registry) *Handler {
	return &Handler{registry: r}
}

type channelResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (h *Handler) List(c echo.Context) error {
	resp := make([]channelResponse, 0, len(h.registry))
	for _, ch := range h.registry {
		resp = append(resp, channelResponse{
			ID:          ch.ID,
			Name:        ch.Name,
			Description: ch.Description,
		})
	}

	return c.JSON(http.StatusOK, map[string]any{"channels": resp})
}
