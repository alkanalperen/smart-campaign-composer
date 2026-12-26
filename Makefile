TEST_COMPOSE := docker compose -f docker-compose.test.yml

.PHONY: up down test

up:
	docker compose up --build

down:
	docker compose down

# Runs all tests in containers. The host needs only Docker and make.
# Both suites run even if the first one fails; the exit code reports either.
# The test database lives in memory. The first `down` removes one left behind by
# an interrupted run, so every run starts empty.
test:
	$(TEST_COMPOSE) down
	$(TEST_COMPOSE) build
	@failed=0; \
	$(TEST_COMPOSE) run --rm backend-test || failed=1; \
	$(TEST_COMPOSE) run --rm frontend-test || failed=1; \
	$(TEST_COMPOSE) down; \
	exit $$failed
