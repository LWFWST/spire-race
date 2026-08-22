package store

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"spirerace/backend/internal/domain"
)

var ErrNotFound = errors.New("not found")

type Memory struct {
	mu        sync.RWMutex
	players   map[string]domain.Player
	steam     map[string]string
	friends   map[string]domain.Friendship
	ratings   map[string]domain.Rating
	parties   map[string]domain.Party
	rooms     map[string]domain.Room
	matches   map[string]domain.Match
	events    map[string][]domain.TelemetryEvent
	appeals   map[string]domain.Appeal
	processed map[string]time.Time
}

func NewMemory() *Memory {
	return &Memory{
		players: make(map[string]domain.Player), ratings: make(map[string]domain.Rating), friends: make(map[string]domain.Friendship),
		steam: make(map[string]string), parties: make(map[string]domain.Party),
		rooms: make(map[string]domain.Room), matches: make(map[string]domain.Match),
		events: make(map[string][]domain.TelemetryEvent), appeals: make(map[string]domain.Appeal),
		processed: make(map[string]time.Time),
	}
}

func (memory *Memory) SearchPlayers(query string, limit int) []domain.Player {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	result := make([]domain.Player, 0, limit)
	for _, player := range memory.players {
		if strings.Contains(strings.ToLower(player.DisplayName), query) || strings.EqualFold(player.ID, query) {
			result = append(result, player)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].DisplayName) < strings.ToLower(result[j].DisplayName)
	})
	if len(result) > limit {
		result = result[:limit]
	}
	return result
}

func (memory *Memory) PutFriendship(friendship domain.Friendship) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.friends[friendKey(friendship.PlayerA, friendship.PlayerB)] = friendship
}

func (memory *Memory) Friendship(playerA, playerB string) (domain.Friendship, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	friendship, ok := memory.friends[friendKey(playerA, playerB)]
	if !ok {
		return domain.Friendship{}, ErrNotFound
	}
	return friendship, nil
}

func (memory *Memory) Friendships(playerID string) []domain.Friendship {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := []domain.Friendship{}
	for _, friendship := range memory.friends {
		if friendship.PlayerA == playerID || friendship.PlayerB == playerID {
			result = append(result, friendship)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UpdatedAt.After(result[j].UpdatedAt) })
	return result
}

func (memory *Memory) DeleteFriendship(playerA, playerB string) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	delete(memory.friends, friendKey(playerA, playerB))
}

func (memory *Memory) PutPlayer(player domain.Player) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.players[player.ID] = player
	if player.SteamID != "" {
		memory.steam[player.SteamID] = player.ID
	}
}

func (memory *Memory) Player(id string) (domain.Player, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	player, ok := memory.players[id]
	if !ok {
		return domain.Player{}, ErrNotFound
	}
	return player, nil
}

func (memory *Memory) PlayerBySteamID(steamID string) (domain.Player, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	id, ok := memory.steam[steamID]
	if !ok {
		return domain.Player{}, ErrNotFound
	}
	return memory.players[id], nil
}

func (memory *Memory) PutRating(rating domain.Rating) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.ratings[ratingKey(rating.PlayerID, rating.SeasonID, rating.Scope, rating.HeroID)] = rating
}

func (memory *Memory) Rating(playerID, seasonID string, scope domain.RatingScope, hero domain.HeroID) domain.Rating {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	rating, ok := memory.ratings[ratingKey(playerID, seasonID, scope, hero)]
	if !ok {
		value := 1000
		if strings.HasPrefix(seasonID, "S") {
			var previous domain.Rating
			found := false
			for _, candidate := range memory.ratings {
				if candidate.PlayerID == playerID && candidate.Scope == scope && candidate.HeroID == hero && candidate.SeasonID < seasonID && strings.HasPrefix(candidate.SeasonID, "S") && (!found || candidate.SeasonID > previous.SeasonID) {
					previous = candidate
					found = true
				}
			}
			if found {
				value = domain.SoftReset(previous.Value)
			}
		}
		return domain.Rating{PlayerID: playerID, SeasonID: seasonID, Scope: scope, HeroID: hero, Value: value}
	}
	return rating
}

