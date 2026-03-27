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

// ChannelStats holds a point-in-time snapshot of one active channel.
type ChannelStats struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Clients       int     `json:"clients"`
	BytesReceived uint64  `json:"bytes_received"`
	BytesPerSec   float64 `json:"bytes_per_sec"`
	ConnectedSecs int64   `json:"connected_secs"`
}

// StatsSnapshot is emitted over SSE every 2 seconds while channels are active.
type StatsSnapshot struct {
	Channels []ChannelStats `json:"channels"`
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
	statsCancel        context.CancelFunc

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
		if len(m.broadcasters) > 0 {
			e.Emit(m.currentStats(), sse.WithName("stats"))
		}
	}))

	statsCtx, statsCancel := context.WithCancel(context.Background())
	m.statsCancel = statsCancel
	go m.runStatsTicker(statsCtx)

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

// currentStats builds a stats snapshot. Must be called with m.mu held.
func (m *Manager) currentStats() StatsSnapshot {
	snapshot := make([]ChannelStats, 0, len(m.broadcasters))
	for id, b := range m.broadcasters {
		ch := m.registry[id]

		b.mu.RLock()
		clients := len(b.clients)
		b.mu.RUnlock()

		var connectedSecs int64
		if ts := b.connectedAtNano.Load(); ts != 0 {
			connectedSecs = int64(time.Since(time.Unix(0, ts)).Seconds())
		}

		snapshot = append(snapshot, ChannelStats{
			ID:            id,
			Name:          ch.Name,
			Clients:       clients,
			BytesReceived: b.bytesReceived.Load(),
			ConnectedSecs: connectedSecs,
		})
	}

	return StatsSnapshot{Channels: snapshot}
}

func (m *Manager) runStatsTicker(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	prevBytes := make(map[string]uint64)

	for {
		select {
		case <-ticker.C:
			m.emitStats(prevBytes)
		case <-ctx.Done():
			return
		}
	}
}

func (m *Manager) emitStats(prevBytes map[string]uint64) {
	m.mu.Lock()
	if len(m.broadcasters) == 0 {
		m.mu.Unlock()
		return
	}
	type entry struct {
		b  *Broadcaster
		ch channel.Channel
	}
	entries := make([]entry, 0, len(m.broadcasters))
	for id, b := range m.broadcasters {
		entries = append(entries, entry{b: b, ch: m.registry[id]})
	}
	m.mu.Unlock()

	snapshot := make([]ChannelStats, 0, len(entries))
	for _, e := range entries {
		bytes := e.b.bytesReceived.Load()
		prev := prevBytes[e.b.channelID]
		prevBytes[e.b.channelID] = bytes

		e.b.mu.RLock()
		clients := len(e.b.clients)
		e.b.mu.RUnlock()

		var connectedSecs int64
		if ts := e.b.connectedAtNano.Load(); ts != 0 {
			connectedSecs = int64(time.Since(time.Unix(0, ts)).Seconds())
		}

		var bps float64
		if bytes >= prev {
			bps = float64(bytes-prev) / 2.0
		}

		snapshot = append(snapshot, ChannelStats{
			ID:            e.b.channelID,
			Name:          e.ch.Name,
			Clients:       clients,
			BytesReceived: bytes,
			BytesPerSec:   bps,
			ConnectedSecs: connectedSecs,
		})
	}

	m.events.Emit(StatsSnapshot{Channels: snapshot}, sse.WithName("stats"))
}

// Shutdown cancels all broadcasters and stops the SSE hub.
func (m *Manager) Shutdown() {
	m.statsCancel()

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
