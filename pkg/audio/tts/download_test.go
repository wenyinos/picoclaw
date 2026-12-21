package tts

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/utils"
)

func TestDownloadTTSAudioRejectsUnsafeDestinationsByDefault(t *testing.T) {
	t.Parallel()
	cases := []string{
		"http://127.0.0.1:8080/audio.mp3",
		"http://localhost/audio.mp3",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1/audio.mp3",
		"http://172.16.0.1/audio.mp3",
		"http://192.168.1.1/audio.mp3",
		"http://[::1]:8080/audio.mp3",
		"ftp://example.com/audio.mp3",
		"file:///etc/passwd",
	}
	for _, rawURL := range cases {
		t.Run(rawURL, func(t *testing.T) {
			_, err := downloadTTSAudio(context.Background(), rawURL, ttsDownloadOptions{})
			if err == nil {
				t.Fatalf("downloadTTSAudio(%q) should be rejected", rawURL)
			}
		})
	}
}

func TestDownloadTTSAudioRejectsRedirectToPrivateHost(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1/secret.mp3", http.StatusFound)
	}))
	defer server.Close()

	_, err := downloadTTSAudio(context.Background(), server.URL+"/audio.mp3", ttsDownloadOptions{
		PrivateHostWhitelist: []string{"127.0.0.1"},
	})
	if err == nil {
		t.Fatal("redirect to private host should be rejected")
	}
	if !strings.Contains(err.Error(), "rejected") && !strings.Contains(err.Error(), "private") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDownloadTTSAudioExplicitWhitelistSuccessAndLimits(t *testing.T) {
	t.Parallel()
	payload := validTestMP3(2)
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/audio.mp3":
			_, _ = w.Write(payload)
		case "/oversized.mp3":
			_, _ = w.Write(make([]byte, maxAudioBytes+1))
		case "/slow.mp3":
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := ttsDownloadOptions{PrivateHostWhitelist: []string{"127.0.0.1"}}

	audio, err := downloadTTSAudio(context.Background(), server.URL+"/audio.mp3", opts)
	if err != nil {
		t.Fatalf("whitelisted download failed: %v", err)
	}
	if !bytes.Equal(audio, payload) {
		t.Fatalf("audio mismatch")
	}
	if gotAuth != "" {
		t.Fatalf("download must not carry Authorization header, got %q", gotAuth)
	}

	if _, err := downloadTTSAudio(context.Background(), server.URL+"/oversized.mp3", opts); err == nil {
		t.Fatal("oversized download should fail")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := downloadTTSAudio(ctx, server.URL+"/slow.mp3", opts); err == nil {
		t.Fatal("timeout download should fail")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDownloadTTSAudioPublicStubSuccess(t *testing.T) {
	t.Parallel()
	payload := validTestMP3(2)
	var gotURL string
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			gotURL = req.URL.String()
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	}
	audio, err := downloadTTSAudio(context.Background(), "https://public.example.com/audio.mp3", ttsDownloadOptions{
		HTTPClient: client,
	})
	if err != nil {
		t.Fatalf("public stub download failed: %v", err)
	}
	if gotURL != "https://public.example.com/audio.mp3" {
		t.Fatalf("request URL = %q", gotURL)
	}
	if !bytes.Equal(audio, payload) {
		t.Fatal("audio mismatch")
	}
}

func startPrivateDNS(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, readErr := conn.ReadFromUDP(buf)
			if readErr != nil {
				return
			}
			if n < 12 {
				continue
			}
			off := 12
			for off < n && buf[off] != 0 {
				off++
			}
			if off+5 > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(buf[off+1 : off+3])
			qend := off + 5
			answer := uint16(0)
			if qtype == 1 { // A
				answer = 1
			}
			resp := make([]byte, 0, qend+16)
			resp = append(resp, buf[0], buf[1])  // ID
			resp = append(resp, 0x81, 0x80)      // standard response, no error
			resp = append(resp, 0, 1)            // QDCOUNT
			resp = append(resp, 0, byte(answer)) // ANCOUNT
			resp = append(resp, 0, 0, 0, 0)      // NS/AR counts
			resp = append(resp, buf[12:qend]...)
			if answer == 1 {
				resp = append(resp,
					0xC0, 0x0C, // pointer to question name
					0, 1, // type A
					0, 1, // class IN
					0, 0, 0, 60, // TTL
					0, 4, 10, 0, 0, 5, // 10.0.0.5
				)
			}
			_, _ = conn.WriteToUDP(resp, addr)
		}
	}()
	return conn.LocalAddr().String()
}

func TestDownloadTTSAudioRejectsHostnameResolvingToPrivateIP(t *testing.T) {
	dnsAddr := startPrivateDNS(t)
	originalResolver := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "udp", dnsAddr)
		},
	}
	defer func() { net.DefaultResolver = originalResolver }()

	_, err := downloadTTSAudio(context.Background(), "http://resolved-private.test/audio.mp3", ttsDownloadOptions{})
	if err == nil {
		t.Fatal("hostname resolving to private IP should be rejected")
	}
	if !strings.Contains(err.Error(), "private") && !strings.Contains(err.Error(), "restricted") &&
		!strings.Contains(err.Error(), "whitelisted") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDownloadTTSAudioAllowsConfiguredLocalProxyFirstHop(t *testing.T) {
	t.Parallel()
	payload := validTestMP3(2)
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "http://public.example.com/audio.mp3" {
			t.Errorf("proxy got unexpected URL %q", r.URL.String())
		}
		_, _ = w.Write(payload)
	}))
	defer proxyServer.Close()

	proxyURL, err := url.Parse(proxyServer.URL)
	if err != nil {
		t.Fatalf("url.Parse(proxyServer.URL): %v", err)
	}
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:       http.ProxyURL(proxyURL),
			DialContext: utils.NewSafeDialContext(&net.Dialer{Timeout: 5 * time.Second}, nil, nil),
		},
	}

	audio, err := downloadTTSAudio(context.Background(), "http://public.example.com/audio.mp3", ttsDownloadOptions{
		HTTPClient: client,
	})
	if err != nil {
		t.Fatalf("expected proxied TTS download to allow local proxy first hop, got %v", err)
	}
	if !bytes.Equal(audio, payload) {
		t.Fatal("audio mismatch")
	}
}
