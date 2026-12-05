package gemini

import (
	"strings"
	"testing"

	"google.golang.org/genai"
)

func TestNormalizeQueryFormat(t *testing.T) {
	tests := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{input: "", want: ""},
		{input: "  ", want: ""},
		{input: "raw", want: "raw"},
		{input: "TEXT", want: "text"},
		{input: " Compact ", want: "compact"},
		{input: "xml", wantErr: true},
	}

	for _, tt := range tests {
		got, err := NormalizeQueryFormat(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("NormalizeQueryFormat(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			continue
		}
		if got != tt.want {
			t.Errorf("NormalizeQueryFormat(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestExtractAndFormatQueryResult(t *testing.T) {
	resp := &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{
			{
				Content: &genai.Content{
					Parts: []*genai.Part{
						{Text: "Max voltage is 48V."},
					},
				},
				GroundingMetadata: &genai.GroundingMetadata{
					GroundingChunks: []*genai.GroundingChunk{
						{
							RetrievedContext: &genai.GroundingChunkRetrievedContext{
								Title: "spec-v1.pdf",
								URI:   "files/abc",
								Text:  "--- PAGE 3 ---\nMaximum operating voltage: 48V DC.",
							},
						},
					},
				},
			},
		},
	}

	compact := ExtractQueryResult(resp)
	if compact.Answer != "Max voltage is 48V." {
		t.Errorf("Answer = %q", compact.Answer)
	}
	if len(compact.Sources) != 1 || compact.Sources[0].Pages != "Page 3" || compact.Sources[0].Title != "spec-v1.pdf" {
		t.Errorf("unexpected Sources: %+v", compact.Sources)
	}

	textOut := FormatQueryText(resp, FormatQueryOptions{FullText: true})
	if !strings.Contains(textOut, "Max voltage is 48V.") || !strings.Contains(textOut, "[Doc] spec-v1.pdf (URI: files/abc, Page 3)") {
		t.Errorf("unexpected FormatQueryText output:\n%s", textOut)
	}
}
