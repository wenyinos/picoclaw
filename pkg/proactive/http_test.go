package proactive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sipeed/picoclaw/pkg/bus"
)

func allowAll(*http.Request) bool { return true }

func postJSON(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/proactive/send", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTPHandlerAuthorization(t *testing.T) {
	svc, reg, _ := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))
	body := `{"bot_id":"bot-a","target_id":"` + target.TargetID + `","text":"hi"}`

	for name, authorize := range map[string]Authorize{
		"nil":   nil,
		"false": func(*http.Request) bool { return false },
	} {
		h := NewHTTPHandler(svc, authorize, true)
		rec := postJSON(t, h, body)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s authorize: status = %d, want 401", name, rec.Code)
		}
	}

	called := false
	h := NewHTTPHandler(svc, func(r *http.Request) bool {
		called = true
		return r.Header.Get("X-Allow") == "yes"
	}, true)
	req := httptest.NewRequest(http.MethodPost, "/api/proactive/send", strings.NewReader(body))
	req.Header.Set("X-Allow", "yes")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("authorized request: called=%v status=%d body=%s", called, rec.Code, rec.Body.String())
	}
}

func TestHTTPHandlerDisabled(t *testing.T) {
	svc, _, _ := newTestService(t)
	h := NewHTTPHandler(svc, allowAll, false)
	rec := postJSON(t, h, `{}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHTTPHandlerMethodAndJSON(t *testing.T) {
	svc, _, _ := newTestService(t)
	h := NewHTTPHandler(svc, allowAll, true)

	req := httptest.NewRequest(http.MethodGet, "/api/proactive/send", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("method status = %d allow = %q", rec.Code, rec.Header().Get("Allow"))
	}

	rec = postJSON(t, h, `{`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d", rec.Code)
	}

	rec = postJSON(t, h, `{"bot_id":"a"}{"bot_id":"b"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("multiple values status = %d", rec.Code)
	}
}

func TestHTTPHandlerBodyLimit(t *testing.T) {
	svc, _, _ := newTestService(t)
	h := NewHTTPHandler(svc, allowAll, true)

	body := `{"text":"` + strings.Repeat("a", int(MaxRequestBodyBytes)+1) + `"}`
	rec := postJSON(t, h, body)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
}

func TestHTTPHandlerErrorCodes(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))

	h := NewHTTPHandler(svc, allowAll, true)
	post := func(body string) *httptest.ResponseRecorder { return postJSON(t, h, body) }
	send := func(botID, targetID, tail string) *httptest.ResponseRecorder {
		body := `{"bot_id":"` + botID + `","target_id":"` + targetID + `","text":"hi"` + tail + `}`
		return post(body)
	}

	if rec := send("bot-a", "tgt_0000000000000000", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown target status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if rec := send("bot-missing", target.TargetID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown bot status = %d", rec.Code)
	}

	out.err = ErrTargetNotConnected
	if rec := send("bot-a", target.TargetID, ""); rec.Code != http.StatusConflict {
		t.Fatalf("not connected status = %d", rec.Code)
	}

	out.err = errors.New("boom")
	if rec := send("bot-a", target.TargetID, ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("delivery failed status = %d", rec.Code)
	}

	out.err = nil
	if rec := send("bot-a", target.TargetID, `,"format":"html"`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad format status = %d", rec.Code)
	}
	emptyText := `{"bot_id":"bot-a","target_id":"` + target.TargetID + `","text":""}`
	if rec := post(emptyText); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty text status = %d", rec.Code)
	}
}

