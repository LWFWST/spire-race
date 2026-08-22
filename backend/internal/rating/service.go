package rating

import (
	"errors"
	"sync"
	"time"

	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/matchmaking"
)

type repository interface {
	Match(string) (domain.Match, error)
	Rating(string, string, domain.RatingScope, domain.HeroID) domain.Rating
	PutRating(domain.Rating)
	UpdateMatch(string, func(*domain.Match) error) (domain.Match, error)
}

type Service struct {
	repository repository
	mu         sync.Mutex
}

func New(repository repository) *Service { return &Service{repository: repository} }

func (service *Service) VerifyAndSettle(matchID string, now time.Time) (domain.Match, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	match, err := service.repository.Match(matchID)
	if err != nil {
		return domain.Match{}, err
	}
	if match.CompletedAt.IsZero() {
		return domain.Match{}, errors.New("match is not complete")
	}
	if match.Verification == domain.VerificationVerified {
		return match, nil
	}
	delta, publicDelta := 0, 0
	if match.Mode == domain.ModeRanked || match.Mode == domain.ModeCasual {
		seasonID := matchmaking.SeasonID(match.CreatedAt)
		scoreA := 0.5
		if !match.Draw {
			if match.WinnerTeamID == match.Teams[0].ID {
				scoreA = 1
			} else {
				scoreA = 0
			}
		}
		delta = domain.EloDelta(match.Teams[0].Rating, match.Teams[1].Rating, maxGames(service.repository, match.Teams[0], seasonID, match.Mode, match.TeamSize, match.Teams[0].Heroes), scoreA)
		applyTeam(service.repository, match.Teams[0], match.Mode, match.TeamSize, seasonID, delta, scoreA, now)
		applyTeam(service.repository, match.Teams[1], match.Mode, match.TeamSize, seasonID, -delta, 1-scoreA, now)
		if match.Mode == domain.ModeRanked {
			publicDelta = delta
			applyTeam(service.repository, match.Teams[0], match.Mode, match.TeamSize, "lifetime", delta, scoreA, now)
			applyTeam(service.repository, match.Teams[1], match.Mode, match.TeamSize, "lifetime", -delta, 1-scoreA, now)
		}
	}
	return service.repository.UpdateMatch(matchID, func(stored *domain.Match) error {
		stored.RatingDelta = publicDelta
		stored.InternalRatingDelta = delta
		stored.Verification = domain.VerificationVerified
		return nil
	})
}

func (service *Service) Invalidate(matchID string, now time.Time) (domain.Match, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	match, err := service.repository.Match(matchID)
	if err != nil {
		return domain.Match{}, err
	}
	if match.Verification == domain.VerificationRejected {
		return match, nil
	}
	if match.Verification == domain.VerificationVerified && (match.Mode == domain.ModeRanked || match.Mode == domain.ModeCasual) {
		seasonID := matchmaking.SeasonID(match.CreatedAt)
		scoreA := 0.5
		if !match.Draw {
			if match.WinnerTeamID == match.Teams[0].ID {
				scoreA = 1
			} else {
				scoreA = 0
			}
		}
		rollbackTeam(service.repository, match.Teams[0], match.Mode, match.TeamSize, seasonID, match.InternalRatingDelta, scoreA, now)
		rollbackTeam(service.repository, match.Teams[1], match.Mode, match.TeamSize, seasonID, -match.InternalRatingDelta, 1-scoreA, now)
		if match.Mode == domain.ModeRanked {
			rollbackTeam(service.repository, match.Teams[0], match.Mode, match.TeamSize, "lifetime", match.InternalRatingDelta, scoreA, now)
			rollbackTeam(service.repository, match.Teams[1], match.Mode, match.TeamSize, "lifetime", -match.InternalRatingDelta, 1-scoreA, now)
		}
	}
	return service.repository.UpdateMatch(matchID, func(stored *domain.Match) error {
		stored.Verification = domain.VerificationRejected
		stored.RatingDelta = 0
		stored.InternalRatingDelta = 0
		return nil
	})
}

func applyTeam(repository repository, team domain.Team, mode domain.QueueMode, teamSize int, seasonID string, delta int, score float64, now time.Time) {
	for index, playerID := range team.PlayerIDs {
		scope, hero := scopeFor(mode, teamSize), domain.HeroID("")
		if teamSize == 1 {
			if index < len(team.Heroes) {
				hero = team.Heroes[index]
			}
		}
		rating := repository.Rating(playerID, seasonID, scope, hero)
		rating.Value += delta
		rating.Games++
		if score > 0.5 {
			rating.Wins++
		} else if score < 0.5 {
			rating.Losses++
		}
		rating.UpdatedAt = now
		repository.PutRating(rating)
	}
}

func rollbackTeam(repository repository, team domain.Team, mode domain.QueueMode, teamSize int, seasonID string, delta int, score float64, now time.Time) {
	for index, playerID := range team.PlayerIDs {
		scope, hero := scopeFor(mode, teamSize), domain.HeroID("")
		if teamSize == 1 && index < len(team.Heroes) {
			hero = team.Heroes[index]
		}
		value := repository.Rating(playerID, seasonID, scope, hero)
		value.Value -= delta
		if value.Games > 0 {
			value.Games--
		}
		if score > 0.5 && value.Wins > 0 {
			value.Wins--
		} else if score < 0.5 && value.Losses > 0 {
			value.Losses--
		}
		value.UpdatedAt = now
		repository.PutRating(value)
	}
}

func maxGames(repository repository, team domain.Team, seasonID string, mode domain.QueueMode, teamSize int, heroes []domain.HeroID) int {
	max := 0
	for index, playerID := range team.PlayerIDs {
		scope, hero := scopeFor(mode, teamSize), domain.HeroID("")
		if teamSize == 1 {
			if index < len(heroes) {
				hero = heroes[index]
			}
		}
		games := repository.Rating(playerID, seasonID, scope, hero).Games
		if games > max {
			max = games
		}
	}
	return max
}

func scopeFor(mode domain.QueueMode, teamSize int) domain.RatingScope {
	if mode == domain.ModeCasual {
		if teamSize == 1 {
			return domain.ScopeCasual1v1
		}
		return domain.ScopeCasualTeam
	}
	if teamSize == 1 {
		return domain.Scope1v1
	}
	return domain.ScopeTeam
}
