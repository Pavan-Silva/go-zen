package ratelimit

import (
	"context"
	"errors"
	"sync"
	"time"
)

var errTickerClosed = errors.New("ratelimit: ticker closed")

// TickerConfig configures a ticker limiter. Interval is the time between
// tokens; Burst is the channel capacity.
type TickerConfig struct {
	Interval time.Duration
	Burst    int
}

// Ticker is the Go wiki ticker limiter with a buffered channel for bursts.
// It is process-local; call Close when the limiter is no longer needed.
type Ticker struct {
	interval time.Duration
	burst    int
	throttle chan time.Time
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
}

var _ Strategy = (*Ticker)(nil)

// NewTicker starts a ticker limiter. It panics when Interval is not positive.
// Burst below one defaults to one. Register Close with shutdown handling.
func NewTicker(config TickerConfig) *Ticker {
	if config.Interval <= 0 {
		panic("ratelimit: ticker Interval must be positive")
	}

	burst := max(config.Burst, 1)

	ctx, cancel := context.WithCancel(context.Background())
	t := &Ticker{
		interval: config.Interval,
		burst:    burst,
		throttle: make(chan time.Time, burst),
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
	}

	go func() {
		defer close(t.done)
		ticker := time.NewTicker(t.interval)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				select {
				case t.throttle <- now:
				case <-t.ctx.Done():
					return
				}
			case <-t.ctx.Done():
				return
			}
		}
	}()

	return t
}

// Allow takes a token from the throttle channel without blocking. key and now
// are unused; every request shares the limiter's channel. It returns
// ctx.Err() when ctx is already canceled and errTickerClosed after Close, or
// when the ticker is closed concurrently, without consuming buffered tokens.
func (t *Ticker) Allow(ctx context.Context, _ string, _ time.Time) (Decision, error) {
	if err := ctx.Err(); err != nil {
		return Decision{}, err
	}
	if err := t.ctx.Err(); err != nil {
		return Decision{}, errTickerClosed
	}

	decision := Decision{Limit: int64(t.burst)}
	select {
	case <-t.throttle:
		if t.ctx.Err() != nil {
			return Decision{}, errTickerClosed
		}
		decision.Allowed = true
	default:
		decision.RetryAfter = t.interval
	}
	decision.Remaining = int64(len(t.throttle))
	decision.ResetAfter = resetDuration(int64(t.burst)-decision.Remaining, t.interval)
	return decision, nil
}

// Wait blocks until the next token is available, matching the wiki usage.
func (t *Ticker) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.ctx.Err(); err != nil {
		return errTickerClosed
	}
	select {
	case <-t.throttle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-t.done:
		return errTickerClosed
	}
}

// Close stops the ticker goroutine. It is safe to call more than once.
func (t *Ticker) Close() error {
	t.once.Do(t.cancel)
	return nil
}
