package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/steamrelay"
	"spirerace/backend/internal/store"
)

type playerStore interface {
	PutPlayer(domain.Player)
	Player(string) (domain.Player, error)
	PlayerBySteamID(string) (domain.Player, error)
}

type DeviceSession struct {
	State       string
	DeviceCode  string
	CreatedAt   time.Time
	CompletedAt time.Time
	PlayerID    string
}

type Service struct {
	secret    []byte
	publicURL string
	players   playerStore
	client    *http.Client
	relayURL  string
	relayKey  []byte
	mu        sync.Mutex
	devices   map[string]*DeviceSession
}

type TokenClaims struct {
	PlayerID string `json:"sub"`
	Expires  int64  `json:"exp"`
	Nonce    string `json:"nonce"`
	Kind     string `json:"kind"`
}

func New(secret, publicURL string, players playerStore) *Service {
	return &Service{
		secret: []byte(secret), publicURL: strings.TrimRight(publicURL, "/"), players: players,
		client: &http.Client{Timeout: 20 * time.Second}, devices: make(map[string]*DeviceSession),
	}
}

func (service *Service) ConfigureSteamRelay(relayURL, secret string) {
	service.relayURL = strings.TrimRight(strings.TrimSpace(relayURL), "/")
	service.relayKey = []byte(strings.TrimSpace(secret))
}

func (service *Service) DevSession(displayName string) (domain.Player, string, string) {
	return service.DevSessionForKey(displayName, "")
}

func (service *Service) DevSessionForKey(displayName, localKey string) (domain.Player, string, string) {
	if strings.TrimSpace(displayName) == "" {
		displayName = "本地攀塔者"
	}
	playerID := "dev_" + randomHex(8)
	if strings.TrimSpace(localKey) != "" {
		digest := sha256.Sum256([]byte(strings.TrimSpace(localKey)))
		playerID = "dev_" + hex.EncodeToString(digest[:8])
	}
	player, err := service.players.Player(playerID)
	if err != nil {
		player = domain.Player{ID: playerID, DisplayName: displayName, CreatedAt: time.Now().UTC()}
	} else {
		player.DisplayName = displayName
	}
	service.players.PutPlayer(player)
	access, _ := service.issue(player.ID, 15*time.Minute, "access")
	refresh, _ := service.issue(player.ID, 30*24*time.Hour, "refresh")
	return player, access, refresh
}

func (service *Service) BeginSteam() (DeviceSession, string) {
	session := DeviceSession{State: randomHex(24), DeviceCode: randomHex(16), CreatedAt: time.Now().UTC()}
	service.mu.Lock()
	service.devices[session.DeviceCode] = &session
	service.mu.Unlock()
	return session, service.publicURL + "/v1/auth/steam/login?state=" + url.QueryEscape(session.State)
}

func (service *Service) SteamRedirect(state string) (string, error) {
	if !service.hasState(state) {
		return "", errors.New("unknown or expired authentication state")
	}
	returnTo := service.publicURL + "/v1/auth/steam/callback?state=" + url.QueryEscape(state)
	query := url.Values{
		"openid.ns":         {"http://specs.openid.net/auth/2.0"},
		"openid.mode":       {"checkid_setup"},
		"openid.return_to":  {returnTo},
		"openid.realm":      {service.publicURL + "/"},
		"openid.identity":   {"http://specs.openid.net/auth/2.0/identifier_select"},
		"openid.claimed_id": {"http://specs.openid.net/auth/2.0/identifier_select"},
	}
	return "https://steamcommunity.com/openid/login?" + query.Encode(), nil
}

func (service *Service) CompleteSteam(ctx context.Context, state string, values url.Values) (domain.Player, error) {
	if !service.hasState(state) {
		return domain.Player{}, errors.New("unknown or expired authentication state")
	}
	verification := cloneValues(values)
	verification.Set("openid.mode", "check_authentication")
	valid, err := service.verifySteam(ctx, verification.Encode())
	if err != nil {
		return domain.Player{}, err
	}
	if !valid {
		return domain.Player{}, errors.New("Steam rejected OpenID assertion")
	}
	claimed := values.Get("openid.claimed_id")
	const prefix = "https://steamcommunity.com/openid/id/"
	if !strings.HasPrefix(claimed, prefix) {
		return domain.Player{}, errors.New("invalid Steam claimed_id")
	}
	steamID := strings.TrimPrefix(claimed, prefix)
	if steamID == "" || strings.ContainsAny(steamID, "/?#") {
		return domain.Player{}, errors.New("invalid Steam ID")
	}
	player, err := service.players.PlayerBySteamID(steamID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return domain.Player{}, err
		}
		player = domain.Player{ID: "steam_" + steamID, SteamID: steamID, DisplayName: "Steam " + steamID[len(steamID)-min(6, len(steamID)):], CreatedAt: time.Now().UTC()}
		service.players.PutPlayer(player)
	}
	service.mu.Lock()
	for _, session := range service.devices {
		if session.State == state {
			session.PlayerID = player.ID
			session.CompletedAt = time.Now().UTC()
		}
	}
	service.mu.Unlock()
	return player, nil
}

