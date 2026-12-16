package ops

import (
	"sort"
	"strings"

	"github.com/sadrishehu/hive/internal/store"
)

// ShortIDs gives every session the shortest form of its ID that is unique
// among the stored sessions of its tool: the tool, then the shortest prefix of
// the native ID, at least eight characters (not counting a leading "ses_"),
// as git shortens hashes. It stays a prefix of the full ID, so every command
// still accepts it.
func ShortIDs(sessions []store.Session) map[string]string {
	byTool := map[string][]store.Session{}
	for _, s := range sessions {
		byTool[s.Tool] = append(byTool[s.Tool], s)
	}
	out := make(map[string]string, len(sessions))
	for tool, group := range byTool {
		sort.Slice(group, func(i, j int) bool { return group[i].NativeID < group[j].NativeID })
		for i, s := range group {
			lcp := 0
			if i > 0 {
				lcp = max(lcp, commonPrefix(s.NativeID, group[i-1].NativeID))
			}
			if i+1 < len(group) {
				lcp = max(lcp, commonPrefix(s.NativeID, group[i+1].NativeID))
			}
			least := 8
			if strings.HasPrefix(s.NativeID, "ses_") {
				least = len("ses_") + 8
			}
			n := min(max(least, lcp+1), len(s.NativeID))
			out[s.ID] = tool + ":" + s.NativeID[:n]
		}
	}
	return out
}

func commonPrefix(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// MinShortID is the least short form of id, still a prefix the commands accept.
func MinShortID(id string) string {
	if id == "" {
		return ""
	}
	tool, native, ok := strings.Cut(id, ":")
	if !ok {
		return id
	}
	least := 8
	if strings.HasPrefix(native, "ses_") {
		least = len("ses_") + 8
	}
	return tool + ":" + native[:min(least, len(native))]
}
