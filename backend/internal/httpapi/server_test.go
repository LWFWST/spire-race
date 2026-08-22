package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"spirerace/backend/internal/anticheat"
	"spirerace/backend/internal/auth"
	"spirerace/backend/internal/config"
	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/matchmaking"
	"spirerace/backend/internal/rating"
	"spirerace/backend/internal/realtime"
	"spirerace/backend/internal/store"
)

func newTestServer() (*Server, *auth.Service, *matchmaking.Service) {
	repository := store.NewMemory()
	hub := realtime.NewHub()
	cfg := config.Config{DevAuth: true, TokenSecret: "test-secret", AdminToken: "admin", PublicURL: "http://example.test"}
	authService := auth.New(cfg.TokenSecret, cfg.PublicURL, repository)
	matcher := matchmaking.New(repository, hub)
	return New(cfg, repository, authService, matcher, rating.New(repository), hub, anticheat.New("0.111.0", map[string]struct{}{"known": {}}, nil, nil)), authService, matcher
}

func request(t *testing.T, handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func TestQueueMatchAndHistoryFlow(t *testing.T) {
	server, authService, matcher := newTestServer()
	_, tokenA, _ := authService.DevSession("A")
	_, tokenB, _ := authService.DevSession("B")
	body := domain.QueueRequest{Mode: domain.ModeRanked, TeamSize: 1, HeroID: domain.HeroIronclad, PingMS: 30}
	for _, token := range []string{tokenA, tokenB} {
		response := request(t, server.Handler(), http.MethodPost, "/v1/queue", token, body)
		if response.Code != http.StatusAccepted {
			t.Fatalf("queue status=%d body=%s", response.Code, response.Body.String())
		}
	}
	if matches := matcher.Tick(); len(matches) != 1 {
		t.Fatalf("matches=%d want 1", len(matches))
	}
	response := request(t, server.Handler(), http.MethodGet, "/v1/matches/history", tokenA, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("history status=%d", response.Code)
	}
	var history []domain.Match
	if err := json.Unmarshal(response.Body.Bytes(), &history); err != nil || len(history) != 1 {
		t.Fatalf("history=%s err=%v", response.Body.String(), err)
	}
}

func TestCustomRoomStartAndIntegrityRejection(t *testing.T) {
	server, authService, _ := newTestServer()
	playerA, tokenA, _ := authService.DevSession("A")
	_, tokenB, _ := authService.DevSession("B")
	rules := domain.RuleSet{Ascension: 7, CombatSL: 2, RoomSL: 2, RetryEnabled: true, DurationSeconds: 3600}
	created := request(t, server.Handler(), http.MethodPost, "/v1/rooms", tokenA, map[string]any{"name": "test", "team_size": 1, "rules": rules})
	if created.Code != http.StatusCreated {
		t.Fatalf("create room: %s", created.Body.String())
	}
	var room domain.Room
	if err := json.Unmarshal(created.Body.Bytes(), &room); err != nil {
		t.Fatal(err)
	}
	if room.OwnerID != playerA.ID || room.Rules.Seed == "" {
		t.Fatalf("bad room: %+v", room)
	}
	joined := request(t, server.Handler(), http.MethodPost, "/v1/rooms/join", tokenB, map[string]string{"code": room.Code})
	if joined.Code != http.StatusOK {
		t.Fatalf("join room: %s", joined.Body.String())
	}
	ready := request(t, server.Handler(), http.MethodPost, "/v1/rooms/"+room.ID+"/ready", tokenB, map[string]bool{"ready": true})
	if ready.Code != http.StatusOK {
		t.Fatalf("ready room: %s", ready.Body.String())
	}
	started := request(t, server.Handler(), http.MethodPost, "/v1/rooms/"+room.ID+"/start", tokenA, map[string]any{})
	if started.Code != http.StatusCreated {
		t.Fatalf("start room: status=%d body=%s", started.Code, started.Body.String())
	}
	report := domain.IntegrityReport{GameVersion: "0.111.0", GameSHA256: "known", DevicePublicKey: "key", LoadedAssemblies: []string{"spire_race", "cheat_mod"}}
	decision := request(t, server.Handler(), http.MethodPost, "/v1/integrity/report", tokenA, report)
	if decision.Code != http.StatusForbidden {
		t.Fatalf("unknown mod integrity status=%d", decision.Code)
	}
}

func TestStrictJSONRejectsUnknownFields(t *testing.T) {
	server, authService, _ := newTestServer()
	_, token, _ := authService.DevSession("A")
	response := request(t, server.Handler(), http.MethodPost, "/v1/queue", token, map[string]any{"mode": "casual", "team_size": 1, "hero_id": "ironclad", "ping_ms": 10, "unexpected": true})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestReadySchedulesOneUnifiedStart(t *testing.T) {
	server, authService, _ := newTestServer()
	playerA, tokenA, _ := authService.DevSession("A")
	playerB, tokenB, _ := authService.DevSession("B")
	now := time.Now().UTC()
	match := domain.Match{ID: "ready-match", Mode: domain.ModeRanked, TeamSize: 1, CreatedAt: now, StartAt: now.Add(10 * time.Minute), Teams: [2]domain.Team{{ID: "a", PlayerIDs: []string{playerA.ID}}, {ID: "b", PlayerIDs: []string{playerB.ID}}}}
	server.store.PutMatch(match)
	first := request(t, server.Handler(), http.MethodPost, "/v1/matches/ready-match/ready", tokenA, map[string]any{})
	if first.Code != http.StatusAccepted {
		t.Fatalf("first ready status=%d body=%s", first.Code, first.Body.String())
	}
	second := request(t, server.Handler(), http.MethodPost, "/v1/matches/ready-match/ready", tokenB, map[string]any{})
	if second.Code != http.StatusOK {
		t.Fatalf("second ready status=%d body=%s", second.Code, second.Body.String())
	}
	stored, err := server.store.Match(match.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.StartScheduled || stored.StartAt.Before(time.Now().UTC().Add(8*time.Second)) || stored.StartAt.After(time.Now().UTC().Add(12*time.Second)) {
		t.Fatalf("bad unified start: %+v", stored)
	}
	original := stored.StartAt
	duplicate := request(t, server.Handler(), http.MethodPost, "/v1/matches/ready-match/ready", tokenA, map[string]any{})
	if duplicate.Code != http.StatusOK {
		t.Fatalf("duplicate ready status=%d", duplicate.Code)
	}
	stored, _ = server.store.Match(match.ID)
	if !stored.StartAt.Equal(original) {
		t.Fatal("duplicate ready rescheduled the match")
	}
}

func TestOfficialSaveQuitSLIsImmediateAndHostOnly(t *testing.T) {
	server, authService, _ := newTestServer()
	playerA, tokenA, _ := authService.DevSession("A")
	playerB, _, _ := authService.DevSession("B")
	playerC, tokenC, _ := authService.DevSession("C")
	match := domain.Match{ID: "official-sl", TeamSize: 2, Teams: [2]domain.Team{
		{ID: "a", PlayerIDs: []string{playerA.ID, playerC.ID}, Progress: domain.TeamProgress{TeamID: "a", CombatSLRemaining: 1, RoomSLRemaining: 1}},
		{ID: "b", PlayerIDs: []string{playerB.ID}, Progress: domain.TeamProgress{TeamID: "b"}},
	}}
	server.store.PutMatch(match)

	rejected := request(t, server.Handler(), http.MethodPost, "/v1/matches/official-sl/sl", tokenC, map[string]any{"team_id": "a", "kind": "combat", "official": true})
	if rejected.Code != http.StatusForbidden {
		t.Fatalf("non-host official SL status=%d body=%s", rejected.Code, rejected.Body.String())
	}
	consumed := request(t, server.Handler(), http.MethodPost, "/v1/matches/official-sl/sl", tokenA, map[string]any{"team_id": "a", "kind": "combat", "official": true})
	if consumed.Code != http.StatusOK {
		t.Fatalf("host official SL status=%d body=%s", consumed.Code, consumed.Body.String())
	}
	stored, err := server.store.Match(match.ID)
	if err != nil {
		t.Fatal(err)
	}
	team, _ := stored.Team("a")
	if team.Progress.CombatSLRemaining != 0 || team.Progress.RoomSLRemaining != 1 {
		t.Fatalf("unexpected remaining SL: %+v", team.Progress)
	}
}

func TestServerTimeEndpoint(t *testing.T) {
	server, _, _ := newTestServer()
	response := request(t, server.Handler(), http.MethodGet, "/v1/time", "", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("time status=%d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		ServerTime time.Time `json:"server_time"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.ServerTime.IsZero() {
		t.Fatalf("invalid time response: %v %s", err, response.Body.String())
	}
}

func TestFriendRequestAcceptSearchAndRoomInvite(t *testing.T) {
	server, authService, _ := newTestServer()
	playerA, tokenA, _ := authService.DevSession("Alpha")
	playerB, tokenB, _ := authService.DevSession("Bravo")

	search := request(t, server.Handler(), http.MethodGet, "/v1/players/search?q=Brav", tokenA, nil)
	if search.Code != http.StatusOK || !bytes.Contains(search.Body.Bytes(), []byte(playerB.ID)) {
		t.Fatalf("search status=%d body=%s", search.Code, search.Body.String())
	}
	requested := request(t, server.Handler(), http.MethodPost, "/v1/friends/requests", tokenA, map[string]string{"player_id": playerB.ID})
	if requested.Code != http.StatusCreated {
		t.Fatalf("friend request status=%d body=%s", requested.Code, requested.Body.String())
	}
	incoming := request(t, server.Handler(), http.MethodGet, "/v1/friends", tokenB, nil)
	if incoming.Code != http.StatusOK || !bytes.Contains(incoming.Body.Bytes(), []byte(`"status":"incoming"`)) {
		t.Fatalf("incoming status=%d body=%s", incoming.Code, incoming.Body.String())
	}
	accepted := request(t, server.Handler(), http.MethodPost, "/v1/friends/"+playerA.ID+"/accept", tokenB, map[string]any{})
	if accepted.Code != http.StatusOK || !bytes.Contains(accepted.Body.Bytes(), []byte(`"status":"accepted"`)) {
		t.Fatalf("accept status=%d body=%s", accepted.Code, accepted.Body.String())
	}

	rules := domain.RuleSet{Ascension: 5, CombatSL: 3, RoomSL: 3, RetryEnabled: true, DurationSeconds: 3600}
	created := request(t, server.Handler(), http.MethodPost, "/v1/rooms", tokenA, map[string]any{"name": "friends", "team_size": 1, "rules": rules})
	var room domain.Room
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &room) != nil {
		t.Fatalf("room status=%d body=%s", created.Code, created.Body.String())
	}
	invited := request(t, server.Handler(), http.MethodPost, "/v1/friends/"+playerB.ID+"/invite", tokenA, map[string]string{"room_id": room.ID})
	if invited.Code != http.StatusAccepted {
		t.Fatalf("invite status=%d body=%s", invited.Code, invited.Body.String())
	}
}

func TestEditableProfileVisualPartyAndBlockFlow(t *testing.T) {
	server, authService, _ := newTestServer()
	playerA, tokenA, _ := authService.DevSession("Alpha")
	playerB, tokenB, _ := authService.DevSession("Bravo")

	updated := request(t, server.Handler(), http.MethodPatch, "/v1/me", tokenA, map[string]string{"display_name": "新名字"})
	if updated.Code != http.StatusOK || !bytes.Contains(updated.Body.Bytes(), []byte("新名字")) {
		t.Fatalf("update profile status=%d body=%s", updated.Code, updated.Body.String())
	}
	profile := request(t, server.Handler(), http.MethodGet, "/v1/players/"+playerA.ID+"/profile", tokenB, nil)
	if profile.Code != http.StatusOK || bytes.Contains(profile.Body.Bytes(), []byte(`"steam_id":"dev:`)) {
		t.Fatalf("public profile status=%d body=%s", profile.Code, profile.Body.String())
	}

	requested := request(t, server.Handler(), http.MethodPost, "/v1/friends/requests", tokenA, map[string]string{"player_id": playerB.ID})
	if requested.Code != http.StatusCreated {
		t.Fatalf("friend request status=%d body=%s", requested.Code, requested.Body.String())
	}
	accepted := request(t, server.Handler(), http.MethodPost, "/v1/friends/"+playerA.ID+"/accept", tokenB, map[string]any{})
	if accepted.Code != http.StatusOK {
		t.Fatalf("accept status=%d body=%s", accepted.Code, accepted.Body.String())
	}

	created := request(t, server.Handler(), http.MethodPost, "/v1/parties", tokenA, map[string]any{})
	var party struct {
		ID      string              `json:"id"`
		Code    string              `json:"code"`
		Members []domain.FriendView `json:"members"`
	}
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &party) != nil || len(party.Members) != 1 || party.Members[0].DisplayName != "新名字" {
		t.Fatalf("create party status=%d body=%s", created.Code, created.Body.String())
	}
	invited := request(t, server.Handler(), http.MethodPost, "/v1/parties/"+party.ID+"/invite", tokenA, map[string]string{"player_id": playerB.ID})
	if invited.Code != http.StatusAccepted {
		t.Fatalf("party invite status=%d body=%s", invited.Code, invited.Body.String())
	}
	joined := request(t, server.Handler(), http.MethodPost, "/v1/parties/join", tokenB, map[string]string{"code": party.Code})
	if joined.Code != http.StatusOK || !bytes.Contains(joined.Body.Bytes(), []byte(`"display_name":"Bravo"`)) {
		t.Fatalf("join party status=%d body=%s", joined.Code, joined.Body.String())
	}
	readParty := request(t, server.Handler(), http.MethodGet, "/v1/parties/"+party.ID, tokenB, nil)
	if readParty.Code != http.StatusOK || !bytes.Contains(readParty.Body.Bytes(), []byte(`"owner_id":"`+playerA.ID+`"`)) {
		t.Fatalf("get party status=%d body=%s", readParty.Code, readParty.Body.String())
	}
	queued := request(t, server.Handler(), http.MethodPost, "/v1/queue", tokenA, domain.QueueRequest{Mode: domain.ModeCasual, TeamSize: 2, HeroID: domain.HeroIronclad, PartyID: party.ID, PingMS: 30})
	if queued.Code != http.StatusAccepted {
		t.Fatalf("party queue status=%d body=%s", queued.Code, queued.Body.String())
	}
	memberQueue := request(t, server.Handler(), http.MethodGet, "/v1/queue", tokenB, nil)
	if memberQueue.Code != http.StatusOK || !bytes.Contains(memberQueue.Body.Bytes(), []byte(`"queued":true`)) {
		t.Fatalf("member queue status=%d body=%s", memberQueue.Code, memberQueue.Body.String())
	}
	memberCancel := request(t, server.Handler(), http.MethodDelete, "/v1/queue", tokenB, nil)
	if memberCancel.Code != http.StatusForbidden {
		t.Fatalf("member cancel status=%d body=%s", memberCancel.Code, memberCancel.Body.String())
	}
	ownerCancel := request(t, server.Handler(), http.MethodDelete, "/v1/queue", tokenA, nil)
	if ownerCancel.Code != http.StatusNoContent {
		t.Fatalf("owner cancel status=%d body=%s", ownerCancel.Code, ownerCancel.Body.String())
	}

	blocked := request(t, server.Handler(), http.MethodPost, "/v1/friends/"+playerB.ID+"/block", tokenA, map[string]any{})
	if blocked.Code != http.StatusOK || !bytes.Contains(blocked.Body.Bytes(), []byte(`"status":"blocked"`)) {
		t.Fatalf("block status=%d body=%s", blocked.Code, blocked.Body.String())
	}
	blockedProfile := request(t, server.Handler(), http.MethodGet, "/v1/players/"+playerA.ID+"/profile", tokenB, nil)
	if blockedProfile.Code != http.StatusForbidden {
		t.Fatalf("blocked profile status=%d body=%s", blockedProfile.Code, blockedProfile.Body.String())
	}
	reRequest := request(t, server.Handler(), http.MethodPost, "/v1/friends/requests", tokenB, map[string]string{"player_id": playerA.ID})
	if reRequest.Code != http.StatusForbidden {
		t.Fatalf("blocked friend request status=%d body=%s", reRequest.Code, reRequest.Body.String())
	}
	unblocked := request(t, server.Handler(), http.MethodDelete, "/v1/friends/"+playerB.ID+"/block", tokenA, nil)
	if unblocked.Code != http.StatusNoContent {
		t.Fatalf("unblock status=%d body=%s", unblocked.Code, unblocked.Body.String())
	}
}

func TestCustomRoomTeamsReadinessAndOwnerDisband(t *testing.T) {
	server, authService, _ := newTestServer()
	playerA, tokenA, _ := authService.DevSession("Alpha")
	_, tokenB, _ := authService.DevSession("Bravo")
	_, tokenC, _ := authService.DevSession("Charlie")
	_, tokenD, _ := authService.DevSession("Delta")
	rules := domain.RuleSet{Ascension: 5, CombatSL: 1, RoomSL: 1, RetryEnabled: true, DurationSeconds: 3600}
	created := request(t, server.Handler(), http.MethodPost, "/v1/rooms", tokenA, map[string]any{"name": "two teams", "team_size": 2, "rules": rules})
	var room struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		OwnerID string `json:"owner_id"`
		Members []struct {
			PlayerID  string `json:"player_id"`
			TeamIndex int    `json:"team_index"`
			Ready     bool   `json:"ready"`
			Owner     bool   `json:"owner"`
		} `json:"members"`
	}
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &room) != nil || room.OwnerID != playerA.ID {
		t.Fatalf("create room status=%d body=%s", created.Code, created.Body.String())
	}
	for _, token := range []string{tokenB, tokenC, tokenD} {
		joined := request(t, server.Handler(), http.MethodPost, "/v1/rooms/join", token, map[string]string{"code": room.Code})
		if joined.Code != http.StatusOK {
			t.Fatalf("join room status=%d body=%s", joined.Code, joined.Body.String())
		}
	}
	nonOwnerUpdate := request(t, server.Handler(), http.MethodPatch, "/v1/rooms/"+room.ID, tokenB, map[string]any{"name": "forbidden", "team_size": 2, "rules": rules})
	if nonOwnerUpdate.Code != http.StatusForbidden {
		t.Fatalf("non-owner update status=%d body=%s", nonOwnerUpdate.Code, nonOwnerUpdate.Body.String())
	}
	tooSmall := request(t, server.Handler(), http.MethodPatch, "/v1/rooms/"+room.ID, tokenA, map[string]any{"name": "too small", "team_size": 1, "rules": rules})
	if tooSmall.Code != http.StatusConflict {
		t.Fatalf("too-small update status=%d body=%s", tooSmall.Code, tooSmall.Body.String())
	}
	rules.Ascension = 9
	updated := request(t, server.Handler(), http.MethodPatch, "/v1/rooms/"+room.ID, tokenA, map[string]any{"name": "updated rules", "team_size": 2, "rules": rules})
	if updated.Code != http.StatusOK || !bytes.Contains(updated.Body.Bytes(), []byte(`"name":"updated rules"`)) || !bytes.Contains(updated.Body.Bytes(), []byte(`"ascension":9`)) {
		t.Fatalf("owner update status=%d body=%s", updated.Code, updated.Body.String())
	}
	beforeReady := request(t, server.Handler(), http.MethodPost, "/v1/rooms/"+room.ID+"/start", tokenA, map[string]any{})
	if beforeReady.Code != http.StatusConflict || !bytes.Contains(beforeReady.Body.Bytes(), []byte("players_not_ready")) {
		t.Fatalf("unready start status=%d body=%s", beforeReady.Code, beforeReady.Body.String())
	}
	for _, token := range []string{tokenB, tokenC, tokenD} {
		ready := request(t, server.Handler(), http.MethodPost, "/v1/rooms/"+room.ID+"/ready", token, map[string]bool{"ready": true})
		if ready.Code != http.StatusOK {
			t.Fatalf("ready room status=%d body=%s", ready.Code, ready.Body.String())
		}
	}
	nonOwnerStart := request(t, server.Handler(), http.MethodPost, "/v1/rooms/"+room.ID+"/start", tokenB, map[string]any{})
	if nonOwnerStart.Code != http.StatusForbidden {
		t.Fatalf("non-owner start status=%d body=%s", nonOwnerStart.Code, nonOwnerStart.Body.String())
	}
	started := request(t, server.Handler(), http.MethodPost, "/v1/rooms/"+room.ID+"/start", tokenA, map[string]any{})
	if started.Code != http.StatusCreated {
		t.Fatalf("owner start status=%d body=%s", started.Code, started.Body.String())
	}
	removed := request(t, server.Handler(), http.MethodGet, "/v1/rooms/"+room.ID, tokenA, nil)
	if removed.Code != http.StatusNotFound {
		t.Fatalf("started room still exists status=%d body=%s", removed.Code, removed.Body.String())
	}

	created = request(t, server.Handler(), http.MethodPost, "/v1/rooms", tokenA, map[string]any{"name": "disband", "team_size": 1, "rules": rules})
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &room) != nil {
		t.Fatalf("create disband room status=%d body=%s", created.Code, created.Body.String())
	}
	joined := request(t, server.Handler(), http.MethodPost, "/v1/rooms/join", tokenB, map[string]string{"code": room.Code})
	if joined.Code != http.StatusOK {
		t.Fatalf("join disband room status=%d body=%s", joined.Code, joined.Body.String())
	}
	disbanded := request(t, server.Handler(), http.MethodDelete, "/v1/rooms/"+room.ID, tokenA, nil)
	if disbanded.Code != http.StatusNoContent {
		t.Fatalf("owner disband status=%d body=%s", disbanded.Code, disbanded.Body.String())
	}
	memberRead := request(t, server.Handler(), http.MethodGet, "/v1/rooms/"+room.ID, tokenB, nil)
	if memberRead.Code != http.StatusNotFound {
		t.Fatalf("member retained disbanded room status=%d body=%s", memberRead.Code, memberRead.Body.String())
	}
}
