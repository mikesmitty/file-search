package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSummarizeUploadBatch(t *testing.T) {
	res := &BatchResult{
		Total:     5,
		Succeeded: []string{"z.pdf", "a.pdf"},
		Failed: map[string]error{
			"slow-b.pdf": fmt.Errorf("indexing: %w", context.DeadlineExceeded),
			"slow-a.pdf": context.DeadlineExceeded,
			"bad.pdf":    errors.New("permission denied"),
		},
	}

	s := summarizeUploadBatch(res)

	if want := []string{"a.pdf", "z.pdf"}; fmt.Sprint(s.Succeeded) != fmt.Sprint(want) {
		t.Errorf("Succeeded = %v, want %v", s.Succeeded, want)
	}
	if want := []string{"slow-a.pdf", "slow-b.pdf"}; fmt.Sprint(s.TimedOut) != fmt.Sprint(want) {
		t.Errorf("TimedOut = %v, want %v", s.TimedOut, want)
	}
	if want := []string{"bad.pdf"}; fmt.Sprint(s.Failed) != fmt.Sprint(want) {
		t.Errorf("Failed = %v, want %v", s.Failed, want)
	}
}

func TestFormatUploadBatchSummaryText(t *testing.T) {
	s := summarizeUploadBatch(&BatchResult{
		Total:     3,
		Succeeded: []string{"ok.pdf"},
		Failed: map[string]error{
			"timeout.pdf": context.DeadlineExceeded,
			"broken.pdf":  errors.New("invalid pdf"),
		},
	})

	out := formatUploadBatchSummaryText(s)

	for _, want := range []string{
		"Summary (total: 3):",
		"✓ Succeeded: 1",
		"⏱ Timed out: 1",
		"✗ Failed: 1",
		"Succeeded files:\n  - ok.pdf",
		"Timed out files:\n  - timeout.pdf: context deadline exceeded",
		"Failed files:\n  - broken.pdf: invalid pdf",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("summary text missing %q:\n%s", want, out)
		}
	}
}

func TestBuildUploadBatchJSON(t *testing.T) {
	s := summarizeUploadBatch(&BatchResult{
		Total:     3,
		Succeeded: []string{"ok.pdf"},
		Failed: map[string]error{
			"timeout.pdf": context.DeadlineExceeded,
			"broken.pdf":  errors.New("invalid pdf"),
		},
	})

	j := buildUploadBatchJSON(s)

	if j["total"] != 3 || j["succeeded"] != 1 || j["failed"] != 2 || j["timed_out"] != 1 {
		t.Fatalf("unexpected counts in JSON summary: %v", j)
	}

	files, ok := j["files"].([]map[string]interface{})
	if !ok || len(files) != 3 {
		t.Fatalf("expected 3 file entries, got %T %v", j["files"], j["files"])
	}
	if files[0]["file"] != "ok.pdf" || files[0]["status"] != "success" {
		t.Errorf("files[0] = %v", files[0])
	}
	if files[1]["file"] != "timeout.pdf" || files[1]["status"] != "timed_out" {
		t.Errorf("files[1] = %v", files[1])
	}
	if files[2]["file"] != "broken.pdf" || files[2]["status"] != "failed" {
		t.Errorf("files[2] = %v", files[2])
	}
}
