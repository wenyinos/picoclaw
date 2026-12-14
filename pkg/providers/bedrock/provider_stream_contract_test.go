//go:build bedrock

package bedrock

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/providers/protocoltypes"
)

func TestBedrockStream_TruncatedWithoutMessageStop(t *testing.T) {
	events := []types.ConverseStreamOutput{
		&types.ConverseStreamOutputMemberContentBlockDelta{
			Value: types.ContentBlockDeltaEvent{
				Delta:             &types.ContentBlockDeltaMemberText{Value: "partial"},
				ContentBlockIndex: aws.Int32(0),
			},
		},
	}

	resp, err := parseStreamResponse(context.Background(), newMockStream(events), nil)
	var truncErr *protocoltypes.StreamTruncatedError
	require.ErrorAs(t, err, &truncErr)
	require.NotNil(t, resp)
	assert.True(t, resp.Partial)
	assert.NotEqual(t, "stop", resp.FinishReason)
	assert.Equal(t, "partial", resp.Content)
}

func TestBedrockStream_TruncatedToolCallRetainsPartial(t *testing.T) {
	events := []types.ConverseStreamOutput{
		&types.ConverseStreamOutputMemberContentBlockStart{
			Value: types.ContentBlockStartEvent{
				ContentBlockIndex: aws.Int32(0),
				Start: &types.ContentBlockStartMemberToolUse{
					Value: types.ToolUseBlockStart{
						ToolUseId: aws.String("call_1"),
						Name:      aws.String("search"),
					},
				},
			},
		},
		&types.ConverseStreamOutputMemberContentBlockDelta{
			Value: types.ContentBlockDeltaEvent{
				ContentBlockIndex: aws.Int32(0),
				Delta: &types.ContentBlockDeltaMemberToolUse{
					Value: types.ToolUseBlockDelta{Input: aws.String(`{"q":"hi"}`)},
				},
			},
		},
		&types.ConverseStreamOutputMemberContentBlockStop{
			Value: types.ContentBlockStopEvent{ContentBlockIndex: aws.Int32(0)},
		},
	}

	resp, err := parseStreamResponse(context.Background(), newMockStream(events), nil)
	var truncErr *protocoltypes.StreamTruncatedError
	require.ErrorAs(t, err, &truncErr)
	require.NotNil(t, resp)
	assert.True(t, resp.Partial)
	require.Len(t, resp.ToolCalls, 1)
	assert.Equal(t, "search", resp.ToolCalls[0].Name)
}

func TestBedrockStream_MessageStopIsComplete(t *testing.T) {
	events := []types.ConverseStreamOutput{
		&types.ConverseStreamOutputMemberContentBlockDelta{
			Value: types.ContentBlockDeltaEvent{
				Delta:             &types.ContentBlockDeltaMemberText{Value: "ok"},
				ContentBlockIndex: aws.Int32(0),
			},
		},
		&types.ConverseStreamOutputMemberMessageStop{
			Value: types.MessageStopEvent{StopReason: types.StopReasonEndTurn},
		},
	}

	resp, err := parseStreamResponse(context.Background(), newMockStream(events), nil)
	require.NoError(t, err)
	assert.False(t, resp.Partial)
	assert.Equal(t, "ok", resp.Content)
	assert.Equal(t, "stop", resp.FinishReason)
}

func TestBedrockStream_EmptyStopReasonRejected(t *testing.T) {
	events := []types.ConverseStreamOutput{
		&types.ConverseStreamOutputMemberContentBlockDelta{
			Value: types.ContentBlockDeltaEvent{
				Delta:             &types.ContentBlockDeltaMemberText{Value: "ok"},
				ContentBlockIndex: aws.Int32(0),
			},
		},
		&types.ConverseStreamOutputMemberMessageStop{
			Value: types.MessageStopEvent{StopReason: ""},
		},
	}

	resp, err := parseStreamResponse(context.Background(), newMockStream(events), nil)
	var truncErr *protocoltypes.StreamTruncatedError
	require.ErrorAs(t, err, &truncErr)
	require.NotNil(t, resp)
	assert.True(t, resp.Partial)
	assert.NotEqual(t, "stop", resp.FinishReason)
}

func TestBedrockStream_StreamErrorReturnsPartial(t *testing.T) {
	streamErr := errors.New("read failed")
	ch := make(chan types.ConverseStreamOutput, 1)
	ch <- &types.ConverseStreamOutputMemberContentBlockDelta{
		Value: types.ContentBlockDeltaEvent{
			Delta:             &types.ContentBlockDeltaMemberText{Value: "partial"},
			ContentBlockIndex: aws.Int32(0),
		},
	}
	close(ch)
	reader := &mockStreamReader{ch: ch, err: streamErr}

	resp, err := parseStreamResponse(context.Background(), reader, nil)
	require.ErrorIs(t, err, streamErr)
	require.NotNil(t, resp)
	assert.True(t, resp.Partial)
	assert.Equal(t, "partial", resp.Content)
}
