package domain

import (
	"errors"
	"testing"
	"time"
)

func testMatch(start time.Time) Match {
	return Match{ID: "m", StartAt: start, Rules: RuleSet{RetryEnabled: true, CombatSL: 1, RoomSL: 1, DurationSeconds: 3 * 60 * 60}, Teams: [2]Team{
		{ID: "a", Progress: TeamProgress{TeamID: "a", Attempt: 1, Status: StatusReady, CombatSLRemaining: 1, RoomSLRemaining: 1}},
		{ID: "b", Progress: TeamProgress{TeamID: "b", Attempt: 1, Status: StatusReady, CombatSLRemaining: 1, RoomSLRemaining: 1}},
	}}
}

func TestDeathKeepsBestAndAllowsRetry(t *testing.T) {
	start := time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC)
	match := testMatch(start)
	updates := []struct {
		at     time.Duration
		update ProgressUpdate
	}{
		{10 * time.Second, ProgressUpdate{Attempt: 1, Floor: 10, Status: StatusRunning, Sequence: 1}},
		{20 * time.Second, ProgressUpdate{Attempt: 1, Floor: 10, Status: StatusDead, Sequence: 2}},
		{40 * time.Second, ProgressUpdate{Attempt: 2, Floor: 1, Status: StatusRunning, Sequence: 3}},
		{50 * time.Second, ProgressUpdate{Attempt: 2, Floor: 5, Status: StatusDead, Sequence: 4}},
	}
	for _, item := range updates {
		if err := match.ApplyProgress("a", item.update, start.Add(item.at)); err != nil {
			t.Fatalf("update rejected: %v", err)
		}
	}
	p := match.Teams[0].Progress
	if p.BestFloor != 10 || p.BestFloorElapsedMS != 10_000 || p.Attempt != 2 {
		t.Fatalf("unexpected retained progress: %+v", p)
	}
	if !match.CompletedAt.IsZero() {
		t.Fatal("death must not finish the match")
	}
}

func TestProgressRejectsReplayAndBackwardsFloor(t *testing.T) {
	start := time.Now().UTC()
	match := testMatch(start)
	if err := match.ApplyProgress("a", ProgressUpdate{Attempt: 1, Floor: 3, Status: StatusRunning, Sequence: 1}, start.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := match.ApplyProgress("a", ProgressUpdate{Attempt: 1, Floor: 4, Status: StatusRunning, Sequence: 1}, start.Add(2*time.Second)); !errors.Is(err, ErrSequenceReplay) {
		t.Fatalf("expected replay error, got %v", err)
	}
	if err := match.ApplyProgress("a", ProgressUpdate{Attempt: 1, Floor: 2, Status: StatusRunning, Sequence: 2}, start.Add(2*time.Second)); !errors.Is(err, ErrInvalidProgress) {
		t.Fatalf("expected transition error, got %v", err)
	}
}

func TestSLQuotaAndTimeout(t *testing.T) {
	start := time.Now().UTC()
	match := testMatch(start)
	if err := match.ConsumeSL("a", true); err != nil {
		t.Fatal(err)
	}
	if err := match.ConsumeSL("a", true); err == nil {
		t.Fatal("combat SL quota exceeded")
	}
	if err := match.ConsumeSL("a", false); err != nil {
		t.Fatal(err)
	}
	if !match.MaybeFinalize(start.Add(3*time.Hour)) || match.CompletedAt.IsZero() {
		t.Fatal("three-hour timeout must finalize")
	}
}

func TestVictoryGraceAndFrozenAbandonScore(t *testing.T) {
	start := time.Now().UTC()
	match := testMatch(start)
	if err := match.ApplyProgress("a", ProgressUpdate{Attempt: 1, Floor: 60, Status: StatusVictory, Sequence: 1}, start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !match.CompletedAt.IsZero() {
		t.Fatal("first victory gets a short tie grace window")
	}
	if !match.MaybeFinalize(start.Add(time.Minute+VictoryGraceWindow)) || match.WinnerTeamID != "a" {
		t.Fatalf("victory not finalized: %+v", match)
	}

	frozen := testMatch(start)
	if err := frozen.ApplyProgress("a", ProgressUpdate{Attempt: 1, Floor: 20, Status: StatusRunning, Sequence: 1}, start.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := frozen.MarkAbandoned("a", start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if frozen.MaybeFinalize(start.Add(2*time.Minute)) || !frozen.CompletedAt.IsZero() {
		t.Fatal("abandon must freeze the score without awarding an immediate win")
	}
	if err := frozen.ApplyProgress("b", ProgressUpdate{Attempt: 1, Floor: 20, Status: StatusRunning, Sequence: 1}, start.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !frozen.CompletedAt.IsZero() {
		t.Fatal("tying the abandoned best floor must not finish the match")
	}
	if err := frozen.ApplyProgress("b", ProgressUpdate{Attempt: 1, Floor: 21, Status: StatusRunning, Sequence: 2}, start.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if frozen.WinnerTeamID != "b" || frozen.CompletedAt.IsZero() {
		t.Fatalf("surpassing the frozen floor must finish the match: %+v", frozen)
	}
}

func TestAbandonedTeamCanStillWinAtTimeout(t *testing.T) {
	start := time.Now().UTC()
	match := testMatch(start)
	if err := match.ApplyProgress("a", ProgressUpdate{Attempt: 1, Floor: 20, Status: StatusRunning, Sequence: 1}, start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := match.MarkAbandoned("a", start.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := match.ApplyProgress("b", ProgressUpdate{Attempt: 1, Floor: 19, Status: StatusRunning, Sequence: 1}, start.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !match.MaybeFinalize(start.Add(3*time.Hour)) || match.WinnerTeamID != "a" {
		t.Fatalf("frozen higher score should win at timeout: %+v", match)
	}
}
