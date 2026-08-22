package matchmaking

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/realtime"
)

type repository interface {
	Party(string) (domain.Party, error)
	Rating(string, string, domain.RatingScope, domain.HeroID) domain.Rating
	PutMatch(domain.Match)
	PlayerMatches(string, int) []domain.Match
}

type Entry struct {
	TicketID  string              `json:"ticket_id"`
	PlayerIDs []string            `json:"player_ids"`
	Heroes    []domain.HeroID     `json:"heroes"`
	Request   domain.QueueRequest `json:"request"`
	Rating    int                 `json:"rating"`
	QueuedAt  time.Time           `json:"queued_at"`
}

type Service struct {
	mu          sync.Mutex
	repository  repository
	hub         *realtime.Hub
	entries     []Entry
	queuedUsers map[string]string
	now         func() time.Time
}

func New(repository repository, hub *realtime.Hub) *Service {
	return &Service{repository: repository, hub: hub, queuedUsers: make(map[string]string), now: func() time.Time { return time.Now().UTC() }}
}

func (service *Service) Enqueue(playerID string, request domain.QueueRequest) (Entry, error) {
	if err := domain.ValidateQueueRequest(request); err != nil {
		return Entry{}, err
	}
	members := []string{playerID}
	if request.PartyID != "" {
		party, err := service.repository.Party(request.PartyID)
		if err != nil {
			return Entry{}, err
		}
		if party.OwnerID != playerID {
			return Entry{}, errors.New("only the party owner can queue")
		}
		members = append([]string(nil), party.Members...)
	}
	if len(members) == 0 || len(members) > request.TeamSize {
		return Entry{}, errors.New("party size exceeds requested team size")
	}

	scope, hero := ratingScope(request)
	totalRating := 0
	for _, member := range members {
		totalRating += service.repository.Rating(member, SeasonID(service.now()), scope, hero).Value
	}
	entry := Entry{
		TicketID: id("q"), PlayerIDs: members, Request: request,
		Rating: totalRating / len(members), QueuedAt: service.now(),
	}
	if request.TeamSize == 1 {
		entry.Heroes = []domain.HeroID{request.HeroID}
	}

	service.mu.Lock()
	defer service.mu.Unlock()
	for _, member := range members {
		if _, ok := service.queuedUsers[member]; ok {
			return Entry{}, errors.New("a party member is already queued")
		}
	}
	service.entries = append(service.entries, entry)
	for _, member := range members {
		service.queuedUsers[member] = entry.TicketID
	}
	return entry, nil
}

func (service *Service) Cancel(playerID string) bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	ticket, ok := service.queuedUsers[playerID]
	if !ok {
		return false
	}
	for index, entry := range service.entries {
		if entry.TicketID != ticket {
			continue
		}
		for _, member := range entry.PlayerIDs {
			delete(service.queuedUsers, member)
		}
		service.entries = append(service.entries[:index], service.entries[index+1:]...)
		return true
	}
	return false
}

func (service *Service) Ticket(playerID string) (Entry, bool) {
	service.mu.Lock()
	defer service.mu.Unlock()
	ticket, ok := service.queuedUsers[playerID]
	if !ok {
		return Entry{}, false
	}
	for _, entry := range service.entries {
		if entry.TicketID == ticket {
			return entry, true
		}
	}
	return Entry{}, false
}

func (service *Service) Tick() []domain.Match {
	service.mu.Lock()
	defer service.mu.Unlock()
	matches := make([]domain.Match, 0)
	for {
		selected := service.selectEntries()
		if len(selected) == 0 {
			break
		}
		match := service.createMatch(selected)
		service.removeSelected(selected)
		service.repository.PutMatch(match)
		matches = append(matches, match)
		service.notify(match)
	}
	return matches
}

func (service *Service) selectEntries() []int {
	if len(service.entries) < 2 {
		return nil
	}
	for start := range service.entries {
		first := service.entries[start]
		teamA := []int{start}
		countA := len(first.PlayerIDs)
		for index := start + 1; index < len(service.entries) && countA < first.Request.TeamSize; index++ {
			candidate := service.entries[index]
			if compatible(first, candidate) && countA+len(candidate.PlayerIDs) <= first.Request.TeamSize {
				teamA = append(teamA, index)
				countA += len(candidate.PlayerIDs)
			}
		}
		if countA != first.Request.TeamSize {
			continue
		}
		teamB := make([]int, 0)
		countB := 0
		for index := start + 1; index < len(service.entries) && countB < first.Request.TeamSize; index++ {
			if contains(teamA, index) {
				continue
			}
			candidate := service.entries[index]
			if compatible(first, candidate) && countB+len(candidate.PlayerIDs) <= first.Request.TeamSize {
				teamB = append(teamB, index)
				countB += len(candidate.PlayerIDs)
			}
		}
		if countB != first.Request.TeamSize {
			continue
		}
		ratingA := averageRating(service.entries, teamA)
		ratingB := averageRating(service.entries, teamB)
		if service.recentOpponents(teamA, teamB) && minDuration(service.now().Sub(oldest(service.entries, teamA)), service.now().Sub(oldest(service.entries, teamB))) < 60*time.Second {
			continue
		}
		window := min(matchWindow(service.now().Sub(oldest(service.entries, teamA))), matchWindow(service.now().Sub(oldest(service.entries, teamB))))
		if abs(ratingA-ratingB) <= window {
			return append(teamA, teamB...)
		}
	}
	return nil
}

