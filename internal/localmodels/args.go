package localmodels

// Action 是一次 library 调用。UnloadFirst 和 Force 只对 load 有意义。
type Action struct {
	Name        string
	Model       string
	UnloadFirst []string
	Force       bool
}

const (
	ActionDownload  = "download"
	ActionLoad      = "load"
	ActionUnload    = "unload"
	ActionUnloadAll = "unload-all"
	ActionRemove    = "remove"
	ActionRefresh   = "refresh"
	ActionCancel    = "cancel"
)

// Arguments 拼出与 Linger tool.go 相同的命令行。Model 由调用方先校验。
func Arguments(baseDir string, action Action) []string {
	args := []string{"-P", "-s", "-m", "localmodels", "library"}
	switch action.Name {
	case ActionRefresh:
		return append(args, "status", "--base-dir", baseDir, "--json")
	case ActionUnloadAll:
		return append(args, "unload", "--all", "--base-dir", baseDir, "--json")
	case ActionDownload:
		return append(args, "download", action.Model, "--base-dir", baseDir, "--jsonl")
	case ActionLoad:
		args = append(args, "load", action.Model)
		for _, other := range action.UnloadFirst {
			args = append(args, "--unload", other)
		}
		if action.Force {
			args = append(args, "--force")
		}
		return append(args, "--base-dir", baseDir, "--jsonl")
	default:
		return append(args, action.Name, action.Model, "--base-dir", baseDir, "--json")
	}
}
