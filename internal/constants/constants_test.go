package constants

import "testing"

func TestNormalizeThinkingLevel(t *testing.T) {
	tests := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{input: "", want: ""},
		{input: "   ", want: ""},
		{input: "low", want: "LOW"},
		{input: "MEDIUM", want: "MEDIUM"},
		{input: " High ", want: "HIGH"},
		{input: "minimal", want: "MINIMAL"},
		{input: "invalid", wantErr: true},
	}

	for _, tt := range tests {
		got, err := NormalizeThinkingLevel(tt.input)
		if (err != nil) != tt.wantErr {
			t.Errorf("NormalizeThinkingLevel(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			continue
		}
		if got != tt.want {
			t.Errorf("NormalizeThinkingLevel(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
