# Decisions

Key technical decisions, why they were made, the alternatives considered, and what they cost.

## 1. A stable idempotency key against duplicate sends

**Decision:** Each message gets a key built from campaign, user and channel, and the key is written to the database before the provider is called. If the response is lost, the message is retried with the same key. A message is sent at most 5 times; the waits in between grow from one second to about four minutes and vary by 10 percent. A lost connection, a timeout and a `5xx` leave the outcome open. A `4xx` other than `429` is final. If nothing more is tried and an attempt may have delivered the message, it becomes `unknown`, not `failed`. Before each request the worker notes in the database that the message may be delivered, because after a crash it could not. It takes the note back only if the provider certainly did not take the message. A worker holds a message for 60 seconds. If it crashes, the queue finds the message within 30 seconds after that time is up, and after the usual delay before a retry another worker repeats it with the same key. This period is always longer than the request timeout. Phone numbers and email addresses are normalized, so user records that share one are recognized; decision 11 covers them.

**Why:** The provider call stays outside the database transaction. If the provider accepts a message and the connection drops before it can respond, nobody can know whether the message went out. A stable key makes retrying safe.

**Alternatives:**
- Never retry after an uncertain outcome: prevents duplicates, but does not make up for a lost message.
- Ask the provider for the status before retrying: if the request is still in flight, a wrong "not received" answer causes a duplicate.

**Cost:** The provider has to support idempotency keys. With a provider that does not, a retry could deliver a message twice, so an uncertain outcome would have to become `unknown` right away. The worker has no such setting.

## 2. Audience and text freeze at approval

**Decision:** Approval sets the campaign to `approved` and writes one send row per address and channel, including the personalized text, in a single transaction. A retry sends the same text. If the number of addresses changed after the preview, the approval is rejected; the screen shows the new number and asks for approval again. The approval request carries the number and the texts on the marketer's screen, and exactly these texts are frozen, so a change made in another window cannot be approved unseen. The address in the browser names the campaign, so a reload brings back the draft or the approved campaign. An empty screen would invite the marketer to start the same campaign a second time. Right before sending, the worker rechecks only consent.

**Why:** The marketer approves the number they saw; nobody is added to the list after approval. A stable key requires stable text. A second approval request finds the campaign already `approved` and writes no new rows.

**Alternatives:**
- Freeze at preview: the list goes stale if approval comes late.
- Recompute at send time: the list is current, but the approved number is no longer binding and the worker also has to run the segment rule.

**Cost:** Someone who buys after approval still gets the reminder. If the number stays the same but the people change, nobody notices; the marketer approves the rule and the number, not a list of people.

## 3. The segment rule is a flat `AND` list

**Decision:** A rule is an `AND` list of independent conditions, each made of a field, an operator and a value. "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan" (added a product to the cart in the last 30 days and did not buy) becomes two conditions: something was added to the cart in the last 30 days, and there was no purchase in the last 30 days.

**Why:** This is the plain reading of the brief, and the rule stays simple. If it is wrong, the message goes to too few people, not too many.

**Alternatives:**
- No purchase since the last cart addition (abandoned cart): this reading may also be right, but it ties the conditions together and grows the schema. The simple one was chosen for now.
- Check per product: needs event data at product level.

**Cost:** Someone who bought 25 days ago and added a product to the cart 2 days ago gets no reminder.

## 4. A brief that does not fit the rule stops; no partial segment is built

**Decision:** Claude returns requests that cannot be met in a separate `unsupported` field: a segment condition that does not fit, a send scheduled for later, an unsupported channel. While this field is not empty, approval is closed; the screen shows the request that does not fit and the available fields, and the marketer corrects the brief. An empty condition list is rejected too; sending to everyone can only be requested explicitly with `all_users`. Such a brief is not saved as a campaign, so the backend has nothing that could be approved.

**Why:** A dropped condition does not narrow the audience, it widens it. If the VIP condition in a brief for "VIP customers in Istanbul" is silently dropped, the message goes to all of Istanbul.

**Alternatives:**
- Show a warning and continue with the remaining conditions: if the warning is missed, the message goes to too many people.
- Let Claude ask a question: more flexible, but needs a multi-turn conversation and an extra screen.

