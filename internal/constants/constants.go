package constants

import "strings"

const (
	// DefaultModel is the default Gemini model used for queries
	DefaultModel = "gemini-2.5-flash"

	// Resource Prefixes
	StoreResourcePrefix     = "fileSearchStores/"
	FileResourcePrefix      = "files/"
	DocumentResourcePrefix  = "/documents/"
	OperationResourcePrefix = "/operations/"
	ModelResourcePrefix     = "models/"
)

// NormalizeEmbeddingModel ensures a non-empty embedding model has the "models/" prefix.
func NormalizeEmbeddingModel(model string) string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, ModelResourcePrefix) {
		return trimmed
	}
	return ModelResourcePrefix + trimmed
}

// GetEmbeddingModelList returns known embedding models supported by File Search stores.
func GetEmbeddingModelList() []string {
	return []string{
		"models/gemini-embedding-001",
		"models/gemini-embedding-2",
	}
}

// GetModelList returns the list of models known to support file search
func GetModelList() []string {
	// Currently only supports these models
	// https://ai.google.dev/gemini-api/docs/file-search#supported-models
	return []string{
		"gemini-3-pro-preview",
		"gemini-2.5-pro",
		"gemini-2.5-flash",
		"gemini-2.5-flash-preview",
		"gemini-2.5-flash-lite",
		"gemini-2.5-flash-lite-preview",
	}
}
