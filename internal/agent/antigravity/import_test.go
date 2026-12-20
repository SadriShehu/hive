package antigravity

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/store"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportTailAndPurge(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "app")
	ideDir := filepath.Join(root, "ide")
	mainID := "11111111-1111-1111-1111-111111111111"
	subID := "22222222-2222-2222-2222-222222222222"
	ideID := "33333333-3333-3333-3333-333333333333"

	mainLog := filepath.Join(appDir, "brain", mainID, ".system_generated", "logs", "transcript.jsonl")
	writeFile(t, mainLog, strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-08-29T22:30:33Z","content":"<USER_REQUEST>\nGo through the project\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nx"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-08-29T22:30:34Z","content":"I will run tests.","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","Cwd":"\"/work/proj/backend\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-08-29T22:30:35Z","content":"ok\ttests"}`,
		`{"step_index":3,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-08-29T23:20:07Z","content":"<USER_REQUEST>\nsecond ask\n</USER_REQUEST>"}`,
	}, "\n")+"\n")
	writeFile(t, filepath.Join(appDir, "brain", subID, ".system_generated", "logs", "transcript.jsonl"),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-08-29T22:50:00Z","content":"<USER_REQUEST>\nresearch\n</USER_REQUEST>"}`+"\n")
	ideLog := filepath.Join(ideDir, "brain", ideID, ".system_generated", "logs", "overview.txt")
	writeFile(t, ideLog, strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-05-28T13:14:08Z","content":"<USER_REQUEST>\nfirst ide ask\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-05-28T13:14:09Z","content":"Done","tool_calls":[{"name":"list_dir","args":{"toolSummary":"\"Listing repo\""}}]}`,
	}, "\n")+"\n")

	dbPath := filepath.Join(appDir, "conversation_summaries.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE conversation_summaries (
			conversation_id text, title text, preview text, workspace_uris text, agent_name text,
			parent_conversation_id text, last_modified_time datetime, last_user_input_time datetime);
		INSERT INTO conversation_summaries VALUES (
			'` + mainID + `', '', 'Project Codebase Overview',
			'["file:///work/proj","file:///work/proj/api"]', '', '',
			'2026-08-29 23:21:59.243288+00:00', '2026-08-29 23:20:07.816421+00:00');
		INSERT INTO conversation_summaries VALUES (
			'` + subID + `', '', '', '["file:///work/proj"]', 'researcher', '` + mainID + `',
			'2026-08-29 23:00:00+00:00', '2026-08-29 22:50:00+00:00');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(root, "hive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &Adapter{AppDirs: []string{appDir, ideDir}}
	var commands []agent.ShellCommand
	n, err := a.Import(context.Background(), st, func(c agent.ShellCommand) { commands = append(commands, c) })
	if err != nil || n != 3 {
		t.Fatalf("Import = %d, %v; want three sessions", n, err)
	}
	main, ok, err := st.Get("antigravity:" + mainID)
	if err != nil || !ok {
		t.Fatalf("main session missing: %v", err)
	}
	if main.Title != "Project Codebase Overview" || main.LastPrompt != "second ask" ||
		main.Cwd != "/work/proj" || main.Transcript != mainLog || main.Kind != store.KindInteractive ||
		main.Status != store.StatusExited || main.Source != store.SourceImport {
		t.Errorf("main session = %+v", main)
	}
	if main.CreatedAt != timestamp("2026-08-29T22:30:33Z") ||
		main.UpdatedAt != timestamp("2026-08-29 23:21:59.243288+00:00") {
		t.Errorf("main times = %d..%d", main.CreatedAt, main.UpdatedAt)
	}
	sub, ok, err := st.Get("antigravity:" + subID)
	if err != nil || !ok {
		t.Fatalf("subagent missing: %v", err)
	}
	if sub.ParentID != "antigravity:"+mainID || sub.Kind != store.KindInternal || sub.Title != "researcher" ||
		sub.LastPrompt != "research" || sub.Cwd != "/work/proj" {
		t.Errorf("subagent = %+v", sub)
	}
	ide, ok, err := st.Get("antigravity:" + ideID)
	if err != nil || !ok {
		t.Fatalf("ide session missing: %v", err)
	}
	if ide.Title != "first ide ask" || ide.LastPrompt != "first ide ask" || ide.Transcript != ideLog ||
		ide.Cwd != "" || ide.CreatedAt != timestamp("2026-05-28T13:14:08Z") {
		t.Errorf("ide session = %+v", ide)
	}
	wantCommands := []agent.ShellCommand{{
		SessionID: "antigravity:" + mainID, At: timestamp("2026-08-29T22:30:34Z"),
		Cwd: "/work/proj/backend", Command: "go test ./...",
	}}
	if len(commands) != 1 || commands[0] != wantCommands[0] {
		t.Errorf("commands = %+v, want %+v", commands, wantCommands)
	}

	commands = nil
	if n, err := a.Import(context.Background(), st, func(c agent.ShellCommand) { commands = append(commands, c) }); err != nil || n != 0 || len(commands) != 0 {
		t.Fatalf("unchanged import = %d, %d commands, %v", n, len(commands), err)
	}

	f, err := os.OpenFile(mainLog, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-08-29T23:30:00Z","content":"<USER_REQUEST>\nthird ask\n</USER_REQUEST>"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	commands = nil
	if n, err := a.Import(context.Background(), st, func(c agent.ShellCommand) { commands = append(commands, c) }); err != nil || n != 1 || len(commands) != 1 {
		t.Fatalf("changed import = %d, %d commands, %v", n, len(commands), err)
	}
	main, _, _ = st.Get("antigravity:" + mainID)
	if main.LastPrompt != "third ask" || main.UpdatedAt != timestamp("2026-08-29T23:30:00Z") {
		t.Errorf("main after append = %+v", main)
	}

	lines, err := a.Tail(main, 10)
	if err != nil {
		t.Fatal(err)
	}
	wantLines := []agent.Line{
		{Role: "user", Text: "Go through the project"},
		{Role: "assistant", Text: "I will run tests."},
		{Role: "tool", Text: "run_command: go test ./..."},
		{Role: "user", Text: "second ask"},
		{Role: "user", Text: "third ask"},
	}
	if len(lines) != len(wantLines) {
		t.Fatalf("Tail = %+v, want %+v", lines, wantLines)
	}
	for i := range wantLines {
		if lines[i] != wantLines[i] {
			t.Errorf("line %d = %+v, want %+v", i, lines[i], wantLines[i])
		}
	}
	if got, err := a.Tail(main, 2); err != nil || len(got) != 2 || got[1].Text != "third ask" {
		t.Errorf("Tail last 2 = %+v, %v", got, err)
	}
	ide.Transcript = ""
	lines, err = a.Tail(ide, 10)
	if err != nil || len(lines) != 3 || lines[0].Text != "first ide ask" ||
		lines[1].Text != "Done" || lines[2].Text != "list_dir: Listing repo" {
		t.Errorf("IDE Tail = %+v, %v", lines, err)
	}
	if _, err := a.Tail(store.Session{NativeID: "missing"}, 5); err == nil {
		t.Error("Tail of a missing log succeeded")
	}

	if err := os.MkdirAll(filepath.Join(appDir, "conversations"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(appDir, "conversations", mainID+".db"), "db")
	writeFile(t, filepath.Join(appDir, "annotations", mainID+".pbtxt"), "x")
	writeFile(t, filepath.Join(appDir, "conversations_precompact", mainID+".db"), "backup")
	sumDB, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sumDB.Exec(`CREATE TABLE conversation_parents (conversation_id text, parent_id text);
		CREATE VIRTUAL TABLE conversations_fts USING fts5(conversation_id UNINDEXED, title);
		INSERT INTO conversations_fts VALUES ('` + mainID + `', 'x'), ('keep', 'y');
		INSERT INTO conversation_parents VALUES ('` + mainID + `', ''), ('keep', '');`)
	if err != nil {
		t.Fatal(err)
	}
	sumDB.Close()
	if err := a.Purge(context.Background(), main); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{
		filepath.Join(appDir, "brain", mainID),
		filepath.Join(appDir, "conversations", mainID+".db"),
		filepath.Join(appDir, "annotations", mainID+".pbtxt"),
		filepath.Join(appDir, "conversations_precompact", mainID+".db"),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s still exists after purge: %v", gone, err)
		}
	}
	check, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	for _, query := range []string{
		`SELECT COUNT(*) FROM conversation_summaries WHERE conversation_id = '` + mainID + `'`,
		`SELECT COUNT(*) FROM conversations_fts WHERE conversation_id = '` + mainID + `'`,
		`SELECT COUNT(*) FROM conversation_parents WHERE conversation_id = '` + mainID + `'`,
	} {
		var n int
		if err := check.QueryRow(query).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s = %d, %v; want 0", query, n, err)
		}
	}
	var kept int
	if err := check.QueryRow(`SELECT COUNT(*) FROM conversation_summaries WHERE conversation_id = '` + subID + `'`).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("unrelated summary row = %d, %v", kept, err)
	}
	if err := check.QueryRow(`SELECT COUNT(*) FROM conversations_fts WHERE conversation_id = 'keep'`).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("unrelated search row = %d, %v", kept, err)
	}
	if err := a.Purge(context.Background(), store.Session{NativeID: "bad/id"}); err == nil {
		t.Error("unsafe session ID accepted")
	}
}