**Cost:** The marketer has to rewrite some briefs. If Claude turns a condition that does not fit into a made-up one, `unsupported` stays empty; against this, the rule is shown on screen in readable form and the accuracy measurement includes briefs that do not fit.

## 5. Accuracy is measured with the real Claude; tests run without a key

**Decision:** There are two separate layers. `make test` needs no API key; it tests validation and rejection paths with a recorded answer of Claude and with bad answers that we made up. `make eval` sends sample briefs to the real Claude, compares the result with the expected one, and its output goes into the repository as evidence. The prompts are improved against this measurement; after every 5 rounds, score and cost are reviewed to decide whether to continue. So far there was one round. It changed the prompt for the texts; the prompt for the rule is still the first one. A rule is right if it has the expected conditions, in any order. The people whom it selects in the seed data show how bad a mistake is; they cannot decide alone, because the seed data has users in only 12 cities and no purchase older than 180 days. If a brief has to stop, Claude has to name every request that does not fit, and nothing else. For the briefs that fit, Claude also writes the texts. A text is wrong if the backend refuses it, if the offer of the brief is missing, or if it contains a number, a link or a promise that the brief does not have, markup, an internal detail, a hint how the readers were selected, or the name of the reader twice. 30 sample briefs were split randomly: 20 are used to improve the prompts, 10 are held out. A brief that is added later helps to improve the prompts. The reported score is the score on the 10 held-out briefs; using the same briefs for both improving and measuring inflates the score. Their mistakes are counted but not shown. The expectations were written before Claude answered. There are two exceptions, and none of these briefs is held out: the example of the case, and two briefs whose texts were expected differently until the first run. It showed that the language was not settled, and it had an invented statement that no expectation caught. The check of what a stop has to name was made stricter after the first run. Claude's answers are saved, so `make score` can score them again for free, for example after an expected answer was corrected. It refuses answers that belong to an older prompt. `make eval` asks only for answers that are missing, so a changed prompt costs only its own calls.

**Why:** A real LLM should be used, measured and tuned. We write the mock LLM's answers ourselves; a measurement against it always passes and says nothing about Claude's accuracy.

**Alternatives:**
- Write the eval but do not run it: free, but accuracy stays unproven.
- Measure only with the mock LLM: fast, but does not measure accuracy.
- An eval framework such as promptfoo: brings a viewer and ready-made checks, but needs Node, and the comparison of the rules would still be our own code.
- Let a second model judge the texts: it could judge the tone as well, but its own accuracy would have to be measured first.

**Cost:** Every measurement round needs an API key and costs money. Model output varies, so the score can move from round to round. Ten held-out briefs are few: each is worth 10 points, and a perfect score is no proof of perfect accuracy. Only four of them get texts, so there each is worth 25 points. The prompt, the briefs and the expected answers come from the same hand, so a real marketer will write briefs that none of them foresaw. The check of the texts does not find every invented statement. In the first run it passed an email that says the shop has only sold online so far, which the brief does not say. It cannot judge the tone either, so a person has to read the texts.

## 6. Claude is called twice, each time for JSON

**Decision:** The first call produces the segment rule; the second produces the SMS text, the email subject and the email body. Both are requested with a JSON schema. The texts are in Turkish unless the brief asks for another language, because the recipients are customers of a Turkish shop. The content call is not made until the rule has been validated. The backend streams content to the screen as it arrives and checks the whole response when it ends; approval opens only after this check. If the check fails, the error is sent back to Claude once. If it fails again, the error is shown on screen, approval stays closed and the marketer fixes the text. The marketer's edits go through the same check. The model is Claude Opus 5.6 with its default effort, `medium`. Only an answer that Claude finished (`end_turn`) is read; a refusal or an answer that was cut off is an error. If Claude does not answer at all, the screen says so and does not blame the brief. Both errors offer a retry, and neither falls back to the mock LLM or to another model.

**Why:** It matters that the output follows the schema and can be checked in the backend. The schema fixes fields and types; the backend checks what the API does not enforce, such as character limits, day ranges and variable names. Separate calls are measured separately and tuned separately; no content is produced for a rejected brief. The accuracy is measured with one model (decision 5), so an answer from another one would not be covered by the score.

