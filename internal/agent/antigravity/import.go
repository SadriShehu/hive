package antigravity

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/store"
)

// summary is one row of Antigravity's conversation summaries database.
type summary struct {
	id, title, preview, workspaceURIs string
	agentName, parentID               string
	lastModified, lastUserInput       string
}

// Import reads past conversations from each Antigravity app data folder: the
// summaries database, and the transcript logs under brain/ for conversations
// it doesn't list.
func (a *Adapter) Import(ctx context.Context, st *store.Store, found func(agent.ShellCommand)) (int, error) {
	n := 0
	var errs []error
	seen := map[string]bool{}
	for _, dir := range a.appDirs() {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		sums, err := readSummaries(ctx, dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
		}
		logs := brainLogs(dir)
		ids := map[string]bool{}
		for id := range sums {
			ids[id] = true
		}
		for id := range logs {
			ids[id] = true
		}
		for id := range conversationIDs(dir) {
			ids[id] = true
		}
		list := make([]string, 0, len(ids))
		for id := range ids {
			list = append(list, id)
		}
		slices.Sort(list)
		for _, id := range list {
			if err := ctx.Err(); err != nil {
				return n, err
			}
			if seen[id] || !agent.SafeID(id) {
				continue
			}
			seen[id] = true
			changed, err := importOne(st, id, sums[id], logs[id], found)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if changed {
				n++
			}
		}
	}
	return n, errors.Join(errs...)
}

// importOne upserts one conversation when anything about it changed since the
// last import.
func importOne(st *store.Store, id string, sum summary, logPath string, found func(agent.ShellCommand)) (bool, error) {
	var info os.FileInfo
	if logPath != "" {
		fi, err := os.Stat(logPath)
		switch {
		case err == nil && !fi.IsDir():
			info = fi
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return false, err
		}
	}
	stamp := summaryStamp(sum)
	if info != nil {
		stamp = fmt.Sprintf("%d:%d|%s", info.Size(), info.ModTime().UnixNano(), stamp)
	}
	key := name + ":" + id
	if old, ok, err := st.ImportState(key); err != nil {
		return false, err
	} else if ok && old == stamp {
		return false, nil
	}

	sessionID := store.ID(name, id)
	var scan scannedLog
	if info != nil {
		var err error
		if scan, err = readLog(logPath, sessionID); err != nil {
			return false, fmt.Errorf("%s: %w", logPath, err)
		}
	}
	if !scan.hasContent && sum.title == "" && sum.preview == "" && sum.agentName == "" {
		return false, nil
	}
	title := firstNonEmpty(sum.title, sum.preview)
	if title == "" {
		title = clip(scan.firstPrompt, 120)
	}
	lastPrompt := firstNonEmpty(scan.lastPrompt, sum.preview)
	created := scan.created
	if created == 0 {
		created = firstNonZero(timestamp(sum.lastUserInput), timestamp(sum.lastModified))
	}
	updated := max(scan.updated, max(timestamp(sum.lastUserInput), timestamp(sum.lastModified)))
	if updated == 0 && info != nil {
		updated = info.ModTime().UnixMilli()
	}
	if created == 0 {
		created = updated
	}
	if updated < created {
		updated = created
	}
	s := store.Session{
		ID: sessionID, Tool: name, NativeID: id, Title: title,
		Cwd: workspaceCwd(sum.workspaceURIs), Kind: store.KindInteractive,
		Status: store.StatusExited, Transcript: logPath, LastPrompt: lastPrompt,
		CreatedAt: created, UpdatedAt: updated, Source: store.SourceImport,
	}
	if sum.parentID != "" && sum.parentID != id {
		s.ParentID = store.ID(name, sum.parentID)
		s.Kind = store.KindInternal
		if sum.agentName != "" {
			s.Title = sum.agentName
		}
	}
	if err := st.Upsert(s); err != nil {
		return false, err
	}
	for _, cmd := range scan.commands {
		if cmd.Cwd == "" {
			cmd.Cwd = s.Cwd
		}
		if cmd.At == 0 {
			cmd.At = updated
		}
		found(cmd)
	}
	if err := st.SetImportState(key, stamp); err != nil {
		return false, err
	}
	return true, nil
}

