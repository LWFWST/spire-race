package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"spirerace/backend/internal/steamrelay"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestVerifyAndReplayProtection(t *testing.T) {
	secret := []byte(strings.Repeat("r", 48))
	relay := &relayServer{
		secret: secret,
		seen:   make(map[string]time.Time),
		client: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.URL.String() != "https://steamcommunity.com/openid/login" {
				t.Fatalf("unexpected upstream: %s", request.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ns:http://specs.openid.net/auth/2.0\nis_valid:true\n")), Header: make(http.Header)}, nil
		})},
	}
	payload := steamrelay.NewRequest("openid.mode=check_authentication", "test-nonce", time.Now().UTC(), secret)
	body, _ := json.Marshal(payload)

	response := httptest.NewRecorder()
	relay.verify(response, httptest.NewRequest(http.MethodPost, "/verify", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var result steamrelay.VerifyResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Valid {
		t.Fatal("valid Steam response was rejected")
	}
	if err := steamrelay.ValidateResponse(result, payload.Nonce, time.Now().UTC(), secret); err != nil {
		t.Fatalf("relay response signature invalid: %v", err)
	}

	replay := httptest.NewRecorder()
	relay.verify(replay, httptest.NewRequest(http.MethodPost, "/verify", bytes.NewReader(body)))
	if replay.Code != http.StatusConflict {
		t.Fatalf("replay status = %d, want %d", replay.Code, http.StatusConflict)
	}
}
