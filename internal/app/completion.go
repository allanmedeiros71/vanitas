package app

import (
	"github.com/allanmedeiros71/vanitas/internal/ui/completion"
	"github.com/allanmedeiros71/vanitas/internal/ui/explorer"
)

// completionState is the completion of the open connection; its zero value is "not connected".
type completionState struct {
	src *completion.Source
}

// routeCompletion keeps the completion source in step with a load of the current connection: it
// stores the source's own results and forgets what the explorer is about to reload. It must run
// before the explorer's Update.
func (m Model) routeCompletion(msg any) {
	switch msg := msg.(type) {
	case completion.LoadedMsg:
		m.completion.src.Apply(msg)
	case explorer.LoadedMsg:
		if ref, ok := msg.Reloaded(); ok {
			m.completion.src.Forget(ref)
		}
	}
}
