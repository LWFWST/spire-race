package steamrelay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	MaxClockSkew = 90 * time.Second
	MaxFormBytes = 64 * 1024
)

type VerifyRequest struct {
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Form      string `json:"form"`
	Signature string `json:"signature"`
}

type VerifyResponse struct {
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Valid     bool   `json:"valid"`
	Error     string `json:"error,omitempty"`
	Signature string `json:"signature"`
}

func NewRequest(form, nonce string, now time.Time, secret []byte) VerifyRequest {
	request := VerifyRequest{Timestamp: now.Unix(), Nonce: nonce, Form: form}
	request.Signature = sign(secret, requestPayload(request))
	return request
}

func ValidateRequest(request VerifyRequest, now time.Time, secret []byte) error {
	if len(secret) < 32 {
		return errors.New("relay secret is too short")
	}
	if request.Nonce == "" || len(request.Nonce) > 128 {
		return errors.New("invalid relay nonce")
	}
	if len(request.Form) == 0 || len(request.Form) > MaxFormBytes {
		return errors.New("invalid Steam verification payload size")
	}
	if !withinSkew(request.Timestamp, now) {
		return errors.New("expired relay request")
	}
	if !validSignature(secret, requestPayload(request), request.Signature) {
		return errors.New("invalid relay request signature")
	}
	return nil
}

func NewResponse(nonce string, valid bool, message string, now time.Time, secret []byte) VerifyResponse {
	response := VerifyResponse{Timestamp: now.Unix(), Nonce: nonce, Valid: valid, Error: message}
	response.Signature = sign(secret, responsePayload(response))
	return response
}

func ValidateResponse(response VerifyResponse, expectedNonce string, now time.Time, secret []byte) error {
	if len(secret) < 32 {
		return errors.New("relay secret is too short")
	}
	if response.Nonce == "" || !hmac.Equal([]byte(response.Nonce), []byte(expectedNonce)) {
		return errors.New("relay response nonce mismatch")
	}
	if !withinSkew(response.Timestamp, now) {
		return errors.New("expired relay response")
	}
	if !validSignature(secret, responsePayload(response), response.Signature) {
		return errors.New("invalid relay response signature")
	}
	return nil
}

func requestPayload(request VerifyRequest) string {
	digest := sha256.Sum256([]byte(request.Form))
	return "steam-verify-request-v1\n" + strconv.FormatInt(request.Timestamp, 10) + "\n" + request.Nonce + "\n" + fmt.Sprintf("%x", digest)
}

func responsePayload(response VerifyResponse) string {
	errorDigest := sha256.Sum256([]byte(response.Error))
	return "steam-verify-response-v1\n" + strconv.FormatInt(response.Timestamp, 10) + "\n" + response.Nonce + "\n" + strconv.FormatBool(response.Valid) + "\n" + fmt.Sprintf("%x", errorDigest)
}

func sign(secret []byte, payload string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func validSignature(secret []byte, payload, provided string) bool {
	expected := sign(secret, payload)
	return hmac.Equal([]byte(expected), []byte(provided))
}

func withinSkew(timestamp int64, now time.Time) bool {
	difference := now.Unix() - timestamp
	if difference < 0 {
		difference = -difference
	}
	return time.Duration(difference)*time.Second <= MaxClockSkew
}