func (service *Service) recentOpponents(teamA, teamB []int) bool {
	playersA, playersB := entryPlayers(service.entries, teamA), entryPlayers(service.entries, teamB)
	setB := make(map[string]struct{}, len(playersB))
	for _, id := range playersB {
		setB[id] = struct{}{}
	}
	cutoff := service.now().Add(-30 * time.Minute)
	for _, player := range playersA {
		for _, match := range service.repository.PlayerMatches(player, 20) {
			if match.CreatedAt.Before(cutoff) {
				continue
			}
			teamIndex := -1
			for i, team := range match.Teams {
				for _, id := range team.PlayerIDs {
					if id == player {
						teamIndex = i
						break
					}
				}
			}
			if teamIndex < 0 {
				continue
			}
			for _, opponent := range match.Teams[1-teamIndex].PlayerIDs {
				if _, ok := setB[opponent]; ok {
					return true
				}
			}
		}
	}
	return false
}

func entryPlayers(entries []Entry, indexes []int) []string {
	result := []string{}
	for _, index := range indexes {
		result = append(result, entries[index].PlayerIDs...)
	}
	return result
}

func (service *Service) createMatch(selected []int) domain.Match {
	base := service.entries[selected[0]]
	teamSize := base.Request.TeamSize
	teams := [2]domain.Team{}
	selectedOffset := 0
	for teamIndex := 0; teamIndex < 2; teamIndex++ {
		team := domain.Team{ID: id("t")}
		ratingTotal := 0
		for len(team.PlayerIDs) < teamSize {
			entry := service.entries[selected[selectedOffset]]
			selectedOffset++
			team.PlayerIDs = append(team.PlayerIDs, entry.PlayerIDs...)
			team.Heroes = append(team.Heroes, entry.Heroes...)
			ratingTotal += entry.Rating * len(entry.PlayerIDs)
		}
		team.Rating = ratingTotal / teamSize
		team.Progress = domain.TeamProgress{
			TeamID: team.ID, Attempt: 1, Status: domain.StatusReady,
			CombatSLRemaining: 0, RoomSLRemaining: 0, LastEventAt: service.now(),
		}
		teams[teamIndex] = team
	}
	rules := domain.CompetitiveRules(base.Request.Mode)
	for index := range teams {
		teams[index].Progress.CombatSLRemaining = rules.CombatSL
		teams[index].Progress.RoomSLRemaining = rules.RoomSL
	}
	now := service.now()
	return domain.Match{
		ID: id("m"), Mode: base.Request.Mode, TeamSize: teamSize, Rules: rules, Teams: teams,
		CreatedAt: now, StartAt: now.Add(10 * time.Minute), Verification: domain.VerificationPending,
	}
}

func (service *Service) removeSelected(selected []int) {
	sort.Sort(sort.Reverse(sort.IntSlice(selected)))
	for _, index := range selected {
		entry := service.entries[index]
		for _, playerID := range entry.PlayerIDs {
			delete(service.queuedUsers, playerID)
		}
		service.entries = append(service.entries[:index], service.entries[index+1:]...)
	}
}

func (service *Service) notify(match domain.Match) {
	for teamIndex, team := range match.Teams {
		role := "join"
		if len(team.PlayerIDs) > 0 {
			role = "host"
		}
		for playerIndex, playerID := range team.PlayerIDs {
			playerRole := "join"
			if playerIndex == 0 {
				playerRole = role
			}
			heroID := domain.HeroID("")
			if playerIndex < len(team.Heroes) {
				heroID = team.Heroes[playerIndex]
			}
			service.hub.Send(playerID, realtime.Envelope{Type: "match_found", Payload: map[string]any{
				"match_id": match.ID, "team_id": team.ID, "team_index": teamIndex,
				"steam_lobby_role": playerRole, "start_at": match.StartAt, "team_size": match.TeamSize,
				"hero_id": heroID, "rules": match.Rules, "server_time": service.now(),
			}})
		}
	}
}

func compatible(a, b Entry) bool {
	if a.Request.Mode != b.Request.Mode || a.Request.TeamSize != b.Request.TeamSize {
		return false
	}
	if a.Request.TeamSize == 1 && a.Request.HeroID != b.Request.HeroID {
		return false
	}
	return true
}

func ratingScope(request domain.QueueRequest) (domain.RatingScope, domain.HeroID) {
	if request.Mode == domain.ModeCasual {
		if request.TeamSize == 1 {
			return domain.ScopeCasual1v1, request.HeroID
		}
		return domain.ScopeCasualTeam, ""
	}
	if request.TeamSize == 1 {
		return domain.Scope1v1, request.HeroID
	}
	return domain.ScopeTeam, ""
}

func SeasonID(now time.Time) string {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if now.Before(start) {
		return "S00"
	}
	season := int(now.Sub(start)/(8*7*24*time.Hour)) + 1
	return "S" + twoDigits(season)
}

func matchWindow(wait time.Duration) int {
	window := 75 + int(wait/(15*time.Second))*25
	if window > 400 {
		return 400
	}
	return window
}

func oldest(entries []Entry, indexes []int) time.Time {
	result := entries[indexes[0]].QueuedAt
	for _, index := range indexes[1:] {
		if entries[index].QueuedAt.Before(result) {
			result = entries[index].QueuedAt
		}
	}
	return result
}

func averageRating(entries []Entry, indexes []int) int {
	total, players := 0, 0
	for _, index := range indexes {
		total += entries[index].Rating * len(entries[index].PlayerIDs)
		players += len(entries[index].PlayerIDs)
	}
	return total / players
}

func contains(values []int, value int) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func id(prefix string) string {
	value := make([]byte, 10)
	_, _ = rand.Read(value)
	return prefix + "_" + hex.EncodeToString(value)
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
func twoDigits(value int) string { return fmt.Sprintf("%02d", value) }
