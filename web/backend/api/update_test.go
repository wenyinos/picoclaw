package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/updater"
)

type updateCall struct {
	channel string
	binary  string
}

func withFakeUpdate(t *testing.T, fn func(channel, binary string) error) *[]updateCall {
	t.Helper()
	var calls []updateCall
	orig := applyOfficialUpdate
	applyOfficialUpdate = func(channel, binary string) error {
		calls = append(calls, updateCall{channel: channel, binary: binary})
		if fn != nil {
			return fn(channel, binary)
		}
		return nil
	}
	t.Cleanup(func() {
		applyOfficialUpdate = orig
	})
	return &calls
}

func postUpdate(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewHandler("")
	req := httptest.NewRequest(http.MethodPost, "/api/update", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.handleUpdate(rec, req)
	return rec
}

func decodeUpdateResponse(t *testing.T, rec *httptest.ResponseRecorder) updateResponse {
	t.Helper()
	var resp updateResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode update response: %v", err)
	}
	return resp
}

func TestUpdateAPI_RejectsCustomSourceAndBinary(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "custom url", body: `{"url":"https://evil.example/picoclaw.tar.gz"}`},
		{name: "custom binary", body: `{"binary":"/tmp/evil"}`},
		{name: "url and binary", body: `{"url":"https://evil.example/x","binary":"evil"}`},
		{name: "custom url with channel", body: `{"channel":"stable","url":"https://evil.example/x"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := withFakeUpdate(t, nil)
			rec := postUpdate(t, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if len(*calls) != 0 {
				t.Fatalf("update hook called %d times, want 0", len(*calls))
			}
			resp := decodeUpdateResponse(t, rec)
			if resp.Status != "error" || !strings.Contains(resp.Message, "not allowed") {
				t.Fatalf("unexpected response: %+v", resp)
			}
		})
	}
}

func TestUpdateAPI_UsesFixedOfficialTarget(t *testing.T) {
	cases := []struct {
		name        string
		body        string
		wantChannel string
	}{
		{name: "default stable", body: `{}`, wantChannel: "stable"},
		{name: "explicit stable", body: `{"channel":"stable"}`, wantChannel: "stable"},
		{name: "nightly", body: `{"channel":"NIGHTLY"}`, wantChannel: "nightly"},
		{name: "empty url and binary ignored", body: `{"url":"","binary":""}`, wantChannel: "stable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := withFakeUpdate(t, nil)
			rec := postUpdate(t, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if len(*calls) != 1 {
				t.Fatalf("update hook called %d times, want 1", len(*calls))
			}
			call := (*calls)[0]
			if call.channel != tc.wantChannel {
				t.Fatalf("channel = %q, want %q", call.channel, tc.wantChannel)
			}
			if call.binary != "picoclaw-launcher" {
				t.Fatalf("binary = %q, want %q", call.binary, "picoclaw-launcher")
			}
			resp := decodeUpdateResponse(t, rec)
			if resp.Status != "ok" {
				t.Fatalf("response status = %q, want ok", resp.Status)
			}
		})
	}
}

func TestUpdateAPI_RejectsInvalidChannelAndMethod(t *testing.T) {
	calls := withFakeUpdate(t, nil)

	rec := postUpdate(t, `{"channel":"beta"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid channel status = %d, want 400", rec.Code)
	}
	if len(*calls) != 0 {
		t.Fatalf("update hook called for invalid channel")
	}

	rec = postUpdate(t, `not-json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", rec.Code)
	}

	h := NewHandler("")
	req := httptest.NewRequest(http.MethodGet, "/api/update", nil)
	getRec := httptest.NewRecorder()
	h.handleUpdate(getRec, req)
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", getRec.Code)
	}
}

func TestUpdateAPI_ReportsUpdaterError(t *testing.T) {
	calls := withFakeUpdate(t, func(_, _ string) error {
		return errors.New("signature verification failed")
	})
	rec := postUpdate(t, `{}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if len(*calls) != 1 {
		t.Fatalf("update hook called %d times, want 1", len(*calls))
	}
	resp := decodeUpdateResponse(t, rec)
	if resp.Status != "error" || !strings.Contains(resp.Message, "signature verification failed") {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestUpdateAPI_CheckAndRollback(t *testing.T) {
	t.Run("check returns release metadata and rollback availability", func(t *testing.T) {
		origCheck := checkLatestRelease
		origAvail := checkRollbackAvailable
		checkLatestRelease = func(channel string) (updater.LatestReleaseInfo, error) {
			return updater.LatestReleaseInfo{
				Channel:     channel,
				TagName:     "v99.0.0",
				HTMLURL:     "https://github.com/wenyinos/picoclaw/releases/tag/v99.0.0",
				PublishedAt: "2026-01-01T00:00:00Z",
			}, nil
		}
		checkRollbackAvailable = func() bool { return true }
		t.Cleanup(func() {
			checkLatestRelease = origCheck
			checkRollbackAvailable = origAvail
		})

		h := NewHandler("")
		req := httptest.NewRequest(http.MethodGet, "/api/update/check?channel=nightly", nil)
		rec := httptest.NewRecorder()
		h.handleUpdateCheck(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var resp updateCheckResponse
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("decode check response: %v", err)
		}
		if resp.Channel != "nightly" || resp.LatestVersion != "v99.0.0" || !resp.UpdateAvailable ||
			!resp.RollbackAvailable {
			t.Fatalf("unexpected check response: %+v", resp)
		}
	})

	t.Run("check rejects invalid channel", func(t *testing.T) {
		h := NewHandler("")
		req := httptest.NewRequest(http.MethodGet, "/api/update/check?channel=beta", nil)
		rec := httptest.NewRecorder()
		h.handleUpdateCheck(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("check reports error gracefully while keeping rollback flag", func(t *testing.T) {
		origCheck := checkLatestRelease
		origAvail := checkRollbackAvailable
		checkLatestRelease = func(string) (updater.LatestReleaseInfo, error) {
			return updater.LatestReleaseInfo{}, errors.New("network unreachable")
		}
		checkRollbackAvailable = func() bool { return true }
		t.Cleanup(func() {
			checkLatestRelease = origCheck
			checkRollbackAvailable = origAvail
		})

		h := NewHandler("")
		req := httptest.NewRequest(http.MethodGet, "/api/update/check", nil)
		rec := httptest.NewRecorder()
		h.handleUpdateCheck(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var resp updateCheckResponse
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("decode check response: %v", err)
		}
		if !resp.RollbackAvailable || !strings.Contains(resp.Error, "network unreachable") {
			t.Fatalf("unexpected check response: %+v", resp)
		}
	})

	t.Run("rollback returns 404 when backup missing", func(t *testing.T) {
		origAvail := checkRollbackAvailable
		checkRollbackAvailable = func() bool { return false }
		t.Cleanup(func() { checkRollbackAvailable = origAvail })

		h := NewHandler("")
		req := httptest.NewRequest(http.MethodPost, "/api/update/rollback", nil)
		rec := httptest.NewRecorder()
		h.handleUpdateRollback(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("rollback invokes hook and succeeds", func(t *testing.T) {
		origAvail := checkRollbackAvailable
		origRollback := rollbackBinary
		called := false
		checkRollbackAvailable = func() bool { return true }
		rollbackBinary = func() error {
			called = true
			return nil
		}
		t.Cleanup(func() {
			checkRollbackAvailable = origAvail
			rollbackBinary = origRollback
		})

		h := NewHandler("")
		req := httptest.NewRequest(http.MethodPost, "/api/update/rollback", nil)
		rec := httptest.NewRecorder()
		h.handleUpdateRollback(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if !called {
			t.Fatal("expected rollback hook to be called")
		}
	})
}
