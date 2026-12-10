package mcp

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mikesmitty/file-search/internal/gemini"
	"google.golang.org/genai"
)

// MockGeminiClient implements GeminiClient for testing
type MockGeminiClient struct {
	ListStoresFunc          func(ctx context.Context) ([]*genai.FileSearchStore, error)
	ListFilesFunc           func(ctx context.Context) ([]*genai.File, error)
	ResolveStoreNameFunc    func(ctx context.Context, nameOrID string) (string, error)
	ListDocumentsFunc       func(ctx context.Context, storeID string) ([]*genai.Document, error)
	CreateStoreFunc         func(ctx context.Context, displayName string) (*genai.FileSearchStore, error)
	DeleteStoreFunc         func(ctx context.Context, name string, force bool) error
	ResolveFileNameFunc     func(ctx context.Context, nameOrID string) (string, error)
	ImportFileFunc          func(ctx context.Context, fileID, storeID string, opts *gemini.ImportFileOptions) error
	QueryFunc               func(ctx context.Context, text string, storeName string, modelName string, metadataFilter string) (*genai.GenerateContentResponse, error)
	QueryWithOptionsFunc    func(ctx context.Context, text string, opts *gemini.QueryOptions) (*genai.GenerateContentResponse, error)
	UploadFileFunc          func(ctx context.Context, path string, opts *gemini.UploadFileOptions) (*genai.File, error)
	DeleteFileFunc          func(ctx context.Context, name string) error
	ResolveDocumentNameFunc func(ctx context.Context, storeNameOrID, docNameOrID string) (string, error)
	DeleteDocumentFunc      func(ctx context.Context, name string, force bool) error
	CloseFunc               func()
}

func (m *MockGeminiClient) ListStores(ctx context.Context) ([]*genai.FileSearchStore, error) {
	return m.ListStoresFunc(ctx)
}
func (m *MockGeminiClient) ListFiles(ctx context.Context) ([]*genai.File, error) {
	return m.ListFilesFunc(ctx)
}
func (m *MockGeminiClient) ResolveStoreName(ctx context.Context, nameOrID string) (string, error) {
	return m.ResolveStoreNameFunc(ctx, nameOrID)
}
func (m *MockGeminiClient) ListDocuments(ctx context.Context, storeID string) ([]*genai.Document, error) {
	return m.ListDocumentsFunc(ctx, storeID)
}
func (m *MockGeminiClient) CreateStore(ctx context.Context, displayName string) (*genai.FileSearchStore, error) {
	return m.CreateStoreFunc(ctx, displayName)
}
func (m *MockGeminiClient) DeleteStore(ctx context.Context, name string, force bool) error {
	return m.DeleteStoreFunc(ctx, name, force)
}
func (m *MockGeminiClient) ResolveFileName(ctx context.Context, nameOrID string) (string, error) {
	return m.ResolveFileNameFunc(ctx, nameOrID)
}
func (m *MockGeminiClient) ImportFile(ctx context.Context, fileID, storeID string, opts *gemini.ImportFileOptions) error {
	return m.ImportFileFunc(ctx, fileID, storeID, opts)
}
func (m *MockGeminiClient) Query(ctx context.Context, text string, storeName string, modelName string, metadataFilter string) (*genai.GenerateContentResponse, error) {
	return m.QueryFunc(ctx, text, storeName, modelName, metadataFilter)
}
func (m *MockGeminiClient) QueryWithOptions(ctx context.Context, text string, opts *gemini.QueryOptions) (*genai.GenerateContentResponse, error) {
	if m.QueryWithOptionsFunc != nil {
		return m.QueryWithOptionsFunc(ctx, text, opts)
	}
	if opts == nil {
		opts = &gemini.QueryOptions{}
	}
	return m.QueryFunc(ctx, text, opts.StoreName, opts.ModelName, opts.MetadataFilter)
}
func (m *MockGeminiClient) UploadFile(ctx context.Context, path string, opts *gemini.UploadFileOptions) (*genai.File, error) {
	return m.UploadFileFunc(ctx, path, opts)
}
func (m *MockGeminiClient) DeleteFile(ctx context.Context, name string) error {
	return m.DeleteFileFunc(ctx, name)
}
func (m *MockGeminiClient) ResolveDocumentName(ctx context.Context, storeNameOrID, docNameOrID string) (string, error) {
	return m.ResolveDocumentNameFunc(ctx, storeNameOrID, docNameOrID)
}
func (m *MockGeminiClient) DeleteDocument(ctx context.Context, name string, force bool) error {
	return m.DeleteDocumentFunc(ctx, name, force)
}
func (m *MockGeminiClient) Close() {
	if m.CloseFunc != nil {
		m.CloseFunc()
	}
}