func (memory *Memory) Leaderboard(seasonID string, scope domain.RatingScope, hero domain.HeroID, limit int) []domain.LeaderboardEntry {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	ratings := make([]domain.Rating, 0)
	for _, rating := range memory.ratings {
		if rating.SeasonID == seasonID && rating.Scope == scope && rating.HeroID == hero {
			ratings = append(ratings, rating)
		}
	}
	sort.Slice(ratings, func(i, j int) bool {
		if ratings[i].Value == ratings[j].Value {
			return ratings[i].UpdatedAt.Before(ratings[j].UpdatedAt)
		}
		return ratings[i].Value > ratings[j].Value
	})
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	if len(ratings) > limit {
		ratings = ratings[:limit]
	}
	entries := make([]domain.LeaderboardEntry, 0, len(ratings))
	for index, rating := range ratings {
		player := memory.players[rating.PlayerID]
		entries = append(entries, domain.LeaderboardEntry{
			Position: index + 1, PlayerID: rating.PlayerID, DisplayName: player.DisplayName,
			Rating: rating.Value, Games: rating.Games, Wins: rating.Wins,
			RankName: domain.RankName(rating.Value, rating.Games),
		})
	}
	return entries
}

func (memory *Memory) LeaderboardAround(seasonID string, scope domain.RatingScope, hero domain.HeroID, playerID string, radius int) []domain.LeaderboardEntry {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	ratings := make([]domain.Rating, 0)
	for _, rating := range memory.ratings {
		if rating.SeasonID == seasonID && rating.Scope == scope && rating.HeroID == hero {
			ratings = append(ratings, rating)
		}
	}
	sort.Slice(ratings, func(i, j int) bool {
		if ratings[i].Value == ratings[j].Value {
			return ratings[i].UpdatedAt.Before(ratings[j].UpdatedAt)
		}
		return ratings[i].Value > ratings[j].Value
	})
	center := -1
	for i, rating := range ratings {
		if rating.PlayerID == playerID {
			center = i
			break
		}
	}
	if center < 0 {
		return nil
	}
	start, end := center-radius, center+radius+1
	if start < 0 {
		start = 0
	}
	if end > len(ratings) {
		end = len(ratings)
	}
	result := make([]domain.LeaderboardEntry, 0, end-start)
	for i := start; i < end; i++ {
		rating := ratings[i]
		player := memory.players[rating.PlayerID]
		result = append(result, domain.LeaderboardEntry{Position: i + 1, PlayerID: rating.PlayerID, DisplayName: player.DisplayName, Rating: rating.Value, Games: rating.Games, Wins: rating.Wins, RankName: domain.RankName(rating.Value, rating.Games)})
	}
	return result
}

func (memory *Memory) PutParty(party domain.Party) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.parties[party.ID] = party
}

func (memory *Memory) Party(id string) (domain.Party, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	party, ok := memory.parties[id]
	if !ok {
		return domain.Party{}, ErrNotFound
	}
	return party, nil
}

func (memory *Memory) PartyByCode(code string) (domain.Party, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	for _, party := range memory.parties {
		if strings.EqualFold(party.Code, code) {
			return party, nil
		}
	}
	return domain.Party{}, ErrNotFound
}

func (memory *Memory) DeleteParty(id string) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	delete(memory.parties, id)
}

func (memory *Memory) PutRoom(room domain.Room) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.rooms[room.ID] = room
}

func (memory *Memory) Room(id string) (domain.Room, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	room, ok := memory.rooms[id]
	if !ok {
		return domain.Room{}, ErrNotFound
	}
	return room, nil
}

func (memory *Memory) RoomByCode(code string) (domain.Room, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	for _, room := range memory.rooms {
		if strings.EqualFold(room.Code, code) {
			return room, nil
		}
	}
	return domain.Room{}, ErrNotFound
}

