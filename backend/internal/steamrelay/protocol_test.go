package steamrelay

import (
	"strings"
	"testing"
	"time"
)

func TestSignedRoundTrip(t *testing.T) {
	secret := []byte(strings.Repeat("s", 48))
	now := time.Unix(1_800_000_000, 0).UTC()
	request := NewRequest("openid.mode=check_authentication", "nonce-1", now, secret)
	if err := ValidateRequest(request, now.Add(10*time.Second), secret); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	response := NewResponse(request.Nonce, true, "", now, secret)
	if err := ValidateResponse(response, request.Nonce, now.Add(10*time.Second), secret); err != nil {
		t.Fatalf("valid response rejected: %v", err)
	}
}

func TestTamperingAndReplayWindowAreRejected(t *testing.T) {
	secret := []byte(strings.Repeat("s", 48))
	now := time.Unix(1_800_000_000, 0).UTC()
	request := NewRequest("openid.mode=check_authentication", "nonce-1", now, secret)
	request.Form += "&openid.claimed_id=forged"
	if err := ValidateRequest(request, now, secret); err == nil {
		t.Fatal("tampered request was accepted")
	}
	request = NewRequest("openid.mode=check_authentication", "nonce-1", now, secret)
	if err := ValidateRequest(request, now.Add(2*time.Minute), secret); err == nil {
		t.Fatal("expired request was accepted")
	}
	response := NewResponse("nonce-1", true, "", now, secret)
	if err := ValidateResponse(response, "nonce-2", now, secret); err == nil {
		t.Fatal("response with wrong nonce was accepted")
	}
}
