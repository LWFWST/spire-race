package anticheat

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"spirerace/backend/internal/domain"
)

func TestIntegrityAllowlist(t *testing.T) {
	v := New("0.111.0", map[string]struct{}{"abc": {}}, nil, nil)
	report := domain.IntegrityReport{GameVersion: "v0.111.0", GameSHA256: "ABC", LoadedAssemblies: []string{"spire_race"}, HarmonyPatchOwner: []string{"stsrace.spire_race"}, DevicePublicKey: "key"}
	if decision := v.Evaluate(report); !decision.Certified {
		t.Fatalf("known build rejected: %+v", decision)
	}
	report.LoadedAssemblies = append(report.LoadedAssemblies, "gameplay_cheat")
	if decision := v.Evaluate(report); decision.Certified {
		t.Fatal("unknown gameplay mod was certified")
	}
}

func TestTelemetryHashChain(t *testing.T) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	events := []domain.TelemetryEvent{
		{MatchID: "m", TeamID: "a", Sequence: 1, ClientUnixMS: 1, Type: "run_started", Payload: map[string]any{"floor": float64(0)}, PreviousHash: ""},
		{MatchID: "m", TeamID: "a", Sequence: 2, ClientUnixMS: 2, Type: "room_entered", Payload: map[string]any{"floor": float64(1)}},
	}
	for i := range events {
		if i > 0 {
			events[i].PreviousHash = events[i-1].Hash
		}
		canonical, err := canonicalEvent(events[i])
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(canonical)
		events[i].Hash = hex.EncodeToString(hash[:])
		signature, err := ecdsa.SignASN1(rand.Reader, privateKey, hash[:])
		if err != nil {
			t.Fatal(err)
		}
		events[i].Signature = base64.StdEncoding.EncodeToString(signature)
	}
	v := New("0.111.0", nil, nil, nil)
	decision := v.EvaluatePlayer("p", domain.IntegrityReport{GameVersion: "0.111.0", GameSHA256: "", DevicePublicKey: base64.StdEncoding.EncodeToString(publicDER)})
	if !decision.Certified {
		t.Fatalf("device certification failed: %+v", decision)
	}
	if err := v.ValidateTelemetry("p", events, 1, ""); err != nil {
		t.Fatalf("valid chain rejected: %v", err)
	}
	if err := v.ValidateTelemetry("p", events[1:], 2, events[0].Hash); err != nil {
		t.Fatalf("valid cross-batch continuation rejected: %v", err)
	}
	if err := v.ValidateTelemetry("p", events[1:], 3, events[0].Hash); err == nil {
		t.Fatal("wrong cross-batch sequence accepted")
	}
	events[1].Payload["floor"] = float64(20)
	if err := v.ValidateTelemetry("p", events, 1, ""); err == nil {
		t.Fatal("tampered payload accepted")
	}
}
