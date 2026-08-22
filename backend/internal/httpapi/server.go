package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"spirerace/backend/internal/anticheat"
	"spirerace/backend/internal/auth"
	"spirerace/backend/internal/config"
	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/matchmaking"
	"spirerace/backend/internal/rating"
	"spirerace/backend/internal/realtime"
	"spirerace/backend/internal/store"
)

type playerContextKey struct{}

type Server struct {
	config      config.Config
	store       store.Repository
	auth        *auth.Service
	matchmaking *matchmaking.Service
	rating      *rating.Service
	hub         *realtime.Hub
	antiCheat   *anticheat.Validator
	handler     http.Handler
	slMu        sync.Mutex
	slVotes     map[string]map[string]time.Time
	readyMu     sync.Mutex
	matchReady  map[string]map[string]bool
	archiver    interface {
		Enqueue(string, string, []domain.TelemetryEvent) error
	}
}

func New(cfg config.Config, repository store.Repository, authService *auth.Service, matchmaker *matchmaking.Service, ratingService *rating.Service, hub *realtime.Hub, validator *anticheat.Validator) *Server {
	server := &Server{config: cfg, store: repository, auth: authService, matchmaking: matchmaker, rating: ratingService, hub: hub, antiCheat: validator, slVotes: make(map[string]map[string]time.Time), matchReady: make(map[string]map[string]bool)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("GET /readyz", server.health)
	mux.HandleFunc("GET /v1/time", server.serverTime)
	mux.HandleFunc("POST /v1/auth/dev", server.devAuth)
	mux.HandleFunc("POST /v1/auth/steam/start", server.steamStart)
	mux.HandleFunc("GET /v1/auth/steam/login", server.steamLogin)
	mux.HandleFunc("GET /v1/auth/steam/callback", server.steamCallback)
	mux.HandleFunc("POST /v1/auth/steam/poll", server.steamPoll)
	mux.HandleFunc("POST /v1/auth/refresh", server.refresh)
	mux.Handle("GET /v1/me", server.requireAuth(http.HandlerFunc(server.me)))
	mux.Handle("PATCH /v1/me", server.requireAuth(http.HandlerFunc(server.updateMe)))
	mux.Handle("GET /v1/players/search", server.requireAuth(http.HandlerFunc(server.searchPlayers)))
	mux.Handle("GET /v1/players/{id}/profile", server.requireAuth(http.HandlerFunc(server.playerProfile)))
	mux.Handle("GET /v1/players/{id}/matches", server.requireAuth(http.HandlerFunc(server.playerHistory)))
	mux.Handle("GET /v1/friends", server.requireAuth(http.HandlerFunc(server.listFriends)))
	mux.Handle("POST /v1/friends/requests", server.requireAuth(http.HandlerFunc(server.requestFriend)))
	mux.Handle("POST /v1/friends/{id}/accept", server.requireAuth(http.HandlerFunc(server.acceptFriend)))
	mux.Handle("DELETE /v1/friends/{id}", server.requireAuth(http.HandlerFunc(server.deleteFriend)))
	mux.Handle("POST /v1/friends/{id}/block", server.requireAuth(http.HandlerFunc(server.blockFriend)))
	mux.Handle("DELETE /v1/friends/{id}/block", server.requireAuth(http.HandlerFunc(server.unblockFriend)))
	mux.Handle("POST /v1/friends/{id}/invite", server.requireAuth(http.HandlerFunc(server.inviteFriend)))
	mux.Handle("POST /v1/parties", server.requireAuth(http.HandlerFunc(server.createParty)))
	mux.Handle("POST /v1/parties/join", server.requireAuth(http.HandlerFunc(server.joinParty)))
	mux.Handle("GET /v1/parties/{id}", server.requireAuth(http.HandlerFunc(server.getParty)))
	mux.Handle("POST /v1/parties/{id}/invite", server.requireAuth(http.HandlerFunc(server.inviteParty)))
	mux.Handle("DELETE /v1/parties/{id}", server.requireAuth(http.HandlerFunc(server.leaveParty)))
	mux.Handle("POST /v1/queue", server.requireAuth(http.HandlerFunc(server.enqueue)))
	mux.Handle("GET /v1/queue", server.requireAuth(http.HandlerFunc(server.queueStatus)))
	mux.Handle("DELETE /v1/queue", server.requireAuth(http.HandlerFunc(server.dequeue)))
	mux.Handle("GET /v1/rooms", server.requireAuth(http.HandlerFunc(server.listRooms)))
	mux.Handle("POST /v1/rooms", server.requireAuth(http.HandlerFunc(server.createRoom)))
	mux.Handle("POST /v1/rooms/join", server.requireAuth(http.HandlerFunc(server.joinRoom)))
	mux.Handle("GET /v1/rooms/{id}", server.requireAuth(http.HandlerFunc(server.getRoom)))
	mux.Handle("PATCH /v1/rooms/{id}", server.requireAuth(http.HandlerFunc(server.updateRoom)))
	mux.Handle("POST /v1/rooms/{id}/ready", server.requireAuth(http.HandlerFunc(server.readyRoom)))
	mux.Handle("POST /v1/rooms/{id}/team", server.requireAuth(http.HandlerFunc(server.switchRoomTeam)))
	mux.Handle("POST /v1/rooms/{id}/start", server.requireAuth(http.HandlerFunc(server.startRoom)))
	mux.Handle("DELETE /v1/rooms/{id}", server.requireAuth(http.HandlerFunc(server.leaveRoom)))
	mux.Handle("GET /v1/leaderboards", server.requireAuth(http.HandlerFunc(server.leaderboard)))
	mux.Handle("GET /v1/matches/history", server.requireAuth(http.HandlerFunc(server.matchHistory)))
	mux.Handle("GET /v1/matches/{id}", server.requireAuth(http.HandlerFunc(server.getMatch)))
	mux.Handle("POST /v1/matches/{id}/progress", server.requireAuth(http.HandlerFunc(server.progress)))
	mux.Handle("POST /v1/matches/{id}/heartbeat", server.requireAuth(http.HandlerFunc(server.heartbeat)))
	mux.Handle("POST /v1/matches/{id}/ready", server.requireAuth(http.HandlerFunc(server.ready)))
	mux.Handle("POST /v1/matches/{id}/lobby", server.requireAuth(http.HandlerFunc(server.publishLobby)))
	mux.Handle("POST /v1/matches/{id}/sl", server.requireAuth(http.HandlerFunc(server.consumeSL)))
	mux.Handle("POST /v1/matches/{id}/abandon", server.requireAuth(http.HandlerFunc(server.abandon)))
	mux.Handle("POST /v1/integrity/report", server.requireAuth(http.HandlerFunc(server.integrity)))
	mux.Handle("POST /v1/telemetry", server.requireAuth(http.HandlerFunc(server.telemetry)))
	mux.Handle("POST /v1/appeals", server.requireAuth(http.HandlerFunc(server.appeal)))
	mux.Handle("GET /v1/ws", server.requireAuth(http.HandlerFunc(server.websocket)))
	mux.HandleFunc("POST /v1/admin/matches/{id}/verify", server.admin(server.verifyMatch))
	mux.HandleFunc("POST /v1/admin/matches/{id}/invalidate", server.admin(server.invalidateMatch))
	mux.HandleFunc("GET /v1/admin/matches/{id}/evidence", server.admin(server.matchEvidence))
	mux.HandleFunc("POST /v1/admin/cosmetics/{id}/approve", server.admin(server.approveCosmetic))
	mux.HandleFunc("POST /v1/admin/players/{id}/ban", server.admin(server.banPlayer))
	mux.HandleFunc("POST /v1/admin/players/{id}/unban", server.admin(server.unbanPlayer))
	mux.HandleFunc("POST /v1/admin/ratings/{id}/adjust", server.admin(server.adjustRating))
	mux.HandleFunc("GET /v1/admin/appeals", server.admin(server.listAppeals))
	mux.HandleFunc("POST /v1/admin/appeals/{id}/resolve", server.admin(server.resolveAppeal))
	server.handler = server.logging(server.recoverer(mux))
	return server
}

func (server *Server) Handler() http.Handler { return server.handler }
func (server *Server) SetEvidenceArchiver(archiver interface {
	Enqueue(string, string, []domain.TelemetryEvent) error
}) {
	server.archiver = archiver
}

func (server *Server) Sweep(now time.Time) {
	for _, match := range server.store.SweepMatches(now) {
		server.broadcastMatch(match, "match_finished")
		server.tryVerify(match)
	}
}

func (server *Server) health(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC(), "service": "spire-race"})
}

