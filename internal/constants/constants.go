package constants

import (
	"fmt"
	"strings"
)

const (
	// DefaultModel is the default Gemini model used for queries
	DefaultModel = "gemini-4-hydrogen"

	// Resource Prefixes
	StoreResourcePrefix     = "fileSearchStores/"
	FileResourcePrefix      = "files/"
	DocumentResourcePrefix  = "/documents/"
	OperationResourcePrefix = "/operations/"
)

// GetModelList returns the list of models known to support file search
func GetModelList() []string {
	// https://ai.google.dev/gemini-api/docs/file-search#supported-models
	return []string{
		"gemini-4-hydrogen",
		"gemini-3-pro-preview",
		"gemini-2.5-pro",
		"gemini-2.5-flash",
		"gemini-2.5-flash-preview",
		"gemini-2.5-flash-lite",
		"gemini-2.5-flash-lite-preview",
	}
}

// NormalizeThinkingLevel validates and normalizes an optional thinking level.
func NormalizeThinkingLevel(level string) (string, error) {
	trimmed := strings.TrimSpace(level)
	if trimmed == "" {
		return "", nil
	}
	upper := strings.ToUpper(trimmed)
	switch upper {
	case "MINIMAL", "LOW", "MEDIUM", "HIGH":
		return upper, nil
	default:
		return "", fmt.Errorf("invalid thinking level %q: must be one of minimal, low, medium, high", level)
	}
}
