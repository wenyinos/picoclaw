package qq

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ProgramCX/GoQQBot/pkg/api"
	"github.com/tencent-connect/botgo/dto"
	"github.com/tencent-connect/botgo/openapi/options"
)

// goqqAPI implements the qqAPI transport contract on top of GoQQBot.
//
// QQ Bot API v2 request bodies are protocol-compatible with botgo's
// dto.APIMessage, so only the transport changes here: message construction,
// reply sequencing and media handling stay untouched. GoQQBot owns access-token
// acquisition and refresh, which replaces the botgo token source.
type goqqAPI struct {
	client *api.Client
}

func newGoQQAPI(appID, appSecret string) *goqqAPI {
	return &goqqAPI{client: api.NewClient(appID, appSecret)}
}

// WS is unused: GoQQBot owns gateway discovery and the WebSocket session.
// It stays on the interface so existing test doubles keep compiling.
func (a *goqqAPI) WS(ctx context.Context, params map[string]string, body string) (*dto.WebsocketAP, error) {
	return nil, fmt.Errorf("qq: websocket discovery is handled by GoQQBot")
}

func (a *goqqAPI) PostGroupMessage(
	ctx context.Context, groupID string, msg dto.APIMessage, _ ...options.Option,
) (*dto.Message, error) {
	raw, err := a.client.Post(ctx, "/v2/groups/"+groupID+"/messages", msg)
	if err != nil {
		return nil, err
	}
	return decodeSentMessage(raw)
}

func (a *goqqAPI) PostC2CMessage(
	ctx context.Context, userID string, msg dto.APIMessage, _ ...options.Option,
) (*dto.Message, error) {
	raw, err := a.client.Post(ctx, "/v2/users/"+userID+"/messages", msg)
	if err != nil {
		return nil, err
	}
	return decodeSentMessage(raw)
}

func (a *goqqAPI) RetractGroupMessage(
	ctx context.Context, groupID, msgID string, _ ...options.Option,
) error {
	_, err := a.client.Delete(ctx, "/v2/groups/"+groupID+"/messages/"+msgID)
	return err
}

func (a *goqqAPI) RetractC2CMessage(
	ctx context.Context, userID, msgID string, _ ...options.Option,
) error {
	_, err := a.client.Delete(ctx, "/v2/users/"+userID+"/messages/"+msgID)
	return err
}

func (a *goqqAPI) PutInteraction(ctx context.Context, interactionID string, body string) error {
	var payload any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		// The platform accepts a raw string body; keep the caller's bytes.
		payload = body
	}
	_, err := a.client.Put(ctx, "/interactions/"+interactionID, payload)
	return err
}

func (a *goqqAPI) Transport(ctx context.Context, method, url string, body any) ([]byte, error) {
	return a.client.Request(ctx, method, apiPath(url), body)
}

// apiPath turns an absolute platform URL into the relative path GoQQBot joins
// onto its own base URL. Relative inputs pass through unchanged.
func apiPath(url string) string {
	if i := strings.Index(url, "://"); i >= 0 {
		rest := url[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[j:]
		}
		return "/"
	}
	return url
}

func decodeSentMessage(raw []byte) (*dto.Message, error) {
	if len(raw) == 0 {
		return &dto.Message{}, nil
	}
	var msg dto.Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, fmt.Errorf("qq: decode sent message: %w", err)
	}
	return &msg, nil
}