func (server *Server) serverTime(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"server_time": time.Now().UTC()})
}

func (server *Server) devAuth(writer http.ResponseWriter, request *http.Request) {
	if !server.config.DevAuth {
		writeError(writer, http.StatusNotFound, "not_found", "development authentication is disabled")
		return
	}
	var body struct {
		DisplayName string `json:"display_name"`
		LocalKey    string `json:"local_key"`
	}
	_ = decodeJSON(request, &body)
	player, access, refresh := server.auth.DevSessionForKey(body.DisplayName, body.LocalKey)
	writeJSON(writer, http.StatusOK, map[string]any{"player": player, "access_token": access, "refresh_token": refresh, "expires_in": 900})
}

func (server *Server) steamStart(writer http.ResponseWriter, request *http.Request) {
	session, loginURL := server.auth.BeginSteam()
	writeJSON(writer, http.StatusOK, map[string]any{"device_code": session.DeviceCode, "verification_url": loginURL, "expires_in": 600, "poll_interval": 2})
}

func (server *Server) steamLogin(writer http.ResponseWriter, request *http.Request) {
	redirect, err := server.auth.SteamRedirect(request.URL.Query().Get("state"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_state", err.Error())
		return
	}
	http.Redirect(writer, request, redirect, http.StatusFound)
}

func (server *Server) steamCallback(writer http.ResponseWriter, request *http.Request) {
	_, err := server.auth.CompleteSteam(request.Context(), request.URL.Query().Get("state"), request.URL.Query())
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "steam_auth_failed", err.Error())
		return
	}
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte("<!doctype html><meta charset=utf-8><title>尖塔竞速</title><body style='background:#111;color:#f4d59a;font:20px sans-serif;text-align:center;padding:15vh'>Steam 绑定成功，可以返回《杀戮尖塔 2》。</body>"))
}

func (server *Server) steamPoll(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		DeviceCode string `json:"device_code"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	player, access, refresh, done, err := server.auth.Poll(body.DeviceCode)
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_device_code", err.Error())
		return
	}
	if !done {
		writeJSON(writer, http.StatusOK, map[string]any{"status": "pending"})
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"status": "complete", "player": player, "access_token": access, "refresh_token": refresh, "expires_in": 900})
}

func (server *Server) refresh(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	access, err := server.auth.Refresh(body.RefreshToken)
	if err != nil {
		writeError(writer, http.StatusUnauthorized, "invalid_refresh_token", err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"access_token": access, "expires_in": 900})
}

func (server *Server) me(writer http.ResponseWriter, request *http.Request) {
	current := playerID(request.Context())
	player, err := server.store.Player(current)
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	writeJSON(writer, http.StatusOK, server.profileResponse(player, false))
}

func (server *Server) updateMe(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	body.DisplayName = strings.TrimSpace(body.DisplayName)
	if length := len([]rune(body.DisplayName)); length < 2 || length > 24 || strings.IndexFunc(body.DisplayName, func(value rune) bool { return value < 32 || value == 127 }) >= 0 {
		writeError(writer, http.StatusBadRequest, "invalid_display_name", "display_name must contain 2-24 visible characters")
		return
	}
	player, err := server.store.Player(playerID(request.Context()))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	player.DisplayName = body.DisplayName
	server.store.PutPlayer(player)
	for _, friendship := range server.store.Friendships(player.ID) {
		if friendship.Status != "accepted" {
			continue
		}
		other := friendship.PlayerA
		if other == player.ID {
			other = friendship.PlayerB
		}
		server.hub.Send(other, realtime.Envelope{Type: "profile_updated", Payload: map[string]any{"player_id": player.ID, "display_name": player.DisplayName}})
	}
	writeJSON(writer, http.StatusOK, server.profileResponse(player, false))
}

func (server *Server) playerProfile(writer http.ResponseWriter, request *http.Request) {
	current, target := playerID(request.Context()), request.PathValue("id")
	if server.blocked(current, target) {
		writeError(writer, http.StatusForbidden, "blocked", "profile unavailable")
		return
	}
	player, err := server.store.Player(target)
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	writeJSON(writer, http.StatusOK, server.profileResponse(player, true))
}

func (server *Server) playerHistory(writer http.ResponseWriter, request *http.Request) {
	current, target := playerID(request.Context()), request.PathValue("id")
	if server.blocked(current, target) {
		writeError(writer, http.StatusForbidden, "blocked", "history unavailable")
		return
	}
	if _, err := server.store.Player(target); err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	writeJSON(writer, http.StatusOK, server.store.PlayerMatches(target, 50))
}

func (server *Server) profileResponse(player domain.Player, public bool) map[string]any {
	season := matchmaking.SeasonID(time.Now().UTC())
	team := server.store.Rating(player.ID, season, domain.ScopeTeam, "")
	heroes := make(map[domain.HeroID]domain.Rating)
	for hero := range domain.PlayableHeroes {
		heroes[hero] = server.store.Rating(player.ID, season, domain.Scope1v1, hero)
	}
	winRate := 0.0
	if team.Games > 0 {
		winRate = float64(team.Wins) / float64(team.Games)
	}
	if public {
		player.SteamID = ""
	}
	return map[string]any{"player": player, "season_id": season, "team_rating": team, "hero_ratings": heroes, "summary": map[string]any{"rating": team.Value, "rank_name": domain.RankName(team.Value, team.Games), "games": team.Games, "wins": team.Wins, "losses": team.Losses, "win_rate": winRate}}
}

func (server *Server) searchPlayers(writer http.ResponseWriter, request *http.Request) {
	query := strings.TrimSpace(request.URL.Query().Get("q"))
	if len([]rune(query)) < 2 {
		writeJSON(writer, http.StatusOK, []domain.FriendView{})
		return
	}
	current := playerID(request.Context())
	season := matchmaking.SeasonID(time.Now().UTC())
	result := []domain.FriendView{}
	for _, player := range server.store.SearchPlayers(query, 12) {
		if player.ID == current {
			continue
		}
		view := server.friendView(player.ID, "none", season)
		if friendship, err := server.store.Friendship(current, player.ID); err == nil {
			view.Status = friendStatus(friendship, current)
		}
		result = append(result, view)
	}
	writeJSON(writer, http.StatusOK, result)
}

func (server *Server) listFriends(writer http.ResponseWriter, request *http.Request) {
	current := playerID(request.Context())
	season := matchmaking.SeasonID(time.Now().UTC())
	result := []domain.FriendView{}
	for _, friendship := range server.store.Friendships(current) {
		other := friendship.PlayerA
		if other == current {
			other = friendship.PlayerB
		}
		if _, err := server.store.Player(other); err != nil {
			continue
		}
		result = append(result, server.friendView(other, friendStatus(friendship, current), season))
	}
	writeJSON(writer, http.StatusOK, result)
}

func (server *Server) requestFriend(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		PlayerID string `json:"player_id"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	current := playerID(request.Context())
	body.PlayerID = strings.TrimSpace(body.PlayerID)
	if body.PlayerID == "" || body.PlayerID == current {
		writeError(writer, http.StatusBadRequest, "invalid_friend", "invalid friend target")
		return
	}
	if _, err := server.store.Player(body.PlayerID); err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	if existing, err := server.store.Friendship(current, body.PlayerID); err == nil {
		if existing.Status == "blocked" {
			writeError(writer, http.StatusForbidden, "blocked", "friend request unavailable")
			return
		}
		writeJSON(writer, http.StatusOK, server.friendView(body.PlayerID, friendStatus(existing, current), matchmaking.SeasonID(time.Now().UTC())))
		return
	}
	now := time.Now().UTC()
	first, second := orderedPlayerIDs(current, body.PlayerID)
	friendship := domain.Friendship{PlayerA: first, PlayerB: second, RequestedBy: current, Status: "pending", CreatedAt: now, UpdatedAt: now}
	server.store.PutFriendship(friendship)
	from, _ := server.store.Player(current)
	server.hub.Send(body.PlayerID, realtime.Envelope{Type: "friend_request", Payload: map[string]any{"player_id": current, "display_name": from.DisplayName}})
	writeJSON(writer, http.StatusCreated, server.friendView(body.PlayerID, "outgoing", matchmaking.SeasonID(now)))
}

