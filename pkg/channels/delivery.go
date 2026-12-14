package channels

import (
	"context"
	"errors"
	"fmt"

	"github.com/sipeed/picoclaw/pkg/bus"
)

// DeliveryState is the confirmed terminal state of one synchronous outbound
// operation. Callers must not treat anything other than DeliveryConfirmed as
// success.
type DeliveryState string

const (
	DeliveryConfirmed DeliveryState = "confirmed"
	DeliveryPartial   DeliveryState = "partial"
	DeliveryFailed    DeliveryState = "failed"
	DeliveryUnknown   DeliveryState = "unknown"
)

// DeliveryResult reports what happened to a synchronous send, including
// already-confirmed chunk/message IDs and the index of the failed part.
type DeliveryResult struct {
	State      DeliveryState
	MessageIDs []string
	FailedPart int
	Err        error
}

func (r DeliveryResult) Confirmed() bool { return r.State == DeliveryConfirmed }

// classifyDeliveryFailure maps a channel send error to a terminal state. A
// permanent error is a definite failure; an ambiguous outcome or interruption
// is reported as unknown so callers do not clear outbox records or report sent.
func classifyDeliveryFailure(err error) DeliveryState {
	switch {
	case err == nil:
		return DeliveryConfirmed
	case errors.Is(err, ErrOutcomeUnknown),
		errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		return DeliveryUnknown
	default:
		return DeliveryFailed
	}
}

func deliveryErrorFor(state DeliveryState, channelName string, err error, failedPart int) error {
	if err != nil {
		return err
	}
	if state == DeliveryPartial {
		return fmt.Errorf("channel %s delivery partial at part %d", channelName, failedPart)
	}
	return fmt.Errorf("channel %s delivery %s", channelName, state)
}

// MediaPartResult reports the confirmed terminal state of one media part.
type MediaPartResult struct {
	PartID     string
	Index      int
	State      DeliveryState
	MessageIDs []string
	Err        error
}

// MediaSendResult reports per-part and aggregate media delivery outcomes.
type MediaSendResult struct {
	State      DeliveryState
	Parts      []MediaPartResult
	MessageIDs []string
	FailedPart int
	Err        error
}

// MediaResultSender is implemented by channels that can report confirmed part
// progress so the manager retries only unfinished attachments.
type MediaResultSender interface {
	SendMediaResult(ctx context.Context, msg bus.OutboundMediaMessage) MediaSendResult
}
