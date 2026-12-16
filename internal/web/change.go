package web

import "slices"

type Change struct {
	At              int64     `json:"at"`
	Counts          Counts    `json:"counts"`
	Sessions        []Session `json:"sessions,omitempty"`
	RemovedSessions []string  `json:"removed_sessions,omitempty"`
	SessionIDs      []string  `json:"session_ids,omitempty"`
	Teams           []Team    `json:"teams,omitempty"`
	RemovedTeams    []string  `json:"removed_teams,omitempty"`
	TeamIDs         []string  `json:"team_ids,omitempty"`
}

func (c Change) saysNothing() bool {
	return len(c.Sessions)+len(c.RemovedSessions)+len(c.SessionIDs)+len(c.Teams)+len(c.RemovedTeams)+len(c.TeamIDs) == 0
}

type partHashes struct {
	sessions map[string]string
	teams    map[string]string
}

func sessionID(s Session) string { return s.ID }

func teamID(t Team) string { return t.ID }

func hashesOf(state Snapshot) partHashes {
	return partHashes{sessions: hashEach(state.Sessions, sessionID), teams: hashEach(state.Teams, teamID)}
}

func hashEach[T any](parts []T, id func(T) string) map[string]string {
	hashes := make(map[string]string, len(parts))
	for _, part := range parts {
		hashes[id(part)] = hashOfPart(part)
	}
	return hashes
}

func idsIn[T any](parts []T, id func(T) string) []string {
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		ids = append(ids, id(part))
	}
	return ids
}

type partChange[T any] struct {
	changed []T
	removed []string
	order   []string
}

func changedParts[T any](before, after []T, known, current map[string]string, id func(T) string) partChange[T] {
	var out partChange[T]
	for _, part := range after {
		if hash, had := known[id(part)]; !had || hash != current[id(part)] {
			out.changed = append(out.changed, part)
		}
	}
	for _, old := range idsIn(before, id) {
		if _, stays := current[old]; !stays {
			out.removed = append(out.removed, old)
		}
	}
	if order := idsIn(after, id); !slices.Equal(order, idsIn(before, id)) {
		out.order = order
	}
	return out
}

func changeBetween(before, after Snapshot, known, current partHashes) Change {
	sessions := changedParts(before.Sessions, after.Sessions, known.sessions, current.sessions, sessionID)
	teams := changedParts(before.Teams, after.Teams, known.teams, current.teams, teamID)
	return Change{At: after.At, Counts: after.Counts,
		Sessions: sessions.changed, RemovedSessions: sessions.removed, SessionIDs: sessions.order,
		Teams: teams.changed, RemovedTeams: teams.removed, TeamIDs: teams.order}
}
