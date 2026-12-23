package main

// Polite requests to other people's web services: spaced out, and retried
// with growing waits when a service says it's busy.

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// pacer keeps requests to a service apart.
type pacer struct {
	// Gap is the least time between the start of two requests.
	Gap time.Duration

	mu   sync.Mutex
	last time.Time
	// sleep is a fake in tests; nil really sleeps.
	sleep func(context.Context, time.Duration) error
}

// wait holds a request back until Gap has passed since the last one.
func (p *pacer) wait(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d := time.Until(p.last.Add(p.Gap)); d > 0 {
		if err := p.pause(ctx, d); err != nil {
			return err
		}
	}
	p.last = time.Now()
	return nil
}

func (p *pacer) pause(ctx context.Context, d time.Duration) error {
	if p.sleep != nil {
		return p.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// do sends the request newRequest makes, up to retries more times while
// the service answers that it's busy or has another passing problem, or
// can't be reached. It returns the last response's status and body.
func (p *pacer) do(ctx context.Context, client *http.Client, retries int, newRequest func() (*http.Request, error)) (*http.Response, []byte, error) {
	backoff := 2 * time.Second
	for attempt := 0; ; attempt++ {
		if err := p.wait(ctx); err != nil {
			return nil, nil, err
		}
		req, err := newRequest()
		if err != nil {
			return nil, nil, err
		}
		resp, body, err := fetch(client, req)
		delay := backoff
		if err != nil {
			if ctx.Err() != nil || attempt >= retries {
				return nil, nil, err
			}
		} else {
			if !retryable(resp.StatusCode) || attempt >= retries {
				return resp, body, nil
			}
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
				delay = time.Duration(s) * time.Second
			}
		}
		backoff = min(backoff*2, time.Minute)
		if err := p.pause(ctx, delay); err != nil {
			return nil, nil, err
		}
	}
}

// fetch sends a request and reads the response's body.
func fetch(client *http.Client, req *http.Request) (*http.Response, []byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return resp, body, err
}

// retryable says whether a response is worth trying again: 503 is how
// MusicBrainz says it's busy and 429 how AcoustID does, and the other
// server errors come and go.
func retryable(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}
