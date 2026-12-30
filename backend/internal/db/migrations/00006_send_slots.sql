-- +goose Up

-- One row per channel. All workers take their send times from it, so the rate limit
-- holds for all of them together.
create table send_slots (
    channel      text primary key check (channel in ('sms', 'email')),
    next_slot    timestamptz not null default now(),
    -- The provider wants to be left alone until then.
    paused_until timestamptz not null default now()
);
insert into send_slots (channel) values ('sms'), ('email');
