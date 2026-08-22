package rating

import (
	"testing"
	"time"

	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/matchmaking"
	"spirerace/backend/internal/store"
)

func TestRankedOneVsOneSettlementIsHeroScopedAndIdempotent(t *testing.T) {
	repository := store.NewMemory()
	now := time.Date(2026, 8, 21, 1, 0, 0, 0, time.UTC)
	match := domain.Match{ID: "m", Mode: domain.ModeRanked, TeamSize: 1, CreatedAt: now.Add(-time.Minute), CompletedAt: now, Verification: domain.VerificationPending, WinnerTeamID: "a", Teams: [2]domain.Team{
		{ID: "a", PlayerIDs: []string{"p1"}, Heroes: []domain.HeroID{domain.HeroIronclad}, Rating: 1000},
		{ID: "b", PlayerIDs: []string{"p2"}, Heroes: []domain.HeroID{domain.HeroIronclad}, Rating: 1000},
	}}
	repository.PutMatch(match)
	service := New(repository)
	settled, err := service.VerifyAndSettle("m", now)
	if err != nil {
		t.Fatal(err)
	}
	if settled.RatingDelta != 24 || settled.Verification != domain.VerificationVerified {
		t.Fatalf("unexpected settlement: %+v", settled)
	}
	season := matchmaking.SeasonID(match.CreatedAt)
	if got := repository.Rating("p1", season, domain.Scope1v1, domain.HeroIronclad); got.Value != 1024 || got.Games != 1 || got.Wins != 1 {
		t.Fatalf("winner rating: %+v", got)
	}
	if got := repository.Rating("p1", season, domain.ScopeTeam, ""); got.Value != 1000 || got.Games != 0 {
		t.Fatalf("team rating should be untouched: %+v", got)
	}
	if got := repository.Rating("p1", "lifetime", domain.Scope1v1, domain.HeroIronclad); got.Value != 1024 || got.Games != 1 {
		t.Fatalf("lifetime rating: %+v", got)
	}
	if _, err := service.VerifyAndSettle("m", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := repository.Rating("p1", season, domain.Scope1v1, domain.HeroIronclad); got.Games != 1 {
		t.Fatalf("settlement was applied twice: %+v", got)
	}
	invalidated, err := service.Invalidate("m", now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if invalidated.Verification != domain.VerificationRejected {
		t.Fatalf("invalidated match: %+v", invalidated)
	}
	if got := repository.Rating("p1", season, domain.Scope1v1, domain.HeroIronclad); got.Value != 1000 || got.Games != 0 || got.Wins != 0 {
		t.Fatalf("season rollback: %+v", got)
	}
	if got := repository.Rating("p1", "lifetime", domain.Scope1v1, domain.HeroIronclad); got.Value != 1000 || got.Games != 0 {
		t.Fatalf("lifetime rollback: %+v", got)
	}
}

func TestCasualSettlementUpdatesOnlyHiddenElo(t *testing.T) {
	repository := store.NewMemory()
	now := time.Date(2026, 8, 21, 1, 0, 0, 0, time.UTC)
	match := domain.Match{ID: "casual", Mode: domain.ModeCasual, TeamSize: 2, CreatedAt: now.Add(-time.Minute), CompletedAt: now, WinnerTeamID: "a", Teams: [2]domain.Team{{ID: "a", PlayerIDs: []string{"a1", "a2"}, Rating: 1000}, {ID: "b", PlayerIDs: []string{"b1", "b2"}, Rating: 1000}}}
	repository.PutMatch(match)
	settled, err := New(repository).VerifyAndSettle(match.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if settled.RatingDelta != 0 {
		t.Fatalf("hidden Elo leaked through public delta: %d", settled.RatingDelta)
	}
	season := matchmaking.SeasonID(match.CreatedAt)
	if got := repository.Rating("a1", season, domain.ScopeCasualTeam, ""); got.Value != 1024 || got.Wins != 1 {
		t.Fatalf("hidden winner rating: %+v", got)
	}
	if got := repository.Rating("a1", season, domain.ScopeTeam, ""); got.Value != 1000 || got.Games != 0 {
		t.Fatalf("public rating changed: %+v", got)
	}
}
