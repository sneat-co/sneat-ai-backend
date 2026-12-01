package claudecli

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"regexp"
)

// streamEvent is the subset of `claude -p --output-format stream-json
// --verbose` events this runner interprets. Unknown fields are ignored by
// encoding/json, so new event shapes never break parsing of the ones
// documented here.
type streamEvent struct {
	Type    string         `json:"type"`
	Message *streamMessage `json:"message,omitempty"`

	// type: "result" fields.
	Result       string  `json:"result,omitempty"`
	IsError      bool    `json:"is_error,omitempty"`
	NumTurns     int     `json:"num_turns,omitempty"`
	TotalCostUSD float64 `json:"total_cost_usd,omitempty"`
	DurationMS   int64   `json:"duration_ms,omitempty"`
}

// streamMessage is the "message" field of an "assistant" stream-json event.
type streamMessage struct {
	Role    string               `json:"role,omitempty"`
	Content []streamContentBlock `json:"content,omitempty"`
}

// streamContentBlock is one content block: "text" (Text set) or "tool_use"
// (ID/Name/Input set).
type streamContentBlock struct {
	Type  string         `json:"type"`
	Text  string         `json:"text,omitempty"`
	Name  string         `json:"name,omitempty"`
	Input map[string]any `json:"input,omitempty"`
}

// parseStreamLine parses one stream-json line. ok=false (not an error) for a
// line that isn't a recognizable JSON event object.
func parseStreamLine(line []byte) (streamEvent, bool) {
	var ev streamEvent
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return streamEvent{}, false
	}
	if err := json.Unmarshal(line, &ev, jsonv1.DefaultOptionsV1()); err != nil {
		return streamEvent{}, false
	}
	if ev.Type == "" {
		return streamEvent{}, false
	}
	return ev, true
}

// toolCallsFrom extracts every tool_use content block of an assistant
// message.
func toolCallsFrom(msg *streamMessage) []streamContentBlock {
	if msg == nil {
		return nil
	}
	var calls []streamContentBlock
	for _, b := range msg.Content {
		if b.Type == "tool_use" {
			calls = append(calls, b)
		}
	}
	return calls
}

// actionIDPattern matches act_* identifiers as minted by
// dal4sneatai.NewActionID.
var actionIDPattern = regexp.MustCompile(`\bact_[a-z0-9]{4,}\b`)

// linkPattern matches Sneat UI deep links.
var linkPattern = regexp.MustCompile(`https://sneat\.app\S*`)

// extractActionIDs returns the unique act_* identifiers found in text.
func extractActionIDs(text string) []string {
	return uniqueMatches(actionIDPattern.FindAllString(text, -1))
}

// extractLinks returns the unique https://sneat.app links found in text,
// with trailing punctuation trimmed.
func extractLinks(text string) []string {
	raw := linkPattern.FindAllString(text, -1)
	for i, s := range raw {
		raw[i] = trimTrailingPunctuation(s)
	}
	return uniqueMatches(raw)
}

func trimTrailingPunctuation(s string) string {
	for len(s) > 0 {
		c := s[len(s)-1]
		if c == '.' || c == ',' || c == ')' || c == ']' || c == '"' || c == '\'' {
			s = s[:len(s)-1]
			continue
		}
		break
	}
	return s
}

func uniqueMatches(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
