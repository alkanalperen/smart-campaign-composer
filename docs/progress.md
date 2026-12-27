# Progress

Handoff note between work sessions, rewritten at every handoff. Last update: 26 December 2026, after step 1.

## Done

- Steps 0 and 1 of `docs/plan.md`, in commits `3c93202`, `603b660` and `e523d5e`.
- `docker compose up` starts Postgres, the API, two workers, the mock provider and the interface without a `.env` file. `make test` needs only Docker. Both were checked in a clean clone.
- The worker only connects to the database, and the mock provider only answers health checks. Sending comes in step 7.
- The design questions so far are settled in `DECISIONS.md` (decisions 1-11) and in the defaults V1-V10 of `docs/plan.md`.

## Open

- The Claude API key is needed by the morning of 28 December.
- The repository has no remote yet. It has to be public at delivery.
- The log of the first session contains personal data, such as an email address and an email thread. Mask it before adding it in step 18.
- Everything has run on one arm64 Mac only. Linux is untested.

For later steps:

- Steps 4 and 5: nginx forwards only `/healthz` to the API. The API routes have to be added, and streaming needs proxy buffering turned off.
- Step 7: River rescues stuck jobs after one hour by default. Decision 1 needs 60 seconds, and the value must be greater than the job timeout.

## Watch out in step 2

- **Shared addresses:** Normalize phone numbers and email addresses when they are written, and index them, but do not make them unique in the user table (decision 11). The uniqueness belongs to the send rows of step 6.
- **Consent cases:** The seed needs shared addresses where every record has consent, where one record lacks it, and where the record without consent does not match the example brief.
- **Event times:** Store cart and purchase events relative to the moment of seeding. With fixed dates, "last 30 days" selects nobody a few weeks later. Include the example of decision 3: bought 25 days ago, added to the cart 2 days ago.
- **Same seed every time:** The eval compares rules by the people they select (decision 5), so the data must not change between runs. `make down` keeps the database, so a second start must not add the users again.
- **Migrations:** Still to be decided: which existing library to use, and how to run migrations and seed exactly once while the API and two workers start together. River brings its own migrations later.
