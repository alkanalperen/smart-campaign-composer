-- +goose Up

-- The texts of the campaign: sms, email_subject and email_body. Null until they
-- are written. They are saved even with a problem in them, so that the marketer
-- can fix it; only approval requires texts without problems.
alter table campaigns add column content jsonb;
