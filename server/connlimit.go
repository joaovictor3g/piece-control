package main

import (
	"net"
	"sync"
)

// limitListener caps concurrent connections per remote address and overall, so one device can't
// exhaust the server by opening (and holding) lots of connections. Extra connections are closed
// immediately.
type limitListener struct {
	net.Listener
	perIP, total int

	mu    sync.Mutex
	byIP  map[string]int
	count int
}

func newLimitListener(l net.Listener, perIP, total int) *limitListener {
	return &limitListener{Listener: l, perIP: perIP, total: total, byIP: map[string]int{}}
}

func (l *limitListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		key := limiterKey(ipFromHostPort(c.RemoteAddr().String()))
		l.mu.Lock()
		if l.count >= l.total || l.byIP[key] >= l.perIP {
			l.mu.Unlock()
			c.Close()
			continue
		}
		l.count++
		l.byIP[key]++
		l.mu.Unlock()
		return &countedConn{Conn: c, release: func() { l.release(key) }}, nil
	}
}

func (l *limitListener) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.count--
	if l.byIP[key]--; l.byIP[key] <= 0 {
		delete(l.byIP, key)
	}
}

type countedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *countedConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}
