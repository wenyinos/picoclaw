package agent

import (
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestApprovalConfigRequires(t *testing.T) {
	cfg := config.ApprovalConfig{Enabled: true, Tools: []string{"exec"}}
	if !cfg.Requires("exec") || !cfg.Requires("EXEC") {
		t.Fatal("exec should require approval")
	}
	if cfg.Requires("read_file") {
		t.Fatal("read_file should not require approval")
	}
	if (config.ApprovalConfig{Enabled: true}).Requires("anything") {
		t.Fatal("an enabled empty tool list must not gate every tool")
	}
	if (config.ApprovalConfig{Enabled: false, Tools: []string{"exec"}}).Requires("exec") {
		t.Fatal("disabled approval must not gate tools")
	}
}

func TestResolveApprovalOnlyRequester(t *testing.T) {
	al := &AgentLoop{pendingApprovals: newApprovalStore()}
	p := &pendingApproval{
		id:       "ap_1",
		channel:  "discord",
		chatID:   "chat-1",
		senderID: "user-1",
		decision: make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p)

	if ok, reason := al.resolveApproval("ap_1", "intruder", true); ok {
		t.Fatal("non-requester must not resolve")
	} else if reason == "" {
		t.Fatal("expected a reason")
	}
	if al.pendingApprovals.get("ap_1") == nil {
		t.Fatal("non-requester click must not consume the approval")
	}

	if ok, _ := al.resolveApproval("ap_1", "user-1", true); !ok {
		t.Fatal("requester should resolve")
	}
	select {
	case decision := <-p.decision:
		if !decision.Approved {
			t.Fatal("decision should be approved")
		}
	case <-time.After(time.Second):
		t.Fatal("decision was not delivered")
	}
	if al.pendingApprovals.get("ap_1") != nil {
		t.Fatal("approval was not removed")
	}
}

func TestTryHandleApprovalCommand(t *testing.T) {
	al := &AgentLoop{pendingApprovals: newApprovalStore()}
	p := &pendingApproval{
		id:       "ap_2",
		channel:  "discord",
		chatID:   "chat-1",
		senderID: "user-1",
		decision: make(chan ApprovalDecision, 1),
	}
	al.pendingApprovals.put(p)

	if !al.tryHandleApprovalCommand(bus.InboundMessage{
		Channel:  "discord",
		ChatID:   "chat-1",
		SenderID: "user-1",
		Content:  "/approval ap_2 reject",
	}) {
		t.Fatal("command was not handled")
	}
	select {
	case decision := <-p.decision:
		if decision.Approved {
			t.Fatal("decision should be rejected")
		}
	case <-time.After(time.Second):
		t.Fatal("decision was not delivered")
	}
}