func (service *Service) verifySteam(ctx context.Context, encodedForm string) (bool, error) {
	if service.relayURL != "" {
		if len(service.relayKey) < 32 {
			return false, errors.New("Steam verification relay is misconfigured")
		}
		nonce := randomHex(16)
		payload := steamrelay.NewRequest(encodedForm, nonce, time.Now().UTC(), service.relayKey)
		body, err := json.Marshal(payload)
		if err != nil {
			return false, err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, service.relayURL+"/verify", strings.NewReader(string(body)))
		if err != nil {
			return false, err
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := service.client.Do(request)
		if err != nil {
			return false, fmt.Errorf("Steam verification relay unavailable: %w", err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(response.Body, 32*1024))
		if err != nil {
			return false, err
		}
		var result steamrelay.VerifyResponse
		if err = json.Unmarshal(raw, &result); err != nil {
			return false, errors.New("invalid Steam verification relay response")
		}
		if err = steamrelay.ValidateResponse(result, nonce, time.Now().UTC(), service.relayKey); err != nil {
			return false, err
		}
		if response.StatusCode != http.StatusOK {
			if result.Error == "" {
				result.Error = "Steam verification failed"
			}
			return false, errors.New(result.Error)
		}
		return result.Valid, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://steamcommunity.com/openid/login", strings.NewReader(encodedForm))
	if err != nil {
		return false, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := service.client.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 32*1024))
	if err != nil {
		return false, err
	}
	return response.StatusCode == http.StatusOK && openIDValid(string(body)), nil
}

func openIDValid(body string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "is_valid:true" {
			return true
		}
	}
	return false
}

func (service *Service) Poll(deviceCode string) (domain.Player, string, string, bool, error) {
	service.mu.Lock()
	session, ok := service.devices[deviceCode]
	if !ok || time.Since(session.CreatedAt) > 10*time.Minute {
		service.mu.Unlock()
		return domain.Player{}, "", "", false, errors.New("unknown or expired device code")
	}
	playerID := session.PlayerID
	if playerID != "" {
		delete(service.devices, deviceCode)
	}
	service.mu.Unlock()
	if playerID == "" {
		return domain.Player{}, "", "", false, nil
	}
	player, err := service.players.Player(playerID)
	if err != nil {
		return domain.Player{}, "", "", false, err
	}
	access, _ := service.issue(player.ID, 15*time.Minute, "access")
	refresh, _ := service.issue(player.ID, 30*24*time.Hour, "refresh")
	return player, access, refresh, true, nil
}

func (service *Service) issue(playerID string, duration time.Duration, kind string) (string, error) {
	claims := TokenClaims{PlayerID: playerID, Expires: time.Now().Add(duration).Unix(), Nonce: randomHex(8), Kind: kind}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	signature := service.sign(encoded)
	return encoded + "." + signature, nil
}

func (service *Service) Verify(token string) (TokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || !hmac.Equal([]byte(service.sign(parts[0])), []byte(parts[1])) {
		return TokenClaims{}, errors.New("invalid token signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return TokenClaims{}, errors.New("invalid token encoding")
	}
	var claims TokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return TokenClaims{}, errors.New("invalid token payload")
	}
	if claims.PlayerID == "" || time.Now().Unix() >= claims.Expires {
		return TokenClaims{}, errors.New("expired token")
	}
	return claims, nil
}

func (service *Service) Refresh(refreshToken string) (string, error) {
	claims, err := service.Verify(refreshToken)
	if err != nil {
		return "", err
	}
	if claims.Kind != "refresh" {
		return "", errors.New("token is not a refresh token")
	}
	return service.issue(claims.PlayerID, 15*time.Minute, "access")
}

func (service *Service) sign(payload string) string {
	mac := hmac.New(sha256.New, service.secret)
	_, _ = mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (service *Service) hasState(state string) bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	for _, session := range service.devices {
		if session.State == state && time.Since(session.CreatedAt) <= 10*time.Minute {
			return true
		}
	}
	return false
}

func cloneValues(values url.Values) url.Values {
	result := make(url.Values, len(values))
	for key, items := range values {
		result[key] = append([]string(nil), items...)
	}
	return result
}

func randomHex(bytes int) string {
	value := make([]byte, bytes)
	if _, err := rand.Read(value); err != nil {
		panic(fmt.Sprintf("secure random source unavailable: %v", err))
	}
	return hex.EncodeToString(value)
}
