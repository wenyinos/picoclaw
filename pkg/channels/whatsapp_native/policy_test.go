package whatsapp

import "testing"

func TestParseWhatsAppMode(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  whatsappAccessMode
	}{
		{"empty defaults to self", "", whatsappModeSelf},
		{"whitespace defaults to self", "   ", whatsappModeSelf},
		{"unknown defaults to self", "invalid", whatsappModeSelf},
		{"self explicit", "self", whatsappModeSelf},
		{"contacts", "contacts", whatsappModeContacts},
		{"contacts trimmed and uppercase", "  CONTACTS ", whatsappModeContacts},
		{"open", "open", whatsappModeOpen},
		{"open mixed case", "Open", whatsappModeOpen},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseWhatsAppMode(tc.input); got != tc.want {
				t.Fatalf("parseWhatsAppMode(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestIsWhatsAppSelfChat(t *testing.T) {
	cases := []struct {
		name   string
		chatID string
		ownID  string
		want   bool
	}{
		{"phone self", "8613800000000@s.whatsapp.net", "8613800000000@s.whatsapp.net", true},
		{"other contact", "8613900000000@s.whatsapp.net", "8613800000000@s.whatsapp.net", false},
		{"empty own", "8613800000000@s.whatsapp.net", "", false},
		{"lid is not matched by phone", "123456789012345@lid", "8613800000000@s.whatsapp.net", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isWhatsAppSelfChat(tc.chatID, tc.ownID); got != tc.want {
				t.Fatalf("isWhatsAppSelfChat(%q, %q) = %v, want %v", tc.chatID, tc.ownID, got, tc.want)
			}
		})
	}
}

func TestIsWhatsAppLIDSelfChat(t *testing.T) {
	cases := []struct {
		name   string
		chatID string
		ownLID string
		want   bool
	}{
		{"lid self", "123456789012345@lid", "123456789012345@lid", true},
		{"lid self with device", "123456789012345@lid", "123456789012345:4@lid", true},
		{"lid other", "123456789012345@lid", "999999999999999@lid", false},
		{"phone chat is not lid", "8613800000000@s.whatsapp.net", "8613800000000@lid", false},
		{"empty own lid", "123456789012345@lid", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isWhatsAppLIDSelfChat(tc.chatID, tc.ownLID); got != tc.want {
				t.Fatalf("isWhatsAppLIDSelfChat(%q, %q) = %v, want %v", tc.chatID, tc.ownLID, got, tc.want)
			}
		})
	}
}

func TestWhatsAppAccessAllowedModes(t *testing.T) {
	contacts := whatsappContactSet([]string{"+8613900000000"})
	cases := []struct {
		name      string
		mode      whatsappAccessMode
		isGroup   bool
		selfChat  bool
		sender    string
		mentioned bool
		want      bool
	}{
		{"self mode self chat", whatsappModeSelf, false, true, "8613800000000", false, true},
		{"self mode other chat", whatsappModeSelf, false, false, "8613900000000", false, false},
		{"self mode group", whatsappModeSelf, true, false, "8613900000000", true, false},
		{"contacts mode self", whatsappModeContacts, false, true, "8613800000000", false, true},
		{"contacts mode contact", whatsappModeContacts, false, false, "8613900000000@s.whatsapp.net", false, true},
		{"contacts mode stranger", whatsappModeContacts, false, false, "8613700000000", false, false},
		{"open mode direct", whatsappModeOpen, false, false, "8613700000000", false, true},
		{"open mode group requires mention", whatsappModeOpen, true, false, "8613700000000", false, false},
		{"open mode group mentioned", whatsappModeOpen, true, false, "8613700000000", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := whatsappAccessAllowed(tc.mode, contacts, tc.isGroup, tc.selfChat, tc.sender, tc.mentioned)
			if got != tc.want {
				t.Fatalf("whatsappAccessAllowed = %v, want %v", got, tc.want)
			}
		})
	}
}
