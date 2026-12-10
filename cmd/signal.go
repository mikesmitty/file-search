package cmd

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// interruptController manages two-stage SIGINT (drain, then cancel) and immediate-cancel SIGTERM.
//   - 1st SIGINT: closes StopStarting() so queued items are skipped while in-flight items finish.
//   - 2nd SIGINT: cancels Context() so in-flight items abort promptly, and restores default signal handling.
//   - SIGTERM:    immediately closes StopStarting(), cancels Context(), and restores default signal handling.
type interruptController struct {
	ctx          context.Context
	cancel       context.CancelFunc
	stopStarting chan struct{}
	stopOnce     sync.Once
	sigCh        chan os.Signal
	done         chan struct{}
	closeOnce    sync.Once
	wg           sync.WaitGroup
}

func newInterruptController(parent context.Context, onEvent func(msg string)) *interruptController {
	ctx, cancel := context.WithCancel(parent)
	ic := &interruptController{
		ctx:          ctx,
		cancel:       cancel,
		stopStarting: make(chan struct{}),
		sigCh:        make(chan os.Signal, 2),
		done:         make(chan struct{}),
	}
	signal.Notify(ic.sigCh, os.Interrupt, syscall.SIGTERM)
	ic.start(onEvent, func() { signal.Stop(ic.sigCh) })
	return ic
}

func (ic *interruptController) start(onEvent func(msg string), stopNotify func()) {
	ic.wg.Add(1)
	go func() {
		defer ic.wg.Done()
		sigintCount := 0
		for {
			select {
			case <-ic.done:
				return
			case sig, ok := <-ic.sigCh:
				if !ok {
					return
				}
				if ic.handleSignal(sig, &sigintCount, onEvent, stopNotify) {
					return
				}
			}
		}
	}()
}

// handleSignal processes a single OS signal and returns true when default signal handling has been restored.
func (ic *interruptController) handleSignal(sig os.Signal, sigintCount *int, onEvent func(msg string), stopNotify func()) bool {
	if sig == syscall.SIGTERM {
		ic.closeStopStarting()
		ic.cancel()
		if onEvent != nil {
			onEvent("SIGTERM received: cancelling in-flight uploads and skipping remaining files...")
		}
		if stopNotify != nil {
			stopNotify()
		}
		return true
	}

	// Treat os.Interrupt (SIGINT) as two-stage: drain on first, cancel on second.
	*sigintCount++
	if *sigintCount == 1 {
		ic.closeStopStarting()
		if onEvent != nil {
			onEvent("Interrupt received: finishing in-flight uploads and skipping remaining files (press Ctrl+C again to cancel immediately)...")
		}
		return false
	}

	ic.closeStopStarting()
	ic.cancel()
	if onEvent != nil {
		onEvent("Second interrupt received: cancelling in-flight uploads (press Ctrl+C again to force exit)...")
	}
	if stopNotify != nil {
		stopNotify()
	}
	return true
}

func (ic *interruptController) closeStopStarting() {
	ic.stopOnce.Do(func() {
		close(ic.stopStarting)
	})
}

func (ic *interruptController) Context() context.Context {
	return ic.ctx
}

func (ic *interruptController) StopStarting() <-chan struct{} {
	return ic.stopStarting
}

func (ic *interruptController) Interrupted() bool {
	select {
	case <-ic.stopStarting:
		return true
	default:
		return ic.ctx.Err() != nil
	}
}

func (ic *interruptController) Close() {
	ic.closeOnce.Do(func() {
		signal.Stop(ic.sigCh)
		close(ic.done)
		ic.wg.Wait()
		ic.cancel()
	})
}
