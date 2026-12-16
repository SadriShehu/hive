package web

import (
	"net/http"
	"runtime/debug"
)

const brokenCall = "hive had an error during this action. The action can be done already. Look before you try it again."

func (s *Server) answerBrokenCalls(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			defer s.answerAfterAPanic(w, r)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) answerAfterAPanic(w http.ResponseWriter, r *http.Request) {
	if cause := recover(); cause != nil {
		s.logf("web: %s broke: %v\n%s", r.URL.Path, cause, debug.Stack())
		writeError(w, http.StatusInternalServerError, codeFailed, brokenCall)
	}
}