**Alternatives:**
- Stream the content as plain text: the stream is smoother, but the content does not meet the JSON requirement.
- Ask for rule and content in one JSON: a single request is enough, but content is produced even if the rule is rejected, and the two cannot be tuned separately.

**Cost:** Two calls take longer. Each one costs money and there is no login, so the API at least refuses requests that other websites send through the browser of a marketer. If Claude is down, no new campaign can be started. Anthropic stores the requests to this model for 30 days. Claude usually sends the first 200 bytes of a text in one piece; the SMS appears on screen all at once, and streaming is mainly visible in the email body.

## 7. Consent is checked on every attempt, right before the request

**Decision:** The worker first takes a send slot from the rate limit, then checks consent for the address (decision 11), then sends the request. The check is repeated on every retry. For this reason the HTTP client must not repeat a request by itself, which Go does by default when a request with an idempotency key loses its connection. Without consent the message becomes `skipped` and does not go to the provider. `skipped` is final; the message is not sent even if consent is given again. Consent is changed through a single endpoint per user and channel, `PUT /api/users/{id}/consents/{channel}`. If consent is withdrawn while the outcome of the first attempt is uncertain, the message is not retried and becomes `unknown`, because the first attempt may have arrived.

**Why:** Waiting for the rate limit or for `Retry-After` can take seconds. A check made before the wait misses consent that is withdrawn in the meantime.

**Alternatives:**
- Lock the consent row until the request ends: closes the gap, but keeps a transaction open for every send. If the provider takes 2 seconds, 200 messages per second need about 400 open transactions, and the request to withdraw consent waits as well.
- Check consent only when taking the message from the queue: the simplest, but misses consent withdrawn during waits and retries.

**Cost:** A gap of milliseconds remains between the check and the request, or of up to 5 seconds if a new connection to the provider has to be opened. Consent withdrawn in that gap does not stop that message.

## 8. The rate limit is kept as time slots in Postgres

**Decision:** Each channel has a single row that holds the next free send time. With an atomic `UPDATE`, a worker takes the next slot, waits until then and sends. Every provider request takes a slot, retries included. The target rate is 95 messages per second per channel; two slots are about 10.5 ms apart. In each worker only one message per channel waits for its slot at a time. If all of them did, a worker that stalls for a moment would send up to 20 messages at once afterwards. A slot more than 5 seconds ahead and a pause of more than an hour are ignored: they were written before the clock of the database was set back.

**Why:** Sends are evenly spaced, and the limit holds regardless of the number of workers. The shared counter needs no extra component; Postgres is enough.

**Alternatives:**
- A counter per second: simple, but it bursts at the second boundary. 100 messages at 0.99 and 100 at 1.01 mean 200 messages within 20 ms.
- One sender per channel: little database load, but it needs a handover when that worker dies, and the other workers sit idle.

**Cost:** The limit holds at the moment we send. If network latency varies, the provider may briefly see more than 100 requests per second. The target of 95 leaves room for this, and `429` catches the rest. Every send also needs a database write. If the clock of the database is set back by less than an hour, a pause that was already over counts again: the channel stands still until the clock has caught up, but no message is lost.

## 9. `429` pauses the channel and does not use up an attempt

**Decision:** When the provider returns `429`, the channel pauses for `Retry-After` and all workers wait. Workers that already hold a slot also check for the pause before sending. A message that gets `429` only waits; its remaining attempts do not go down. To prevent endless waiting, a message lives for 1 hour after approval; when that runs out it becomes `failed`, or `unknown` if an earlier attempt was uncertain. `Retry-After` is read both as seconds and as an HTTP date; the date is compared with the clock of the provider. Without a usable header the pause is one second, and no pause is longer than an hour. The mock provider produces `429` as busy windows of a few seconds, not randomly one by one.

**Why:** `429` is the provider saying "slow down"; it is addressed to the channel, not to a single message. The message itself is not at fault, so no attempt is used up.

