package runtime

import "fmt"

// mustBuildRunArgs is the single-value test helper for BuildRunArgs; tests
// that exercise capability errors call BuildRunArgs directly.
func mustBuildRunArgs(ctx *RunContext) []string {
	args, err := BuildRunArgs(ctx)
	if err != nil {
		panic(fmt.Sprintf("BuildRunArgs: %v", err))
	}
	return args
}
