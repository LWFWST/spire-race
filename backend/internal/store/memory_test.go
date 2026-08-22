package store

import (
	"testing"

	"spirerace/backend/internal/domain"
)

func TestNewSeasonUsesSoftResetWithoutCopyingGames(t *testing.T) {
	repository := NewMemory()
	repository.PutRating(domain.Rating{PlayerID: "p", SeasonID: "S04", Scope: domain.ScopeTeam, Value: 1800, Games: 80, Wins: 50})
	current := repository.Rating("p", "S05", domain.ScopeTeam, "")
	if current.Value != 1600 || current.Games != 0 || current.SeasonID != "S05" {
		t.Fatalf("soft-reset rating: %+v", current)
	}
	if lifetime := repository.Rating("p", "lifetime", domain.ScopeTeam, ""); lifetime.Value != 1000 {
		t.Fatalf("lifetime must not inherit season: %+v", lifetime)
	}
}
