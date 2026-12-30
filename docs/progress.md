# Progress

Handoff note between work sessions, rewritten at every handoff. Last update: 30 December 2026, after step 16. Delivery is on 31 December 2026 at 13:00.

## Done

- Steps 0 to 16 of `docs/plan.md`, 6b and 9b included. Everything is on GitHub in the public repository, and CI runs `make test` there on every push, on Linux.
- `/code-review high` ran on phases 1 to 3, up to `37a0c58`. The important findings are fixed.
- The real Claude was measured (`docs/eval/report.md`): 9 of 10 held-out briefs read correctly, 4 of 4 texts for them without a mistake. For the briefs that help to improve the prompts it is 21 of 21 and 13 of 13.

## Next: step 17

1. Complete `README.md`. It has the commands, the endpoints and three limitations. Still missing: the setup step by step (with and without a key), a short summary of the architecture, the result of the measurement as proof that the real Claude was tried, and the other limitations. Candidates are the costs in `DECISIONS.md`, such as decision 5 (few held-out texts, invented statements), 9 (one hour per campaign), 13 (characters are counted, not SMS segments), 16 (a wrong but valid draft is only stopped by the marketer) and 17 (nobody collects the metrics).
2. Compare `DECISIONS.md`, `CLAUDE.md` and `docs/plan.md` with the code. Decide whether `docs/review-step-6.md` stays: it describes the state of 28 December.
3. Try the installation in a clean clone: `docker compose up` without a `.env`, one campaign with the mock LLM from the brief to the finished dashboard, then `make test`.

Step 18 follows: `/code-review high` on the commits since `37a0c58`, the masked session logs in `ai-sessions/`, and the delivery email, which the developer sends.

## Open risks

- **Time:** Step 18 depends on step 17, and the last session needs its log in the repository too. If time gets short, polish the README less, but do not skip the clean clone.
- **Session logs:** So far there are four with 47 MB together, the largest has 28 MB, and the subagents have logs of their own. They contain personal data, such as an email address, names and an email thread. Search all of them for personal data and keys before they are added: the repository is public, and a commit cannot be taken back.
- **Not confirmed by the developer:** the expected answers in `backend/internal/eval/briefs.json`, and how the 13 texts in the report sound.
- **Held-out briefs:** One of them is read wrongly. Do not improve a prompt with it, or the score is worth nothing. A changed prompt also has to be paid for again.

## Good to know

- Commits, pushes and paid calls to Claude happen only when the developer says so. Never read or print `.env`; it has a real key, so `make up` on the development machine uses the paid Claude.
- The application that runs there is several days old. The next `make up` replaces it and applies the newer migrations to its database.
- The Docker disk there has only 15 GB, and a few runs of `make test` fill it. Then builds fail and tests crawl. The Go caches can be deleted at any time: `docker buildx prune --filter type=exec.cachemount`, and `go clean -cache` in the volume `smart-campaign-composer-test_go-build-cache`.