// getReflectedToolsMap is a helper to access the internal tools map via reflection
func getReflectedToolsMap(server interface{}) reflect.Value {
	return reflect.ValueOf(server).Elem().FieldByName("tools")
}

// TestServerTools verifies that tools are registered correctly.
func TestNewServer_ToolRegistration(t *testing.T) {
	mockClient := &MockGeminiClient{}
	enabledTools := []string{"all"}

	s := NewServer(mockClient, enabledTools)

	val := getReflectedToolsMap(s)
	if !val.IsValid() {
		t.Fatalf("Could not find 'tools' field in MCPServer")
	}

	if val.Kind() != reflect.Map {
		t.Fatalf("'tools' field is not a map")
	}

	registeredTools := val.MapKeys()
	if len(registeredTools) == 0 {
		t.Errorf("Expected tools to be registered, got 0")
	}

	expectedTools := []string{
		"list_stores",
		"list_files",
		"list_documents",
		"create_store",
		"delete_store",
		"import_file_to_store",
		"query_knowledge_base",
		"upload_file",
		"delete_file",
		"delete_document",
	}

	for _, expected := range expectedTools {
		found := false
		for _, key := range registeredTools {
			if key.String() == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected tool %s to be registered", expected)
		}
	}
}

func TestNewServer_SelectiveToolRegistration(t *testing.T) {
	mockClient := &MockGeminiClient{}
	enabledTools := []string{"query", "upload"}

	s := NewServer(mockClient, enabledTools)

	val := getReflectedToolsMap(s)
	if !val.IsValid() {
		t.Fatalf("Could not find 'tools' field in MCPServer")
	}

	registeredTools := val.MapKeys()

	// query -> query_knowledge_base
	// upload -> upload_file

	expectedTools := []string{
		"query_knowledge_base",
		"upload_file",
	}

	for _, expected := range expectedTools {
		found := false
		for _, key := range registeredTools {
			if key.String() == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected tool %s to be registered", expected)
		}
	}

	// Ensure others are NOT registered
	unexpectedTools := []string{
		"delete_file",
		"create_store",
	}

	for _, unexpected := range unexpectedTools {
		found := false
		for _, key := range registeredTools {
			if key.String() == unexpected {
				found = true
				break
			}
		}
		if found {
			t.Errorf("Did not expect tool %s to be registered", unexpected)
		}
	}
}

// To make this testable, let's assume we refactor RunServer to return the server instance in a future step.
// For now, I will add a test that ensures the MockClient satisfies the interface.
func TestMockClientSatisfiesInterface(t *testing.T) {
	var _ GeminiClient = &MockGeminiClient{}
}

func TestListStoresHandler_OutputFormat(t *testing.T) {
	// Mock client that returns a list of stores
	mockClient := &MockGeminiClient{
		ListStoresFunc: func(ctx context.Context) ([]*genai.FileSearchStore, error) {
			return []*genai.FileSearchStore{
				{Name: "stores/123", DisplayName: "Test Store"},
			}, nil
		},
	}

	// Create the handler using the factory
	handler := makeListStoresHandler(mockClient)

	// Call the handler
	req := mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      "list_stores",
			Arguments: map[string]interface{}{},
		},
	}

	result, err := handler(context.Background(), req)
	if err != nil {
		t.Fatalf("Handler returned error: %v", err)
	}

	// Check that result content is NOT an error
	if result.IsError {
		t.Fatalf("Handler returned tool error")
	}

	if len(result.Content) == 0 {
		t.Fatalf("Handler returned no content")
	}

	// Get the first content item (TextContent)
	textContent, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("Expected TextContent, got %T", result.Content[0])
	}

	// Parse JSON content
	var output map[string]interface{}
	if err := json.Unmarshal([]byte(textContent.Text), &output); err != nil {
		t.Fatalf("Failed to parse JSON output: %v", err)
	}

	stores, ok := output["stores"]
	if !ok {
		t.Errorf("Expected output to have 'stores' key, got: %s", textContent.Text)
	}

	storesArray, ok := stores.([]interface{})
	if !ok || len(storesArray) == 0 {
		t.Errorf("Expected 'stores' to be a non-empty array, got: %s", textContent.Text)
	}
}

