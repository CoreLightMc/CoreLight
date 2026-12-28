// Package redis talks to a Redis server.
//
// All methods wait for the answer, so plugins must not call them in a loop of the game: use server.Async.
package redis

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// Options say where the Redis server is.
type Options struct {
	Host           string `yaml:"host"`
	Port           int    `yaml:"port"` // 0 is 6379
	User           string `yaml:"user"` // usually empty
	Password       string `yaml:"password"`
	Database       int    `yaml:"database"`
	TLS            bool   `yaml:"tls"`
	MaxConnections int    `yaml:"max-connections"` // 0 is 8
}

const (
	dialTimeout = 5 * time.Second
	timeout     = 5 * time.Second
	maxIdle     = 5 * time.Minute
	maxBulk     = 512 << 20 // as in Redis itself
	maxArray    = 1 << 24
	maxDepth    = 16
)

// Error is an answer in which Redis refuses a command.
type Error string

func (e Error) Error() string { return "redis: " + string(e) }

// ErrClosed is returned after Close.
var ErrClosed = errors.New("redis: the client is closed")

// Client is a pool of connections. It can be used by many goroutines at once.
type Client struct {
	o Options
	// OnUse is called before every command, if it isn't nil.
	OnUse func()

	places chan struct{} // one for each connection there may be
	mu     sync.Mutex
	idle   []*conn
	subs   map[*subscription]struct{}
	closed bool
}

type conn struct {
	net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
	used time.Time
}

// New makes a client. It connects when it's first used.
func New(o Options) *Client {
	if o.Host == "" {
		o.Host = "127.0.0.1"
	}
	if o.Port == 0 {
		o.Port = 6379
	}
	if o.MaxConnections <= 0 {
		o.MaxConnections = 8
	}
	return &Client{o: o, places: make(chan struct{}, o.MaxConnections), subs: map[*subscription]struct{}{}}
}

func (c *Client) dial() (*conn, error) {
	d := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	addr := net.JoinHostPort(c.o.Host, strconv.Itoa(c.o.Port))
	var nc net.Conn
	var err error
	if c.o.TLS {
		nc, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: c.o.Host, MinVersion: tls.VersionTLS12})
	} else {
		nc, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("redis: %w", err)
	}
	cn := &conn{Conn: nc, r: bufio.NewReader(nc), w: bufio.NewWriter(nc), used: time.Now()}
	var hello [][]any
	if c.o.User != "" {
		hello = append(hello, []any{"AUTH", c.o.User, c.o.Password})
	} else if c.o.Password != "" {
		hello = append(hello, []any{"AUTH", c.o.Password})
	}
	if c.o.Database != 0 {
		hello = append(hello, []any{"SELECT", c.o.Database})
	}
	if len(hello) > 0 {
		answers, err := cn.exchange(timeout, hello)
		for _, a := range answers {
			if e, ok := a.(Error); ok && err == nil {
				err = e
			}
		}
		if err != nil {
			nc.Close()
			return nil, err
		}
	}
	return cn, nil
}

// alive tells whether a connection that wasn't used for a while still works.
func (cn *conn) alive() bool {
	idle := time.Since(cn.used)
	if idle > maxIdle || cn.r.Buffered() > 0 {
		return false
	}
	if idle < time.Second {
		return true
	}
	a, err := cn.exchange(time.Second, [][]any{{"PING"}})
	return err == nil && a[0] == "PONG"
}

func (c *Client) get(wait time.Duration) (*conn, error) {
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case c.places <- struct{}{}:
	case <-t.C:
		return nil, errors.New("redis: all connections are busy")
	}
	for {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			<-c.places
			return nil, ErrClosed
		}
		if len(c.idle) == 0 {
			c.mu.Unlock()
			break
		}
		cn := c.idle[len(c.idle)-1]
		c.idle = c.idle[:len(c.idle)-1]
		c.mu.Unlock()
		if cn.alive() {
			return cn, nil
		}
		cn.Close()
	}
	cn, err := c.dial()
	if err != nil {
		<-c.places
	}
	return cn, err
}

func (c *Client) put(cn *conn, broken bool) {
	c.mu.Lock()
	if broken || c.closed {
		cn.Close()
	} else {
		cn.used = time.Now()
		c.idle = append(c.idle, cn)
	}
	c.mu.Unlock()
	<-c.places
}

