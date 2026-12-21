package tts

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/sipeed/picoclaw/pkg/utils"
)

const (
	ttsDownloadTimeout      = 60 * time.Second
	ttsDownloadMaxRedirects = 5
)

type ttsDownloadOptions struct {
	PrivateHostWhitelist []string
	AllowPrivateHosts    bool
	// HTTPClient is only used by in-package tests to stub public network
	// responses; initial URL and redirect validation still apply.
	HTTPClient *http.Client
}

func validateTTSDownloadOptions(opts ttsDownloadOptions) error {
	if _, err := utils.NewPrivateHostWhitelist(opts.PrivateHostWhitelist); err != nil {
		return fmt.Errorf("invalid voice TTS private_host_whitelist: %w", err)
	}
	return nil
}

func validateTTSDownloadURL(
	rawURL string,
	whitelist *utils.PrivateHostWhitelist,
	allowPrivate func() bool,
) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid TTS audio URL: %w", err)
	}
	if parsed.User != nil {
		return fmt.Errorf("invalid TTS audio URL: userinfo is not allowed")
	}
	if err := utils.ValidateSafeHTTPURL(rawURL, whitelist, allowPrivate); err != nil {
		return fmt.Errorf("TTS audio URL rejected: %w", err)
	}
	return nil
}

// downloadTTSAudio downloads and size-limits an audio URL returned by a
// provider. Both Qwen-Audio-TTS and Voice Studio return a signed URL instead
// of inline audio. Initial URL, redirects and the actual dialed IP are checked
// against the shared network destination guard; private/loopback/link-local
// destinations require explicit configuration.
func downloadTTSAudio(ctx context.Context, rawURL string, opts ttsDownloadOptions) ([]byte, error) {
	whitelist, err := utils.NewPrivateHostWhitelist(opts.PrivateHostWhitelist)
	if err != nil {
		return nil, fmt.Errorf("invalid TTS audio download private host whitelist: %w", err)
	}
	allowPrivate := func() bool { return opts.AllowPrivateHosts }
	if err := validateTTSDownloadURL(rawURL, whitelist, allowPrivate); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid TTS audio URL: %w", err)
	}

	var client *http.Client
	if opts.HTTPClient != nil {
		copied := *opts.HTTPClient
		client = &copied
	} else {
		safeClient, clientErr := utils.CreateSafeHTTPClient(utils.SafeHTTPClientOptions{
			Timeout:              ttsDownloadTimeout,
			PrivateHostWhitelist: opts.PrivateHostWhitelist,
			AllowPrivateHosts:    allowPrivate,
			MaxRedirects:         ttsDownloadMaxRedirects,
		})
		if clientErr != nil {
			return nil, fmt.Errorf("failed to create TTS audio download client: %w", clientErr)
		}
		client = safeClient
	}
	if client.Timeout <= 0 {
		client.Timeout = ttsDownloadTimeout
	}

	existingRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= ttsDownloadMaxRedirects {
			return fmt.Errorf("too many TTS audio redirects")
		}
		if err := validateTTSDownloadURL(req.URL.String(), whitelist, allowPrivate); err != nil {
			return fmt.Errorf("TTS audio redirect rejected: %w", err)
		}
		if existingRedirect != nil {
			return existingRedirect(req, via)
		}
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create TTS audio download request: %w", err)
	}
	utils.AllowConfiguredProxyFirstHop(req, client.Transport)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download TTS audio: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := readLimited(resp.Body, 2048)
		return nil, newTTSHTTPErrorFromResponse("TTS audio download", resp, body)
	}
	audio, err := readLimited(resp.Body, maxAudioBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read TTS audio: %w", err)
	}
	return audio, nil
}
