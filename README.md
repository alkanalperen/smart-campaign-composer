# Smart Campaign Composer

Turns a marketer's brief into an audience rule and SMS/email texts with Claude, and sends the campaign after approval. The users are made up and the provider is a mock, so nobody gets a real message.

## Commands

Only Docker and `make` are needed.

- `make up` builds and starts everything. The interface is at http://localhost:8080. Without `ANTHROPIC_API_KEY` in `.env` or in the environment, a mock LLM answers; `.env.example` shows the setting.
- `make test` runs all tests. It needs no API key.

http://localhost:8080/healthz says whether the API reaches its database, and http://localhost:8080/metrics shows the messages by status and what Claude answered, in the format of Prometheus. Each worker has both paths as well, but only inside the Docker network: `docker compose exec worker wget -qO- http://127.0.0.1:8080/metrics`.

The technical decisions and their reasons are in `DECISIONS.md`.

## Limitations

- **Consent withdrawn at the last moment:** Consent is checked right before every request to the provider. If it is withdrawn between this check and the request, the message still goes out. The gap lasts milliseconds, or up to 5 seconds if a new connection to the provider has to be opened (decision 7).
- **No login:** Anyone who can reach port 8080 can approve campaigns and change consents. Requests that other websites send through a browser are refused. A website that lets its own name point to this computer (DNS rebinding) can get around that.
- **The mock provider forgets:** It keeps the idempotency keys in memory. If it restarts during a campaign, it can accept a repeated message a second time.