func (cn *conn) exchange(wait time.Duration, cmds [][]any) ([]any, error) {
	if err := cn.SetDeadline(time.Now().Add(wait)); err != nil {
		return nil, fmt.Errorf("redis: %w", err)
	}
	for _, cmd := range cmds {
		if err := cn.write(cmd); err != nil {
			return nil, err
		}
	}
	if err := cn.w.Flush(); err != nil {
		return nil, fmt.Errorf("redis: %w", err)
	}
	out := make([]any, len(cmds))
	for i := range cmds {
		var err error
		if out[i], err = read(cn.r, 0); err != nil {
			return nil, fmt.Errorf("redis: %w", err)
		}
	}
	return out, nil
}

func (cn *conn) write(cmd []any) error {
	if len(cmd) == 0 {
		return errors.New("redis: empty command")
	}
	fmt.Fprintf(cn.w, "*%d\r\n", len(cmd))
	for _, a := range cmd {
		s, err := text(a)
		if err != nil {
			return err
		}
		fmt.Fprintf(cn.w, "$%d\r\n", len(s))
		cn.w.WriteString(s)
		cn.w.WriteString("\r\n")
	}
	return nil
}

func text(a any) (string, error) {
	switch a := a.(type) {
	case string:
		return a, nil
	case []byte:
		return string(a), nil
	case bool:
		if a {
			return "1", nil
		}
		return "0", nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(a), nil
	case float32:
		return strconv.FormatFloat(float64(a), 'g', -1, 32), nil
	case float64:
		return strconv.FormatFloat(a, 'g', -1, 64), nil
	}
	return "", fmt.Errorf("redis: a %T can't be sent; make it a string first", a)
}