func TestHTTPHandlerSuccessShape(t *testing.T) {
	svc, reg, _ := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))
	svc.SetSendReceiptFunc(func(ctx context.Context, msg bus.OutboundMessage) (DeliveryReceipt, error) {
		return DeliveryReceipt{MessageID: "m-123"}, nil
	})

	h := NewHTTPHandler(svc, allowAll, true)
	rec := postJSON(t, h, `{"bot_id":"bot-a","target_id":"`+target.TargetID+`","text":"hi","format":"markdown"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["ok"] != true || got["outcome"] != OutcomeSent || got["message_id"] != "m-123" {
		t.Fatalf("response = %+v", got)
	}
}

func TestTargetsHTTPCRUD(t *testing.T) {
	reg, _ := newTestRegistry(t, 2)
	h := NewTargetsHTTPHandler(reg, allowAll, true)

	call := func(method, target string, body string) *httptest.ResponseRecorder {
		var reader *strings.Reader
		if body == "" {
			reader = strings.NewReader("")
		} else {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, target, reader)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := call(http.MethodPost, "/api/proactive/targets",
		`{"bot_id":"bot-a","channel":"telegram_main","chat_id":"c1","chat_type":"direct","label":"L"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created targetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !IsValidTargetID(created.Target.TargetID) || created.Target.CreatedAt.IsZero() {
		t.Fatalf("created target = %+v", created.Target)
	}

	rec = call(http.MethodGet, "/api/proactive/targets", "")
	var listed targetsListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(listed.Targets) != 1 {
		t.Fatalf("list status=%d targets=%+v", rec.Code, listed.Targets)
	}

	updatedBody := `{"bot_id":"bot-a","target_id":"` + created.Target.TargetID +
		`","channel":"telegram_main","chat_id":"c2","label":"Renamed"}`
	rec = call(http.MethodPut, "/api/proactive/targets", updatedBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated targetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	identityChanged := updated.Target.TargetID != created.Target.TargetID
	if updated.Target.Label != "Renamed" || updated.Target.ChatID != "c2" || identityChanged {
		t.Fatalf("updated = %+v", updated.Target)
	}

	rec = call(http.MethodGet, "/api/proactive/targets?bot_id=other", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Targets) != 0 {
		t.Fatalf("filtered list = %+v", listed.Targets)
	}

	rec = call(http.MethodDelete, "/api/proactive/targets?bot_id=bot-a&target_id="+created.Target.TargetID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "/api/proactive/targets", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Targets) != 0 {
		t.Fatalf("targets remain after delete: %+v", listed.Targets)
	}
}

func TestTargetsHTTPAuthAndErrors(t *testing.T) {
	reg, _ := newTestRegistry(t, 1)
	h := NewTargetsHTTPHandler(reg, allowAll, true)

	req := httptest.NewRequest(http.MethodGet, "/api/proactive/targets", nil)
	rec := httptest.NewRecorder()
	NewTargetsHTTPHandler(reg, nil, true).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("nil auth status = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	NewTargetsHTTPHandler(reg, allowAll, false).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled status = %d", rec.Code)
	}

	rec = postJSON(t, h, `{"bot_id":"bot-a","channel":"telegram"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid target status = %d", rec.Code)
	}

	// Fill the registry to exercise the limit response.
	req = httptest.NewRequest(http.MethodPost, "/api/proactive/targets",
		strings.NewReader(`{"bot_id":"bot-a","channel":"telegram","chat_id":"c1"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first create status = %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/proactive/targets",
		strings.NewReader(`{"bot_id":"bot-b","channel":"telegram","chat_id":"c2"}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("limit status = %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/proactive/targets", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without ids status = %d", rec.Code)
	}
}

func TestTargetsHTTPDeleteWithBody(t *testing.T) {
	reg, _ := newTestRegistry(t, 0)
	target := mustCreate(t, reg, testTarget("bot-a"))
	h := NewTargetsHTTPHandler(reg, allowAll, true)

	req := httptest.NewRequest(http.MethodDelete, "/api/proactive/targets",
		strings.NewReader(`{"bot_id":"bot-a","target_id":"`+target.TargetID+`"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete body status = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := reg.Get("bot-a", target.TargetID); ok {
		t.Fatal("target still exists")
	}
}

func TestHTTPHandlerDoesNotReportNonConfirmedAsSent(t *testing.T) {
	for _, outcome := range []string{OutcomePartial, OutcomeUnknown} {
		t.Run(outcome, func(t *testing.T) {
			svc, reg, _ := newTestService(t)
			target := mustCreate(t, reg, testTarget("bot-a"))
			svc.SetSendReceiptFunc(func(context.Context, bus.OutboundMessage) (DeliveryReceipt, error) {
				return DeliveryReceipt{Outcome: outcome, MessageID: "m-1"}, nil
			})
			h := NewHTTPHandler(svc, allowAll, true)
			rec := postJSON(t, h, `{"bot_id":"bot-a","target_id":"`+target.TargetID+`","text":"hi"}`)
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got["ok"] != false || got["outcome"] != outcome || got["outcome"] == OutcomeSent {
				t.Fatalf("response = %+v", got)
			}
		})
	}
}

func TestHTTPHandlersDynamicDisable(t *testing.T) {
	svc, reg, out := newTestService(t)
	target := mustCreate(t, reg, testTarget("bot-a"))
	h := NewHTTPHandler(svc, allowAll, true)
	rec := postJSON(t, h, `{"bot_id":"bot-a","target_id":"`+target.TargetID+`","text":"hi"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("initial status = %d body=%s", rec.Code, rec.Body.String())
	}
	h.SetEnabled(false)
	rec = postJSON(t, h, `{"bot_id":"bot-a","target_id":"`+target.TargetID+`","text":"hi"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled status = %d body=%s", rec.Code, rec.Body.String())
	}
	if len(out.messages()) != 1 {
		t.Fatalf("messages = %d, want 1", len(out.messages()))
	}

	th := NewTargetsHTTPHandler(reg, allowAll, true)
	th.SetEnabled(false)
	req := httptest.NewRequest(http.MethodGet, "/api/proactive/targets", nil)
	trec := httptest.NewRecorder()
	th.ServeHTTP(trec, req)
	if trec.Code != http.StatusNotFound {
		t.Fatalf("targets disabled status = %d", trec.Code)
	}
}
