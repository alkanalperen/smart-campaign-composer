-- +goose Up

create table users (
    id         bigint primary key,
    first_name text   not null, -- empty when unknown
    city       text   not null
);

-- How a user can be reached on a channel, and whether they agreed to it. A user
-- without a row for a channel cannot be reached there. Several users may share
-- an address, so it is indexed but not unique.
create table contacts (
    user_id bigint  not null references users (id),
    channel text    not null check (channel in ('sms', 'email')),
    address text    not null,
    consent boolean not null,
    primary key (user_id, channel),
    -- Shared addresses are found by comparing text. This rejects an address that
    -- skipped the normalization in internal/contact.
    constraint contacts_address_normalized check (
        case channel
            when 'sms' then address ~ '^\+[1-9][0-9]{7,14}$'
            when 'email' then address = lower(address) and address ~ '^[^\s@]+@[^\s@]+$'
        end
    )
);

create index contacts_channel_address on contacts (channel, address);

create table events (
    id          bigint generated always as identity primary key,
    user_id     bigint      not null references users (id),
    type        text        not null check (type in ('cart_add', 'purchase')),
    occurred_at timestamptz not null
);

create index events_user_type_time on events (user_id, type, occurred_at);
