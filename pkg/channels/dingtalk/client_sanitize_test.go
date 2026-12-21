package dingtalk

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
	const appSecret = "dingtalk-super-appsecret-abc"
	const accessToken = "dingtalk-access-token-123"

	client := &apiClient{
		httpClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, errors.New("dial timeout")
			}),
		},
		baseURL:      "https://api.dingtalk.com",
		oapiBaseURL:  "https://oapi.dingtalk.com",
		clientID:     "ding-appkey",
		clientSecret: appSecret,
		now:          time.Now,
	}

	if _, err := client.accessToken(context.Background()); err == nil {
		t.Fatal("accessToken() error = nil, want error")
	} else if strings.Contains(err.Error(), appSecret) || strings.Contains(err.Error(), "appsecret=") {
		t.Fatalf("accessToken() error leaked appsecret: %v", err)
	}

	client.token = accessToken
	client.expiresAt = time.Now().Add(time.Hour)

	if _, err := client.uploadMedia(context.Background(), "file", "a.txt", []byte("hi")); err == nil {
		t.Fatal("uploadMedia() error = nil, want error")
	} else if strings.Contains(err.Error(), accessToken) || strings.Contains(err.Error(), "access_token=") {
		t.Fatalf("uploadMedia() error leaked access_token: %v", err)
	}
}
