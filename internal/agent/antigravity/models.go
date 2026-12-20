package antigravity

import (
	"context"
	"strings"

	"github.com/sadrishehu/hive/internal/agent"
)

// ListModels asks Antigravity what models the signed-in account can run now:
// `agy models` prints one `slug   Display Name` row per model.
func (a *Adapter) ListModels(ctx context.Context) ([]string, error) {
	out, err := agent.RunTool(ctx, nil, "agy", "models")
	if err != nil {
		return nil, err
	}
	var models []string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if slug := fields[0]; strings.Contains(slug, "-") {
			models = append(models, slug)
		}
	}
	return models, nil
}
