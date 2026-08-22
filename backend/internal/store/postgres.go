package store

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spirerace/backend/internal/domain"
)

type Postgres struct{ pool *pgxpool.Pool }

func NewPostgres(ctx context.Context, databaseURL string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

func (postgres *Postgres) Close() { postgres.pool.Close() }

func (postgres *Postgres) PutPlayer(player domain.Player) {
	_, err := postgres.pool.Exec(context.Background(), `insert into players(id,steam_id,display_name,created_at,banned_until) values($1,nullif($2,''),$3,$4,nullif($5,'0001-01-01'::timestamptz)) on conflict(id) do update set steam_id=excluded.steam_id,display_name=excluded.display_name,banned_until=excluded.banned_until`, player.ID, player.SteamID, player.DisplayName, player.CreatedAt, player.BannedUntil)
	logWrite("player", err)
}

func (postgres *Postgres) Player(id string) (domain.Player, error) {
	return postgres.player(`select id,coalesce(steam_id,''),display_name,created_at,coalesce(banned_until,'0001-01-01'::timestamptz) from players where id=$1`, id)
}
func (postgres *Postgres) PlayerBySteamID(id string) (domain.Player, error) {
	return postgres.player(`select id,coalesce(steam_id,''),display_name,created_at,coalesce(banned_until,'0001-01-01'::timestamptz) from players where steam_id=$1`, id)
}
func (postgres *Postgres) player(query, id string) (domain.Player, error) {
	var value domain.Player
	err := postgres.pool.QueryRow(context.Background(), query, id).Scan(&value.ID, &value.SteamID, &value.DisplayName, &value.CreatedAt, &value.BannedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return value, err
}

func (postgres *Postgres) SearchPlayers(query string, limit int) []domain.Player {
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	rows, err := postgres.pool.Query(context.Background(), `select id,coalesce(steam_id,''),display_name,created_at,coalesce(banned_until,'0001-01-01'::timestamptz) from players where display_name ilike '%' || $1 || '%' or id=$1 order by lower(display_name) limit $2`, strings.TrimSpace(query), limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := []domain.Player{}
	for rows.Next() {
		var player domain.Player
		if rows.Scan(&player.ID, &player.SteamID, &player.DisplayName, &player.CreatedAt, &player.BannedUntil) == nil {
			result = append(result, player)
		}
	}
	return result
}

func (postgres *Postgres) PutFriendship(value domain.Friendship) {
	playerA, playerB := orderedPlayers(value.PlayerA, value.PlayerB)
	_, err := postgres.pool.Exec(context.Background(), `insert into friendships(player_a,player_b,requested_by,status,created_at,updated_at) values($1,$2,$3,$4,$5,$6) on conflict(player_a,player_b) do update set requested_by=excluded.requested_by,status=excluded.status,updated_at=excluded.updated_at`, playerA, playerB, value.RequestedBy, value.Status, value.CreatedAt, value.UpdatedAt)
	logWrite("friendship", err)
}

func (postgres *Postgres) Friendship(first, second string) (domain.Friendship, error) {
	first, second = orderedPlayers(first, second)
	var value domain.Friendship
	err := postgres.pool.QueryRow(context.Background(), `select player_a,player_b,requested_by,status,created_at,updated_at from friendships where player_a=$1 and player_b=$2`, first, second).Scan(&value.PlayerA, &value.PlayerB, &value.RequestedBy, &value.Status, &value.CreatedAt, &value.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return value, err
}

func (postgres *Postgres) Friendships(playerID string) []domain.Friendship {
	rows, err := postgres.pool.Query(context.Background(), `select player_a,player_b,requested_by,status,created_at,updated_at from friendships where player_a=$1 or player_b=$1 order by updated_at desc`, playerID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := []domain.Friendship{}
	for rows.Next() {
		var value domain.Friendship
		if rows.Scan(&value.PlayerA, &value.PlayerB, &value.RequestedBy, &value.Status, &value.CreatedAt, &value.UpdatedAt) == nil {
			result = append(result, value)
		}
	}
	return result
}

func (postgres *Postgres) DeleteFriendship(first, second string) {
	first, second = orderedPlayers(first, second)
	_, err := postgres.pool.Exec(context.Background(), `delete from friendships where player_a=$1 and player_b=$2`, first, second)
	logWrite("delete friendship", err)
}

func (postgres *Postgres) PutRating(value domain.Rating) {
	_, err := postgres.pool.Exec(context.Background(), `insert into ratings(player_id,season_id,scope,hero_id,value,games,wins,losses,updated_at) values($1,$2,$3,$4,$5,$6,$7,$8,$9) on conflict(player_id,season_id,scope,hero_id) do update set value=excluded.value,games=excluded.games,wins=excluded.wins,losses=excluded.losses,updated_at=excluded.updated_at`, value.PlayerID, value.SeasonID, value.Scope, value.HeroID, value.Value, value.Games, value.Wins, value.Losses, value.UpdatedAt)
	logWrite("rating", err)
}

func (postgres *Postgres) Rating(playerID, seasonID string, scope domain.RatingScope, hero domain.HeroID) domain.Rating {
	value := domain.Rating{PlayerID: playerID, SeasonID: seasonID, Scope: scope, HeroID: hero, Value: 1000}
	err := postgres.pool.QueryRow(context.Background(), `select value,games,wins,losses,updated_at from ratings where player_id=$1 and season_id=$2 and scope=$3 and hero_id=$4`, playerID, seasonID, scope, hero).Scan(&value.Value, &value.Games, &value.Wins, &value.Losses, &value.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) && strings.HasPrefix(seasonID, "S") {
		var previous int
		if priorErr := postgres.pool.QueryRow(context.Background(), `select value from ratings where player_id=$1 and season_id like 'S%' and season_id<$2 and scope=$3 and hero_id=$4 order by season_id desc limit 1`, playerID, seasonID, scope, hero).Scan(&previous); priorErr == nil {
			value.Value = domain.SoftReset(previous)
		}
	} else if err != nil {
		slog.Error("postgres rating read failed", "error", err)
	}
	return value
}

func (postgres *Postgres) Leaderboard(seasonID string, scope domain.RatingScope, hero domain.HeroID, limit int) []domain.LeaderboardEntry {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := postgres.pool.Query(context.Background(), `select r.player_id,p.display_name,r.value,r.games,r.wins from ratings r join players p on p.id=r.player_id where r.season_id=$1 and r.scope=$2 and r.hero_id=$3 order by r.value desc,r.updated_at asc limit $4`, seasonID, scope, hero, limit)
	if err != nil {
		slog.Error("postgres leaderboard failed", "error", err)
		return nil
	}
	defer rows.Close()
	result := make([]domain.LeaderboardEntry, 0, limit)
	for rows.Next() {
		var entry domain.LeaderboardEntry
		if rows.Scan(&entry.PlayerID, &entry.DisplayName, &entry.Rating, &entry.Games, &entry.Wins) == nil {
			entry.Position = len(result) + 1
			entry.RankName = domain.RankName(entry.Rating, entry.Games)
			result = append(result, entry)
		}
	}
	return result
}

func (postgres *Postgres) LeaderboardAround(seasonID string, scope domain.RatingScope, hero domain.HeroID, playerID string, radius int) []domain.LeaderboardEntry {
	rows, err := postgres.pool.Query(context.Background(), `with ranked as (select row_number() over(order by r.value desc,r.updated_at asc)::int position,r.player_id,p.display_name,r.value,r.games,r.wins from ratings r join players p on p.id=r.player_id where r.season_id=$1 and r.scope=$2 and r.hero_id=$3), center as (select position from ranked where player_id=$4) select ranked.position,ranked.player_id,ranked.display_name,ranked.value,ranked.games,ranked.wins from ranked,center where ranked.position between center.position-$5 and center.position+$5 order by ranked.position`, seasonID, scope, hero, playerID, radius)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := []domain.LeaderboardEntry{}
	for rows.Next() {
		var e domain.LeaderboardEntry
		if rows.Scan(&e.Position, &e.PlayerID, &e.DisplayName, &e.Rating, &e.Games, &e.Wins) == nil {
			e.RankName = domain.RankName(e.Rating, e.Games)
			result = append(result, e)
		}
	}
	return result
}

func (postgres *Postgres) PutParty(value domain.Party) {
	postgres.putJSON("parties", value.ID, value.Code, value.CreatedAt, value)
}
func (postgres *Postgres) Party(id string) (domain.Party, error) {
	var value domain.Party
	return value, postgres.getJSON(`select payload from parties where id=$1`, id, &value)
}
func (postgres *Postgres) PartyByCode(code string) (domain.Party, error) {
	var value domain.Party
	return value, postgres.getJSON(`select payload from parties where upper(code)=upper($1)`, code, &value)
}
func (postgres *Postgres) DeleteParty(id string) {
	_, err := postgres.pool.Exec(context.Background(), `delete from parties where id=$1`, id)
	logWrite("delete party", err)
}

func (postgres *Postgres) PutRoom(value domain.Room) {
	postgres.putJSON("rooms", value.ID, value.Code, value.CreatedAt, value)
}
func (postgres *Postgres) Room(id string) (domain.Room, error) {
	var value domain.Room
	return value, postgres.getJSON(`select payload from rooms where id=$1`, id, &value)
}
func (postgres *Postgres) RoomByCode(code string) (domain.Room, error) {
	var value domain.Room
	return value, postgres.getJSON(`select payload from rooms where upper(code)=upper($1)`, code, &value)
}
func (postgres *Postgres) Rooms() []domain.Room {
	rows, err := postgres.pool.Query(context.Background(), `select payload from rooms order by created_at desc limit 500`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := []domain.Room{}
	for rows.Next() {
		var raw []byte
		var value domain.Room
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &value) == nil {
			result = append(result, value)
		}
	}
	return result
}

func (postgres *Postgres) DeleteRoom(id string) {
	_, err := postgres.pool.Exec(context.Background(), `delete from rooms where id=$1`, id)
	logWrite("room", err)
}

func (postgres *Postgres) PutMatch(value domain.Match) {
	raw, _ := json.Marshal(value)
	_, err := postgres.pool.Exec(context.Background(), `insert into matches(id,created_at,completed_at,payload) values($1,$2,nullif($3,'0001-01-01'::timestamptz),$4) on conflict(id) do update set completed_at=excluded.completed_at,payload=excluded.payload`, value.ID, value.CreatedAt, value.CompletedAt, raw)
	logWrite("match", err)
}
func (postgres *Postgres) Match(id string) (domain.Match, error) {
	var value domain.Match
	return value, postgres.getJSON(`select payload from matches where id=$1`, id, &value)
}
func (postgres *Postgres) UpdateMatch(id string, update func(*domain.Match) error) (domain.Match, error) {
	tx, err := postgres.pool.Begin(context.Background())
	if err != nil {
		return domain.Match{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var raw []byte
	if err = tx.QueryRow(context.Background(), `select payload from matches where id=$1 for update`, id).Scan(&raw); errors.Is(err, pgx.ErrNoRows) {
		return domain.Match{}, ErrNotFound
	} else if err != nil {
		return domain.Match{}, err
	}
	var value domain.Match
	if err = json.Unmarshal(raw, &value); err != nil {
		return domain.Match{}, err
	}
	if err = update(&value); err != nil {
		return domain.Match{}, err
	}
	raw, _ = json.Marshal(value)
	if _, err = tx.Exec(context.Background(), `update matches set completed_at=nullif($2,'0001-01-01'::timestamptz),payload=$3 where id=$1`, id, value.CompletedAt, raw); err != nil {
		return domain.Match{}, err
	}
	if err = tx.Commit(context.Background()); err != nil {
		return domain.Match{}, err
	}
	return value, nil
}

func (postgres *Postgres) PlayerMatches(playerID string, limit int) []domain.Match {
	if limit <= 0 {
		limit = 50
	}
	rows, err := postgres.pool.Query(context.Background(), `select payload from matches where jsonb_path_exists(payload,'$.teams[*].player_ids[*] ? (@ == $player)',jsonb_build_object('player',to_jsonb($1::text))) order by created_at desc limit $2`, playerID, limit)
	if err != nil {
		slog.Error("postgres history failed", "error", err)
		return nil
	}
	defer rows.Close()
	result := []domain.Match{}
	for rows.Next() {
		var raw []byte
		var value domain.Match
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &value) == nil {
			result = append(result, value)
		}
	}
	return result
}

func (postgres *Postgres) AppendTelemetry(key string, events []domain.TelemetryEvent) bool {
	tx, err := postgres.pool.Begin(context.Background())
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	tag, err := tx.Exec(context.Background(), `insert into idempotency_keys(key,created_at) values($1,now()) on conflict do nothing`, key)
	if err != nil || tag.RowsAffected() == 0 {
		return false
	}
	for _, event := range events {
		raw, _ := json.Marshal(event)
		if _, err = tx.Exec(context.Background(), `insert into telemetry(match_id,player_id,team_id,sequence,payload,created_at) values($1,$2,$3,$4,$5,now())`, event.MatchID, event.PlayerID, event.TeamID, event.Sequence, raw); err != nil {
			return false
		}
	}
	return tx.Commit(context.Background()) == nil
}
func (postgres *Postgres) HasIdempotency(key string) bool {
	var exists bool
	_ = postgres.pool.QueryRow(context.Background(), `select exists(select 1 from idempotency_keys where key=$1)`, key).Scan(&exists)
	return exists
}
func (postgres *Postgres) Telemetry(matchID string) []domain.TelemetryEvent {
	rows, err := postgres.pool.Query(context.Background(), `select payload from telemetry where match_id=$1 order by team_id,sequence`, matchID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := []domain.TelemetryEvent{}
	for rows.Next() {
		var raw []byte
		var value domain.TelemetryEvent
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &value) == nil {
			result = append(result, value)
		}
	}
	return result
}
func (postgres *Postgres) PutAppeal(value domain.Appeal) {
	raw, _ := json.Marshal(value)
	_, err := postgres.pool.Exec(context.Background(), `insert into appeals(id,player_id,match_id,status,created_at,payload) values($1,$2,nullif($3,''),$4,$5,$6) on conflict(id) do update set status=excluded.status,payload=excluded.payload`, value.ID, value.PlayerID, value.MatchID, value.Status, value.CreatedAt, raw)
	logWrite("appeal", err)
}

func (postgres *Postgres) Appeals(status string, limit int) []domain.Appeal {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := postgres.pool.Query(context.Background(), `select payload from appeals where $1='' or status=$1 order by created_at asc limit $2`, status, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	result := []domain.Appeal{}
	for rows.Next() {
		var raw []byte
		var value domain.Appeal
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &value) == nil {
			result = append(result, value)
		}
	}
	return result
}

func (postgres *Postgres) UpdateAppeal(id string, update func(*domain.Appeal) error) (domain.Appeal, error) {
	var value domain.Appeal
	err := postgres.getJSON(`select payload from appeals where id=$1`, id, &value)
	if err != nil {
		return value, err
	}
	if err = update(&value); err != nil {
		return value, err
	}
	postgres.PutAppeal(value)
	return value, nil
}

func (postgres *Postgres) SweepMatches(now time.Time) []domain.Match {
	rows, err := postgres.pool.Query(context.Background(), `select id from matches where completed_at is null`)
	if err != nil {
		return nil
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	completed := []domain.Match{}
	for _, id := range ids {
		value, err := postgres.UpdateMatch(id, func(match *domain.Match) error {
			if !now.Before(match.StartAt) {
				for i := range match.Teams {
					p := &match.Teams[i].Progress
					if p.Status != domain.StatusAbandoned && !p.LastEventAt.IsZero() && now.Sub(p.LastEventAt) > 10*time.Minute {
						_ = match.MarkAbandoned(match.Teams[i].ID, now)
					}
				}
			}
			match.MaybeFinalize(now)
			return nil
		})
		if err == nil && !value.CompletedAt.IsZero() {
			completed = append(completed, value)
		}
	}
	return completed
}

func (postgres *Postgres) putJSON(table, id, code string, created time.Time, value any) {
	raw, _ := json.Marshal(value)
	query := `insert into ` + table + `(id,code,created_at,payload) values($1,$2,$3,$4) on conflict(id) do update set code=excluded.code,payload=excluded.payload`
	_, err := postgres.pool.Exec(context.Background(), query, id, code, created, raw)
	logWrite(table, err)
}
func (postgres *Postgres) getJSON(query, id string, target any) error {
	var raw []byte
	err := postgres.pool.QueryRow(context.Background(), query, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}
func logWrite(kind string, err error) {
	if err != nil {
		slog.Error("postgres write failed", "kind", kind, "error", err)
	}
}

func orderedPlayers(first, second string) (string, string) {
	if first > second {
		return second, first
	}
	return first, second
}

var _ Repository = (*Postgres)(nil)
