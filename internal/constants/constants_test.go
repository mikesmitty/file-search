package constants

import "testing"

func TestNormalizeEmbeddingModel(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: ""},
		{input: "   ", want: ""},
		{input: "gemini-embedding-2", want: "models/gemini-embedding-2"},
		{input: "models/gemini-embedding-2", want: "models/gemini-embedding-2"},
		{input: "  gemini-embedding-001  ", want: "models/gemini-embedding-001"},
	}

	for _, tt := range tests {
		if got := NormalizeEmbeddingModel(tt.input); got != tt.want {
			t.Errorf("NormalizeEmbeddingModel(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
