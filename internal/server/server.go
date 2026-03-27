package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	channelpkg "github.com/freman/lofimixin/internal/channel"
	mymiddleware "github.com/freman/lofimixin/internal/middleware"
	"github.com/freman/lofimixin/internal/proxy"
	"github.com/freman/lofimixin/internal/track"
)

type Server struct {
	echo    *echo.Echo
	manager *proxy.Manager
	addr    string
	logger  *slog.Logger
}

func New(
	addr string,
	frontendFS fs.ReadFileFS,
	tracks []track.Track,
	registry channelpkg.Registry,
	manager *proxy.Manager,
	logger *slog.Logger,
) *Server {
	e := echo.New()
	e.Use(middleware.Recover())
	e.Use(mymiddleware.RequestLogger(logger))

	trackHandler := track.NewHandler(tracks)
	channelHandler := channelpkg.NewHandler(registry)
	streamHandler := proxy.NewStreamHandler(registry, manager)

	e.GET("/", func(c echo.Context) error {
		data, err := frontendFS.ReadFile("index.html")
		if err != nil {
			return c.String(http.StatusInternalServerError, "frontend not available")
		}

		return c.HTMLBlob(http.StatusOK, data)
	})
	e.GET("/stats", func(c echo.Context) error {
		data, err := frontendFS.ReadFile("stats.html")
		if err != nil {
			return c.String(http.StatusInternalServerError, "frontend not available")
		}

		return c.HTMLBlob(http.StatusOK, data)
	})
	e.GET("/tracks", trackHandler.List)
	e.GET("/tracks/:id", trackHandler.Serve)
	e.GET("/channels", channelHandler.List)
	e.GET("/stream/:id", streamHandler.Proxy)
	e.GET("/events", echo.WrapHandler(manager.Events()))

	return &Server{
		echo:    e,
		manager: manager,
		addr:    addr,
		logger:  logger,
	}
}

func (s *Server) Run() {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	defer shutdownCancel()

	sc := echo.StartConfig{
		Address:         s.addr,
		HideBanner:      true,
		HidePort:        true,
		GracefulContext: shutdownCtx,
		GracefulTimeout: 30 * time.Second,
		OnShutdownError: func(err error) {
			s.logger.Error("shutdown error", "error", err)
		},
	}

	go func() {
		<-quit
		s.logger.Info("shutting down")
		s.manager.Shutdown()
		shutdownCancel()
	}()

	s.logger.Info("starting server", "addr", s.addr)
	if err := sc.Start(s.echo); err != nil && err != http.ErrServerClosed {
		s.logger.Error("server error", "error", err)
		os.Exit(1)
	}
}
