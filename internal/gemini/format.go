package gemini

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"google.golang.org/genai"
)

var (
	pageHeaderRegex       = regexp.MustCompile(`--- PAGE (\d+) ---`)
	excessiveNewlineRegex = regexp.MustCompile(`\n{3,}`)
)

// QuerySource represents a single grounding source from a File Search response.
type QuerySource struct {
	Type  string `json:"type"`
	Title string `json:"title,omitempty"`
	URI   string `json:"uri,omitempty"`
	Pages string `json:"pages,omitempty"`
	Text  string `json:"text,omitempty"`
}

// CompactQueryResult is a concise representation of a GenerateContentResponse.
type CompactQueryResult struct {
	Answer  string        `json:"answer"`
	Sources []QuerySource `json:"sources,omitempty"`
}

// FormatQueryOptions controls text formatting of a GenerateContentResponse.
type FormatQueryOptions struct {
	FullText bool
	Debug    bool
}

// NormalizeQueryFormat validates and normalizes a query output format ("raw", "text", "compact").
func NormalizeQueryFormat(format string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(format))
	switch trimmed {
	case "", "raw", "text", "compact":
		return trimmed, nil
	default:
		return "", fmt.Errorf("invalid query format %q: must be one of raw, text, compact", format)
	}
}

// ExtractQueryResult extracts the answer text and grounding sources from a GenerateContentResponse.
func ExtractQueryResult(resp *genai.GenerateContentResponse) *CompactQueryResult {
	result := &CompactQueryResult{}
	if resp == nil {
		return result
	}

	var answerParts []string
	for _, cand := range resp.Candidates {
		if cand == nil {
			continue
		}
		if cand.Content != nil {
			for _, part := range cand.Content.Parts {
				if part != nil && part.Text != "" {
					answerParts = append(answerParts, part.Text)
				}
			}
		}
		if cand.GroundingMetadata != nil {
			for _, chunk := range cand.GroundingMetadata.GroundingChunks {
				if chunk == nil {
					continue
				}
				if chunk.Web != nil {
					result.Sources = append(result.Sources, QuerySource{
						Type:  "web",
						Title: chunk.Web.Title,
						URI:   chunk.Web.URI,
					})
				} else if chunk.RetrievedContext != nil {
					title := chunk.RetrievedContext.Title
					if title == "" {
						title = "Unknown Document"
					}
					result.Sources = append(result.Sources, QuerySource{
						Type:  "document",
						Title: title,
						URI:   chunk.RetrievedContext.URI,
						Pages: extractPageSpan(chunk.RetrievedContext),
						Text:  chunk.RetrievedContext.Text,
					})
				}
			}
		}
	}
	result.Answer = strings.Join(answerParts, "\n")
	return result
}

func extractPageSpan(rc *genai.GroundingChunkRetrievedContext) string {
	if rc.RAGChunk != nil && rc.RAGChunk.PageSpan != nil {
		span := rc.RAGChunk.PageSpan
		if span.FirstPage > 0 {
			if span.FirstPage == span.LastPage || span.LastPage == 0 {
				return fmt.Sprintf("Page %d", span.FirstPage)
			}
			return fmt.Sprintf("Pages %d-%d", span.FirstPage, span.LastPage)
		}
	}
	if rc.Text != "" {
		if matches := pageHeaderRegex.FindStringSubmatch(rc.Text); len(matches) > 1 {
			return fmt.Sprintf("Page %s", matches[1])
		}
	}
	return ""
}

// FormatQueryText formats a GenerateContentResponse as human- and agent-readable plain text.
func FormatQueryText(resp *genai.GenerateContentResponse, opts FormatQueryOptions) string {
	if resp == nil {
		return ""
	}

	var sb strings.Builder
	extracted := ExtractQueryResult(resp)
	if extracted.Answer != "" {
		sb.WriteString(extracted.Answer)
		sb.WriteByte('\n')
	}

	hasGrounding := false
	for _, cand := range resp.Candidates {
		if cand != nil && cand.GroundingMetadata != nil {
			hasGrounding = true
			break
		}
	}

	if hasGrounding {
		sb.WriteString("\n[Grounding Metadata]\n")
		if opts.Debug {
			for _, cand := range resp.Candidates {
				if cand != nil && cand.GroundingMetadata != nil {
					if debugJSON, err := json.MarshalIndent(cand.GroundingMetadata, "", "  "); err == nil {
						sb.Write(debugJSON)
						sb.WriteByte('\n')
					}
				}
			}
		}
	}

	if len(extracted.Sources) > 0 {
		sb.WriteString("\nSources:\n")
		for i, src := range extracted.Sources {
			if src.Type == "web" {
				fmt.Fprintf(&sb, "  %d. [Web] %s (%s)\n", i+1, src.Title, src.URI)
				continue
			}

			var locParts []string
			if src.URI != "" {
				locParts = append(locParts, fmt.Sprintf("URI: %s", src.URI))
			}
			if src.Pages != "" {
				locParts = append(locParts, src.Pages)
			}
			locStr := ""
			if len(locParts) > 0 {
				locStr = fmt.Sprintf(" (%s)", strings.Join(locParts, ", "))
			}
			fmt.Fprintf(&sb, "  %d. [Doc] %s%s\n", i+1, src.Title, locStr)

			if src.Text != "" {
				if opts.FullText {
					text := excessiveNewlineRegex.ReplaceAllString(src.Text, "\n\n")
					fmt.Fprintf(&sb, "     Full Text:\n%s\n", text)
				} else {
					text := strings.ReplaceAll(src.Text, "\n", " ")
					text = strings.ReplaceAll(text, "\r", " ")
					text = strings.Join(strings.Fields(text), " ")
					if len(text) > 200 {
						text = text[:197] + "..."
					}
					fmt.Fprintf(&sb, "     Snippet: %s\n", text)
				}
			}
		}
	}

	return sb.String()
}