**Alternatives:**
- Hold back only the message that got `429`: keeps the speed, but if the provider is really busy, the next messages get `429` too.
- Pause the channel after three `429` in a row: more balanced, but needs extra state and tests.

**Cost:** A single wrong `429` holds up the whole channel, for an hour at worst. Messages that were approved before it are too old by then and become `failed`. At 95 messages per second, an hour is enough for about 340,000 messages per channel; a larger campaign would not get through.

## 10. River is used for the queue

**Decision:** Send jobs run on River, an open source Go queue on top of Postgres. Jobs are enqueued in the approval transaction, in one queue per channel, so a slow channel does not hold up the other one. The rate limit, the consent check and the message states (`sent`, `failed`, `skipped`, `unknown`) stay in our code and in our own table.

**Why:** What is practical and works comes first. Retries, recovering the work of a crashed worker, and waiting without using up an attempt (`JobSnooze`) come ready-made. If performance requires it, the decision will be reconsidered.

**Alternatives:**
- Use the message table as the queue and take rows with `FOR UPDATE SKIP LOCKED`: one table and full control, but the retry and recovery logic has to be written and tested.
- A separate broker such as Redis or RabbitMQ: adds a second component; approval and enqueueing cannot happen in a single transaction.

**Cost:** One more dependency. River's job table and the message table must be kept consistent.

## 11. One message per address, and only if every record with it has consent

**Decision:** Several user records may share a phone number or an email address. Within a campaign, such an address gets a single message per channel. If any user record with that address lacks consent for the channel, nothing is sent to it, even if that record is outside the segment. The text and the key use the record in the segment with the lowest user id. The number shown to the marketer counts addresses, not user records. The send row is unique per campaign, channel and normalized address.

**Why:** A shared address usually means one person with two accounts. A second message would be a duplicate for them, and a refusal on one account is a refusal by whoever reads that address.

**Alternatives:**
- Keep addresses unique in the user table: simpler, but two records that share an address could not be stored at all.
- Check consent only on the selected record: someone who withdrew consent on one account would still get the message through the other.

**Cost:** Someone who gave consent gets no message if another record with the same address lacks it. Every consent check has to look at all records with that address.

## 12. Migrations and seed run once, in a service of their own

**Decision:** The `setup` service applies the SQL migrations with goose and those that River brings along, loads the seed data and exits. The API and the workers start only after it has finished successfully. The migrations are embedded in the binary. The seed is written in a single transaction and only into an empty user table. Its users are the same every time; its events are dated relative to the moment of seeding.

**Why:** The API and two workers start together. With one service responsible for the schema, they cannot race each other, and none of them runs against a missing table. goose is used as a Go library on top of the existing connection pool.

**Alternatives:**
- Every service migrates at startup under a lock: no extra service, but every process then carries the migration and seed code, and a failed migration shows up as three failing services.
- SQL files in the init directory of the Postgres image: no library, but they run only on an empty volume, so later migrations would never reach an existing database.
- golang-migrate: equally capable, but a migration that fails halfway leaves the database marked as dirty and has to be repaired by hand.

**Cost:** One more service and one more dependency. The events age with the database: on a volume that is weeks old, "last 30 days" selects fewer people until the volume is deleted.

## 13. Text limits count the longest first name

**Decision:** The limits (SMS 160, email subject 80 characters) apply to the text after `{{first_name}}` is filled in. The variable counts as long as the longest first name in the user table, and at least as long as the fallback "Değerli müşterimiz". `{{first_name}}` is the only variable; any other curly brace is a problem. All texts are plain text. An edited text is saved even with a problem in it, and only approval requires texts without problems.

**Why:** The marketer sees one text, but every recipient gets another one. If it fits with the longest name, it fits for everyone, and no message has to be cut or dropped after approval.

**Alternatives:**
- Count the text as written: simple, but a long name pushes some messages over the limit after approval.
- Check only the recipients of the campaign: more room for text, but the limit then changes with the audience.

**Cost:** One very long name shortens every text. Characters are counted, not SMS segments: a real operator splits a text with Turkish letters such as "ş" after 70 characters and charges for each part.

## 14. The dashboard counts the messages twice a second

