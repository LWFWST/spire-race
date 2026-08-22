begin;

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

commit;
