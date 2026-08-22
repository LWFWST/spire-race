package domain

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrSequenceReplay  = errors.New("sequence must increase exactly by one")
	ErrInvalidProgress = errors.New("invalid progress transition")
)

const VictoryGraceWindow = 2 * time.Second

type ProgressUpdate struct {
	Attempt       int       `json:"attempt"`
	Floor         int       `json:"floor"`
	Status        RunStatus `json:"state"`
	Sequence      uint64    `json:"sequence"`
	StateChecksum string    `json:"state_checksum,omitempty"`
}

func (match *Match) ApplyProgress(teamID string, update ProgressUpdate, now time.Time) error {
	if !match.CompletedAt.IsZero() {
		return errors.New("match is already complete")
	}
	if now.Before(match.StartAt) {
		return errors.New("match has not started")
	}
	team, err := match.Team(teamID)
	if err != nil {
		return err
	}
	progress := &team.Progress
	if terminal(progress.Status) && update.Attempt == progress.Attempt && update.Status != progress.Status {
		return fmt.Errorf("%w: terminal state cannot transition", ErrInvalidProgress)
	}
	if update.Sequence != progress.LastSequence+1 {
		return ErrSequenceReplay
	}
	if update.Attempt < progress.Attempt || update.Attempt > progress.Attempt+1 {
		return fmt.Errorf("%w: invalid attempt", ErrInvalidProgress)
	}
	if update.Attempt == progress.Attempt && update.Floor < progress.CurrentFloor {
		return fmt.Errorf("%w: floor moved backwards without retry", ErrInvalidProgress)
	}
	if update.Attempt == progress.Attempt+1 {
		if !match.Rules.RetryEnabled || progress.Status != StatusDead {
			return fmt.Errorf("%w: retry not allowed", ErrInvalidProgress)
		}
		if update.Floor > 1 {
			return fmt.Errorf("%w: retry must start at floor 0 or 1", ErrInvalidProgress)
		}
	}
	if update.Floor < 0 || update.Attempt < 1 {
		return fmt.Errorf("%w: negative floor or invalid attempt", ErrInvalidProgress)
	}
	if !validRunStatus(update.Status) {
		return fmt.Errorf("%w: invalid status", ErrInvalidProgress)
	}

	elapsed := now.Sub(match.StartAt).Milliseconds()
	progress.Attempt = update.Attempt
	progress.CurrentFloor = update.Floor
	progress.Status = update.Status
	progress.LastSequence = update.Sequence
	progress.LastEventAt = now
	if update.StateChecksum != "" {
		progress.StateChecksum = update.StateChecksum
	}
	if update.Floor > progress.BestFloor {
		progress.BestFloor = update.Floor
		progress.BestFloorElapsedMS = elapsed
	}
	if update.Status == StatusVictory && progress.VictoryElapsedMS == 0 {
		progress.VictoryElapsedMS = elapsed
	}

	if match.shouldFinalize(now) {
		match.Finalize(now)
	}
	return nil
}

func (match *Match) ConsumeSL(teamID string, combat bool) error {
	if !match.CompletedAt.IsZero() {
		return errors.New("match is already complete")
	}
	team, err := match.Team(teamID)
	if err != nil {
		return err
	}
	if combat {
		if team.Progress.CombatSLRemaining <= 0 {
			return errors.New("no combat SL remaining")
		}
		team.Progress.CombatSLRemaining--
	} else {
		if team.Progress.RoomSLRemaining <= 0 {
			return errors.New("no room SL remaining")
		}
		team.Progress.RoomSLRemaining--
	}
	return nil
}

func (match *Match) MarkAbandoned(teamID string, now time.Time) error {
	if !match.CompletedAt.IsZero() {
		return errors.New("match is already complete")
	}
	team, err := match.Team(teamID)
	if err != nil {
		return err
	}
	team.Progress.Status = StatusAbandoned
	team.Progress.LastEventAt = now
	team.Progress.AbandonedAt = now
	match.MaybeFinalize(now)
	return nil
}

// MaybeFinalize applies timeout and terminal-state rules. Abandoning freezes a
// team's score; it does not forfeit the match. The remaining team must finish,
// strictly exceed that best floor, also abandon, or reach the time limit.
func (match *Match) MaybeFinalize(now time.Time) bool {
	if !match.CompletedAt.IsZero() {
		return false
	}
	if !match.shouldFinalize(now) {
		return false
	}
	match.Finalize(now)
	return true
}

func (match *Match) Team(teamID string) (*Team, error) {
	for index := range match.Teams {
		if match.Teams[index].ID == teamID {
			return &match.Teams[index], nil
		}
	}
	return nil, errors.New("team does not belong to match")
}

func (match *Match) Opponent(teamID string) (*Team, error) {
	for index := range match.Teams {
		if match.Teams[index].ID != teamID {
			return &match.Teams[index], nil
		}
	}
	return nil, errors.New("opponent not found")
}

func (match *Match) TimedOut(now time.Time) bool {
	return !now.Before(match.StartAt.Add(time.Duration(match.Rules.DurationSeconds) * time.Second))
}

func (match *Match) shouldFinalize(now time.Time) bool {
	if match.TimedOut(now) {
		return true
	}
	aProgress := match.Teams[0].Progress
	bProgress := match.Teams[1].Progress
	a := aProgress.Status
	b := bProgress.Status
	if a == StatusAbandoned && b == StatusAbandoned {
		return true
	}
	if a == StatusAbandoned {
		return b == StatusVictory || bProgress.BestFloor > aProgress.BestFloor || (b == StatusDead && !match.Rules.RetryEnabled)
	}
	if b == StatusAbandoned {
		return a == StatusVictory || aProgress.BestFloor > bProgress.BestFloor || (a == StatusDead && !match.Rules.RetryEnabled)
	}
	if a == StatusVictory && b == StatusVictory {
		return true
	}
	if a == StatusVictory {
		return !now.Before(aProgress.LastEventAt.Add(VictoryGraceWindow))
	}
	if b == StatusVictory {
		return !now.Before(bProgress.LastEventAt.Add(VictoryGraceWindow))
	}
	return false
}

func (match *Match) Finalize(now time.Time) {
	if !match.CompletedAt.IsZero() {
		return
	}
	comparison := CompareProgress(match.Teams[0].Progress, match.Teams[1].Progress)
	match.CompletedAt = now
	match.Verification = VerificationPending
	if comparison == 0 {
		match.Draw = true
		return
	}
	if comparison > 0 {
		match.WinnerTeamID = match.Teams[0].ID
	} else {
		match.WinnerTeamID = match.Teams[1].ID
	}
}

func terminal(status RunStatus) bool {
	return status == StatusDead || status == StatusVictory || status == StatusAbandoned
}

func validRunStatus(status RunStatus) bool {
	return status == StatusReady || status == StatusRunning || terminal(status)
}
