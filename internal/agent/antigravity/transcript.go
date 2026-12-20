package antigravity

import (
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// timestamp reads the ways Antigravity stores a time: ISO-8601 in transcripts
// and "2006-01-02 15:04:05.999999-07:00" in its summaries database.
func timestamp(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		if n < 1e12 {
			n *= 1000
		}
		return n
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

// userRequest returns the text of a user_input step without the metadata
// wrapper around it. An approval comment keeps its comment.
func userRequest(content string) string {
	if i := strings.Index(content, "<USER_REQUEST>"); i >= 0 {
		rest := content[i+len("<USER_REQUEST>"):]
		if j := strings.Index(rest, "</USER_REQUEST>"); j >= 0 {
			if text := strings.TrimSpace(rest[:j]); text != "" {
				return text
			}
			content = content[:i]
		}
	}
	if i := strings.Index(content, "<ADDITIONAL_METADATA>"); i >= 0 {
		content = content[:i]
	}
	return strings.TrimSpace(content)
}

// unquoteArg decodes a tool argument stored as a quoted JSON string, the way
// Antigravity's transcript writes proto Struct values.
func unquoteArg(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
	}
	return value
}

// toolSummary is a one-line description of a tool call from a transcript.
func toolSummary(name string, args gjson.Result) string {
	if !args.IsObject() {
		return name
	}
	for _, key := range []string{"toolSummary", "toolAction", "CommandLine", "AbsolutePath", "Path",
		"DirectoryPath", "Query", "Prompt", "Url", "Uri", "ServerName", "Action"} {
		value := unquoteArg(args.Get(key).String())
		if value = strings.TrimSpace(value); value != "" {
			value, _, _ = strings.Cut(value, "\n")
			if name != "" {
				return name + ": " + value
			}
			return value
		}
	}
	return name
}

// clip flattens s to one line and cuts it to n runes.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
