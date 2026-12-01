// Package state holds the printer state shared by the IPP server and print backends.
package state

type PrinterState struct {
	Idle, Processing, Stopped bool
	Reasons                   []string
	Message                   string
	QueuedJobs                int
}
