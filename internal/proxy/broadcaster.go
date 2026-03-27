package proxy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"
)

const chunkSize = 4096

type client struct {
	ch   chan []byte
	done chan struct{}
}

type Broadcaster struct {
	channelID   string
	upstreamURL string
	headers     map[string]string

	dialTimeout time.Duration
	idleTimeout time.Duration
	bufCap      int // channel capacity in chunks

	mu      sync.RWMutex
	clients map[*client]struct{}

	ctx    context.Context
	cancel context.CancelFunc

	upstreamContentType string
	started             chan struct{}
	startErr            error

	connectedAtNano atomic.Int64  // unix nanoseconds; 0 = not yet connected
	bytesReceived   atomic.Uint64 // total bytes read from upstream

	logger  *slog.Logger
	manager *Manager
}

func newBroadcaster(
	channelID, upstreamURL string,
	headers map[string]string,
	dialTimeout, idleTimeout time.Duration,
	clientBufferBytes int,
	logger *slog.Logger,
	manager *Manager,
) *Broadcaster {
	ctx, cancel := context.WithCancel(context.Background())
	bufCap := max(clientBufferBytes/chunkSize, 2)

	return &Broadcaster{
		channelID:   channelID,
		upstreamURL: upstreamURL,
		headers:     headers,
		dialTimeout: dialTimeout,
		idleTimeout: idleTimeout,
		bufCap:      bufCap,
		clients:     make(map[*client]struct{}),
		ctx:         ctx,
		cancel:      cancel,
		started:     make(chan struct{}),
		logger:      logger,
		manager:     manager,
	}
}

func schemeHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}

	return u.Scheme + "://" + u.Host
}

func (b *Broadcaster) run() {
	b.logger.Debug("upstream dial started", "channel_id", b.channelID, "upstream_url", schemeHost(b.upstreamURL))

	transport := &http.Transport{
		DisableCompression: true,
		DialContext: (&net.Dialer{
			Timeout: b.dialTimeout,
		}).DialContext,
	}
	httpClient := &http.Client{Transport: transport}

	req, err := http.NewRequestWithContext(b.ctx, http.MethodGet, b.upstreamURL, nil)
	if err != nil {
		b.startErr = fmt.Errorf("build request: %w", err)
		close(b.started)
		b.shutdown()

		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	for k, v := range b.headers {
		req.Header.Set(k, v)
	}

	b.logger.Debug("upstream request", "channel_id", b.channelID, headersAttr("outgoing_headers", req.Header))

	resp, err := httpClient.Do(req)
	if err != nil {
		b.startErr = fmt.Errorf("upstream dial: %w", err)
		b.logger.Error("upstream connect failed", "channel_id", b.channelID, "error", b.startErr)
		close(b.started)
		b.shutdown()

		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		b.startErr = fmt.Errorf("upstream returned %d", resp.StatusCode)
		b.logger.Error("upstream connect failed", "channel_id", b.channelID, "error", b.startErr)
		close(b.started)
		b.shutdown()

		return
	}

	b.upstreamContentType = resp.Header.Get("Content-Type")
	b.connectedAtNano.Store(time.Now().UnixNano())
	b.logger.Info("upstream connected", "channel_id", b.channelID, "content_type", b.upstreamContentType)
	b.logger.Debug("upstream response", "channel_id", b.channelID, "status", resp.StatusCode, headersAttr("response_headers", resp.Header))

	// Signal waiting clients that dial succeeded.
	close(b.started)
	b.manager.emitActive(b.channelID)

	// Idle watchdog.
	lastRead := time.Now()
	idleTicker := time.NewTicker(b.idleTimeout / 2)
	defer idleTicker.Stop()

	go func() {
		for {
			select {
			case <-idleTicker.C:
				if time.Since(lastRead) >= b.idleTimeout {
					b.logger.Warn("upstream idle timeout", "channel_id", b.channelID)
					resp.Body.Close()
					return
				}
			case <-b.ctx.Done():
				return
			}
		}
	}()

	buf := make([]byte, chunkSize)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			lastRead = time.Now()
			b.bytesReceived.Add(uint64(n))
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			b.distribute(chunk)
		}
		if err != nil {
			if err == io.EOF {
				b.logger.Info("upstream EOF", "channel_id", b.channelID)
			} else {
				b.logger.Error("upstream read error", "channel_id", b.channelID, "error", err)
			}
			resp.Body.Close()
			b.shutdown()

			return
		}
	}
}

func (b *Broadcaster) distribute(chunk []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()

	var toRemove []*client
	for c := range b.clients {
		select {
		case c.ch <- chunk:
		default:
			// Back-pressure: client too slow.
			toRemove = append(toRemove, c)
		}
	}
	for _, c := range toRemove {
		delete(b.clients, c)
		close(c.done)
		b.logger.Warn("client disconnected (back-pressure)", "channel_id", b.channelID, "client_count", len(b.clients))
	}
}

func (b *Broadcaster) addClient(c *client) {
	b.mu.Lock()
	b.clients[c] = struct{}{}
	count := len(b.clients)
	b.mu.Unlock()
	b.logger.Debug("client registered", "channel_id", b.channelID, "client_count", count)
}

func (b *Broadcaster) removeClient(c *client) {
	b.mu.Lock()
	_, exists := b.clients[c]
	if exists {
		delete(b.clients, c)
	}
	count := len(b.clients)
	b.mu.Unlock()
	if exists {
		b.logger.Debug("client disconnected (normal)", "channel_id", b.channelID, "client_count", count)
	}
}

func (b *Broadcaster) shutdown() {
	b.mu.Lock()
	for c := range b.clients {
		select {
		case <-c.done:
		default:
			close(c.done)
		}
	}
	b.clients = make(map[*client]struct{})
	b.mu.Unlock()

	b.cancel()
	b.logger.Info("broadcaster shutdown", "channel_id", b.channelID)
	b.manager.remove(b.channelID)
}
