package tui

import "github.com/sadrishehu/hive/internal/ops"

type (
	Ops                = ops.Ops
	TeamSnapshot       = ops.TeamSnapshot
	TeamTemplate       = ops.TeamTemplate
	TeamTemplateMember = ops.TeamTemplateMember
	BranchReport       = ops.BranchReport
)

var NewLiveOps = ops.NewLive
