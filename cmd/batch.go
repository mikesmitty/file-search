package cmd

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/mikesmitty/file-search/internal/gemini"
)

// BatchOptions provides configuration for batch processing.
type BatchOptions struct {
	Concurrency  int           // Number of parallel operations (default: 5)
	Quiet        bool
	OnProgress   func(current, total int, file string, err error)
	Timeout      time.Duration // Optional per-file timeout (<= 0 disables)
	Retries      int           // Optional per-file retries on transient failure/timeout (<= 0 disables)
	RetryBackoff time.Duration // Delay between retries (0 defaults to 1s; < 0 disables delay)
}

func runWithTimeoutAndRetry(ctx context.Context, file string, processor func(ctx context.Context, file string) error, opts *BatchOptions) error {
	retries := opts.Retries
	if retries < 0 {
		retries = 0
	}
	backoff := opts.RetryBackoff
	if backoff == 0 {
		backoff = time.Second
	}

	var err error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 && backoff > 0 {
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		attemptCtx := ctx
		var cancel context.CancelFunc
		if opts.Timeout > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		}

		err = processor(attemptCtx, file)
		if cancel != nil {
			cancel()
		}
		if err == nil {
			return nil
		}
		// Do not retry if the parent context is done, the local file does not exist,
		// or the file was already uploaded and only server-side indexing polling timed out.
		var idxTimeoutErr *gemini.IndexingTimeoutError
		if ctx.Err() != nil || errors.Is(err, os.ErrNotExist) || errors.As(err, &idxTimeoutErr) {
			return err
		}
	}
	return err
}

// BatchResult holds the outcome of a batch processing operation.
type BatchResult struct {
	Succeeded []string
	Failed    map[string]error
	Total     int
}

// processBatch processes a slice of files concurrently.
// It takes a context, a list of files, a processor function for each file, and batch options.
// The processor function should return an error if the processing of a single file fails.
// It returns a BatchResult summarizing the operation.
func processBatch(ctx context.Context, files []string, processor func(ctx context.Context, file string) error, opts *BatchOptions) *BatchResult {
	result := &BatchResult{
		Succeeded: make([]string, 0),
		Failed:    make(map[string]error),
		Total:     len(files),
	}

	if len(files) == 0 {
		return result
	}

	if opts == nil {
		opts = &BatchOptions{}
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 5 // Default concurrency
	}

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex // Protects result, fileIdx, and progress updates
		inProgress  = make(chan struct{}, opts.Concurrency)
		processedMu sync.Mutex // Protects processedCount
		processedCount int
	)

	for _, file := range files {
		inProgress <- struct{}{} // Acquire a slot

		wg.Add(1)
		go func(f string) {
			defer func() {
				<-inProgress // Release the slot
				wg.Done()
			}()

			err := runWithTimeoutAndRetry(ctx, f, processor, opts)

			mu.Lock()
			processedMu.Lock()
			processedCount++
			current := processedCount
			mu.Unlock()
			processedMu.Unlock()
			
			if opts.OnProgress != nil && !opts.Quiet {
				opts.OnProgress(current, result.Total, f, err)
			}

			mu.Lock()
			if err != nil {
				result.Failed[f] = err
			} else {
				result.Succeeded = append(result.Succeeded, f)
			}
			mu.Unlock()
		}(file)
	}

	wg.Wait()
	return result
}