func (server *Server) acceptFriend(writer http.ResponseWriter, request *http.Request) {
	current, other := playerID(request.Context()), request.PathValue("id")
	friendship, err := server.store.Friendship(current, other)
	if err != nil || friendship.Status != "pending" {
		writeError(writer, http.StatusNotFound, "not_found", "friend request not found")
		return
	}
	if friendship.RequestedBy == current {
		writeError(writer, http.StatusConflict, "invalid_friend", "outgoing request cannot be accepted by requester")
		return
	}
	friendship.Status = "accepted"
	friendship.UpdatedAt = time.Now().UTC()
	server.store.PutFriendship(friendship)
	player, _ := server.store.Player(current)
	server.hub.Send(other, realtime.Envelope{Type: "friend_accepted", Payload: map[string]any{"player_id": current, "display_name": player.DisplayName}})
	writeJSON(writer, http.StatusOK, server.friendView(other, "accepted", matchmaking.SeasonID(time.Now().UTC())))
}

func (server *Server) deleteFriend(writer http.ResponseWriter, request *http.Request) {
	current, other := playerID(request.Context()), request.PathValue("id")
	friendship, err := server.store.Friendship(current, other)
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "friendship not found")
		return
	}
	if friendship.Status == "blocked" {
		writeError(writer, http.StatusConflict, "blocked", "use unblock to remove a block")
		return
	}
	server.store.DeleteFriendship(current, other)
	server.hub.Send(other, realtime.Envelope{Type: "friend_removed", Payload: map[string]any{"player_id": current}})
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) blockFriend(writer http.ResponseWriter, request *http.Request) {
	current, other := playerID(request.Context()), strings.TrimSpace(request.PathValue("id"))
	if other == "" || other == current {
		writeError(writer, http.StatusBadRequest, "invalid_friend", "invalid block target")
		return
	}
	if _, err := server.store.Player(other); err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	now := time.Now().UTC()
	first, second := orderedPlayerIDs(current, other)
	friendship := domain.Friendship{PlayerA: first, PlayerB: second, RequestedBy: current, Status: "blocked", CreatedAt: now, UpdatedAt: now}
	if existing, err := server.store.Friendship(current, other); err == nil {
		friendship.CreatedAt = existing.CreatedAt
	}
	server.store.PutFriendship(friendship)
	server.hub.Send(other, realtime.Envelope{Type: "friend_blocked", Payload: map[string]any{"player_id": current}})
	writeJSON(writer, http.StatusOK, server.friendView(other, "blocked", matchmaking.SeasonID(now)))
}

func (server *Server) unblockFriend(writer http.ResponseWriter, request *http.Request) {
	current, other := playerID(request.Context()), request.PathValue("id")
	friendship, err := server.store.Friendship(current, other)
	if err != nil || friendship.Status != "blocked" || friendship.RequestedBy != current {
		writeError(writer, http.StatusNotFound, "not_found", "block not found")
		return
	}
	server.store.DeleteFriendship(current, other)
	server.hub.Send(other, realtime.Envelope{Type: "friend_unblocked", Payload: map[string]any{"player_id": current}})
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) inviteFriend(writer http.ResponseWriter, request *http.Request) {
	current, other := playerID(request.Context()), request.PathValue("id")
	friendship, err := server.store.Friendship(current, other)
	if err != nil || friendship.Status != "accepted" {
		writeError(writer, http.StatusForbidden, "forbidden", "accepted friendship required")
		return
	}
	var body struct {
		RoomID string `json:"room_id"`
	}
	if err = decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	room, err := server.store.Room(body.RoomID)
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	if !roomHasPlayer(room, current) {
		writeError(writer, http.StatusForbidden, "forbidden", "not a room member")
		return
	}
	from, _ := server.store.Player(current)
	server.hub.Send(other, realtime.Envelope{Type: "room_invite", Payload: map[string]any{"room_id": room.ID, "code": room.Code, "name": room.Name, "from_player_id": current, "from_display_name": from.DisplayName, "team_size": room.TeamSize}})
	writeJSON(writer, http.StatusAccepted, map[string]any{"sent": true})
}

func (server *Server) friendView(playerID, status, season string) domain.FriendView {
	player, _ := server.store.Player(playerID)
	rating := server.store.Rating(playerID, season, domain.ScopeTeam, "")
	winRate := 0.0
	if rating.Games > 0 {
		winRate = float64(rating.Wins) / float64(rating.Games)
	}
	return domain.FriendView{PlayerID: player.ID, DisplayName: player.DisplayName, Status: status, Online: server.hub.IsOnline(player.ID), Rating: rating.Value, RankName: domain.RankName(rating.Value, rating.Games), Games: rating.Games, Wins: rating.Wins, WinRate: winRate}
}

func friendStatus(friendship domain.Friendship, current string) string {
	if friendship.Status == "accepted" {
		return "accepted"
	}
	if friendship.Status == "blocked" {
		if friendship.RequestedBy == current {
			return "blocked"
		}
		return "blocked_by"
	}
	if friendship.RequestedBy == current {
		return "outgoing"
	}
	return "incoming"
}

func (server *Server) blocked(first, second string) bool {
	friendship, err := server.store.Friendship(first, second)
	return err == nil && friendship.Status == "blocked"
}

func orderedPlayerIDs(first, second string) (string, string) {
	if first > second {
		return second, first
	}
	return first, second
}

func (server *Server) createParty(writer http.ResponseWriter, request *http.Request) {
	owner := playerID(request.Context())
	party := domain.Party{ID: newID("p"), Code: strings.ToUpper(randomCode(6)), OwnerID: owner, Members: []string{owner}, CreatedAt: time.Now().UTC()}
	server.store.PutParty(party)
	writeJSON(writer, http.StatusCreated, server.partyView(party))
}

func (server *Server) joinParty(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	body.Code = strings.ToUpper(strings.TrimSpace(body.Code))
	party, err := server.store.PartyByCode(body.Code)
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "party not found")
		return
	}
	id := playerID(request.Context())
	if !contains(party.Members, id) {
		if len(party.Members) >= 4 {
			writeError(writer, http.StatusConflict, "party_full", "party is full")
			return
		}
		party.Members = append(party.Members, id)
		server.store.PutParty(party)
	}
	server.broadcastParty(party, "party_updated")
	writeJSON(writer, http.StatusOK, server.partyView(party))
}

func (server *Server) getParty(writer http.ResponseWriter, request *http.Request) {
	party, err := server.store.Party(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "party not found")
		return
	}
	if !contains(party.Members, playerID(request.Context())) {
		writeError(writer, http.StatusForbidden, "forbidden", "not a party member")
		return
	}
	writeJSON(writer, http.StatusOK, server.partyView(party))
}

func (server *Server) inviteParty(writer http.ResponseWriter, request *http.Request) {
	party, err := server.store.Party(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "party not found")
		return
	}
	current := playerID(request.Context())
	if party.OwnerID != current {
		writeError(writer, http.StatusForbidden, "forbidden", "only the party owner can invite")
		return
	}
	if len(party.Members) >= 4 {
		writeError(writer, http.StatusConflict, "party_full", "party is full")
		return
	}
	var body struct {
		PlayerID string `json:"player_id"`
	}
	if err = decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	friendship, err := server.store.Friendship(current, body.PlayerID)
	if err != nil || friendship.Status != "accepted" {
		writeError(writer, http.StatusForbidden, "forbidden", "accepted friendship required")
		return
	}
	from, _ := server.store.Player(current)
	server.hub.Send(body.PlayerID, realtime.Envelope{Type: "party_invite", Payload: map[string]any{"party_id": party.ID, "code": party.Code, "from_player_id": current, "from_display_name": from.DisplayName, "members": len(party.Members)}})
	writeJSON(writer, http.StatusAccepted, map[string]any{"sent": true})
}

