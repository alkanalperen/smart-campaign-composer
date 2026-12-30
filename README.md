# Smart Campaign Composer

Turns a marketer's brief into an audience rule and SMS/email texts with Claude, and sends the campaign after approval. The users are made up and the provider is a mock, so nobody gets a real message.

## Setup

You need Docker with Compose, and port 8080 has to be free. An API key is not needed. If `ANTHROPIC_API_KEY` is already set in your shell, the real Claude answers, and that costs money; `env -u ANTHROPIC_API_KEY docker compose up` starts without this key.

1. Get the code:

   ```bash
   git clone https://github.com/alkanalperen/smart-campaign-composer.git
   cd smart-campaign-composer
   ```

2. Start it. The first time, this downloads about 600 MB and takes a few minutes.

   ```bash
   docker compose up
   ```

3. Open http://localhost:8080 and click "Örnek brief’i kullan", "Kitleyi çıkar", "Mesajları üret" and "Onayla", one after the other. The campaign goes to 297 phone numbers and 268 email addresses, and the dashboard is usually finished within 20 seconds.

Without an API key, a mock LLM answers, and the screen says so. It only looks for known phrases in simple Turkish briefs, so compare the rule on the screen with your brief.

For the real Claude:

1. Copy `.env.example` to `.env` and write your key into it. The file says where to get one. A key that is set in your shell is used instead of this one.
2. Run `docker compose up` again. The notice about the mock LLM disappears.

A campaign then costs about 2 cents, and Anthropic stores the requests for 30 days. If Claude does not answer, the screen says so and offers a retry; the mock LLM never steps in.

## Commands

- `docker compose down` stops everything and keeps the data. With `--volumes` it deletes the data too, and the next start loads fresh users. Do that after a few weeks: the events of the users are dated at the first start, so "last 30 days" selects fewer people over time (decision 12).
- `make up` is `docker compose up`, but builds first what has changed. `make down` is `docker compose down`.
- `make test` runs all tests. It needs only Docker and `make`, no API key. The first run downloads another 1 GB for the browser test, takes about 6 minutes and needs about 10 GB of disk space. GitHub Actions runs it on every push.
- `make score` scores the saved answers of the real Claude again, free and without a key. `make eval` first asks Claude for the answers that are missing; it needs a key and costs money.

To look inside while it runs:

- http://localhost:8080/healthz says whether the API reaches its database.
- http://localhost:8080/metrics shows the messages by status, how long Claude took, what became of its answers and how many tokens they needed, in the format of Prometheus. Each worker has both paths as well, but only inside the Docker network: `docker compose exec worker wget -qO- http://127.0.0.1:8080/metrics`.
- `docker compose exec mock-provider wget -qO- http://127.0.0.1:8080/messages` lists what the provider really got.
- `curl -X PUT http://localhost:8080/api/users/8/consents/sms -d '{"consent": false}'` withdraws a consent. User 8 is in the audience of the example, so try it right after the approval.

## How it works

```text
browser ── frontend ── api ── Claude or the mock LLM
           nginx, Vue   │
                     postgres: data, queue, rate limit
                        │
                     worker (2) ── mock-provider
```

Apart from the browser and Claude, these are the services in `docker-compose.yml`. One more, `setup`, creates the tables and the users and then exits. The backend is a single Go module; the packages named below are in `backend/internal/`.

1. **Audience:** Claude reads the brief and returns a rule as JSON. The backend checks it against a fixed list of fields and operators, builds a parameterized query from it and counts the addresses with consent. If the brief asks for something that the rule cannot express, the campaign stops and the screen names it (`llm`, `segment`).
2. **Texts:** In a second call, Claude writes the SMS and the email. They appear on the screen while they are written. The backend checks their length and variables, also after every edit (`content`).
3. **Approval:** One transaction freezes the audience and the texts and puts one message per address into the queue. A second approval changes nothing (`campaign`).
4. **Sending:** Before every request, a worker takes the next free slot of the rate limit that all workers share, and then checks the consent. A message whose outcome is unclear is sent again with the same idempotency key, so the provider delivers it only once (`sending`, `provider`).
5. **Dashboard:** The API counts the messages by status twice a second and streams the numbers to the screen.

The brief is untrusted. Claude has no tools and sees no user data, so a brief that misleads it can only lead to a wrong draft, and a person approves every draft (decision 16).

[`DECISIONS.md`](DECISIONS.md) explains why it is built this way, with the alternatives and the costs. [`CLAUDE.md`](CLAUDE.md) says what is where in the code. [`ai-sessions/`](ai-sessions/README.md) has the logs of the work with Claude Code.

## Tried with the real Claude

On 29 and 30 December 2026, Claude Opus 5.6 read 31 sample briefs and wrote texts for the 17 that fit. What we expect of the answers was written down before; decision 5 names the exceptions.

| Briefs | Read correctly | Texts without a mistake |
|---|---|---|
| Held out, never used to improve the prompts: **the score** | **9 of 10** | **4 of 4** |
| Used to improve the prompts | 21 of 21 | 13 of 13 |

[`docs/eval/report.md`](docs/eval/report.md) has the details and the texts, and [`docs/eval/answers.jsonl`](docs/eval/answers.jsonl) has every answer of Claude. `make score` computes the report from the answers again.

## Limitations

**Not built**

- **Optional parts of the case:** Scheduled sending, A/B variants and texts in the language of each recipient are missing. Only CI is there.
- **No login:** Anyone who can reach port 8080 can approve campaigns and change consents. Requests that other websites send through a browser are refused. A website that lets its own name point to this computer (DNS rebinding) can get around that.
- **No way back after approval:** An approved campaign cannot be stopped, and failed messages cannot be sent again.
- **Missing screens:** There is no list of campaigns, only the address in the browser leads back to one. Consents change only through the API.
- **Nobody collects the metrics:** There is no history and no alert (decision 17).

**Audience and texts**

- **Few conditions:** A rule knows the city, additions to the cart and purchases in the last 1 to 365 days, and all conditions have to hold. A brief that asks for more has to be rewritten (decisions 3 and 4).
- **Only a person notices a wrong draft:** A rule that is wider than the brief or an invented statement in a text can pass all checks. The marketer has to read both before the approval (decision 16).
- **Small measurement:** Ten held-out briefs are few, and only four of them have texts. The briefs, the expected answers and the prompts come from the same hand. The check of the texts does not find every invented statement and cannot judge the tone (decision 5).
- **Characters, not SMS segments:** The limit is 160 characters. A real operator splits a text with letters such as "ş" after 70 and charges for each part (decision 13).

**Sending**

- **Consent withdrawn at the last moment:** Consent is checked right before every request to the provider. If it is withdrawn between this check and the request, the message still goes out. The gap lasts milliseconds, or up to 5 seconds if a new connection to the provider has to be opened (decision 7).
- **Frozen audience:** Someone who buys after the approval still gets the reminder (decision 2).
- **One hour:** A message that was not sent within an hour after the approval is given up. All campaigns share the rate limit, which allows about 340,000 messages per channel in that time (decision 9).
- **No limit per person:** Whoever is in the audience of two campaigns gets both, even if they are the same.
- **Accepted is not delivered:** `sent` means that the provider took the message. Whether it reached the phone is not tracked. A message that the provider may or may not have taken ends as `unknown`.
- **Small amounts of data:** It was tried with 5,000 users. An approval holds the whole audience in memory, and every open dashboard counts all messages of its campaign twice a second (decision 14).
- **The mock provider forgets:** It keeps the idempotency keys in memory. If it restarts during a campaign, it can accept a repeated message a second time.
