-- +goose Up

-- Null while the campaign is a draft. Once it is set, the texts and the audience
-- no longer change.
alter table campaigns add column approved_at timestamptz;

-- One row per message that an approved campaign sends. The rows are written
-- together with the approval, so they are the frozen audience and text.
create table messages (
    id              bigint generated always as identity primary key,
    campaign_id     uuid   not null references campaigns (id),
    user_id         bigint not null references users (id),
    channel         text   not null check (channel in ('sms', 'email')),
    address         text   not null,
    -- The provider recognizes a repeated message by this key, so it stays the same
    -- for every attempt.
    idempotency_key text   not null unique,
    subject         text   not null, -- empty for SMS
    body            text   not null,
    status          text   not null default 'pending'
        check (status in ('pending', 'sent', 'failed', 'skipped', 'unknown')),
    unique (campaign_id, channel, address)
);
