package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContainsDotDot(t *testing.T) {
	tests := []struct {
		path     string
		expected bool
	}{
		{"safe/path/module.wasm", false},
		{"../etc/passwd", true},
		{"module.wasm", false},
	}

	for _, test := range tests {
		result := containsDotDot(test.path)
		if result != test.expected {
			t.Errorf("containsDotDot(%q) = %v; expected %v", test.path, result, test.expected)
		}
	}
}

func TestExecuteHandlerMethodNotAllowed(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "/execute", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(executeHandler)
	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusMethodNotAllowed {
		t.Errorf("handler returned wrong status code: got %v want %v", status, http.StatusMethodNotAllowed)
	}
}

func TestExecuteHandlerInvalidJSON(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "/execute", bytes.NewBuffer([]byte("invalid json")))
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(executeHandler)
	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusBadRequest {
		t.Errorf("handler returned wrong status code: got %v want %v", status, http.StatusBadRequest)
	}
}

func TestExecuteHandlerInvalidPathTraversal(t *testing.T) {
	execReq := ExecuteRequest{
		ModulePath:   "../malicious.wasm",
		FunctionName: "process_input",
		Input:        "test",
	}
	body, _ := json.Marshal(execReq)

	req, err := http.NewRequest(http.MethodPost, "/execute", bytes.NewBuffer(body))
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(executeHandler)
	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusBadRequest {
		t.Errorf("handler returned wrong status code for path traversal: got %v want %v", status, http.StatusBadRequest)
	}
}
