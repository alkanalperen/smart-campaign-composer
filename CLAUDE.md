# Smart Campaign Composer

An application that turns a marketer's brief into an audience rule and SMS/email text, and sends it after approval. Requirements are in `docs/case.md`, decisions and their reasons in `DECISIONS.md`, and the order of work in `docs/plan.md`.

## Commands

- `make up`: builds and starts all services. The interface is at http://localhost:8080. With an API key in the shell or in `.env` (the shell comes first), every campaign asks Claude, which costs money; without one, the mock LLM answers.
- `make down`: stops the services. Database data is kept.
- `make test`: runs all tests in Docker. The machine needs neither Go nor Node.
- `make eval`: lets the real Claude read the sample briefs and write texts for those that fit, and writes the score to `docs/eval/report.md`. It asks only for answers that are missing in `docs/eval/answers.jsonl` or belong to an older prompt. Needs an API key in the shell or in `.env`; all answers together cost about 0.60 dollars, so ask the developer first.
- `make score`: scores the saved answers of Claude again. Free, and needs no key.

## Structure

- `backend/`: a single Go module. `cmd/api`, `cmd/worker` and `cmd/mockprovider` are separate processes; shared code lives under `internal/`. `cmd/setup` applies the migrations in `internal/db/migrations` and loads the seed data before the others start. `cmd/eval` measures how well Claude reads briefs and writes texts; the sample briefs with the expectations are in `internal/eval/briefs.json`.
- `/healthz` on the API, the workers and the mock provider, `/metrics` on the API and the workers. A metric is defined in the package that measures it; `internal/metrics` only serves them.
- `frontend/`: Vue 3 and TypeScript. nginx serves the interface and forwards API requests to the `api` service.
- `e2e/`: one browser test with Playwright, from the brief to the finished dashboard.
- `docker-compose.yml` defines the application, `docker-compose.test.yml` only the environment of `make test`, `make eval` and `make score`. That one reuses the services of the application for the browser test.
- `.github/workflows/test.yml` runs `make test` on GitHub on every push.
- `ai-sessions/`: the raw logs of the Claude Code sessions, with personal data masked. Its `README.md` says what was changed and what is missing. Do not edit the logs.

## Before every commit

1. **Code:** The change is written together with its test, and `make test` passes.
2. **Reviewer:** If the uncommitted diff changes code or tests, the `reviewer` agent (`.claude/agents/reviewer.md`) runs on it. Build and container files count as code. It does not run when only documents change, such as `docs/`, `README.md` or `DECISIONS.md`.
3. **Fixes:** Findings are fixed and `make test` passes again. If a finding is not fixed, the developer is told why.
4. **Developer review:** The developer reads the diff personally. The reviewer does not replace this.
5. **Commit:** The developer commits. No squash, rebase or force push.

## At the end of every phase and before delivery

Run `/code-review high` on the commits of the phase, for example `/code-review high <last commit before the phase>..HEAD`. Without a target it skips commits that are already pushed to `main`. Findings are fixed in order of severity. This comes on top of the `reviewer` agent.

## Rules

- Everything in the repository is in English: code, comments, commit messages and documents. Three things stay in Turkish: `docs/case.md`, the source text of the requirements; text that marketers or recipients read, such as the interface, sample briefs and messages; and the logs in `ai-sessions/`.
- The brief and LLM output are untrusted input. The segment rule is validated in the backend and never executed as SQL.
- A second message is never sent for the same campaign, user and channel.
- If several user records share a phone number or email address, a campaign sends a single message to it. If any of those records lacks consent, nothing is sent to that address.
- Consent is checked right before every send attempt.
- The limit of 100 messages per second per channel applies to all workers combined.
- If a structural decision changes, `DECISIONS.md` is updated in the same commit.
