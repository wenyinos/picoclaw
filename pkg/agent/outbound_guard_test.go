package agent

import (
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bottext"
)

func TestGuardAssistantText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "hello", "hello"},
		{"quoted tag", "use `<run_code>` in docs", "use `<run_code>` in docs"},
		{"incomplete run_code", "<run_code>secret()", bottext.T("zh", "guard.tool_markup")},
		{"function calls", "before <function_calls> after", bottext.T("zh", "guard.tool_markup")},
		{"antml", "x antml:invoke y", bottext.T("zh", "guard.tool_markup")},
	}
	for _, tc := range cases {
		if got := GuardAssistantText(tc.in, "zh"); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := GuardAssistantText("<tool_calls>", "en"); !strings.Contains(got, "hidden") {
		t.Fatalf("English guard text = %q", got)
	}
}
