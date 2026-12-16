package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestACallThatBreaksIsStillAnswered(t *testing.T) {
	backend, s, b := apiServer(t)
	logged := &strings.Builder{}
	s.cfg.Logf = func(format string, args ...any) { logged.WriteString(format) }
	backend.afterKeys = func() { panic("after the key") }

	rec := b.post("/api/keys", `{"id":"`+liveID+`","keys":["Escape"]}`)
	var answer errorReply
	json.Unmarshal(rec.Body.Bytes(), &answer)
	if rec.Code != http.StatusInternalServerError || answer.Code != codeFailed || !strings.Contains(answer.Error, "can be done already") {
		t.Fatalf("a call that broke after the key: %d %s", rec.Code, rec.Body)
	}
	if len(backend.pressed) != 1 || !strings.Contains(logged.String(), "broke") {
		t.Fatalf("pressed %+v, logged %q", backend.pressed, logged)
	}

	backend.afterKeys = nil
	decode[keysReply](t, b.post("/api/keys", `{"id":"`+liveID+`","keys":["Escape"]}`))
}
