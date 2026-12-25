package channels

// Capability names describe what a channel instance can do at runtime. The
// dashboard uses the same names so a feature toggle and its runtime gate never
// drift apart.
type Capability string

const (
	CapabilityStreaming        Capability = "streaming"
	CapabilityMessageEdit      Capability = "message_edit"
	CapabilityTyping           Capability = "typing"
	CapabilityPlaceholder      Capability = "placeholder"
	CapabilityReaction         Capability = "reaction"
	CapabilityMedia            Capability = "media"
	CapabilityFile             Capability = "file"
	CapabilityImage            Capability = "image"
	CapabilityVoice            Capability = "voice"
	CapabilityCommands         Capability = "commands"
	CapabilityThread           Capability = "thread"
	CapabilityApprovalButtons  Capability = "approval_buttons"
	CapabilityGroupHistory     Capability = "group_history"
	CapabilityProactiveDeliver Capability = "proactive_delivery"
)

// CapabilitySet is a set of capability names.
type CapabilitySet map[Capability]bool

// CapabilityProvider lets a channel declare capabilities that cannot be
// inferred from Go interfaces (file vs image media, threads, group-history
// capture, or explicit approval button declarations).
type CapabilityProvider interface {
	Capabilities() CapabilitySet
}

// DetectCapabilities combines interface-based discovery with the channel's
// declared capabilities. It never returns nil.
func DetectCapabilities(ch Channel) CapabilitySet {
	set := CapabilitySet{}
	if ch == nil {
		return set
	}
	if _, ok := ch.(StreamingCapable); ok {
		set[CapabilityStreaming] = true
	}
	if _, ok := ch.(MessageEditor); ok {
		set[CapabilityMessageEdit] = true
	}
	if _, ok := ch.(TypingCapable); ok {
		set[CapabilityTyping] = true
	}
	if _, ok := ch.(PlaceholderCapable); ok {
		set[CapabilityPlaceholder] = true
	}
	if _, ok := ch.(ReactionCapable); ok {
		set[CapabilityReaction] = true
	}
	provider, hasProvider := ch.(CapabilityProvider)
	var providerCaps CapabilitySet
	if hasProvider {
		providerCaps = provider.Capabilities()
		for capability, enabled := range providerCaps {
			if enabled {
				set[capability] = true
			}
		}
	}
	if _, ok := ch.(MediaSender); ok && (!hasProvider || providerCaps[CapabilityMedia]) {
		set[CapabilityMedia] = true
	}
	if _, ok := ch.(CommandRegistrarCapable); ok {
		set[CapabilityCommands] = true
	}
	if _, ok := ch.(ApprovalPrompter); ok {
		set[CapabilityApprovalButtons] = true
	}
	return set
}

// SupportsCapability reports whether the channel advertises the capability at
// runtime. CapabilityProvider declarations are authoritative for media kinds,
// so placeholder MediaSender implementations cannot claim image/voice delivery.
func SupportsCapability(ch Channel, capability Capability) bool {
	if ch == nil {
		return false
	}
	return DetectCapabilities(ch)[capability]
}

// CapabilitiesMap returns a JSON-friendly map for the dashboard.
func CapabilitiesMap(ch Channel) map[string]bool {
	set := DetectCapabilities(ch)
	out := make(map[string]bool, len(set))
	for capability := range set {
		out[string(capability)] = true
	}
	return out
}
