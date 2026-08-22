package matchmaking

import (
	"testing"
	"time"

	"spirerace/backend/internal/domain"
	"spirerace/backend/internal/realtime"
	"spirerace/backend/internal/store"
)

func TestOneVsOneMatchesOnlySameHero(t *testing.T) {
	repository := store.NewMemory()
	service := New(repository, realtime.NewHub())
	service.now = func() time.Time { return time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC) }
	for _, item := range []struct {
		id   string
		hero domain.HeroID
	}{{"i1", domain.HeroIronclad}, {"s1", domain.HeroSilent}, {"i2", domain.HeroIronclad}, {"s2", domain.HeroSilent}} {
		_, err := service.Enqueue(item.id, domain.QueueRequest{Mode: domain.ModeRanked, TeamSize: 1, HeroID: item.hero, PingMS: 30})
		if err != nil {
			t.Fatal(err)
		}
	}
	matches := service.Tick()
	if len(matches) != 2 {
		t.Fatalf("got %d matches, want 2", len(matches))
	}
	for _, match := range matches {
		if match.Teams[0].Heroes[0] != match.Teams[1].Heroes[0] {
			t.Fatalf("cross-hero 1v1 created: %+v", match.Teams)
		}
		if match.Rules.Ascension < 5 || match.Rules.Ascension > 10 {
			t.Fatalf("ranked ascension out of range: %d", match.Rules.Ascension)
		}
	}
}

func TestTwoVsTwoFillsSoloQueue(t *testing.T) {
	repository := store.NewMemory()
	service := New(repository, realtime.NewHub())
	for _, id := range []string{"p1", "p2", "p3", "p4"} {
		if _, err := service.Enqueue(id, domain.QueueRequest{Mode: domain.ModeCasual, TeamSize: 2, PingMS: 30}); err != nil {
			t.Fatal(err)
		}
	}
	matches := service.Tick()
	if len(matches) != 1 || len(matches[0].Teams[0].PlayerIDs) != 2 || len(matches[0].Teams[1].PlayerIDs) != 2 {
		t.Fatalf("2v2 fill failed: %+v", matches)
	}
}

func TestMatchWindowExpansion(t *testing.T) {
	if matchWindow(0) != 75 || matchWindow(15*time.Second) != 100 || matchWindow(10*time.Minute) != 400 {
		t.Fatal("unexpected matchmaking window expansion")
	}
}

func TestRecentOpponentIsAvoidedWhenAlternativesExist(t *testing.T) {
	repository := store.NewMemory()
	service := New(repository, realtime.NewHub())
	now := time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	repository.PutMatch(domain.Match{ID: "recent", CreatedAt: now.Add(-5 * time.Minute), Teams: [2]domain.Team{{ID: "a", PlayerIDs: []string{"p1"}}, {ID: "b", PlayerIDs: []string{"p2"}}}})
	for _, id := range []string{"p1", "p2", "p3", "p4"} {
		if _, err := service.Enqueue(id, domain.QueueRequest{Mode: domain.ModeRanked, TeamSize: 1, HeroID: domain.HeroIronclad, PingMS: 20}); err != nil {
			t.Fatal(err)
		}
	}
	matches := service.Tick()
	if len(matches) != 2 {
		t.Fatalf("matches=%d want 2", len(matches))
	}
	for _, match := range matches {
		a, b := match.Teams[0].PlayerIDs[0], match.Teams[1].PlayerIDs[0]
		if (a == "p1" && b == "p2") || (a == "p2" && b == "p1") {
			t.Fatal("recent opponents were rematched despite alternatives")
		}
	}
}
