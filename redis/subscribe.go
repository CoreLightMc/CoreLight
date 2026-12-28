package redis

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// how long a subscription's connection may be silent; it's asked for a sign of life in between
var (
	silence   = 45 * time.Second
	pingEvery = 15 * time.Second
	retryMin  = time.Second
	retryMax  = 30 * time.Second
)

type subscription struct {
	c        *Client
	channels []string
	f        func(channel, message string)
	problem  func(error)
	done     chan struct{}
	once     sync.Once
	mu       sync.Mutex
	cn       *conn
}

func (s *subscription) stop() {
	s.once.Do(func() {
		close(s.done)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.cn != nil {
			s.cn.Close()
		}
	})
}

// Subscribe calls f for every message on the channels until stop is called, in a goroutine of its own. A channel with a *
// is a pattern, such as "chat:*". If the connection breaks, problem is called (it may be nil) and it connects again;
// messages that were sent in between are lost.
func (c *Client) Subscribe(f func(channel, message string), problem func(error), channels ...string) (stop func()) {
	s := &subscription{c: c, channels: channels, f: f, problem: problem, done: make(chan struct{})}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || len(channels) == 0 {
		return func() {}
	}
	c.subs[s] = struct{}{}
	go s.run()
	return func() {
		c.mu.Lock()
		delete(c.subs, s)
		c.mu.Unlock()
		s.stop()
	}
}

func (s *subscription) run() {
	wait := retryMin
	for {
		worked, err := s.listen()
		select {
		case <-s.done:
			return
		default:
		}
		if s.problem != nil {
			s.problem(err)
		}
		if worked {
			wait = retryMin
		}
		select {
		case <-s.done:
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, retryMax)
	}
}

func (s *subscription) listen() (worked bool, err error) {
	cn, err := s.c.dial()
	if err != nil {
		return false, err
	}
	defer cn.Close()
	s.mu.Lock()
	s.cn = cn
	s.mu.Unlock()
	select {
	case <-s.done: // stop may have come before cn was there
		return false, nil
	default:
	}

	var wm sync.Mutex
	send := func(cmd ...any) error {
		wm.Lock()
		defer wm.Unlock()
		cn.SetWriteDeadline(time.Now().Add(timeout))
		if err := cn.write(cmd); err != nil {
			return err
		}
		return cn.w.Flush()
	}
	plain, patterns := []any{"SUBSCRIBE"}, []any{"PSUBSCRIBE"}
	for _, ch := range s.channels {
		if strings.Contains(ch, "*") {
			patterns = append(patterns, ch)
		} else {
			plain = append(plain, ch)
		}
	}
	for _, cmd := range [][]any{plain, patterns} {
		if len(cmd) > 1 {
			if err := send(cmd...); err != nil {
				return false, fmt.Errorf("redis: %w", err)
			}
		}
	}
	over := make(chan struct{})
	defer close(over)
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				if send("PING") != nil {
					cn.Close()
					return
				}
			case <-over:
				return
			}
		}
	}()
	for {
		cn.SetReadDeadline(time.Now().Add(silence))
		v, err := read(cn.r, 0)
		if err != nil {
			return worked, fmt.Errorf("redis: %w", err)
		}
		if e, ok := v.(Error); ok {
			return worked, e
		}
		l, _ := v.([]any)
		if len(l) == 0 {
			return worked, errors.New("redis: unexpected answer to a subscription")
		}
		worked = true
		switch {
		case l[0] == "message" && len(l) == 3:
			s.deliver(l[1], l[2])
		case l[0] == "pmessage" && len(l) == 4:
			s.deliver(l[2], l[3])
		}
	}
}

func (s *subscription) deliver(channel, message any) {
	ch, ok1 := channel.(string)
	m, ok2 := message.(string)
	select {
	case <-s.done:
	default:
		if ok1 && ok2 {
			s.f(ch, m)
		}
	}
}
