package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
)

// Role constants for normalized messages.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
	RoleSystem    = "system"
)

// Message is a normalized message for display in the viewer.
type Message struct {
	Role          string `json:"role"`
	Content       string `json:"content,omitempty"`
	ToolName      string `json:"tool_name,omitempty"`
	ToolInput     any    `json:"tool_input,omitempty"`
	ToolResult    string `json:"tool_result,omitempty"`
	IsCollapsible bool   `json:"is_collapsible,omitempty"`
}

// ParseTranscript auto-detects the agent format and normalizes to []Message.
// startOffset is the raw message index from which to begin (used by
// checkpoint_transcript_start to show only the relevant portion).
func ParseTranscript(raw []byte, agentHint string, startOffset int) ([]Message, error) {
	// Detect format: if starts with '{' it may be JSON (OpenCode/Gemini), else JSONL.
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}

	var msgs []Message
	var err error

	switch agentHint {
	case "opencode", "OpenCode":
		msgs, err = parseOpenCode(trimmed, startOffset)
	case "gemini", "Gemini CLI":
		msgs, err = parseGemini(trimmed, startOffset)
	default:
		// Claude Code / unknown: try JSONL first.
		if trimmed[0] == '{' && !isJSONL(trimmed) {
			// Single JSON object — try OpenCode then Gemini.
			msgs, err = parseOpenCode(trimmed, startOffset)
			if err == nil && len(msgs) > 0 {
				return msgs, nil
			}
			msgs, err = parseGemini(trimmed, startOffset)
		} else {
			msgs, err = parseClaudeCode(trimmed, startOffset)
		}
	}

	// If offset filtering produced empty results, retry without offset.
	if err == nil && len(msgs) == 0 && startOffset > 0 {
		return ParseTranscript(raw, agentHint, 0)
	}
	return msgs, err
}

// isJSONL returns true if the data looks like multiple JSON objects (one per line).
func isJSONL(data []byte) bool {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	count := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		count++
		if count > 1 {
			return true
		}
	}
	return false
}

// ─── Claude Code (JSONL) ─────────────────────────────────────────────────────

type claudeCodeLine struct {
	Type    string          `json:"type"`
	Message json.RawMessage `json:"message"`
}

type claudeMessage struct {
	Role    string           `json:"role"`
	Content json.RawMessage  `json:"content"`
}

type claudeContentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	// tool_result
	Content json.RawMessage `json:"content,omitempty"`
}

func parseClaudeCode(data []byte, startOffset int) ([]Message, error) {
	var msgs []Message
	scanner := bufio.NewScanner(bytes.NewReader(data))
	// Some transcripts can have very long lines (tool outputs).
	scanner.Buffer(make([]byte, 10*1024*1024), 10*1024*1024)
	rawIndex := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry claudeCodeLine
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if entry.Type != "user" && entry.Type != "assistant" {
			continue
		}
		rawIndex++
		if rawIndex <= startOffset {
			continue
		}
		var msg claudeMessage
		if err := json.Unmarshal(entry.Message, &msg); err != nil {
			continue
		}
		normalized := normalizeClaudeMessage(msg)
		msgs = append(msgs, normalized...)
	}
	return msgs, nil
}

func normalizeClaudeMessage(msg claudeMessage) []Message {
	// content can be a string or an array of content blocks.
	var contentStr string
	if err := json.Unmarshal(msg.Content, &contentStr); err == nil {
		// Plain string content.
		return []Message{{Role: msg.Role, Content: contentStr}}
	}

	var blocks []claudeContentBlock
	if err := json.Unmarshal(msg.Content, &blocks); err != nil {
		return nil
	}

	var msgs []Message
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text != "" {
				msgs = append(msgs, Message{Role: msg.Role, Content: b.Text})
			}
		case "tool_use":
			var inputStr string
			if b.Input != nil {
				pretty, _ := json.MarshalIndent(b.Input, "", "  ")
				inputStr = string(pretty)
			}
			msgs = append(msgs, Message{
				Role:          RoleTool,
				ToolName:      b.Name,
				ToolInput:     inputStr,
				IsCollapsible: true,
			})
		case "tool_result":
			result := extractToolResult(b.Content)
			msgs = append(msgs, Message{
				Role:          RoleTool,
				ToolName:      "result",
				ToolResult:    result,
				IsCollapsible: len(result) > 500,
			})
		}
	}
	return msgs
}