func TestListFilesHandler_OutputFormat(t *testing.T) {
	// Mock client that returns a list of files
	mockClient := &MockGeminiClient{
		ListFilesFunc: func(ctx context.Context) ([]*genai.File, error) {
			return []*genai.File{
				{Name: "files/123", DisplayName: "Test File"},
			}, nil
		},
	}

	handler := makeListFilesHandler(mockClient)

	req := mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      "list_files",
			Arguments: map[string]interface{}{},
		},
	}

	result, err := handler(context.Background(), req)
	if err != nil {
		t.Fatalf("Handler returned error: %v", err)
	}

	textContent, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("Expected TextContent")
	}

	var output map[string]interface{}
	if err := json.Unmarshal([]byte(textContent.Text), &output); err != nil {
		t.Fatalf("Failed to parse JSON output: %v", err)
	}

	files, ok := output["files"]
	if !ok {
		t.Errorf("Expected output to have 'files' key, got: %s", textContent.Text)
	}

	filesArray, ok := files.([]interface{})
	if !ok || len(filesArray) == 0 {
		t.Errorf("Expected 'files' to be a non-empty array, got: %s", textContent.Text)
	}
}

func TestListDocumentsHandler_OutputFormat(t *testing.T) {
	// Mock client
	mockClient := &MockGeminiClient{
		ResolveStoreNameFunc: func(ctx context.Context, nameOrID string) (string, error) {
			return "stores/resolved-id", nil
		},
		ListDocumentsFunc: func(ctx context.Context, storeID string) ([]*genai.Document, error) {
			return []*genai.Document{
				{Name: "corpora/123/documents/456", DisplayName: "Test Doc"},
			}, nil
		},
	}

	handler := makeListDocumentsHandler(mockClient)

	req := mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name: "list_documents",
			Arguments: map[string]interface{}{
				"store_name": "test-store",
			},
		},
	}

	result, err := handler(context.Background(), req)
	if err != nil {
		t.Fatalf("Handler returned error: %v", err)
	}

	textContent, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("Expected TextContent")
	}

	var output map[string]interface{}
	if err := json.Unmarshal([]byte(textContent.Text), &output); err != nil {
		t.Fatalf("Failed to parse JSON output: %v", err)
	}

	documents, ok := output["documents"]
	if !ok {
		t.Errorf("Expected output to have 'documents' key, got: %s", textContent.Text)
	}

	documentsArray, ok := documents.([]interface{})
	if !ok || len(documentsArray) == 0 {
		t.Errorf("Expected 'documents' to be a non-empty array, got: %s", textContent.Text)
	}
}

func TestQueryKnowledgeBase_ModelAndThinkingConfig(t *testing.T) {
	tests := []struct {
		name              string
		defaultModel      string
		defaultThinking   string
		argModel          string
		argThinking       string
		wantModel         string
		wantThinkingLevel string
	}{
		{
			name:              "falls back to built-in default",
			wantModel:         "gemini-4-hydrogen",
			wantThinkingLevel: "",
		},
		{
			name:              "uses server config defaults",
			defaultModel:      "gemini-4-hydrogen",
			defaultThinking:   "low",
			wantModel:         "gemini-4-hydrogen",
			wantThinkingLevel: "low",
		},
		{
			name:              "per-call args override server config defaults",
			defaultModel:      "gemini-4-hydrogen",
			defaultThinking:   "low",
			argModel:          "gemini-2.5-pro",
			argThinking:       "high",
			wantModel:         "gemini-2.5-pro",
			wantThinkingLevel: "high",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotOpts *gemini.QueryOptions
			mockClient := &MockGeminiClient{
				QueryWithOptionsFunc: func(ctx context.Context, text string, opts *gemini.QueryOptions) (*genai.GenerateContentResponse, error) {
					gotOpts = opts
					return &genai.GenerateContentResponse{}, nil
				},
			}

			s := NewServerWithConfig(mockClient, []string{"query_knowledge_base"}, ServerConfig{
				DefaultQueryModel:    tt.defaultModel,
				DefaultThinkingLevel: tt.defaultThinking,
			})

			tool := s.GetTool("query_knowledge_base")
			if tool == nil {
				t.Fatalf("query_knowledge_base tool not registered")
			}

			args := map[string]interface{}{"query": "hello"}
			if tt.argModel != "" {
				args["model"] = tt.argModel
			}
			if tt.argThinking != "" {
				args["thinking_level"] = tt.argThinking
			}

			res, err := tool.Handler(context.Background(), mcp.CallToolRequest{
				Params: mcp.CallToolParams{
					Name:      "query_knowledge_base",
					Arguments: args,
				},
			})
			if err != nil {
				t.Fatalf("Handler returned error: %v", err)
			}
			if res.IsError {
				t.Fatalf("Handler returned tool error: %v", res.Content)
			}
			if gotOpts.ModelName != tt.wantModel {
				t.Errorf("ModelName = %q, want %q", gotOpts.ModelName, tt.wantModel)
			}
			if gotOpts.ThinkingLevel != tt.wantThinkingLevel {
				t.Errorf("ThinkingLevel = %q, want %q", gotOpts.ThinkingLevel, tt.wantThinkingLevel)
			}
		})
	}
}
