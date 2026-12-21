package wecomapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAPIClient_ErrorsRedactSecrets(t *testing.T) {
	const corpSecret = "wecom-super-secret-xyz"
	const accessToken = "wecom-access-token-999"

	client := &apiClient{
		baseURL: "https://qyapi.weixin.qq.com",
		corpID:  "ww-corp-id",
		agentID: 1000002,
		secret:  corpSecret,
		client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, errors.New("network unreachable")
			}),
		},
		now: time.Now,
	}

	_, err := client.accessToken(context.Background())
	if err == nil {
		t.Fatal("accessToken() error = nil, want error")
	}
	if strings.Contains(err.Error(), corpSecret) || strings.Contains(err.Error(), "corpsecret=") {
		t.Fatalf("accessToken() error leaked corpsecret: %v", err)
	}

	// Pre-populate cached token so sendMessage/downloadMedia hit token query URLs.
	client.token = accessToken
	client.expiresAt = time.Now().Add(time.Hour)

	if err := client.sendMessage(context.Background(), wecomSendMessageRequest{
		ToUser:  "user1",
		MsgType: "text",
		Text:    &wecomContent{Content: "hi"},
	}); err == nil {
		t.Fatal("sendMessage() error = nil, want error")
	} else if strings.Contains(err.Error(), accessToken) || strings.Contains(err.Error(), "access_token=") {
		t.Fatalf("sendMessage() error leaked access_token: %v", err)
	}

	if _, _, _, err := client.downloadMedia(context.Background(), "media-1"); err == nil {
		t.Fatal("downloadMedia() error = nil, want error")
	} else if strings.Contains(err.Error(), accessToken) || strings.Contains(err.Error(), "access_token=") {
		t.Fatalf("downloadMedia() error leaked access_token: %v", err)
	}
}
