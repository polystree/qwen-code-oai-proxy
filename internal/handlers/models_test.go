package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

func TestModels_Success(t *testing.T) {
	// Setup mock with 2 models
	mock := &mockModelLister{
		resp: &qwen.ModelListResponse{
			Object: "list",
			Data: []qwen.ModelInfo{
				{ID: "qwen-turbo", Object: "model", Created: 1700000000, OwnedBy: "qwen"},
				{ID: "qwen-max", Object: "model", Created: 1700000001, OwnedBy: "qwen"},
			},
		},
	}

	// Create handler
	handler := Models(mock)

	// Create request
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/v1/models", http.NoBody)

	// Execute
	handler(w, r)

	// Verify status code
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Verify JSON response
	var got qwen.ModelListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	// Verify object
	if got.Object != "list" {
		t.Errorf("expected object='list', got '%s'", got.Object)
	}

	// Verify data length
	if len(got.Data) != 2 {
		t.Errorf("expected 2 models, got %d", len(got.Data))
	}

	// Verify first model
	if got.Data[0].ID != "qwen-turbo" {
		t.Errorf("expected first model ID='qwen-turbo', got '%s'", got.Data[0].ID)
	}
	if got.Data[0].OwnedBy != "qwen" {
		t.Errorf("expected first model OwnedBy='qwen', got '%s'", got.Data[0].OwnedBy)
	}

	// Verify second model
	if got.Data[1].ID != "qwen-max" {
		t.Errorf("expected second model ID='qwen-max', got '%s'", got.Data[1].ID)
	}
}

func TestModels_EmptyList(t *testing.T) {
	// Setup mock with empty Data slice
	mock := &mockModelLister{
		resp: &qwen.ModelListResponse{
			Object: "list",
			Data:   []qwen.ModelInfo{},
		},
	}

	// Create handler
	handler := Models(mock)

	// Create request
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/v1/models", http.NoBody)

	// Execute
	handler(w, r)

	// Verify status code
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Verify JSON response
	var got qwen.ModelListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	// Verify object
	if got.Object != "list" {
		t.Errorf("expected object='list', got '%s'", got.Object)
	}

	// Verify empty data
	if got.Data == nil {
		t.Error("expected Data to be empty slice, got nil")
	}
	if len(got.Data) != 0 {
		t.Errorf("expected 0 models, got %d", len(got.Data))
	}
}

func TestModels_NilResponse(t *testing.T) {
	// Setup mock with nil response
	mock := &mockModelLister{
		resp: nil,
	}

	// Create handler
	handler := Models(mock)

	// Create request
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/v1/models", http.NoBody)

	// Execute
	handler(w, r)

	// Verify status code - should still be 200
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Verify JSON response - should be null
	var got qwen.ModelListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		// If unmarshal fails, check if it's literally "null"
		if w.Body.String() == "null" {
			// Expected behavior - nil response becomes JSON null
			return
		}
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	// If unmarshal succeeded, got should have zero values (empty response)
	if got.Object != "" || got.Data != nil {
		t.Errorf("expected null/empty response, got %+v", got)
	}
}
