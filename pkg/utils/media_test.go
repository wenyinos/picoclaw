package utils

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSanitizeURLForLog(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      string
		forbidden []string
	}{
		{
			name:  "empty",
			input: "",
			want:  "",
		},
		{
			name:      "telegram bot file URL",
			input:     "https://api.telegram.org/file/bot123456789:ABCdefGHI_jklMNO/photos/file_1.jpg",
			want:      "https://api.telegram.org/file/bot[REDACTED]/photos/file_1.jpg",
			forbidden: []string{"123456789", "ABCdefGHI_jklMNO"},
		},
		{
			name:      "telegram bot API URL with query and fragment",
			input:     "https://api.telegram.org/bot998877:SECRETTOKEN/getFile?file_id=xyz#frag",
			want:      "https://api.telegram.org/bot[REDACTED]/getFile",
			forbidden: []string{"998877", "SECRETTOKEN", "file_id", "frag"},
		},
		{
			name:      "wecom gettoken URL",
			input:     "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=ww123&corpsecret=super-secret-value",
			want:      "https://qyapi.weixin.qq.com/cgi-bin/gettoken",
			forbidden: []string{"corpsecret", "super-secret-value", "ww123"},
		},
		{
			name:      "dingtalk upload URL with access token and userinfo",
			input:     "https://user:pass@oapi.dingtalk.com/media/upload?access_token=dt-token-999&type=image",
			want:      "https://oapi.dingtalk.com/media/upload",
			forbidden: []string{"user", "pass", "access_token", "dt-token-999"},
		},
		{
			name:      "unparseable URL strips query and bot token",
			input:     "http://[::1]:bad/bot12345:XYZ/getMe?token=secret",
			want:      "http://[::1]:bad/bot[REDACTED]/getMe",
			forbidden: []string{"12345", "XYZ", "token", "secret"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeURLForLog(tc.input)
			if got != tc.want {
				t.Fatalf("SanitizeURLForLog(%q) = %q, want %q", tc.input, got, tc.want)
			}
			for _, f := range tc.forbidden {
				if strings.Contains(got, f) {
					t.Fatalf("SanitizeURLForLog(%q) leaked %q in %q", tc.input, f, got)
				}
			}
		})
	}
}

func TestSanitizeErrorForLog(t *testing.T) {
	if got := SanitizeErrorForLog(nil); got != "" {
		t.Fatalf("SanitizeErrorForLog(nil) = %q, want empty", got)
	}

	t.Run("wrapped url.Error with wecom corpsecret", func(t *testing.T) {
		rawURL := "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=ww1&corpsecret=my-corp-secret"
		err := fmt.Errorf("request failed: %w", &url.Error{
			Op:  "Get",
			URL: rawURL,
			Err: errors.New("dial tcp timeout"),
		})
		got := SanitizeErrorForLog(err)
		if strings.Contains(got, "my-corp-secret") || strings.Contains(got, "corpsecret") {
			t.Fatalf("SanitizeErrorForLog leaked secret: %q", got)
		}
		if !strings.Contains(got, "https://qyapi.weixin.qq.com/cgi-bin/gettoken") {
			t.Fatalf("SanitizeErrorForLog missing sanitized host/path: %q", got)
		}
		if !strings.Contains(got, "dial tcp timeout") {
			t.Fatalf("SanitizeErrorForLog missing inner error: %q", got)
		}
	})

	t.Run("url.Error with dingtalk access_token", func(t *testing.T) {
		err := &url.Error{
			Op:  "Post",
			URL: "https://oapi.dingtalk.com/media/upload?access_token=ding-secret-token&type=file",
			Err: errors.New("connection reset"),
		}
		got := SanitizeErrorForLog(err)
		if strings.Contains(got, "ding-secret-token") || strings.Contains(got, "access_token") {
			t.Fatalf("SanitizeErrorForLog leaked token: %q", got)
		}
	})

	t.Run("plain error with embedded secrets and telegram bot path", func(t *testing.T) {
		err := errors.New(
			"failed https://api.telegram.org/bot112233:AABBCC/file/a.png?api_key=k1&corpsecret=c1&appsecret=a1&access_token=t1&token=t2&secret=s1",
		)
		got := SanitizeErrorForLog(err)
		for _, leaked := range []string{"112233", "AABBCC", "k1", "c1", "a1", "t1", "t2", "s1"} {
			if strings.Contains(got, leaked) {
				t.Fatalf("SanitizeErrorForLog leaked %q in %q", leaked, got)
			}
		}
		if !strings.Contains(got, "/bot[REDACTED]/") {
			t.Fatalf("SanitizeErrorForLog missing bot redaction: %q", got)
		}
	})
}

