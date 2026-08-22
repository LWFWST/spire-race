package domain

import (
	"math"
	"testing"
)

func TestValidateQueueRequest(t *testing.T) {
	valid := QueueRequest{Mode: ModeRanked, TeamSize: 1, HeroID: HeroIronclad, PingMS: 120}
	if err := ValidateQueueRequest(valid); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	for name, request := range map[string]QueueRequest{
		"mode": {Mode: ModeCustom, TeamSize: 1, HeroID: HeroIronclad},
		"size": {Mode: ModeCasual, TeamSize: 5},
		"ping": {Mode: ModeCasual, TeamSize: 2, PingMS: 121},
		"hero": {Mode: ModeRanked, TeamSize: 1, HeroID: "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			if ValidateQueueRequest(request) == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestCompetitiveRuleRanges(t *testing.T) {
	for i := 0; i < 100; i++ {
		casual := CompetitiveRules(ModeCasual)
		if casual.Seed == "" || casual.Ascension < 0 || casual.Ascension > 7 || casual.CombatSL != 3 || casual.RoomSL != 3 {
			t.Fatalf("bad casual rules: %+v", casual)
		}
		ranked := CompetitiveRules(ModeRanked)
		if ranked.Seed == "" || ranked.Ascension < 5 || ranked.Ascension > 10 || ranked.CombatSL != 1 || ranked.RoomSL != 1 {
			t.Fatalf("bad ranked rules: %+v", ranked)
		}
	}
}

func TestRanksEloAndSoftReset(t *testing.T) {
	if got := RankName(2200, 9); got != "涅奥试炼" {
		t.Fatalf("placement rank = %q", got)
	}
	cases := []struct {
		rating int
		want   string
	}{{799, "涅奥余烬"}, {800, "码头行者"}, {1000, "蔓生猎手"}, {1200, "蜂巢破局者"}, {1400, "荣耀卫士"}, {1600, "古老者"}, {1800, "尖塔征服者"}, {2000, "建筑师"}}
	for _, tc := range cases {
		if got := RankName(tc.rating, 10); got != tc.want {
			t.Errorf("RankName(%d)=%q want %q", tc.rating, got, tc.want)
		}
	}
	if math.Abs(ExpectedScore(1000, 1000)-0.5) > 1e-9 {
		t.Fatal("equal ratings must have 0.5 expectation")
	}
	if got := EloDelta(1000, 1000, 0, 1); got != 24 {
		t.Fatalf("placement Elo delta=%d want 24", got)
	}
	if got := EloDelta(1800, 1800, 10, 1); got != 8 {
		t.Fatalf("high-rating Elo delta=%d want 8", got)
	}
	if got := SoftReset(1750); got != 1563 {
		t.Fatalf("SoftReset=%d want 1563", got)
	}
}

func TestCompareProgressOrder(t *testing.T) {
	dead := TeamProgress{Status: StatusDead, BestFloor: 50, BestFloorElapsedMS: 90_000}
	victory := TeamProgress{Status: StatusVictory, BestFloor: 1, VictoryElapsedMS: 500_000}
	if CompareProgress(victory, dead) != 1 {
		t.Fatal("victory must beat higher-floor death")
	}
	if CompareProgress(TeamProgress{Status: StatusDead, BestFloor: 40}, dead) != -1 {
		t.Fatal("higher floor must win")
	}
	fast := TeamProgress{Status: StatusDead, BestFloor: 50, BestFloorElapsedMS: 80_000}
	if CompareProgress(fast, dead) != 1 {
		t.Fatal("earlier first arrival must win floor tie")
	}
	if CompareProgress(TeamProgress{Status: StatusAbandoned}, TeamProgress{Status: StatusAbandoned}) != 0 {
		t.Fatal("equal frozen scores must draw")
	}
	if CompareProgress(TeamProgress{Status: StatusAbandoned, BestFloor: 20}, TeamProgress{Status: StatusRunning, BestFloor: 19}) != 1 {
		t.Fatal("abandon must preserve the frozen best floor")
	}
}
