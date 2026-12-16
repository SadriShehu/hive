package claude

import (
	"testing"

	"github.com/sadrishehu/hive/internal/agent"
)

func TestStopFailureAtTheUsageLimitMarksTheAccountLimited(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		wantLimited   bool
	}{
		{"5-hour limit", `"error":"rate_limit","last_assistant_message":"You've hit your 5-hour limit · resets 2:20pm"`, true},
		{"weekly limit", `"error":"rate_limit","last_assistant_message":"You've hit your weekly limit · resets Mon 12:00am"`, true},
		{"older wording", `"error":"rate_limit","last_assistant_message":"Claude usage limit reached."`, true},
		{"a short API rate limit", `"error":"rate_limit","last_assistant_message":"API Error: Rate limit reached"`, false},
		{"a server error", `"error":"server_error","last_assistant_message":"API Error: Connection lost mid-response."`, false},
		{"limit words with another error", `"error":"server_error","last_assistant_message":"You've hit your limit"`, false},
		{"no error fields", `"cwd":"/work"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdin := []byte(`{"session_id":"S","hook_event_name":"StopFailure",` + tc.payload + `}`)
			events, err := New().ParseHook(stdin, nil, func(string) string { return "" })
			if err != nil || len(events) != 1 {
				t.Fatalf("events = %+v, err = %v", events, err)
			}
			if events[0].Type != agent.Idle || events[0].AccountLimited != tc.wantLimited {
				t.Fatalf("event = %+v, want idle with AccountLimited = %v", events[0], tc.wantLimited)
			}
		})
	}
}

func TestAnOrdinaryStopNeverMarksTheAccountLimited(t *testing.T) {
	stdin := []byte(`{"session_id":"S","hook_event_name":"Stop","error":"rate_limit","last_assistant_message":"You've hit your weekly limit"}`)
	events, err := New().ParseHook(stdin, nil, func(string) string { return "" })
	if err != nil || len(events) != 1 || events[0].AccountLimited {
		t.Fatalf("events = %+v, err = %v, want one event that is not limited", events, err)
	}
}
