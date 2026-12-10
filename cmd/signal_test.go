package cmd

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestInterruptController_TwoStageSIGINT(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ic := &interruptController{
		ctx:          ctx,
		cancel:       cancel,
		stopStarting: make(chan struct{}),
		sigCh:        make(chan os.Signal, 2),
		done:         make(chan struct{}),
	}
	defer ic.Close()

	var events []string
	stoppedNotify := false
	sigintCount := 0

	// 1st SIGINT: drains (closes stopStarting) without cancelling ctx.
	done := ic.handleSignal(os.Interrupt, &sigintCount, func(msg string) { events = append(events, msg) }, func() { stoppedNotify = true })
	if done {
		t.Fatalf("expected 1st SIGINT to keep listening for 2nd SIGINT")
	}
	if !ic.Interrupted() {
		t.Errorf("expected Interrupted() == true after 1st SIGINT")
	}
	if ic.Context().Err() != nil {
		t.Errorf("expected Context() NOT cancelled on 1st SIGINT, got %v", ic.Context().Err())
	}
	if stoppedNotify {
		t.Errorf("expected default signal handling NOT restored after 1st SIGINT")
	}

	// 2nd SIGINT: cancels ctx immediately and restores default signal handling.
	done = ic.handleSignal(os.Interrupt, &sigintCount, func(msg string) { events = append(events, msg) }, func() { stoppedNotify = true })
	if !done {
		t.Fatalf("expected 2nd SIGINT to finish signal loop")
	}
	if ic.Context().Err() == nil {
		t.Errorf("expected Context() cancelled after 2nd SIGINT")
	}
	if !stoppedNotify {
		t.Errorf("expected default signal handling restored after 2nd SIGINT")
	}
	if len(events) != 2 || !strings.Contains(events[0], "finishing in-flight") || !strings.Contains(events[1], "Second interrupt") {
		t.Errorf("unexpected events: %v", events)
	}
}

func TestInterruptController_SIGTERMImmediateCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ic := &interruptController{
		ctx:          ctx,
		cancel:       cancel,
		stopStarting: make(chan struct{}),
		sigCh:        make(chan os.Signal, 2),
		done:         make(chan struct{}),
	}
	defer ic.Close()

	var events []string
	stoppedNotify := false
	sigintCount := 0

	done := ic.handleSignal(syscall.SIGTERM, &sigintCount, func(msg string) { events = append(events, msg) }, func() { stoppedNotify = true })
	if !done {
		t.Fatalf("expected SIGTERM to finish signal loop")
	}
	if !ic.Interrupted() {
		t.Errorf("expected Interrupted() == true after SIGTERM")
	}
	if ic.Context().Err() == nil {
		t.Errorf("expected Context() cancelled immediately on SIGTERM")
	}
	if !stoppedNotify {
		t.Errorf("expected default signal handling restored on SIGTERM")
	}
	if len(events) != 1 || !strings.Contains(events[0], "SIGTERM") {
		t.Errorf("unexpected events: %v", events)
	}
}

func TestProcessBatch_DrainStopStarting(t *testing.T) {
	stopStarting := make(chan struct{})
	started := make(chan string, 5)
	release := make(chan struct{})

	files := []string{"f1.pdf", "f2.pdf", "f3.pdf", "f4.pdf"}
	processor := func(ctx context.Context, file string) error {
		started <- file
		<-release
		return ctx.Err()
	}

	doneCh := make(chan *BatchResult, 1)
	go func() {
		doneCh <- processBatch(context.Background(), files, processor, &BatchOptions{
			Concurrency:  1,
			StopStarting: stopStarting,
		})
	}()

	// Wait for f1.pdf to start, then trigger drain (1st SIGINT behavior).
	first := <-started
	if first != "f1.pdf" {
		t.Fatalf("expected f1.pdf to start first, got %s", first)
	}
	close(stopStarting)
	// Let f1.pdf finish cleanly.
	close(release)

	select {
	case res := <-doneCh:
		if len(res.Succeeded) != 1 || res.Succeeded[0] != "f1.pdf" {
			t.Errorf("expected f1.pdf to succeed during drain, got Succeeded=%v", res.Succeeded)
		}
		if len(res.Failed) != 0 {
			t.Errorf("expected 0 failed during drain, got Failed=%v", res.Failed)
		}
		if len(res.Skipped) != 3 {
			t.Errorf("expected 3 skipped files (f2, f3, f4), got Skipped=%v", res.Skipped)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("processBatch did not return after drain")
	}
}