func (server *Server) leaveParty(writer http.ResponseWriter, request *http.Request) {
	party, err := server.store.Party(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "party not found")
		return
	}
	id := playerID(request.Context())
	if !contains(party.Members, id) {
		writeError(writer, http.StatusForbidden, "forbidden", "not a party member")
		return
	}
	originalMembers := append([]string(nil), party.Members...)
	party.Members = remove(party.Members, id)
	if party.OwnerID == id || len(party.Members) == 0 {
		server.store.DeleteParty(party.ID)
		for _, member := range originalMembers {
			if member != id {
				server.hub.Send(member, realtime.Envelope{Type: "party_disbanded", Payload: map[string]any{"party_id": party.ID}})
			}
		}
	} else {
		server.store.PutParty(party)
		server.broadcastParty(party, "party_updated")
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) partyView(party domain.Party) map[string]any {
	season := matchmaking.SeasonID(time.Now().UTC())
	members := make([]domain.FriendView, 0, len(party.Members))
	for _, member := range party.Members {
		members = append(members, server.friendView(member, "member", season))
	}
	return map[string]any{"id": party.ID, "code": party.Code, "owner_id": party.OwnerID, "members": members, "created_at": party.CreatedAt}
}

func (server *Server) broadcastParty(party domain.Party, event string) {
	payload := server.partyView(party)
	for _, member := range party.Members {
		server.hub.Send(member, realtime.Envelope{Type: event, Payload: payload})
	}
}

func (server *Server) enqueue(writer http.ResponseWriter, request *http.Request) {
	if !server.config.DevAuth && !server.antiCheat.IsCertified(playerID(request.Context())) {
		writeError(writer, http.StatusForbidden, "integrity_required", "complete integrity certification before entering matchmaking")
		return
	}
	var body domain.QueueRequest
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	entry, err := server.matchmaking.Enqueue(playerID(request.Context()), body)
	if err != nil {
		writeError(writer, http.StatusBadRequest, "queue_rejected", err.Error())
		return
	}
	if body.PartyID != "" {
		if party, partyErr := server.store.Party(body.PartyID); partyErr == nil {
			for _, member := range party.Members {
				server.hub.Send(member, realtime.Envelope{Type: "party_queued", Payload: entry})
			}
		}
	}
	writeJSON(writer, http.StatusAccepted, entry)
}

func (server *Server) queueStatus(writer http.ResponseWriter, request *http.Request) {
	entry, ok := server.matchmaking.Ticket(playerID(request.Context()))
	if !ok {
		writeJSON(writer, http.StatusOK, map[string]any{"queued": false})
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"queued": true, "ticket": entry})
}

