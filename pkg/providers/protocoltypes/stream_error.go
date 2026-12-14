package protocoltypes

// StreamTruncatedError reports that a provider stream ended without an explicit
// completion marker (for example finish_reason, [DONE], message_stop, or
// MessageStop). Partial carries whatever response data was accumulated before
// truncation; callers must not treat it as complete or execute its tool calls.
type StreamTruncatedError struct {
	Provider string
	Reason   string
	Partial  *LLMResponse
	Wrapped  error
}

func (e *StreamTruncatedError) Error() string {
	if e == nil {
		return "stream truncated before completion"
	}
	msg := "stream truncated before completion"
	if e.Provider != "" {
		msg = e.Provider + ": " + msg
	}
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	if e.Wrapped != nil {
		msg += ": " + e.Wrapped.Error()
	}
	return msg
}

func (e *StreamTruncatedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Wrapped
}
