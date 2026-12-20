package antigravity

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/store"
)

// tailBytes is how much of a transcript's end the preview reads.
const tailBytes = 512 << 10

// Tail returns the last n entries of a conversation's transcript log.
func (a *Adapter) Tail(s store.Session, n int) ([]agent.Line, error) {
	if n <= 0 {
		return nil, nil
	}
	path := s.Transcript
	if path == "" {
		path = a.logPath(s.NativeID)
	}
	if path == "" {
		return nil, errors.New("no transcript recorded for this session")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	start := max(int64(0), fi.Size()-tailBytes)
	data := make([]byte, fi.Size()-start)
	if _, err := f.ReadAt(data, start); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:] // the first line is cut
		}
	}
	var lines []agent.Line
	for raw := range bytes.SplitSeq(data, []byte("\n")) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 || !gjson.ValidBytes(raw) {
			continue
		}
		source := gjson.GetBytes(raw, "source").String()
		typ := gjson.GetBytes(raw, "type").String()
		if typ == "USER_INPUT" && (source == "" || strings.HasPrefix(source, "USER")) {
			if text := userRequest(gjson.GetBytes(raw, "content").String()); text != "" {
				lines = append(lines, agent.Line{Role: "user", Text: text})
			}
		}
		if typ == "PLANNER_RESPONSE" {
			if text := strings.TrimSpace(gjson.GetBytes(raw, "content").String()); text != "" {
				lines = append(lines, agent.Line{Role: "assistant", Text: text})
			}
		}
		gjson.GetBytes(raw, "tool_calls").ForEach(func(_, call gjson.Result) bool {
			lines = append(lines, agent.Line{Role: "tool", Text: toolSummary(call.Get("name").String(), call.Get("args"))})
			return true
		})
	}
	return lines[max(0, len(lines)-n):], nil
}

// logPath finds a conversation's readable log in any of the app data folders.
func (a *Adapter) logPath(id string) string {
	if !agent.SafeID(id) {
		return ""
	}
	for _, dir := range a.appDirs() {
		logs := filepath.Join(dir, "brain", id, ".system_generated", "logs")
		for _, file := range []string{"transcript.jsonl", "overview.txt", "transcript_full.jsonl"} {
			p := filepath.Join(logs, file)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	return ""
}
