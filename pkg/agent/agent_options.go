package agent

import (
	runtimeevents "github.com/sipeed/picoclaw/pkg/events"
	"github.com/sipeed/picoclaw/pkg/grouphistory"
	"github.com/sipeed/picoclaw/pkg/proactive"
)

// AgentLoopOption configures an AgentLoop at construction time.
type AgentLoopOption func(*AgentLoop)

// WithProactiveSync injects the optional session mirror coordinator.
func WithProactiveSync(sync *proactive.SessionSync) AgentLoopOption {
	return func(al *AgentLoop) {
		al.proactiveSync = sync
	}
}

// WithGroupHistory injects the shared group archive used by the group_history
// and group_file tools. The store is owned by the gateway.
func WithGroupHistory(store *grouphistory.Store) AgentLoopOption {
	return func(al *AgentLoop) {
		al.groupHistory = store
	}
}

// WithRuntimeEvents injects the runtime event bus used for new observation APIs.
//
// The injected bus is treated as externally owned and will not be closed by
// AgentLoop.Close. Passing nil leaves the default owned runtime bus enabled.
func WithRuntimeEvents(bus runtimeevents.Bus) AgentLoopOption {
	return func(al *AgentLoop) {
		if bus == nil {
			return
		}
		al.runtimeEvents = bus
		al.ownsRuntimeEvents = false
	}
}