func extractToolResult(raw json.RawMessage) string {
	if raw == nil {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var blocks []claudeContentBlock
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var sb strings.Builder
		for _, b := range blocks {
			if b.Type == "text" {
				sb.WriteString(b.Text)
			}
		}
		return sb.String()
	}
	return string(raw)
}

// ─── OpenCode (single JSON) ───────────────────────────────────────────────────

type openCodeSession struct {
	Info     json.RawMessage  `json:"info"`
	Messages []openCodeMessage `json:"messages"`
}

type openCodeMessage struct {
	Info  openCodeMsgInfo  `json:"info"`
	Parts []openCodePart   `json:"parts"`
}

type openCodeMsgInfo struct {
	Role string `json:"role"`
}

type openCodeToolState struct {
	Status string          `json:"status"`
	Input  json.RawMessage `json:"input,omitempty"`
	Output string          `json:"output,omitempty"`
}

type openCodePart struct {
	Type   string              `json:"type"`
	Text   string              `json:"text,omitempty"`
	// Real OpenCode export format uses "tool" and "callID".
	Tool   string              `json:"tool,omitempty"`
	CallID string              `json:"callID,omitempty"`
	State  *openCodeToolState  `json:"state,omitempty"`
	// Older/alternate format.
	ToolName string          `json:"tool_name,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
	Output   string          `json:"output,omitempty"`
}

func parseOpenCode(data []byte, startOffset int) ([]Message, error) {
	var session openCodeSession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, err
	}
	var msgs []Message
	for rawIndex, m := range session.Messages {
		if rawIndex < startOffset {
			continue
		}
		role := m.Info.Role
		if role == "" {
			role = RoleUser
		}
		for _, part := range m.Parts {
			switch part.Type {
			case "text":
				if part.Text != "" {
					msgs = append(msgs, Message{Role: role, Content: part.Text})
				}
			case "tool":
				// Real OpenCode export format.
				toolName := part.Tool
				if toolName == "" {
					toolName = part.ToolName
				}
				var inputStr string
				var outputStr string
				if part.State != nil {
					if part.State.Input != nil {
						pretty, _ := json.MarshalIndent(part.State.Input, "", "  ")
						inputStr = string(pretty)
					}
					outputStr = part.State.Output
				} else if part.Input != nil {
					pretty, _ := json.MarshalIndent(part.Input, "", "  ")
					inputStr = string(pretty)
					outputStr = part.Output
				}
				msgs = append(msgs, Message{
					Role:          RoleTool,
					ToolName:      toolName,
					ToolInput:     inputStr,
					ToolResult:    outputStr,
					IsCollapsible: true,
				})
			// Skip step-start, step-finish and other non-display parts.
			}
		}
	}
	return msgs, nil
}

// ─── Gemini CLI (single JSON) ─────────────────────────────────────────────────

type geminiTranscript struct {
	Messages []geminiMessage `json:"messages"`
}

type geminiMessage struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

func parseGemini(data []byte, startOffset int) ([]Message, error) {
	var t geminiTranscript
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, err
	}
	var msgs []Message
	for rawIndex, m := range t.Messages {
		if rawIndex < startOffset {
			continue
		}
		role := RoleUser
		if m.Type == "gemini" || m.Type == "assistant" || m.Type == "model" {
			role = RoleAssistant
		}
		msgs = append(msgs, Message{Role: role, Content: m.Content})
	}
	return msgs, nil
}
