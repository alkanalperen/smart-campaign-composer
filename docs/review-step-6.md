# Manual review after step 6

For the developer's own review of commits `68cf4da` to `c50f462` (steps 2 to 6). It lists what matters most, not everything. Written on 28 December 2026; line numbers belong to `c50f462`.

What works now: brief, audience rule, texts, approval. What is missing: nothing is sent yet, and the real Claude is not connected.

## Read these first, about 45 minutes

| # | File | What to check |
|---|---|---|
| 1 | `backend/internal/campaign/approve.go:45` | `Approve`: the order inside the transaction. Lock, already approved, problems in the text, number of addresses, then writing. |
| 2 | `backend/internal/segment/audience.go:87` | `audienceQuery`: the only place that decides who gets a message. The preview and the approval both use it. |
| 3 | `backend/internal/segment/rule.go:53` | `operators`: the allowlist. Each entry validates the value and holds its SQL. |
| 4 | `backend/internal/llm/llm.go:54` | `parseReading`: a missing `unsupported` list is an error, a filled one discards the rule. |
| 5 | `frontend/src/ContentEditor.vue:81` | `write` and `save`: the text on the screen and the saved text must not drift apart. |

The tables are in `backend/internal/db/migrations/`, four short files.

## Decisions to agree with

All reasons are in `DECISIONS.md`. These are the ones a reviewer is most likely to ask about.

- **Decision 2, approval:** The request carries the number and the texts on the screen, and exactly these are frozen. If the number changed, nothing is approved. If the number is the same but the people changed, nobody notices.
- **Decision 4, unsupported requests:** Such a brief gets no row in `campaigns`, so there is nothing to approve. This is stronger than a flag that every caller has to check.
- **Decision 11, shared addresses:** One message per address. One record without consent blocks the address, even if that record is outside the audience.
- **Decision 12, `setup` service:** Migrations and seed run in a service of their own. The API and the workers wait for it.
- **Decision 13, text length:** `{{first_name}}` counts as long as the longest name in the user table, and at least 18 characters, the length of the fallback "Değerli müşterimiz". The limit counts characters, not the SMS segments a real operator charges for.

## Risky places

1. **Two campaigns for the same people.** Uniqueness holds within one campaign only. If the answer to an approval is lost, the screen allows nothing but another approval (`frontend/src/ApprovalPanel.vue:38`). Reloading the page gets around that: the screen forgets the campaign, and the marketer can start the same one again. There is no endpoint to load a campaign yet.
2. **The mock LLM can miss a condition.** It searches for phrases (`backend/internal/llm/mock.go:28`). A missed condition makes the audience larger. The review found several such cases; they are fixed and tested, but others will exist. One more turned up while these notes were written: "en az 3 kez" was reported as unsupported, "en az üç kez" was silently dropped. It is fixed in a commit of its own after `c50f462`. The protection is the rule and the number on the screen.
3. **Consent between approval and sending.** Approval looks at consent once. The check right before every send belongs to the worker and does not exist yet (decision 7).
4. **Approved campaigns are not sent.** Approval writes rows with the status `pending`, but no queue job. Campaigns approved before step 7 will stay pending.
5. **No login.** Anyone who reaches port 8080 can approve a campaign. This is a default taken without asking (V4 in `docs/plan.md`) and belongs in the README.

## Not covered by tests

- The path through nginx (`frontend/nginx.conf`). It was tried by hand in a browser. The browser test comes in step 7.
- The two fixes made after the last review of step 6: the state after a lost answer, and an approval in another window. They have tests, but the reviewer agent has not seen them, and they were not tried in a browser.
- Linux on amd64. Everything has run on one arm64 Mac.

## Try it yourself, about 10 minutes

1. Run `make up` and open http://localhost:8080.
2. Use the example brief. Expected on a fresh database: 297 SMS and 268 email addresses.
3. Write a brief with "VIP". Expected: the request is listed and there is no approval.
4. Write `{{ad}}` into the SMS. Expected: a problem under the field, and "Onayla" is disabled.
5. Before approving, withdraw a consent, then approve. Expected: the new number and a second request for approval.

```bash
docker compose exec postgres psql -U campaign -c "update contacts set consent = false where user_id = 8 and channel = 'sms'"
```

## Questions to answer in the review

- Is "last 30 days without a purchase" the right reading of the example brief (decision 3)?
- Should a page reload bring the campaign back? This would close risk 1.
- Are conditions such as "never bought" or "bought at least 3 times" needed? The rule does not have them. They should be reported as unsupported; the mock LLM does that only for some wordings (risk 2).
