# Progress

Handoff note between work sessions, rewritten at every handoff. Last update: 30 December 2026, during step 18. Delivery is on 31 December 2026 at 13:00.

## Done

- Steps 0 to 17 of `docs/plan.md`, 6b and 9b included. Everything is on GitHub in the public repository, and CI runs `make test` there on every push, on Linux.
- `/code-review high` ran on all phases, up to `43721f9`. The important findings are fixed.
- The masked session logs are in `ai-sessions/`. Its `README.md` says what was masked and what was left out.
- The real Claude was measured (`docs/eval/report.md`): 9 of 10 held-out briefs read correctly, 4 of 4 texts for them without a mistake. For the briefs that help to improve the prompts it is 21 of 21 and 13 of 13.
- The installation was tried in a clean clone of the public repository without a `.env`: `docker compose up` started everything, one campaign went from the brief to the finished dashboard, and `make test` passed.

## Next: the rest of step 18

1. Copy the logs once more right before the delivery, masked and checked again, because every message since then is missing in them.
2. Send the delivery email. The developer does that.

## Open risks

- **Session logs:** The originals contain personal data. Never add them without the masking: the repository is public, and a commit cannot be taken back.
- **Not confirmed by the developer:** the expected answers in `backend/internal/eval/briefs.json`, and how the 13 texts in the report sound.
- **Held-out briefs:** One of them is read wrongly. Do not improve a prompt with it, or the score is worth nothing. A changed prompt also has to be paid for again.

## Good to know

- Commits, pushes and paid calls to Claude happen only when the developer says so. Never read or print `.env`; it has a real key, so `make up` on the development machine uses the paid Claude.
- The application that runs there is several days old. The next `make up` replaces it and applies the newer migrations to its database.
- The Docker disk there has only 15 GB, and the database of the running application is on it. A `make test` that builds everything needs about 3.5 GB of free space there, and BuildKit drops its cache by itself below 2.8 GB, so most runs build everything. Look at the free space first: during step 17 the disk was full for a moment. The Go caches can be deleted at any time, but not while images are built: `docker buildx prune --filter type=exec.cachemount`, and `go clean -cache` in the volume `smart-campaign-composer-test_go-build-cache`.
