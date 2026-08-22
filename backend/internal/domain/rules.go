package domain

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	mathrand "math/rand/v2"
	"time"
)

func ValidateQueueRequest(request QueueRequest) error {
	if request.Mode != ModeCasual && request.Mode != ModeRanked {
		return errors.New("mode must be casual or ranked")
	}
	if request.TeamSize < 1 || request.TeamSize > 4 {
		return errors.New("team_size must be between 1 and 4")
	}
	if request.PingMS < 0 || request.PingMS > 120 {
		return errors.New("ping_ms must be between 0 and 120")
	}
	if request.TeamSize == 1 {
		if _, ok := PlayableHeroes[request.HeroID]; !ok {
			return errors.New("1v1 requires a supported hero_id")
		}
	}
	return nil
}

func ValidateCustomRules(teamSize int, rules RuleSet) error {
	if teamSize < 1 || teamSize > 4 {
		return errors.New("team_size must be between 1 and 4")
	}
	if rules.Ascension < 0 || rules.Ascension > 10 {
		return errors.New("ascension must be between 0 and 10")
	}
	if rules.CombatSL < 0 || rules.CombatSL > 99 || rules.RoomSL < 0 || rules.RoomSL > 99 {
		return errors.New("SL quota must be between 0 and 99")
	}
	if rules.DurationSeconds < 15*60 || rules.DurationSeconds > 6*60*60 {
		return errors.New("duration_seconds must be between 900 and 21600")
	}
	return nil
}

func SelectAscension(minimum, maximum int) (int, error) {
	if minimum < 0 || maximum > 10 || minimum > maximum {
		return 0, errors.New("ascension range must be within 0-10")
	}
	return minimum + mathrand.IntN(maximum-minimum+1), nil
}

func CompetitiveRules(mode QueueMode) RuleSet {
	rules := RuleSet{
		Seed:            randomSeed(),
		RetryEnabled:    true,
		DurationSeconds: 3 * 60 * 60,
	}
	if mode == ModeRanked {
		rules.Ascension = 5 + mathrand.IntN(6)
		rules.CombatSL = 1
		rules.RoomSL = 1
	} else {
		rules.Ascension = mathrand.IntN(8)
		rules.CombatSL = 3
		rules.RoomSL = 3
	}
	return rules
}

func randomSeed() string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(buffer)
}

func RankName(rating int, games int) string {
	if games < 10 {
		return "涅奥试炼"
	}
	switch {
	case rating < 800:
		return "涅奥余烬"
	case rating < 1000:
		return "码头行者"
	case rating < 1200:
		return "蔓生猎手"
	case rating < 1400:
		return "蜂巢破局者"
	case rating < 1600:
		return "荣耀卫士"
	case rating < 1800:
		return "古老者"
	case rating < 2000:
		return "尖塔征服者"
	default:
		return "建筑师"
	}
}

func ExpectedScore(ours, theirs int) float64 {
	return 1 / (1 + math.Pow(10, float64(theirs-ours)/400))
}

func RatingK(rating, games int) int {
	if games < 10 {
		return 48
	}
	if rating >= 1800 {
		return 16
	}
	return 32
}

func EloDelta(ours, theirs, games int, score float64) int {
	return int(math.Round(float64(RatingK(ours, games)) * (score - ExpectedScore(ours, theirs))))
}

func SoftReset(rating int) int {
	return int(math.Round(1000 + 0.75*float64(rating-1000)))
}

// CompareProgress returns 1 when a wins, -1 when b wins, and 0 for an exact draw.
func CompareProgress(a, b TeamProgress) int {
	aVictory := a.Status == StatusVictory || a.VictoryElapsedMS > 0
	bVictory := b.Status == StatusVictory || b.VictoryElapsedMS > 0
	if aVictory != bVictory {
		if aVictory {
			return 1
		}
		return -1
	}
	if aVictory {
		return compareLowerWins(a.VictoryElapsedMS, b.VictoryElapsedMS)
	}
	if a.BestFloor != b.BestFloor {
		if a.BestFloor > b.BestFloor {
			return 1
		}
		return -1
	}
	return compareLowerWins(a.BestFloorElapsedMS, b.BestFloorElapsedMS)
}

func compareLowerWins(a, b int64) int {
	if a == b {
		return 0
	}
	if a == 0 {
		return -1
	}
	if b == 0 {
		return 1
	}
	if a < b {
		return 1
	}
	return -1
}
