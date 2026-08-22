package store

import (
	"time"

	"spirerace/backend/internal/domain"
)

type Repository interface {
	PutPlayer(domain.Player)
	Player(string) (domain.Player, error)
	PlayerBySteamID(string) (domain.Player, error)
	SearchPlayers(string, int) []domain.Player
	PutFriendship(domain.Friendship)
	Friendship(string, string) (domain.Friendship, error)
	Friendships(string) []domain.Friendship
	DeleteFriendship(string, string)
	PutRating(domain.Rating)
	Rating(string, string, domain.RatingScope, domain.HeroID) domain.Rating
	Leaderboard(string, domain.RatingScope, domain.HeroID, int) []domain.LeaderboardEntry
	LeaderboardAround(string, domain.RatingScope, domain.HeroID, string, int) []domain.LeaderboardEntry
	PutParty(domain.Party)
	Party(string) (domain.Party, error)
	PartyByCode(string) (domain.Party, error)
	DeleteParty(string)
	PutRoom(domain.Room)
	Room(string) (domain.Room, error)
	RoomByCode(string) (domain.Room, error)
	Rooms() []domain.Room
	DeleteRoom(string)
	PutMatch(domain.Match)
	Match(string) (domain.Match, error)
	UpdateMatch(string, func(*domain.Match) error) (domain.Match, error)
	PlayerMatches(string, int) []domain.Match
	AppendTelemetry(string, []domain.TelemetryEvent) bool
	HasIdempotency(string) bool
	Telemetry(string) []domain.TelemetryEvent
	PutAppeal(domain.Appeal)
	Appeals(string, int) []domain.Appeal
	UpdateAppeal(string, func(*domain.Appeal) error) (domain.Appeal, error)
	SweepMatches(time.Time) []domain.Match
}

var _ Repository = (*Memory)(nil)
