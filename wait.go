package stringbrowser

import (
	"context"
	"errors"
	"time"
)

// WaitParams configures polling waits.
type WaitParams struct {
	// PollInterval is the time between reads (2s by default).
	PollInterval time.Duration
}

// poll calls check every interval until it reports done, an error, or ctx ends.
func poll[T any](ctx context.Context, every time.Duration, check func() (T, bool, error)) (T, error) {
	var zero T
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		v, done, err := check()
		if err != nil {
			return zero, waitErr(ctx, err)
		}
		if done {
			return v, nil
		}
		select {
		case <-ctx.Done():
			return zero, waitErr(ctx, ctx.Err())
		case <-t.C:
		}
	}
}

// waitErr reports a wait whose context ran out as ErrWaitTimeout, whether the deadline hit
// between reads or during one.
func waitErr(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() != nil {
		return ErrWaitTimeout
	}
	return err
}
