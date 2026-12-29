-- +goose Up

-- Set before every request to the provider, because a worker that crashes during
-- the request cannot do it any more. Taken back only if the provider certainly did
-- not take the message. If it is still set when nothing more will be tried, nobody
-- knows whether the message was delivered. It means nothing once the status is
-- `sent`.
alter table messages add column maybe_delivered boolean not null default false;
