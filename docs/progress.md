# Progress

Handoff note between work sessions, rewritten at every handoff. Last update: 30 December 2026, after step 17. Delivery is on 31 December 2026 at 13:00.

## Done

- Steps 0 to 17 of `docs/plan.md`, 6b and 9b included. Everything is on GitHub in the public repository, and CI runs `make test` there on every push, on Linux.
- `/code-review high` ran on phases 1 to 3, up to `37a0c58`. The important findings are fixed.
- The real Claude was measured (`docs/eval/report.md`): 9 of 10 held-out briefs read correctly, 4 of 4 texts for them without a mistake. For the briefs that help to improve the prompts it is 21 of 21 and 13 of 13.
- The installation was tried in a clean clone of the public repository without a `.env`: `docker compose up` started everything, one campaign went from the brief to the finished dashboard, and `make test` passed.

## Next: step 18

1. Run `/code-review high 37a0c58..HEAD` and fix the findings in order of severity.
2. Mask the session logs and add them in `ai-sessions/`, with a `README.md` that names every log that cannot be shared and why.
3. Send the delivery email. The developer does that.

## Open risks

- **Time:** The last session needs its log in the repository too.
- **Session logs:** The four until step 16 have 47 MB together, the largest has 28 MB. Every later session adds one, and the subagents have logs of their own. They contain personal data, such as an email address, names and an email thread. Search all of them for personal data and keys before they are added: the repository is public, and a commit cannot be taken back.
- **Not confirmed by the developer:** the expected answers in `backend/internal/eval/briefs.json`, and how the 13 texts in the report sound.
- **Held-out briefs:** One of them is read wrongly. Do not improve a prompt with it, or the score is worth nothing. A changed prompt also has to be paid for again.

## Good to know

- Commits, pushes and paid calls to Claude happen only when the developer says so. Never read or print `.env`; it has a real key, so `make up` on the development machine uses the paid Claude.
- The application that runs there is several days old. The next `make up` replaces it and applies the newer migrations to its database.
- The Docker disk there has only 15 GB, and the database of the running application is on it. A `make test` that builds everything needs about 3.5 GB of free space there, and BuildKit drops its cache by itself below 2.8 GB, so most runs build everything. Look at the free space first: during step 17 the disk was full for a moment. The Go caches can be deleted at any time, but not while images are built: `docker buildx prune --filter type=exec.cachemount`, and `go clean -cache` in the volume `smart-campaign-composer-test_go-build-cache`.