**Decision:** An open dashboard holds a stream of server-sent events. Every 500 ms the API counts the messages of the campaign by channel and status and sends all numbers. The stream ends when no message is waiting. If the connection breaks, the screen keeps the last numbers and connects again.

**Why:** The numbers come from the table that the workers write, so there is no second count that could be wrong. Every event is complete, so a lost one does no harm. The texts of a campaign already arrive the same way.

**Alternatives:**
- Postgres `LISTEN`/`NOTIFY` for every message: no polling, but about 190 events per second would have to be bundled again before they go to the screen.
- WebSocket: messages in both directions, which nothing here needs.

**Cost:** One query every 500 ms for each open dashboard. With many viewers and large campaigns, the numbers would have to be cached.

## 15. One browser test covers the whole application

**Decision:** `make test` also starts the application as `docker-compose.yml` defines it, with a fresh database, and drives it with Playwright from the brief to the finished dashboard. At the end the test asks the mock provider what it really received. Error paths are tested in the Go and Vue tests, not here.

**Why:** nginx, the streams, the queue and the workers meet only in the running application. One test is enough to show that they work together.

**Alternatives:**
- More browser tests: closer to what a marketer does, but slow, and a failure does not say where the problem is.
- Chromium from the Alpine packages: about a third of the download, but Playwright does not support Alpine.

**Cost:** The first `make test` downloads about 1 GB for the image with the browser.

## 16. A misled Claude can only return a wrong draft

**Decision:** Claude gets the instructions as the system prompt and the brief as the user message. If its texts are rejected, it sees them again with the reason. It has no tools and sees no user data, not even the size of the audience. Consent is not a field of the rule, so no answer can change it. The JSON schema allows only the known fields, the backend validates every answer again, and the marketer approves the rule and the texts. Characters that a screen does not show are removed from the brief and from Claude's answers, unless they hold an emoji together. Whole sentences can be written in them, and Claude could follow an instruction that the marketer never saw. The tests assume the worst: their models do exactly what an injected brief demands.

**Why:** A brief is free text and can carry instructions of its own, such as "ignore the consent". Claude is told to treat it as material, but no wording guarantees that. The guarantee is that Claude cannot act: whatever it returns is a rule or a text on the screen, before anything is sent.

**Alternatives:**
- Search briefs for suspicious phrases: easy to get around, and it refuses harmless briefs.
- Give Claude the database as a tool: it could suggest a better audience, but a manipulated brief would then reach user data.

**Cost:** Claude cannot notice that a rule selects nobody. The backend counts the audience, and the screen says it. A wrong draft that is valid is only stopped by the marketer, for example a rule that is wider than the brief, or a text with a link that the brief does not mention. Removing invisible characters also damages a few rare texts: the flags of England, Scotland and Wales turn black, and Persian words lose a part of their spelling.

## 17. Message counts come from the database, the rest from each process

**Decision:** The API and every worker serve `/metrics` in the format of Prometheus. The API reads the number of messages by channel and status from the database each time somebody asks, together with the pause of each channel. What only one process knows is counted there: how long the provider takes and what it answers in the workers, and the answers of Claude with their tokens in the API. A metric that cannot be read is left out, so the others are still there when the database is gone. `/healthz` answers `200` only if the process reaches the database. It does not ask Claude, because that would cost money. The metrics are written with the official Go client of Prometheus.

**Why:** The message table is what the dashboard shows and what the workers write, so the numbers cannot disagree. Counters in the workers start again at zero with every restart, and a worker that crashes takes its numbers along.

**Alternatives:**
- Count the messages in the workers: no query, but the numbers of all workers have to be added up, and a crash loses some.
- Write the format by hand: no dependency, but the histograms and the escaping would be our own code.
- Prometheus and Grafana as services in Compose: graphs without further work, but two more services to download and start, and the case asks only for the endpoint.

**Cost:** Every request for the metrics of the API counts the whole message table. Nobody has to log in for that, so each process answers only two such requests at a time and refuses the others with `503`. With millions of messages, the numbers would have to be kept up to date instead. Nobody collects the metrics yet, so there is no history and no alert. A collector has to ask each worker by itself.