// read reads one answer: a string, int64, nil, Error or []any of those.
func read(r *bufio.Reader, depth int) (any, error) {
	line, err := r.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || line[len(line)-2] != '\r' {
		return nil, errors.New("this doesn't seem to be a Redis server")
	}
	kind, rest := line[0], string(line[1:len(line)-2])
	switch kind {
	case '+':
		return rest, nil
	case '-':
		return Error(rest), nil
	}
	n, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return nil, errors.New("this doesn't seem to be a Redis server")
	}
	switch {
	case kind == ':':
		return n, nil
	case kind == '$' && n == -1, kind == '*' && n == -1:
		return nil, nil
	case kind == '$' && n >= 0 && n <= maxBulk:
		b := make([]byte, n+2)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, err
		}
		return string(b[:n]), nil
	case kind == '*' && n >= 0 && n <= maxArray && depth < maxDepth:
		out := make([]any, 0, min(n, 1024))
		for range n {
			v, err := read(r, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("unexpected answer %q", line)
}

func (c *Client) exchange(wait time.Duration, cmds [][]any) ([]any, error) {
	if c.OnUse != nil {
		c.OnUse()
	}
	for _, cmd := range cmds { // so that a mistake doesn't cost the connection
		for _, a := range cmd {
			if _, err := text(a); err != nil {
				return nil, err
			}
		}
	}
	cn, err := c.get(wait)
	if err != nil {
		return nil, err
	}
	out, err := cn.exchange(wait, cmds)
	c.put(cn, err != nil)
	return out, err
}

// Do sends any command, such as Do("ZADD", "top", 12, "Steve"). The answer is a string, int64, nil or []any of those.
func (c *Client) Do(args ...any) (any, error) { return c.DoWithin(timeout, args...) }

// DoWithin is Do for commands that take longer than 5 seconds, such as BLPOP.
func (c *Client) DoWithin(wait time.Duration, args ...any) (any, error) {
	out, err := c.exchange(wait, [][]any{args})
	if err != nil {
		return nil, err
	}
	if e, ok := out[0].(Error); ok {
		return nil, e
	}
	return out[0], nil
}

// Pipeline sends several commands at once, which is faster than one by one. An answer may be an Error.
func (c *Client) Pipeline(cmds ...[]any) ([]any, error) {
	if len(cmds) == 0 {
		return nil, nil
	}
	return c.exchange(timeout, cmds)
}

// Transaction is a Pipeline between which no other client can do anything (MULTI and EXEC).
func (c *Client) Transaction(cmds ...[]any) ([]any, error) {
	if len(cmds) == 0 {
		return nil, nil
	}
	all := append(append([][]any{{"MULTI"}}, cmds...), []any{"EXEC"})
	out, err := c.exchange(timeout, all)
	if err != nil {
		return nil, err
	}
	for _, a := range out { // the first mistake is the cause
		if e, ok := a.(Error); ok {
			return nil, e
		}
	}
	list, _ := out[len(out)-1].([]any)
	return list, nil
}

// ---- the usual commands

// String turns the answer of Do into a string; found is false for nil.
func String(v any, err error) (s string, found bool, _ error) {
	switch v := v.(type) {
	case string:
		return v, true, err
	case int64:
		return strconv.FormatInt(v, 10), true, err
	case nil:
		return "", false, err
	}
	return "", false, fmt.Errorf("redis: the answer is a %T, not a string", v)
}

// Int turns the answer of Do into a number; nil is 0.
func Int(v any, err error) (int64, error) {
	switch v := v.(type) {
	case int64:
		return v, err
	case string:
		n, e := strconv.ParseInt(v, 10, 64)
		return n, errors.Join(err, e)
	case nil:
		return 0, err
	}
	return 0, fmt.Errorf("redis: the answer is a %T, not a number", v)
}

// Strings turns the answer of Do into a list; nil in it becomes "".
func Strings(v any, err error) ([]string, error) {
	if err != nil || v == nil {
		return nil, err
	}
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("redis: the answer is a %T, not a list", v)
	}
	out := make([]string, len(l))
	for i, v := range l {
		if out[i], _, err = String(v, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Ping checks the connection.
func (c *Client) Ping() error { _, err := c.Do("PING"); return err }

// Get reads a key. found is false if it doesn't exist.
func (c *Client) Get(key string) (value string, found bool, err error) {
	return String(c.Do("GET", key))
}

// Set writes a key. It's deleted again after ttl; 0 keeps it.
func (c *Client) Set(key string, value any, ttl time.Duration) error {
	args := []any{"SET", key, value}
	if ttl > 0 {
		args = append(args, "PX", max(1, ttl.Milliseconds()))
	}
	_, err := c.Do(args...)
	return err
}

// SetNew is Set only if the key doesn't exist yet. It returns whether it was set, which makes it useful as a lock.
func (c *Client) SetNew(key string, value any, ttl time.Duration) (bool, error) {
	args := []any{"SET", key, value, "NX"}
	if ttl > 0 {
		args = append(args, "PX", max(1, ttl.Milliseconds()))
	}
	v, err := c.Do(args...)
	return v != nil, err
}

// Delete deletes keys and returns how many there were.
func (c *Client) Delete(keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	args := []any{"DEL"}
	for _, k := range keys {
		args = append(args, k)
	}
	return Int(c.Do(args...))
}

// Add adds to a number, which starts at 0, and returns the new one.
func (c *Client) Add(key string, n int64) (int64, error) { return Int(c.Do("INCRBY", key, n)) }

// Expire deletes a key after some time.
func (c *Client) Expire(key string, ttl time.Duration) error {
	_, err := c.Do("PEXPIRE", key, max(1, ttl.Milliseconds()))
	return err
}

// HashGet reads one field of a hash.
func (c *Client) HashGet(key, field string) (value string, found bool, err error) {
	return String(c.Do("HGET", key, field))
}

// HashAll reads a whole hash.
func (c *Client) HashAll(key string) (map[string]string, error) {
	l, err := Strings(c.Do("HGETALL", key))
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(l)/2)
	for i := 0; i+1 < len(l); i += 2 {
		out[l[i]] = l[i+1]
	}
	return out, nil
}

// HashSet writes fields of a hash: HashSet("player:steve", "money", 5, "rank", "vip").
func (c *Client) HashSet(key string, fieldsAndValues ...any) error {
	_, err := c.Do(append([]any{"HSET", key}, fieldsAndValues...)...)
	return err
}

// Publish sends a message to all who listen to a channel, on this server and others. It returns how many they were.
func (c *Client) Publish(channel string, message any) (int64, error) {
	return Int(c.Do("PUBLISH", channel, message))
}

// Close closes all connections and ends the subscriptions.
func (c *Client) Close() {
	c.mu.Lock()
	c.closed = true
	idle, subs := c.idle, c.subs
	c.idle, c.subs = nil, nil
	c.mu.Unlock()
	for _, cn := range idle {
		cn.Close()
	}
	for s := range subs {
		s.stop()
	}
}
