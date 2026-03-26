package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/freman/sse"

	"github.com/freman/lofimixin/internal/channel"
	"github.com/freman/lofimixin/internal/config"
)

// ChannelStatus is emitted over SSE whenever a channel goes active or inactive.
type ChannelStatus struct {
	ID     string `json:"id"`
	Active bool   `json:"active"`
}

type Manager struct {
	mu           sync.Mutex
	broadcasters map[string]*Broadcaster

	registry           channel.Registry
	dialTimeout        time.Duration
	idleTimeout        time.Duration
	bufBytes           int
	maxUpstreams       int
	passThroughHeaders bool
	globalHeaders      map[string]string
	logger             *slog.Logger

	events *sse.EventStream
}

func NewManager(cfg *config.Config, registry channel.Registry, logger *slog.Logger) *Manager {
	m := &Manager{
		broadcasters:       make(map[string]*Broadcaster),
		registry:           registry,
		dialTimeout:        cfg.Server.UpstreamDialTimeout.Duration,
		idleTimeout:        cfg.Server.UpstreamIdleTimeout.Duration,
		bufBytes:           cfg.Server.ClientBufferBytes,
		maxUpstreams:       cfg.Server.MaxUpstreams,
		passThroughHeaders: cfg.Server.PassThroughHeaders,
		globalHeaders:      cfg.Server.Headers,
		logger:             logger,
	}

	m.events = sse.New(sse.WithOnConnect(func(e sse.Emitter) {
		// Send the current state to a newly connected browser.
		m.mu.Lock()
		defer m.mu.Unlock()
		for id := range m.broadcasters {
			e.Emit(ChannelStatus{ID: id, Active: true}, sse.WithName("channel"))
		}
	}))

	return m
}

// Events returns the SSE handler for the /events endpoint.
func (m *Manager) Events() http.Handler {
	return m.events
}

// Subscribe returns the broadcaster and a new client registered to it.
// browserHeaders are forwarded to the upstream when pass_through_headers is enabled.
// It blocks until the upstream is connected or ctx is cancelled.
func (m *Manager) Subscribe(ctx context.Context, id string, browserHeaders http.Header) (*Broadcaster, *client, error) {
	ch, ok := m.registry[id]
	if !ok {
		return nil, nil, fmt.Errorf("channel not found: %s", id)
	}

	// Resolve effective pass-through setting: per-channel overrides global.
	passThrough := m.passThroughHeaders
	if ch.PassThroughHeaders != nil {
		passThrough = *ch.PassThroughHeaders
	}

	m.logger.Debug("subscribe",
		"channel_id", id,
		"pass_through_headers", passThrough,
		headersAttr("browser_headers", browserHeaders),
	)

	// Merge headers in priority order (lowest to highest):
	//   browser headers < global headers < channel headers
	merged := make(map[string]string)
	if passThrough {
		for k, vs := range browserHeaders {
			if len(vs) > 0 {
				merged[k] = vs[0]
			}
		}
	}
	maps.Copy(merged, m.globalHeaders)
	maps.Copy(merged, ch.Headers)

	m.mu.Lock()
	b, exists := m.broadcasters[id]
	if !exists {
		if len(m.broadcasters) >= m.maxUpstreams {
			m.mu.Unlock()
			return nil, nil, fmt.Errorf("upstream limit of %d reached", m.maxUpstreams)
		}
		b = newBroadcaster(id, ch.UpstreamURL, merged,
			m.dialTimeout, m.idleTimeout, m.bufBytes, m.logger, m)
		m.broadcasters[id] = b
		go b.run()
	}

	c := &client{
		ch:   make(chan []byte, b.bufCap),
		done: make(chan struct{}),
	}
	b.addClient(c)
	m.mu.Unlock()

	// Wait for broadcaster to dial.
	select {
	case <-b.started:
	case <-ctx.Done():
		b.removeClient(c)
		return nil, nil, ctx.Err()
	}

	if b.startErr != nil {
		b.removeClient(c)
		return nil, nil, b.startErr
	}

	return b, c, nil
}

func (m *Manager) Unsubscribe(id string, c *client) {
	m.mu.Lock()
	b, ok := m.broadcasters[id]
	m.mu.Unlock()
	if ok {
		b.removeClient(c)
	}
}

// remove is called by the broadcaster when it shuts down.
func (m *Manager) remove(id string) {
	m.mu.Lock()
	delete(m.broadcasters, id)
	m.mu.Unlock()
	m.events.Emit(ChannelStatus{ID: id, Active: false}, sse.WithName("channel"))
}

// emitActive is called by the broadcaster once the upstream is connected.
func (m *Manager) emitActive(id string) {
	m.events.Emit(ChannelStatus{ID: id, Active: true}, sse.WithName("channel"))
}

// Shutdown cancels all broadcasters and stops the SSE hub.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	broadcasters := make([]*Broadcaster, 0, len(m.broadcasters))
	for _, b := range m.broadcasters {
		broadcasters = append(broadcasters, b)
	}
	m.mu.Unlock()

	for _, b := range broadcasters {
		b.cancel()
	}

	m.events.Shutdown()
}
