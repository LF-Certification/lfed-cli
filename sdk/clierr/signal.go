package clierr

import (
	"context"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
)

// WithSignals returns a context that SIGINT or SIGTERM cancels. exit
// returns the exit code for the signal that arrived, and ExitOK when none
// did. The first signal restores the default action, so a second signal
// stops the process at once. The caller MUST call stop.
func WithSignals(parent context.Context) (ctx context.Context, exit func() int, stop func()) {
	ctx, cancel := context.WithCancel(parent)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	var code atomic.Int32
	go func() {
		select {
		case sig := <-signals:
			if sig == syscall.SIGTERM {
				code.Store(ExitSIGTERM)
			} else {
				code.Store(ExitSIGINT)
			}
			signal.Stop(signals)
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() int { return int(code.Load()) }, func() {
		signal.Stop(signals)
		cancel()
	}
}