func (server *Server) dequeue(writer http.ResponseWriter, request *http.Request) {
	current := playerID(request.Context())
	entry, queued := server.matchmaking.Ticket(current)
	if queued && entry.Request.PartyID != "" {
		party, err := server.store.Party(entry.Request.PartyID)
		if err == nil && party.OwnerID != current {
			writeError(writer, http.StatusForbidden, "forbidden", "only the party owner can cancel matchmaking")
			return
		}
	}
	server.matchmaking.Cancel(current)
	if queued && entry.Request.PartyID != "" {
		for _, member := range entry.PlayerIDs {
			server.hub.Send(member, realtime.Envelope{Type: "party_queue_cancelled", Payload: map[string]any{"party_id": entry.Request.PartyID}})
		}
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) listRooms(writer http.ResponseWriter, request *http.Request) {
	rooms := server.store.Rooms()
	result := make([]map[string]any, 0, len(rooms))
	for _, room := range rooms {
		result = append(result, server.roomView(normalizeRoom(room)))
	}
	writeJSON(writer, http.StatusOK, result)
}

func (server *Server) createRoom(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Name         string         `json:"name"`
		TeamSize     int            `json:"team_size"`
		AscensionMax *int           `json:"ascension_max,omitempty"`
		Rules        domain.RuleSet `json:"rules"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.Rules.Seed == "" {
		body.Rules.Seed = randomCode(16)
	}
	if body.AscensionMax != nil {
		selected, err := domain.SelectAscension(body.Rules.Ascension, *body.AscensionMax)
		if err != nil {
			writeError(writer, http.StatusBadRequest, "invalid_rules", err.Error())
			return
		}
		body.Rules.Ascension = selected
	}
	if err := domain.ValidateCustomRules(body.TeamSize, body.Rules); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_rules", err.Error())
		return
	}
	owner := playerID(request.Context())
	room := domain.Room{ID: newID("r"), Code: strings.ToUpper(randomCode(6)), OwnerID: owner, Name: strings.TrimSpace(body.Name), TeamSize: body.TeamSize, Rules: body.Rules, PlayerIDs: []string{owner}, Members: []domain.RoomMember{{PlayerID: owner, TeamIndex: 0, Ready: true}}, CreatedAt: time.Now().UTC()}
	if room.Name == "" {
		room.Name = "私人竞速房"
	}
	server.store.PutRoom(room)
	writeJSON(writer, http.StatusCreated, server.roomView(room))
}

func (server *Server) joinRoom(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	body.Code = strings.ToUpper(strings.TrimSpace(body.Code))
	room, err := server.store.RoomByCode(body.Code)
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	id := playerID(request.Context())
	if !roomHasPlayer(room, id) {
		if len(room.Members) >= room.TeamSize*2 {
			writeError(writer, http.StatusConflict, "room_full", "room is full")
			return
		}
		team := 0
		if roomTeamCount(room, 0) >= room.TeamSize || roomTeamCount(room, 1) < roomTeamCount(room, 0) {
			team = 1
		}
		room.Members = append(room.Members, domain.RoomMember{PlayerID: id, TeamIndex: team})
		room = syncRoomPlayers(room)
		server.store.PutRoom(room)
		server.broadcastRoom(room, "room_updated")
	}
	writeJSON(writer, http.StatusOK, server.roomView(room))
}

func (server *Server) getRoom(writer http.ResponseWriter, request *http.Request) {
	room, err := server.store.Room(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	if !roomHasPlayer(room, playerID(request.Context())) {
		writeError(writer, http.StatusForbidden, "forbidden", "not a room member")
		return
	}
	writeJSON(writer, http.StatusOK, server.roomView(room))
}

func (server *Server) updateRoom(writer http.ResponseWriter, request *http.Request) {
	room, err := server.store.Room(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	if room.OwnerID != playerID(request.Context()) {
		writeError(writer, http.StatusForbidden, "forbidden", "only the owner can change room rules")
		return
	}
	var body struct {
		Name     string         `json:"name"`
		TeamSize int            `json:"team_size"`
		Rules    domain.RuleSet `json:"rules"`
	}
	if err = decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.Rules.Seed == "" {
		body.Rules.Seed = randomCode(16)
	}
	if err = domain.ValidateCustomRules(body.TeamSize, body.Rules); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_rules", err.Error())
		return
	}
	if roomTeamCount(room, 0) > body.TeamSize || roomTeamCount(room, 1) > body.TeamSize {
		writeError(writer, http.StatusConflict, "team_size_too_small", "new team size is smaller than an occupied team")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		body.Name = "私人竞速房"
	}
	room.Name = body.Name
	room.TeamSize = body.TeamSize
	room.Rules = body.Rules
	for index := range room.Members {
		room.Members[index].Ready = room.Members[index].PlayerID == room.OwnerID
	}
	room = syncRoomPlayers(room)
	server.store.PutRoom(room)
	server.broadcastRoom(room, "room_updated")
	writeJSON(writer, http.StatusOK, server.roomView(room))
}

func (server *Server) readyRoom(writer http.ResponseWriter, request *http.Request) {
	room, err := server.store.Room(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	current := playerID(request.Context())
	if current == room.OwnerID {
		writeError(writer, http.StatusConflict, "owner_does_not_ready", "the owner starts the room instead of readying")
		return
	}
	var body struct {
		Ready bool `json:"ready"`
	}
	if err = decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	found := false
	for index := range room.Members {
		if room.Members[index].PlayerID == current {
			room.Members[index].Ready = body.Ready
			found = true
		}
	}
	if !found {
		writeError(writer, http.StatusForbidden, "forbidden", "not a room member")
		return
	}
	server.store.PutRoom(room)
	server.broadcastRoom(room, "room_updated")
	writeJSON(writer, http.StatusOK, server.roomView(room))
}

func (server *Server) switchRoomTeam(writer http.ResponseWriter, request *http.Request) {
	room, err := server.store.Room(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	var body struct {
		TeamIndex int `json:"team_index"`
	}
	if err = decodeJSON(request, &body); err != nil || (body.TeamIndex != 0 && body.TeamIndex != 1) {
		writeError(writer, http.StatusBadRequest, "invalid_team", "team_index must be 0 or 1")
		return
	}
	current := playerID(request.Context())
	memberIndex := -1
	for index := range room.Members {
		if room.Members[index].PlayerID == current {
			memberIndex = index
			break
		}
	}
	if memberIndex < 0 {
		writeError(writer, http.StatusForbidden, "forbidden", "not a room member")
		return
	}
	if room.Members[memberIndex].TeamIndex != body.TeamIndex && roomTeamCount(room, body.TeamIndex) >= room.TeamSize {
		writeError(writer, http.StatusConflict, "team_full", "target team is full")
		return
	}
	room.Members[memberIndex].TeamIndex = body.TeamIndex
	room.Members[memberIndex].Ready = current == room.OwnerID
	room = syncRoomPlayers(room)
	server.store.PutRoom(room)
	server.broadcastRoom(room, "room_updated")
	writeJSON(writer, http.StatusOK, server.roomView(room))
}

func (server *Server) leaveRoom(writer http.ResponseWriter, request *http.Request) {
	room, err := server.store.Room(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	current := playerID(request.Context())
	if !roomHasPlayer(room, current) {
		writeError(writer, http.StatusForbidden, "forbidden", "not a room member")
		return
	}
	if current == room.OwnerID {
		server.store.DeleteRoom(room.ID)
		for _, member := range room.Members {
			server.hub.Send(member.PlayerID, realtime.Envelope{Type: "room_disbanded", Payload: map[string]any{"room_id": room.ID}})
		}
	} else {
		members := room.Members[:0]
		for _, member := range room.Members {
			if member.PlayerID != current {
				members = append(members, member)
			}
		}
		room.Members = members
		room = syncRoomPlayers(room)
		server.store.PutRoom(room)
		server.hub.Send(current, realtime.Envelope{Type: "room_left", Payload: map[string]any{"room_id": room.ID}})
		server.broadcastRoom(room, "room_updated")
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) startRoom(writer http.ResponseWriter, request *http.Request) {
	room, err := server.store.Room(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "room not found")
		return
	}
	room = normalizeRoom(room)
	if room.OwnerID != playerID(request.Context()) {
		writeError(writer, http.StatusForbidden, "forbidden", "only the owner can start")
		return
	}
	if len(room.Members) != room.TeamSize*2 || roomTeamCount(room, 0) != room.TeamSize || roomTeamCount(room, 1) != room.TeamSize {
		writeError(writer, http.StatusConflict, "room_not_full", "both teams must be full")
		return
	}
	for _, member := range room.Members {
		if member.PlayerID != room.OwnerID && !member.Ready {
			writeError(writer, http.StatusConflict, "players_not_ready", "all non-owner players must be ready")
			return
		}
	}
	now := time.Now().UTC()
	teams := [2]domain.Team{}
	for i := 0; i < 2; i++ {
		players := []string{}
		for _, member := range room.Members {
			if member.TeamIndex == i {
				players = append(players, member.PlayerID)
			}
		}
		teamID := newID("t")
		teams[i] = domain.Team{ID: teamID, PlayerIDs: players, Rating: 1000, Progress: domain.TeamProgress{TeamID: teamID, Attempt: 1, Status: domain.StatusReady, CombatSLRemaining: room.Rules.CombatSL, RoomSLRemaining: room.Rules.RoomSL, LastEventAt: now}}
	}
	match := domain.Match{ID: newID("m"), Mode: domain.ModeCustom, TeamSize: room.TeamSize, Rules: room.Rules, Teams: teams, CreatedAt: now, StartAt: now.Add(10 * time.Minute), Verification: domain.VerificationPending}
	server.store.PutMatch(match)
	server.store.DeleteRoom(room.ID)
	for _, member := range room.Members {
		server.hub.Send(member.PlayerID, realtime.Envelope{Type: "room_started", Payload: map[string]any{"room_id": room.ID, "match_id": match.ID}})
	}
	server.notifyAssignments(match)
	writeJSON(writer, http.StatusCreated, match)
}

func normalizeRoom(room domain.Room) domain.Room {
	if len(room.Members) == 0 {
		for index, id := range room.PlayerIDs {
			team := 0
			if index >= room.TeamSize {
				team = 1
			}
			room.Members = append(room.Members, domain.RoomMember{PlayerID: id, TeamIndex: team, Ready: id == room.OwnerID})
		}
	}
	return syncRoomPlayers(room)
}

func syncRoomPlayers(room domain.Room) domain.Room {
	room.PlayerIDs = room.PlayerIDs[:0]
	for team := 0; team < 2; team++ {
		for _, member := range room.Members {
			if member.TeamIndex == team {
				room.PlayerIDs = append(room.PlayerIDs, member.PlayerID)
			}
		}
	}
	return room
}

func roomHasPlayer(room domain.Room, id string) bool {
	for _, member := range room.Members {
		if member.PlayerID == id {
			return true
		}
	}
	return false
}

func roomTeamCount(room domain.Room, team int) int {
	count := 0
	for _, member := range room.Members {
		if member.TeamIndex == team {
			count++
		}
	}
	return count
}

func (server *Server) roomView(room domain.Room) map[string]any {
	season := matchmaking.SeasonID(time.Now().UTC())
	members := make([]map[string]any, 0, len(room.Members))
	for _, member := range room.Members {
		view := server.friendView(member.PlayerID, "member", season)
		members = append(members, map[string]any{"player_id": view.PlayerID, "display_name": view.DisplayName, "online": view.Online, "rating": view.Rating, "rank_name": view.RankName, "team_index": member.TeamIndex, "ready": member.Ready, "owner": member.PlayerID == room.OwnerID})
	}
	return map[string]any{"id": room.ID, "code": room.Code, "owner_id": room.OwnerID, "name": room.Name, "team_size": room.TeamSize, "rules": room.Rules, "members": members, "created_at": room.CreatedAt}
}

func (server *Server) broadcastRoom(room domain.Room, event string) {
	payload := server.roomView(room)
	for _, member := range room.Members {
		server.hub.Send(member.PlayerID, realtime.Envelope{Type: event, Payload: payload})
	}
}

func (server *Server) leaderboard(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	season := query.Get("season_id")
	if season == "" {
		season = matchmaking.SeasonID(time.Now().UTC())
	}
	scope := domain.RatingScope(query.Get("scope"))
	if scope == "" {
		scope = domain.ScopeTeam
	}
	hero := domain.HeroID(query.Get("hero_id"))
	if scope != domain.ScopeTeam && scope != domain.Scope1v1 {
		writeError(writer, http.StatusBadRequest, "invalid_scope", "only public team and 1v1 ratings are available")
		return
	}
	if scope == domain.Scope1v1 {
		if _, ok := domain.PlayableHeroes[hero]; !ok {
			writeError(writer, http.StatusBadRequest, "invalid_hero", "1v1 leaderboard requires a supported hero_id")
			return
		}
	} else {
		hero = ""
	}
	limit, _ := strconv.Atoi(query.Get("limit"))
	if limit == 0 {
		limit = 100
	}
	writeJSON(writer, http.StatusOK, map[string]any{"season_id": season, "scope": scope, "hero_id": hero, "entries": server.store.Leaderboard(season, scope, hero, limit), "nearby": server.store.LeaderboardAround(season, scope, hero, playerID(request.Context()), 2)})
}

func (server *Server) matchHistory(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, server.store.PlayerMatches(playerID(request.Context()), 50))
}

func (server *Server) getMatch(writer http.ResponseWriter, request *http.Request) {
	match, err := server.store.Match(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "match not found")
		return
	}
	if !playerInMatch(match, playerID(request.Context())) {
		writeError(writer, http.StatusForbidden, "forbidden", "not a match participant")
		return
	}
	writeJSON(writer, http.StatusOK, match)
}

func (server *Server) progress(writer http.ResponseWriter, request *http.Request) {
	matchID := request.PathValue("id")
	var body struct {
		TeamID string `json:"team_id"`
		domain.ProgressUpdate
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	match, err := server.store.UpdateMatch(matchID, func(match *domain.Match) error {
		if !playerInTeam(*match, body.TeamID, playerID(request.Context())) {
			return errors.New("not a member of this team")
		}
		return match.ApplyProgress(body.TeamID, body.ProgressUpdate, time.Now().UTC())
	})
	if err != nil {
		writeError(writer, http.StatusConflict, "invalid_progress", err.Error())
		return
	}
	event := "progress"
	if !match.CompletedAt.IsZero() {
		event = "match_finished"
	}
	server.broadcastMatch(match, event)
	if !match.CompletedAt.IsZero() {
		server.tryVerify(match)
	}
	writeJSON(writer, http.StatusOK, match)
}

func (server *Server) publishLobby(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		TeamID  string `json:"team_id"`
		LobbyID string `json:"lobby_id"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.LobbyID == "" || len(body.LobbyID) > 64 {
		writeError(writer, http.StatusBadRequest, "invalid_lobby", "lobby_id is required")
		return
	}
	match, err := server.store.UpdateMatch(request.PathValue("id"), func(match *domain.Match) error {
		team, err := match.Team(body.TeamID)
		if err != nil {
			return err
		}
		if len(team.PlayerIDs) == 0 || team.PlayerIDs[0] != playerID(request.Context()) {
			return errors.New("only the team captain can publish a lobby")
		}
		team.LobbyID = body.LobbyID
		return nil
	})
	if err != nil {
		writeError(writer, http.StatusForbidden, "lobby_rejected", err.Error())
		return
	}
	team, _ := match.Team(body.TeamID)
	for index, id := range team.PlayerIDs {
		if index > 0 {
			server.hub.Send(id, realtime.Envelope{Type: "lobby_ready", Payload: map[string]any{"match_id": match.ID, "team_id": body.TeamID, "lobby_id": body.LobbyID}})
		}
	}
	writeJSON(writer, http.StatusOK, match)
}

func (server *Server) consumeSL(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		TeamID   string `json:"team_id"`
		Kind     string `json:"kind"`
		Official bool   `json:"official,omitempty"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.Kind != "combat" && body.Kind != "room" {
		writeError(writer, http.StatusBadRequest, "invalid_sl_kind", "kind must be combat or room")
		return
	}
	matchID := request.PathValue("id")
	match, err := server.store.Match(matchID)
	if err != nil || !playerInTeam(match, body.TeamID, playerID(request.Context())) {
		writeError(writer, http.StatusForbidden, "sl_rejected", "not a member of this team")
		return
	}
	team, _ := match.Team(body.TeamID)
	if body.Official {
		if len(team.PlayerIDs) == 0 || team.PlayerIDs[0] != playerID(request.Context()) {
			writeError(writer, http.StatusForbidden, "sl_rejected", "only the official lobby host may report save-and-quit SL")
			return
		}
		match, err = server.store.UpdateMatch(matchID, func(match *domain.Match) error {
			if !playerInTeam(*match, body.TeamID, playerID(request.Context())) {
				return errors.New("not a member of this team")
			}
			return match.ConsumeSL(body.TeamID, body.Kind == "combat")
		})
		if err != nil {
			writeError(writer, http.StatusConflict, "sl_rejected", err.Error())
			return
		}
		server.broadcastMatch(match, "sl_consumed")
		writeJSON(writer, http.StatusOK, map[string]any{"authorized": true, "match": match})
		return
	}
	voteKey := matchID + "\x00" + body.TeamID + "\x00" + body.Kind
	server.slMu.Lock()
	votes := server.slVotes[voteKey]
	if votes == nil {
		votes = make(map[string]time.Time)
		server.slVotes[voteKey] = votes
	}
	now := time.Now().UTC()
	for id, votedAt := range votes {
		if now.Sub(votedAt) > 30*time.Second {
			delete(votes, id)
		}
	}
	votes[playerID(request.Context())] = now
	voteCount := len(votes)
	authorized := voteCount == len(team.PlayerIDs)
	if authorized {
		delete(server.slVotes, voteKey)
	}
	server.slMu.Unlock()
	if !authorized {
		server.broadcastTeam(*team, "sl_vote", map[string]any{"match_id": matchID, "team_id": body.TeamID, "kind": body.Kind, "votes": voteCount, "required": len(team.PlayerIDs)})
		writeJSON(writer, http.StatusAccepted, map[string]any{"authorized": false, "votes": voteCount, "required": len(team.PlayerIDs)})
		return
	}
	match, err = server.store.UpdateMatch(matchID, func(match *domain.Match) error {
		if !playerInTeam(*match, body.TeamID, playerID(request.Context())) {
			return errors.New("not a member of this team")
		}
		return match.ConsumeSL(body.TeamID, body.Kind == "combat")
	})
	if err != nil {
		writeError(writer, http.StatusConflict, "sl_rejected", err.Error())
		return
	}
	server.broadcastTeam(*team, "sl_authorized", map[string]any{"match_id": match.ID, "team_id": body.TeamID, "kind": body.Kind})
	server.broadcastMatch(match, "sl_consumed")
	writeJSON(writer, http.StatusOK, map[string]any{"authorized": true, "match": match})
}

func (server *Server) heartbeat(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		TeamID string `json:"team_id"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	_, err := server.store.UpdateMatch(request.PathValue("id"), func(match *domain.Match) error {
		if !playerInTeam(*match, body.TeamID, playerID(request.Context())) {
			return errors.New("not a member of this team")
		}
		team, err := match.Team(body.TeamID)
		if err == nil {
			team.Progress.LastEventAt = time.Now().UTC()
		}
		return err
	})
	if err != nil {
		writeError(writer, http.StatusConflict, "heartbeat_rejected", err.Error())
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) ready(writer http.ResponseWriter, request *http.Request) {
	matchID, id := request.PathValue("id"), playerID(request.Context())
	match, err := server.store.Match(matchID)
	if err != nil || !playerInMatch(match, id) {
		writeError(writer, http.StatusForbidden, "ready_rejected", "not a match participant")
		return
	}
	if match.StartScheduled {
		writeJSON(writer, http.StatusOK, map[string]any{"scheduled": true, "start_at": match.StartAt, "server_time": time.Now().UTC()})
		return
	}
	server.readyMu.Lock()
	ready := server.matchReady[matchID]
	if ready == nil {
		ready = make(map[string]bool)
		server.matchReady[matchID] = ready
	}
	ready[id] = true
	count, required := len(ready), match.TeamSize*2
	if count < required {
		server.readyMu.Unlock()
		server.broadcastMatchPayload(match, "ready_status", map[string]any{"match_id": matchID, "ready": count, "required": required, "server_time": time.Now().UTC()})
		writeJSON(writer, http.StatusAccepted, map[string]any{"scheduled": false, "ready": count, "required": required, "server_time": time.Now().UTC()})
		return
	}
	delete(server.matchReady, matchID)
	server.readyMu.Unlock()
	startAt := time.Now().UTC().Add(10 * time.Second)
	match, err = server.store.UpdateMatch(matchID, func(stored *domain.Match) error { stored.StartAt = startAt; stored.StartScheduled = true; return nil })
	if err != nil {
		writeError(writer, http.StatusConflict, "ready_rejected", err.Error())
		return
	}
	server.broadcastMatchPayload(match, "start_scheduled", map[string]any{"match_id": matchID, "start_at": startAt, "server_time": time.Now().UTC()})
	writeJSON(writer, http.StatusOK, map[string]any{"scheduled": true, "start_at": startAt, "server_time": time.Now().UTC()})
}

func (server *Server) abandon(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		TeamID string `json:"team_id"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	match, err := server.store.UpdateMatch(request.PathValue("id"), func(match *domain.Match) error {
		if !playerInTeam(*match, body.TeamID, playerID(request.Context())) {
			return errors.New("not a member of this team")
		}
		return match.MarkAbandoned(body.TeamID, time.Now().UTC())
	})
	if err != nil {
		writeError(writer, http.StatusConflict, "abandon_rejected", err.Error())
		return
	}
	event := "abandon_pending"
	if !match.CompletedAt.IsZero() {
		event = "match_finished"
	}
	server.broadcastMatch(match, event)
	if !match.CompletedAt.IsZero() {
		server.tryVerify(match)
	}
	writeJSON(writer, http.StatusOK, match)
}

func (server *Server) integrity(writer http.ResponseWriter, request *http.Request) {
	var report domain.IntegrityReport
	if err := decodeJSON(request, &report); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	decision := server.antiCheat.EvaluatePlayer(playerID(request.Context()), report)
	status := http.StatusOK
	if !decision.Certified {
		status = http.StatusForbidden
	}
	writeJSON(writer, status, decision)
}

func (server *Server) telemetry(writer http.ResponseWriter, request *http.Request) {
	idempotency := request.Header.Get("Idempotency-Key")
	if idempotency == "" {
		writeError(writer, http.StatusBadRequest, "missing_idempotency_key", "Idempotency-Key is required")
		return
	}
	var events []domain.TelemetryEvent
	if err := decodeJSON(request, &events); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if server.store.HasIdempotency(idempotency) {
		writeJSON(writer, http.StatusAccepted, map[string]any{"accepted": true, "duplicate": true})
		return
	}
	if len(events) == 0 {
		writeError(writer, http.StatusBadRequest, "empty_telemetry", "at least one event is required")
		return
	}
	currentPlayer := playerID(request.Context())
	matchID, teamID := events[0].MatchID, events[0].TeamID
	for index := range events {
		event := &events[index]
		if event.MatchID != matchID || event.TeamID != teamID {
			writeError(writer, http.StatusBadRequest, "mixed_telemetry", "one batch must contain one match and team")
			return
		}
		match, err := server.store.Match(event.MatchID)
		if err != nil || !playerInTeam(match, event.TeamID, currentPlayer) {
			writeError(writer, http.StatusForbidden, "forbidden", "telemetry does not belong to player")
			return
		}
		event.PlayerID = currentPlayer
	}
	expected, previous := uint64(1), ""
	for _, stored := range server.store.Telemetry(matchID) {
		if stored.PlayerID == currentPlayer && stored.Sequence >= expected {
			expected = stored.Sequence + 1
			previous = stored.Hash
		}
	}
	if err := server.antiCheat.ValidateTelemetry(currentPlayer, events, expected, previous); err != nil {
		writeError(writer, http.StatusUnprocessableEntity, "invalid_telemetry", err.Error())
		return
	}
	inserted := server.store.AppendTelemetry(idempotency, events)
	if inserted && server.archiver != nil {
		if err := server.archiver.Enqueue(currentPlayer, idempotency, events); err != nil {
			slog.Warn("evidence archive enqueue failed", "error", err, "match_id", matchID)
		}
	}
	if inserted {
		if match, err := server.store.Match(matchID); err == nil && !match.CompletedAt.IsZero() {
			server.tryVerify(match)
		}
	}
	writeJSON(writer, http.StatusAccepted, map[string]any{"accepted": true, "duplicate": !inserted})
}

func (server *Server) appeal(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		MatchID string `json:"match_id"`
		Kind    string `json:"kind"`
		Message string `json:"message"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if len(strings.TrimSpace(body.Message)) < 5 || len(body.Message) > 4000 {
		writeError(writer, http.StatusBadRequest, "invalid_message", "message must contain 5-4000 characters")
		return
	}
	appeal := domain.Appeal{ID: newID("a"), PlayerID: playerID(request.Context()), MatchID: body.MatchID, Kind: body.Kind, Message: body.Message, Status: "open", CreatedAt: time.Now().UTC()}
	server.store.PutAppeal(appeal)
	writeJSON(writer, http.StatusCreated, appeal)
}

func (server *Server) websocket(writer http.ResponseWriter, request *http.Request) {
	connection, err := websocket.Accept(writer, request, &websocket.AcceptOptions{OriginPatterns: []string{"*"}})
	if err != nil {
		return
	}
	defer connection.CloseNow()
	id := playerID(request.Context())
	unregister := server.hub.Register(id, connection)
	defer unregister()
	server.hub.Send(id, realtime.Envelope{Type: "connected", Payload: map[string]any{"server_time": time.Now().UTC()}})
	for {
		var envelope realtime.Envelope
		if err := wsjson.Read(request.Context(), connection, &envelope); err != nil {
			return
		}
		if envelope.Type == "heartbeat" {
			server.hub.Send(id, realtime.Envelope{Type: "heartbeat_ack", RequestID: envelope.RequestID, Payload: map[string]any{"server_time": time.Now().UTC()}})
		}
	}
}

func (server *Server) verifyMatch(writer http.ResponseWriter, request *http.Request) {
	match, err := server.rating.VerifyAndSettle(request.PathValue("id"), time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusConflict, "verify_failed", err.Error())
		return
	}
	server.broadcastMatch(match, "result_verified")
	writeJSON(writer, http.StatusOK, match)
}

func (server *Server) invalidateMatch(writer http.ResponseWriter, request *http.Request) {
	match, err := server.rating.Invalidate(request.PathValue("id"), time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusConflict, "invalidate_failed", err.Error())
		return
	}
	server.broadcastMatch(match, "result_rejected")
	writeJSON(writer, http.StatusOK, match)
}
func (server *Server) matchEvidence(writer http.ResponseWriter, request *http.Request) {
	match, err := server.store.Match(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "match not found")
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"match": match, "telemetry": server.store.Telemetry(match.ID)})
}