func (memory *Memory) Rooms() []domain.Room {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	rooms := make([]domain.Room, 0, len(memory.rooms))
	for _, room := range memory.rooms {
		rooms = append(rooms, room)
	}
	sort.Slice(rooms, func(i, j int) bool { return rooms[i].CreatedAt.After(rooms[j].CreatedAt) })
	return rooms
}

func (memory *Memory) DeleteRoom(id string) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	delete(memory.rooms, id)
}

func (memory *Memory) PutMatch(match domain.Match) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.matches[match.ID] = match
}

func (memory *Memory) Match(id string) (domain.Match, error) {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	match, ok := memory.matches[id]
	if !ok {
		return domain.Match{}, ErrNotFound
	}
	return match, nil
}

func (memory *Memory) UpdateMatch(id string, update func(*domain.Match) error) (domain.Match, error) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	match, ok := memory.matches[id]
	if !ok {
		return domain.Match{}, ErrNotFound
	}
	if err := update(&match); err != nil {
		return domain.Match{}, err
	}
	memory.matches[id] = match
	return match, nil
}

func (memory *Memory) PlayerMatches(playerID string, limit int) []domain.Match {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := make([]domain.Match, 0)
	for _, match := range memory.matches {
		for _, team := range match.Teams {
			for _, id := range team.PlayerIDs {
				if id == playerID {
					result = append(result, match)
				}
			}
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

func (memory *Memory) SweepMatches(now time.Time) []domain.Match {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	completed := make([]domain.Match, 0)
	for id, match := range memory.matches {
		if !match.CompletedAt.IsZero() {
			continue
		}
		if !now.Before(match.StartAt) {
			for teamIndex := range match.Teams {
				progress := &match.Teams[teamIndex].Progress
				if progress.Status != domain.StatusAbandoned && !progress.LastEventAt.IsZero() && now.Sub(progress.LastEventAt) > 10*time.Minute {
					_ = match.MarkAbandoned(match.Teams[teamIndex].ID, now)
				}
			}
		}
		if match.MaybeFinalize(now) {
			memory.matches[id] = match
			completed = append(completed, match)
			continue
		}
		memory.matches[id] = match
	}
	return completed
}

func (memory *Memory) AppendTelemetry(idempotencyKey string, events []domain.TelemetryEvent) bool {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	if _, ok := memory.processed[idempotencyKey]; ok {
		return false
	}
	for _, event := range events {
		memory.events[event.MatchID] = append(memory.events[event.MatchID], event)
	}
	memory.processed[idempotencyKey] = time.Now().UTC()
	return true
}

func (memory *Memory) HasIdempotency(key string) bool {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	_, ok := memory.processed[key]
	return ok
}

func (memory *Memory) Telemetry(matchID string) []domain.TelemetryEvent {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	return append([]domain.TelemetryEvent(nil), memory.events[matchID]...)
}

func (memory *Memory) PutAppeal(appeal domain.Appeal) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	memory.appeals[appeal.ID] = appeal
}

func (memory *Memory) Appeals(status string, limit int) []domain.Appeal {
	memory.mu.RLock()
	defer memory.mu.RUnlock()
	result := []domain.Appeal{}
	for _, appeal := range memory.appeals {
		if status == "" || appeal.Status == status {
			result = append(result, appeal)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.Before(result[j].CreatedAt) })
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if len(result) > limit {
		result = result[:limit]
	}
	return result
}

func (memory *Memory) UpdateAppeal(id string, update func(*domain.Appeal) error) (domain.Appeal, error) {
	memory.mu.Lock()
	defer memory.mu.Unlock()
	appeal, ok := memory.appeals[id]
	if !ok {
		return domain.Appeal{}, ErrNotFound
	}
	if err := update(&appeal); err != nil {
		return domain.Appeal{}, err
	}
	memory.appeals[id] = appeal
	return appeal, nil
}

func ratingKey(playerID, seasonID string, scope domain.RatingScope, hero domain.HeroID) string {
	return playerID + "\x00" + seasonID + "\x00" + string(scope) + "\x00" + string(hero)
}

func friendKey(playerA, playerB string) string {
	if playerA > playerB {
		playerA, playerB = playerB, playerA
	}
	return playerA + "\x00" + playerB
}