// readSummaries reads conversation_summaries.db, opened read-only.
func readSummaries(ctx context.Context, dir string) (map[string]summary, error) {
	out := map[string]summary{}
	path := filepath.Join(dir, "conversation_summaries.db")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return out, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT conversation_id, COALESCE(title, ''), COALESCE(preview, ''),
			COALESCE(workspace_uris, ''), COALESCE(agent_name, ''), COALESCE(parent_conversation_id, ''),
			COALESCE(CAST(last_modified_time AS TEXT), ''), COALESCE(CAST(last_user_input_time AS TEXT), '')
		FROM conversation_summaries`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var s summary
		if err := rows.Scan(&s.id, &s.title, &s.preview, &s.workspaceURIs, &s.agentName,
			&s.parentID, &s.lastModified, &s.lastUserInput); err != nil {
			return out, err
		}
		if s.id != "" {
			out[s.id] = s
		}
	}
	return out, rows.Err()
}

// brainLogs maps each conversation under brain/ to its readable log.
func brainLogs(dir string) map[string]string {
	out := map[string]string{}
	entries, err := os.ReadDir(filepath.Join(dir, "brain"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id := e.Name()
		logs := filepath.Join(dir, "brain", id, ".system_generated", "logs")
		for _, file := range []string{"transcript.jsonl", "overview.txt", "transcript_full.jsonl"} {
			p := filepath.Join(logs, file)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				out[id] = p
				break
			}
		}
	}
	return out
}

// conversationIDs lists conversations kept as files even without a readable log.
func conversationIDs(dir string) map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join(dir, "conversations"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		for _, ext := range []string{".db", ".pb"} {
			if id, ok := strings.CutSuffix(e.Name(), ext); ok && id != "" {
				out[id] = true
			}
		}
	}
	return out
}

func summaryStamp(s summary) string {
	raw := strings.Join([]string{s.title, s.preview, s.agentName, s.parentID, s.workspaceURIs,
		s.lastModified, s.lastUserInput}, "\x00")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func workspaceCwd(raw string) string {
	var uris []string
	if json.Unmarshal([]byte(raw), &uris) != nil || len(uris) == 0 {
		return ""
	}
	u := strings.TrimSpace(uris[0])
	if strings.HasPrefix(u, "file://") {
		if parsed, err := url.Parse(u); err == nil {
			p := parsed.Path
			if unescaped, err := url.PathUnescape(p); err == nil {
				p = unescaped
			}
			if p != "" {
				return filepath.FromSlash(p)
			}
		}
		return strings.TrimPrefix(u, "file://")
	}
	return u
}

func firstNonZero(values ...int64) int64 {
	for _, v := range values {
		if v != 0 {
			return v
		}
	}
	return 0
}

// scannedLog is what one transcript says about its conversation.
type scannedLog struct {
	firstPrompt, lastPrompt string
	created, updated        int64
	hasContent              bool
	commands                []agent.ShellCommand
}

// readLog reads Antigravity's transcript.jsonl (or the IDE's overview.txt),
// collecting the user prompts, times and shell commands.
func readLog(path, sessionID string) (scannedLog, error) {
	var out scannedLog
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			out.line(line, sessionID)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func (t *scannedLog) line(line []byte, sessionID string) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || !gjson.ValidBytes(line) {
		return
	}
	t.hasContent = true
	at := timestamp(gjson.GetBytes(line, "created_at").String())
	if at != 0 {
		if t.created == 0 || at < t.created {
			t.created = at
		}
		if at > t.updated {
			t.updated = at
		}
	}
	source := gjson.GetBytes(line, "source").String()
	typ := gjson.GetBytes(line, "type").String()
	if typ == "USER_INPUT" && (source == "" || strings.HasPrefix(source, "USER")) {
		if text := userRequest(gjson.GetBytes(line, "content").String()); text != "" {
			if t.firstPrompt == "" {
				t.firstPrompt = text
			}
			t.lastPrompt = text
		}
	}
	gjson.GetBytes(line, "tool_calls").ForEach(func(_, call gjson.Result) bool {
		if call.Get("name").String() != "run_command" {
			return true
		}
		args := call.Get("args")
		command := strings.TrimSpace(unquoteArg(args.Get("CommandLine").String()))
		if command == "" {
			return true
		}
		t.commands = append(t.commands, agent.ShellCommand{
			SessionID: sessionID, At: at,
			Cwd:     strings.TrimSpace(unquoteArg(args.Get("Cwd").String())),
			Command: command,
		})
		return true
	})
}
