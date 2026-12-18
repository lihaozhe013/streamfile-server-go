package traffic

import (
	"strings"
	"sync"
	"time"
)

const (
	RetryAfterSeconds   = 60
	LargeTransferBytes  = 1024 * 1024
	ProxyBytesPerSecond = 512 * 1024
	maxClientTransfers  = 4
	maxGlobalTransfers  = 16
	clientIdleDuration  = 10 * time.Minute
	maxTrackedClients   = 10_000
)

type bucket struct {
	tokens          float64
	updatedAt       time.Time
	capacity        float64
	refillPerSecond float64
}

type clientState struct {
	general         bucket
	content         bucket
	listing         bucket
	search          bucket
	activeTransfers int
	lastSeen        time.Time
}

type Limiter struct {
	mu              sync.Mutex
	clients         map[string]*clientState
	globalGeneral   bucket
	globalContent   bucket
	globalSearch    bucket
	activeTransfers int
	requestsSeen    uint64
	now             func() time.Time
}

func newBucket(capacity, refillPerSecond float64, now time.Time) bucket {
	return bucket{
		tokens:          capacity,
		updatedAt:       now,
		capacity:        capacity,
		refillPerSecond: refillPerSecond,
	}
}

func refill(value *bucket, now time.Time) {
	elapsed := now.Sub(value.updatedAt).Seconds()
	if elapsed < 0 {
		elapsed = 0
	}
	value.tokens += elapsed * value.refillPerSecond
	if value.tokens > value.capacity {
		value.tokens = value.capacity
	}
	value.updatedAt = now
}

func NewLimiter() *Limiter {
	return NewLimiterWithClock(time.Now)
}

func NewLimiterWithClock(clock func() time.Time) *Limiter {
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	return &Limiter{
		clients:       make(map[string]*clientState),
		globalGeneral: newBucket(60, 30, now),
		globalContent: newBucket(20, 10, now),
		globalSearch:  newBucket(10, 0.5, now),
		now:           clock,
	}
}

func isReadRequest(method string) bool {
	return method == "GET" || method == "HEAD"
}

func isContentRequest(method, path string) bool {
	return isReadRequest(method) && (path == "/files" ||
		strings.HasPrefix(path, "/files/") ||
		path == "/api/markdown-content" ||
		path == "/api/subtitle-vtt")
}

func isSearchRequest(method, path string) bool {
	return isReadRequest(method) &&
		(path == "/api/search" || strings.HasPrefix(path, "/api/search/"))
}

// Allow checks every applicable token bucket for one request and consumes one
// token from each bucket only when all checks pass.
func (l *Limiter) Allow(clientAddress, method, path string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.requestsSeen++
	if l.requestsSeen%256 == 0 {
		l.pruneClients(now)
	}

	client := l.getClient(clientAddress, now)
	if client == nil {
		return false
	}

	limits := []*bucket{&l.globalGeneral, &client.general}
	if isContentRequest(method, path) {
		limits = append(limits, &l.globalContent, &client.content)
	} else if isSearchRequest(method, path) {
		limits = append(limits, &l.globalSearch, &client.search)
	} else if isReadRequest(method) && path == "/api/list-files" {
		limits = append(limits, &client.listing)
	}

	for _, limit := range limits {
		refill(limit, now)
	}
	for _, limit := range limits {
		if limit.tokens < 1 {
			return false
		}
	}
	for _, limit := range limits {
		limit.tokens -= 1
	}
	return true
}

// AcquireTransfer reserves a concurrent large-transfer slot. The returned
// release function is idempotent and must be called when the transfer ends.
func (l *Limiter) AcquireTransfer(clientAddress string) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	client := l.getClient(clientAddress, now)
	if client == nil {
		return nil, false
	}
	if client.activeTransfers >= maxClientTransfers || l.activeTransfers >= maxGlobalTransfers {
		return nil, false
	}
	client.activeTransfers++
	l.activeTransfers++

	released := false
	release := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if released {
			return
		}
		released = true
		if client.activeTransfers > 0 {
			client.activeTransfers--
		}
		if l.activeTransfers > 0 {
			l.activeTransfers--
		}
	}
	return release, true
}

func (l *Limiter) getClient(address string, now time.Time) *clientState {
	if existing, ok := l.clients[address]; ok {
		existing.lastSeen = now
		return existing
	}

	if len(l.clients) >= maxTrackedClients {
		l.pruneClients(now)
		if len(l.clients) >= maxTrackedClients {
			var oldestAddress string
			var oldestSeen time.Time
			found := false
			for candidateAddress, candidate := range l.clients {
				if candidate.activeTransfers != 0 {
					continue
				}
				if !found || candidate.lastSeen.Before(oldestSeen) {
					oldestAddress = candidateAddress
					oldestSeen = candidate.lastSeen
					found = true
				}
			}
			if !found {
				return nil
			}
			delete(l.clients, oldestAddress)
		}
	}

	created := &clientState{
		general:         newBucket(30, 10, now),
		content:         newBucket(20, 1, now),
		listing:         newBucket(10, 0.5, now),
		search:          newBucket(3, 0.1, now),
		activeTransfers: 0,
		lastSeen:        now,
	}
	l.clients[address] = created
	return created
}

func (l *Limiter) pruneClients(now time.Time) {
	for address, client := range l.clients {
		if client.activeTransfers == 0 && now.Sub(client.lastSeen) > clientIdleDuration {
			delete(l.clients, address)
		}
	}
}
