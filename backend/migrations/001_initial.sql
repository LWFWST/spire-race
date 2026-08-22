begin;

create table if not exists players (
    id text primary key,
    steam_id text unique,
    display_name text not null,
    created_at timestamptz not null,
    banned_until timestamptz
);

create table if not exists ratings (
    player_id text not null references players(id) on delete cascade,
    season_id text not null,
    scope text not null check (scope in ('team','1v1','casual_team','casual_1v1')),
    hero_id text not null default '',
    value integer not null default 1000,
    games integer not null default 0,
    wins integer not null default 0,
    losses integer not null default 0,
    updated_at timestamptz not null,
    primary key (player_id, season_id, scope, hero_id)
);
create index if not exists ratings_leaderboard_idx on ratings(season_id, scope, hero_id, value desc, updated_at asc);

create table if not exists friendships (
    player_a text not null references players(id) on delete cascade,
    player_b text not null references players(id) on delete cascade,
    requested_by text not null references players(id) on delete cascade,
    status text not null check (status in ('pending','accepted')),
    created_at timestamptz not null,
    updated_at timestamptz not null,
    primary key (player_a, player_b),
    check (player_a < player_b),
    check (requested_by = player_a or requested_by = player_b)
);
create index if not exists friendships_player_b_idx on friendships(player_b, updated_at desc);

create table if not exists parties (id text primary key, code text not null, created_at timestamptz not null, payload jsonb not null);
create unique index if not exists parties_code_idx on parties(upper(code));
create table if not exists rooms (id text primary key, code text not null, created_at timestamptz not null, payload jsonb not null);
create unique index if not exists rooms_code_idx on rooms(upper(code));
create table if not exists matches (id text primary key, created_at timestamptz not null, completed_at timestamptz, payload jsonb not null);
create index if not exists matches_open_idx on matches(created_at) where completed_at is null;
create index if not exists matches_payload_gin on matches using gin(payload jsonb_path_ops);

create table if not exists idempotency_keys (key text primary key, created_at timestamptz not null);
create table if not exists telemetry (
    match_id text not null references matches(id) on delete cascade,
    player_id text not null references players(id) on delete cascade,
    team_id text not null,
    sequence bigint not null,
    payload jsonb not null,
    created_at timestamptz not null,
    primary key(match_id, player_id, sequence)
);
create table if not exists appeals (
    id text primary key,
    player_id text not null references players(id),
    match_id text references matches(id),
    status text not null,
    created_at timestamptz not null,
    payload jsonb not null
);

commit;
