package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/freman/lofimixin/frontend"
	"github.com/freman/lofimixin/internal/channel"
	"github.com/freman/lofimixin/internal/config"
	"github.com/freman/lofimixin/internal/proxy"
	"github.com/freman/lofimixin/internal/server"
	"github.com/freman/lofimixin/internal/track"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	logger, err := buildLogger(cfg.Server.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger error: %v\n", err)
		os.Exit(1)
	}

	tracks, err := track.Scan(cfg.Server.TracksDir)
	if err != nil {
		logger.Error("track scan failed", "tracks_dir", cfg.Server.TracksDir, "error", err)
		os.Exit(1)
	}
	logger.Info("tracks loaded", "count", len(tracks))

	registry := channel.NewRegistry(cfg.Channels)
	manager := proxy.NewManager(cfg, registry, logger)

	srv := server.New(cfg.Server.Listen, frontend.FS, tracks, registry, manager, logger)
	srv.Run()
}

func buildLogger(level string) (*slog.Logger, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("invalid log level %q: %w", level, err)
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})

	return slog.New(h), nil
}