func TestDownloadFile_ReusesSharedTransport(t *testing.T) {
	rtDirect1, err := getDownloadRoundTripper("", false)
	if err != nil {
		t.Fatalf("getDownloadRoundTripper(direct, false) #1 failed: %v", err)
	}
	rtDirect2, err := getDownloadRoundTripper("", false)
	if err != nil {
		t.Fatalf("getDownloadRoundTripper(direct, false) #2 failed: %v", err)
	}
	if rtDirect1 != rtDirect2 {
		t.Fatal("expected identical RoundTripper instance for same (proxy, blockPrivateTargets)")
	}

	rtSafe1, err := getDownloadRoundTripper("", true)
	if err != nil {
		t.Fatalf("getDownloadRoundTripper(direct, true) #1 failed: %v", err)
	}
	rtSafe2, err := getDownloadRoundTripper("", true)
	if err != nil {
		t.Fatalf("getDownloadRoundTripper(direct, true) #2 failed: %v", err)
	}
	if rtSafe1 != rtSafe2 {
		t.Fatal("expected identical safe RoundTripper instance for same (proxy, blockPrivateTargets)")
	}
	if rtSafe1 == rtDirect1 {
		t.Fatal("expected different RoundTripper instances for different blockPrivateTargets")
	}
	if _, ok := rtSafe1.(*safeProxyGuardRoundTripper); !ok {
		t.Fatalf("expected safeProxyGuardRoundTripper when blockPrivateTargets=true, got %T", rtSafe1)
	}
	if tr := unwrapTransport(rtSafe1); tr == nil || tr.DialContext == nil {
		t.Fatal("expected safe transport to preserve DialContext")
	}

	rtProxy, err := getDownloadRoundTripper("http://127.0.0.1:8080", true)
	if err != nil {
		t.Fatalf("getDownloadRoundTripper(proxy, true) failed: %v", err)
	}
	if rtProxy == rtSafe1 {
		t.Fatal("expected different RoundTripper instances for different proxyURL")
	}
	if tr := unwrapTransport(rtProxy); tr == nil || tr.Proxy == nil {
		t.Fatal("expected proxied transport to preserve Proxy")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok-media"))
	}))
	defer srv.Close()

	p1 := DownloadFile(srv.URL+"/a.txt", "a.txt", DownloadOptions{Timeout: 5 * time.Second})
	if p1 == "" {
		t.Fatal("first DownloadFile failed")
	}
	defer os.Remove(p1)

	p2 := DownloadFile(srv.URL+"/b.txt", "b.txt", DownloadOptions{Timeout: 5 * time.Second})
	if p2 == "" {
		t.Fatal("second DownloadFile failed")
	}
	defer os.Remove(p2)

	// SSRF guard must still block loopback targets when BlockPrivateTargets is enabled.
	if blocked := DownloadFile(srv.URL+"/c.txt", "c.txt", DownloadOptions{
		Timeout:             5 * time.Second,
		BlockPrivateTargets: true,
	}); blocked != "" {
		os.Remove(blocked)
		t.Fatal("expected DownloadFile with BlockPrivateTargets=true to reject loopback URL")
	}
}
