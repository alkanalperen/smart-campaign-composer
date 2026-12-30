# Work plan

Requirements: `docs/case.md`. Decisions and their reasons: `DECISIONS.md`. Deadline: 31 December 2026, 13:00.

Each step is a small diff with its own test. Once the diff has been read and approved, it becomes a single commit. Finished steps are ticked here.

## Phase 1 · Thin flow, everything mocked

**26 December, foundation**
- [x] 0. Documents: case, decisions, plan, `.gitignore`. First commit.
- [x] 1. Skeleton: `docker compose up` starts the API, the worker, the mock provider, Postgres and the interface. `make test` needs only Docker.
- [x] 2. Data: a seed of 5,000 users, some of them sharing a phone number or email address, with cart and purchase events and channel consents.
- [x] 3. Rule: the JSON rule is validated, translated into a parameterized query, and the number of addresses per channel is returned.

**27 December, flow**
- [x] 4. Brief screen: the rule from the mock LLM is shown in readable form with the number of addresses. A request that does not fit closes approval.
- [x] 5. Content: the text streams to the screen, is previewed and edited; length and variables are checked.
- [x] 6. Approval: audience and text freeze in a single transaction; if the number changed, approval is requested again.
- [x] 6b. CI (bonus in `docs/case.md`): GitHub Actions runs `make test` on every push.
- [x] 7. Sending and dashboard: the worker sends to the mock provider and the status is visible live. One browser test goes from the brief to the dashboard.

## Phase 2 · Real Claude

**28 December**
- [x] 8. Claude client: two calls and their error paths. Without a key, the mock LLM runs. `.env.example` shows the key setting.
- [x] 9. `make eval`: 30 briefs, first score.
- [x] 9b. `make eval` measures the texts too, as `docs/case.md` asks.

## Phase 3 · Reliability, test first

**28-29 December**
- [x] 10. Single send: double approval, 3 workers, a worker that crashes mid-send, user records that share an address.
- [x] 11. Dropped connection and 5xx: retry with the same key, `unknown`.
- [x] 12. Rate limit and `429`: 95/s per channel across 3 workers combined, `Retry-After` in two formats.
- [x] 13. Withdrawn consent: while waiting for the rate limit and between two attempts.
- [x] 14. Bad LLM output and prompt injection samples.

## Phase 4 · Tuning and delivery

**30 December**
- [x] 15. Metrics and health check endpoints.
- [x] 16. Tuning: for the remaining time. After every 5 rounds, score and cost are reviewed to decide whether to continue.
- [x] 17. Final check of `README.md`, `DECISIONS.md` and `CLAUDE.md`; trial installation in a clean copy.
- [ ] 18. `/code-review high` on the commits since `37a0c58`, mask and add the session logs, delivery email. The repository is already public.

The morning of 31 December is a buffer.

## If we fall behind

Cut order: tuning rounds first, then dashboard polish. The Phase 3 tests, `make test`, starting without `.env` and the documents are not cut.

## What only the developer can do

- The Claude API key, by the morning of 28 December. The developer writes it to `.env`; it is not pasted into the chat.
- Approve the expected results of the eval, about 30 minutes.
- Send the delivery email with Reply All.

## Defaults taken without asking

**Product**
- V1. A campaign goes out on both channels; if the brief says "SMS only", a single channel is selected. Someone who consented to both channels gets both.
- V2. If `first_name` is empty, "Değerli müşterimiz" (dear customer) is used. The length check takes this into account too.
- V3. If Claude fails while a key is set, there is no silent fallback to the mock; the error and a "tekrar dene" (retry) button are shown. While the mock LLM is running, the screen says so.
- V4. The interface is written in Vue 3 and TypeScript. The dashboard and the content stream use SSE. There is no login and there are no roles.
- V5. A message accepted by the provider counts as `sent`; whether it reached the phone is not tracked.

**Technical**
- V6. The model is `claude-opus-5-6`. A cheaper model is used only if the eval score holds. With this model, requests are stored on Anthropic's side for 30 days; this is not a problem because the briefs are fake data.
- V7. Claude uses no tools and sees no user data; it sees only the brief and the list of fields. Consent is not a field in the rule.
- V8. On 5xx, timeouts and dropped connections there are at most 5 attempts; the wait grows and includes random jitter. 4xx other than `429` is not retried and becomes `failed`, or `unknown` if an earlier attempt may have delivered the message.
- V9. Compose starts with 2 workers; the reliability tests run with 3 workers.
- V10. The mock provider keeps keys in memory and forgets them if it restarts. This is listed as a limitation in the README.
