-- +goose Up

-- A campaign is saved only when its brief fits the segment rule completely. A
-- brief with a request that does not fit never gets a row, so it cannot be
-- approved.
create table campaigns (
    id         uuid        primary key default uuidv7(),
    brief      text        not null,
    rule       jsonb       not null,
    channels   text[]      not null check (channels <@ array['sms', 'email'] and cardinality(channels) > 0),
    created_at timestamptz not null default now()
);
