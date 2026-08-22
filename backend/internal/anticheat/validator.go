package anticheat

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"spirerace/backend/internal/domain"
)

type Validator struct {
	gameVersion string
	gameHashes  map[string]struct{}
	pckHashes   map[string]struct{}
	modHashes   map[string]struct{}
	mu          sync.RWMutex
	cosmeticDLL map[string]struct{}
	patchOwners map[string]struct{}
	deviceKeys  map[string]*ecdsa.PublicKey
	certified   map[string]bool
}

func New(gameVersion string, gameHashes, pckHashes, modHashes map[string]struct{}) *Validator {
	return &Validator{
		gameVersion: gameVersion, gameHashes: gameHashes, pckHashes: pckHashes, modHashes: modHashes,
		cosmeticDLL: map[string]struct{}{"spire_race": {}},
		patchOwners: map[string]struct{}{"stsrace.spire_race": {}, "spire_race": {}},
		deviceKeys:  make(map[string]*ecdsa.PublicKey), certified: make(map[string]bool),
	}
}

func (validator *Validator) EvaluatePlayer(playerID string, report domain.IntegrityReport) domain.IntegrityDecision {
	decision := validator.Evaluate(report)
	der, err := base64.StdEncoding.DecodeString(report.DevicePublicKey)
	if err != nil {
		decision.Reasons = append(decision.Reasons, "invalid_device_key")
		decision.RiskScore += 100
	}
	parsed, parseErr := x509.ParsePKIXPublicKey(der)
	key, ok := parsed.(*ecdsa.PublicKey)
	if parseErr != nil || !ok {
		decision.Reasons = append(decision.Reasons, "invalid_device_key")
		decision.RiskScore += 100
	}
	decision.Certified = decision.RiskScore < 100
	validator.mu.Lock()
	defer validator.mu.Unlock()
	validator.certified[playerID] = decision.Certified
	if decision.Certified {
		validator.deviceKeys[playerID] = key
	} else {
		delete(validator.deviceKeys, playerID)
	}
	return decision
}

func (validator *Validator) IsCertified(playerID string) bool {
	validator.mu.RLock()
	defer validator.mu.RUnlock()
	return validator.certified[playerID]
}

func (validator *Validator) ApproveCosmetic(id string) {
	validator.mu.Lock()
	defer validator.mu.Unlock()
	normalized := strings.ToLower(strings.TrimSpace(id))
	validator.cosmeticDLL[normalized] = struct{}{}
	validator.patchOwners[normalized] = struct{}{}
}

func (validator *Validator) Evaluate(report domain.IntegrityReport) domain.IntegrityDecision {
	decision := domain.IntegrityDecision{Certified: true}
	if strings.TrimPrefix(strings.ToLower(report.GameVersion), "v") != strings.TrimPrefix(strings.ToLower(validator.gameVersion), "v") {
		decision.Reasons = append(decision.Reasons, "unsupported_game_version")
		decision.RiskScore += 100
	}
	if len(validator.gameHashes) > 0 {
		if _, ok := validator.gameHashes[strings.ToLower(report.GameSHA256)]; !ok {
			decision.Reasons = append(decision.Reasons, "game_binary_hash_mismatch")
			decision.RiskScore += 100
		}
	}
	if len(validator.pckHashes) > 0 {
		if _, ok := validator.pckHashes[strings.ToLower(report.PckSHA256)]; !ok {
			decision.Reasons = append(decision.Reasons, "game_pck_hash_mismatch")
			decision.RiskScore += 100
		}
	}
	if len(validator.modHashes) > 0 {
		if _, ok := validator.modHashes[strings.ToLower(report.ModSHA256)]; !ok {
			decision.Reasons = append(decision.Reasons, "platform_mod_hash_mismatch")
			decision.RiskScore += 100
		}
	}
	for name, hash := range report.NativeModules {
		if strings.TrimSpace(name) == "" || len(strings.TrimSpace(hash)) != 64 {
			decision.Reasons = append(decision.Reasons, "invalid_native_module_evidence")
			decision.RiskScore += 25
			break
		}
	}
	if strings.TrimSpace(report.DevicePublicKey) == "" {
		decision.Reasons = append(decision.Reasons, "missing_device_key")
		decision.RiskScore += 25
	}
	validator.mu.RLock()
	for _, assembly := range report.LoadedAssemblies {
		assembly = strings.ToLower(strings.TrimSpace(assembly))
		if assembly == "" {
			continue
		}
		if _, ok := validator.cosmeticDLL[assembly]; !ok {
			decision.Reasons = append(decision.Reasons, "unapproved_mod:"+assembly)
			decision.RiskScore += 100
		}
	}
	for _, owner := range report.HarmonyPatchOwner {
		owner = strings.ToLower(strings.TrimSpace(owner))
		if owner == "" {
			continue
		}
		if _, ok := validator.patchOwners[owner]; !ok {
			decision.Reasons = append(decision.Reasons, "unknown_patch_owner:"+owner)
			decision.RiskScore += 100
		}
	}
	validator.mu.RUnlock()
	decision.Certified = decision.RiskScore < 100
	return decision
}

// ValidateTelemetry verifies ordering, cross-batch linkage and the device ECDSA signature.
func (validator *Validator) ValidateTelemetry(playerID string, events []domain.TelemetryEvent, expectedSequence uint64, previous string) error {
	if len(events) == 0 {
		return nil
	}
	validator.mu.RLock()
	key := validator.deviceKeys[playerID]
	validator.mu.RUnlock()
	if key == nil {
		return errors.New("device key has not been certified")
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Sequence < events[j].Sequence })
	for _, event := range events {
		if event.Sequence != expectedSequence {
			return fmt.Errorf("telemetry sequence gap at %d", expectedSequence)
		}
		if event.PreviousHash != previous {
			return fmt.Errorf("telemetry previous_hash mismatch at %d", event.Sequence)
		}
		canonical, err := canonicalEvent(event)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(canonical)
		actual := hex.EncodeToString(hash[:])
		if !strings.EqualFold(actual, event.Hash) {
			return fmt.Errorf("telemetry hash mismatch at %d", event.Sequence)
		}
		signature, err := base64.StdEncoding.DecodeString(event.Signature)
		if err != nil || !ecdsa.VerifyASN1(key, hash[:], signature) {
			return fmt.Errorf("telemetry signature mismatch at %d", event.Sequence)
		}
		previous = event.Hash
		expectedSequence++
	}
	return nil
}

func canonicalEvent(event domain.TelemetryEvent) ([]byte, error) {
	payload := struct {
		MatchID      string         `json:"match_id"`
		TeamID       string         `json:"team_id"`
		Sequence     uint64         `json:"sequence"`
		ClientUnixMS int64          `json:"client_unix_ms"`
		Type         string         `json:"event_type"`
		Payload      map[string]any `json:"payload"`
		PreviousHash string         `json:"previous_hash"`
	}{event.MatchID, event.TeamID, event.Sequence, event.ClientUnixMS, event.Type, event.Payload, event.PreviousHash}
	return json.Marshal(payload)
}
