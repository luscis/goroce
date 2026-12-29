package model

// CommandResult is a transcript of one driver-selected verification command.
type CommandResult struct {
	Command string
	Output  string
	Failed  bool
}
