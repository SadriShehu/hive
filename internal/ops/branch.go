package ops

import "github.com/sadrishehu/hive/internal/tracker"

// BranchReport is what git says about a team: each member's branch on a
// worktrees team, or the folder its members share.
type BranchReport struct {
	Worktrees   bool
	Base        string
	Trees       []tracker.WorktreeState
	Head        string // the shared folder's branch, or short hash
	Uncommitted int    // paths with changes in the shared folder
}