func (server *Server) approveCosmetic(writer http.ResponseWriter, request *http.Request) {
	server.antiCheat.ApproveCosmetic(request.PathValue("id"))
	writer.WriteHeader(http.StatusNoContent)
}

func (server *Server) banPlayer(writer http.ResponseWriter, request *http.Request) {
	player, err := server.store.Player(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	var body struct {
		Hours int `json:"hours"`
	}
	_ = decodeJSON(request, &body)
	if body.Hours <= 0 {
		body.Hours = 24
	}
	player.BannedUntil = time.Now().UTC().Add(time.Duration(body.Hours) * time.Hour)
	server.store.PutPlayer(player)
	writeJSON(writer, http.StatusOK, player)
}

func (server *Server) unbanPlayer(writer http.ResponseWriter, request *http.Request) {
	player, err := server.store.Player(request.PathValue("id"))
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "player not found")
		return
	}
	player.BannedUntil = time.Time{}
	server.store.PutPlayer(player)
	writeJSON(writer, http.StatusOK, player)
}

func (server *Server) adjustRating(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		SeasonID string             `json:"season_id"`
		Scope    domain.RatingScope `json:"scope"`
		HeroID   domain.HeroID      `json:"hero_id"`
		Delta    int                `json:"delta"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.SeasonID == "" || body.Delta < -1000 || body.Delta > 1000 {
		writeError(writer, http.StatusBadRequest, "invalid_adjustment", "season_id is required and delta must be within -1000..1000")
		return
	}
	validScope := body.Scope == domain.ScopeTeam || body.Scope == domain.Scope1v1 || body.Scope == domain.ScopeCasualTeam || body.Scope == domain.ScopeCasual1v1
	if !validScope {
		writeError(writer, http.StatusBadRequest, "invalid_scope", "unsupported rating scope")
		return
	}
	if body.Scope == domain.Scope1v1 || body.Scope == domain.ScopeCasual1v1 {
		if _, ok := domain.PlayableHeroes[body.HeroID]; !ok {
			writeError(writer, http.StatusBadRequest, "invalid_hero", "hero-scoped rating requires a supported hero")
			return
		}
	} else {
		body.HeroID = ""
	}
	rating := server.store.Rating(request.PathValue("id"), body.SeasonID, body.Scope, body.HeroID)
	rating.Value += body.Delta
	rating.UpdatedAt = time.Now().UTC()
	server.store.PutRating(rating)
	writeJSON(writer, http.StatusOK, rating)
}

func (server *Server) listAppeals(writer http.ResponseWriter, request *http.Request) {
	limit, _ := strconv.Atoi(request.URL.Query().Get("limit"))
	writeJSON(writer, http.StatusOK, server.store.Appeals(request.URL.Query().Get("status"), limit))
}
func (server *Server) resolveAppeal(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, "bad_json", err.Error())
		return
	}
	if body.Status != "accepted" && body.Status != "rejected" {
		writeError(writer, http.StatusBadRequest, "invalid_status", "status must be accepted or rejected")
		return
	}
	appeal, err := server.store.UpdateAppeal(request.PathValue("id"), func(value *domain.Appeal) error { value.Status = body.Status; return nil })
	if err != nil {
		writeError(writer, http.StatusNotFound, "not_found", "appeal not found")
		return
	}
	writeJSON(writer, http.StatusOK, appeal)
}

func (server *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		token := strings.TrimSpace(strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer "))
		if token == "" {
			token = request.URL.Query().Get("access_token")
		}
		claims, err := server.auth.Verify(token)
		if err != nil {
			writeError(writer, http.StatusUnauthorized, "unauthorized", err.Error())
			return
		}
		if claims.Kind != "access" {
			writeError(writer, http.StatusUnauthorized, "unauthorized", "access token required")
			return
		}
		player, err := server.store.Player(claims.PlayerID)
		if err != nil {
			writeError(writer, http.StatusUnauthorized, "unauthorized", "player no longer exists")
			return
		}
		if player.BannedUntil.After(time.Now().UTC()) {
			writeError(writer, http.StatusForbidden, "banned", "account is temporarily banned")
			return
		}
		next.ServeHTTP(writer, request.WithContext(context.WithValue(request.Context(), playerContextKey{}, claims.PlayerID)))
	})
}

func (server *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Admin-Token") != server.config.AdminToken {
			writeError(writer, http.StatusUnauthorized, "unauthorized", "invalid admin token")
			return
		}
		next(writer, request)
	}
}

func (server *Server) broadcastMatch(match domain.Match, eventType string) {
	for _, team := range match.Teams {
		for _, id := range team.PlayerIDs {
			server.hub.Send(id, realtime.Envelope{Type: eventType, Payload: match})
		}
	}
}

func (server *Server) broadcastTeam(team domain.Team, eventType string, payload any) {
	for _, playerID := range team.PlayerIDs {
		server.hub.Send(playerID, realtime.Envelope{Type: eventType, Payload: payload})
	}
}

func (server *Server) broadcastMatchPayload(match domain.Match, eventType string, payload any) {
	for _, team := range match.Teams {
		server.broadcastTeam(team, eventType, payload)
	}
}

func (server *Server) notifyAssignments(match domain.Match) {
	for teamIndex, team := range match.Teams {
		for playerIndex, playerID := range team.PlayerIDs {
			role := "join"
			if playerIndex == 0 {
				role = "host"
			}
			hero := domain.HeroID("")
			if playerIndex < len(team.Heroes) {
				hero = team.Heroes[playerIndex]
			}
			server.hub.Send(playerID, realtime.Envelope{Type: "match_found", Payload: map[string]any{"match_id": match.ID, "team_id": team.ID, "team_index": teamIndex, "steam_lobby_role": role, "start_at": match.StartAt, "team_size": match.TeamSize, "hero_id": hero, "rules": match.Rules, "server_time": time.Now().UTC()}})
		}
	}
}

func (server *Server) tryVerify(match domain.Match) {
	if match.CompletedAt.IsZero() || match.Verification == domain.VerificationVerified || match.Verification == domain.VerificationRejected {
		return
	}
	ready, suspicious := server.evidenceState(match)
	if !ready {
		return
	}
	if suspicious {
		updated, err := server.store.UpdateMatch(match.ID, func(stored *domain.Match) error { stored.Verification = domain.VerificationReview; return nil })
		if err == nil {
			server.broadcastMatch(updated, "result_under_review")
		}
		return
	}
	settled, err := server.rating.VerifyAndSettle(match.ID, time.Now().UTC())
	if err == nil {
		server.broadcastMatch(settled, "result_verified")
	}
}

func (server *Server) evidenceState(match domain.Match) (bool, bool) {
	events := server.store.Telemetry(match.ID)
	if len(events) == 0 {
		return false, false
	}
	started := make(map[string]bool)
	terminalTeams := make(map[string]bool)
	checksums := make(map[string]map[string]string)
	roomCombat := make(map[string]bool)
	roomKnown := make(map[string]bool)
	suspicious := false
	for _, event := range events {
		if event.Type == "run_started" {
			started[event.PlayerID] = true
			if seed := fmt.Sprint(event.Payload["seed"]); seed != "" && seed != match.Rules.Seed {
				suspicious = true
			}
			if asc, ok := event.Payload["ascension"].(float64); ok && int(asc) != match.Rules.Ascension {
				suspicious = true
			}
		}
		if event.Type == "victory" || event.Type == "death" || event.Type == "abandon" || event.Type == "official_abandon" {
			terminalTeams[event.TeamID] = true
		}
		if event.Type == "official_state_diverged" {
			suspicious = true
		}
		if event.Type == "official_checksum" {
			id, value := fmt.Sprint(event.Payload["checksum_id"]), fmt.Sprint(event.Payload["checksum"])
			if checksums[event.TeamID] == nil {
				checksums[event.TeamID] = make(map[string]string)
			}
			if existing, ok := checksums[event.TeamID][id]; ok && existing != value {
				suspicious = true
			} else {
				checksums[event.TeamID][id] = value
			}
		}
		if event.Type == "room_entered" {
			roomKnown[event.PlayerID] = true
			roomCombat[event.PlayerID] = strings.Contains(strings.ToLower(fmt.Sprint(event.Payload["room_type"])), "combat")
		}
		if event.Type == "combat_sl" && (!roomKnown[event.PlayerID] || !roomCombat[event.PlayerID]) {
			suspicious = true
		}
		if event.Type == "room_sl" && (!roomKnown[event.PlayerID] || roomCombat[event.PlayerID]) {
			suspicious = true
		}
	}
	for _, team := range match.Teams {
		for _, player := range team.PlayerIDs {
			if !started[player] {
				return false, suspicious
			}
		}
	}
	if match.WinnerTeamID != "" {
		winner, _ := match.Team(match.WinnerTeamID)
		if winner.Progress.Status == domain.StatusVictory && !terminalTeams[winner.ID] {
			return false, suspicious
		}
	}
	for _, team := range match.Teams {
		if team.Progress.Status == domain.StatusAbandoned && !terminalTeams[team.ID] {
			return false, suspicious
		}
	}
	return true, suspicious
}

func (server *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		start := time.Now()
		next.ServeHTTP(writer, request)
		slog.Info("http_request", "method", request.Method, "path", request.URL.Path, "duration_ms", time.Since(start).Milliseconds())
	})
}

func (server *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			if value := recover(); value != nil {
				slog.Error("panic", "error", value)
				writeError(writer, http.StatusInternalServerError, "internal_error", "unexpected server error")
			}
		}()
		next.ServeHTTP(writer, request)
	})
}

func playerID(ctx context.Context) string {
	value, _ := ctx.Value(playerContextKey{}).(string)
	return value
}

func playerInMatch(match domain.Match, playerID string) bool {
	for _, team := range match.Teams {
		if contains(team.PlayerIDs, playerID) {
			return true
		}
	}
	return false
}
func playerInTeam(match domain.Match, teamID, playerID string) bool {
	for _, team := range match.Teams {
		if team.ID == teamID {
			return contains(team.PlayerIDs, playerID)
		}
	}
	return false
}
func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
func remove(values []string, value string) []string {
	result := make([]string, 0, len(values))
	for _, candidate := range values {
		if candidate != value {
			result = append(result, candidate)
		}
	}
	return result
}

func decodeJSON(request *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(request.Body, (2<<20)+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request contains trailing JSON values")
		}
		return err
	}
	return nil
}
func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
func writeError(writer http.ResponseWriter, status int, code, message string) {
	writeJSON(writer, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func newID(prefix string) string {
	value := make([]byte, 12)
	_, _ = rand.Read(value)
	return prefix + "_" + hex.EncodeToString(value)
}
func randomCode(length int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	value := make([]byte, length)
	random := make([]byte, length)
	_, _ = rand.Read(random)
	for i := range value {
		value[i] = alphabet[int(random[i])%len(alphabet)]
	}
	return string(value)
}

var _ = fmt.Sprintf
