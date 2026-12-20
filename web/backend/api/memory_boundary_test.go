package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/sipeed/picoclaw/pkg/memstore"
)

func TestMemoryAPIBoundaryProposalSettingsAndReject(t *testing.T) {
	h, _ := newMemoryTestHandler(t)
	mux := http.NewServeMux()
	h.registerMemoryRoutes(mux)

	rec := doJSON(t, mux, http.MethodGet, "/api/memory/settings", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings status = %d: %s", rec.Code, rec.Body.String())
	}
	var settings struct {
		AvailableWebChannels []string `json:"available_web_channels"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.AvailableWebChannels) != 1 || settings.AvailableWebChannels[0] != "pico" {
		t.Fatalf("available_web_channels = %#v", settings.AvailableWebChannels)
	}

	store, cfg, err := h.memoryStore()
	if err != nil {
		t.Fatal(err)
	}
	svc := memstore.NewMemoryService(store, memoryConfigFrom(cfg))
	plan, err := svc.ProposeBoundaryChange(context.Background(), memstore.MemoryContext{
		DomainID: memstore.DomainLegacyUnassigned, ChatKind: memstore.ChatKindPrivate,
		Channel: "pico", ChannelType: "pico", Purpose: memstore.PurposeChat,
	}, "", memstore.AddInput{Text: "待拒绝的边界", Layer: memstore.LayerBoundary})
	if err != nil {
		t.Fatal(err)
	}

	rec = doJSON(t, mux, http.MethodPost, "/api/memory/plans/"+plan.PlanID+"/reject", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reject status = %d: %s", rec.Code, rec.Body.String())
	}
	var rejected memstore.ChangePlan
	if err := json.Unmarshal(rec.Body.Bytes(), &rejected); err != nil {
		t.Fatal(err)
	}
	if rejected.Status != "rejected" {
		t.Fatalf("rejected plan status = %s", rejected.Status)
	}
}
