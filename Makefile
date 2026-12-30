TEST_COMPOSE := docker compose -f docker-compose.test.yml

.PHONY: up down test eval score

up:
	docker compose up --build

down:
	docker compose down

# Runs all tests in containers. The host needs only Docker and make.
# Every suite runs even if an earlier one fails; the exit code reports any failure.
# The test database lives in memory. The first `down` removes one left behind by
# an interrupted run, so every run starts empty.
test:
	$(TEST_COMPOSE) down
	$(TEST_COMPOSE) build
	@failed=0; \
	$(TEST_COMPOSE) run --rm backend-test || failed=1; \
	$(TEST_COMPOSE) run --rm frontend-test || failed=1; \
	$(TEST_COMPOSE) run --rm e2e-test || { failed=1; $(TEST_COMPOSE) logs setup api worker mock-provider; }; \
	$(TEST_COMPOSE) down; \
	exit $$failed

# Lets the real Claude read the sample briefs and write texts for those that fit, and
# scores the answers. Needs an API key in the shell or in .env; the shell comes first.
# Claude is asked only for answers that are missing or belong to an older prompt; all of
# them cost about 0.60 dollars. If a question gets no answer, the answers to the others
# are kept.
eval:
	$(TEST_COMPOSE) build eval
	@failed=0; \
	$(TEST_COMPOSE) run --rm -T --no-deps eval ask < $(ANSWERS) > docs/eval/answers.new || failed=1; \
	if [ -s docs/eval/answers.new ]; then mv docs/eval/answers.new $(ANSWERS); fi; \
	exit $$failed
	$(MAKE) score

# Scores the saved answers again, for example after an expected answer was
# corrected. It asks nobody and costs nothing.
ANSWERS := docs/eval/answers.jsonl
score:
	$(TEST_COMPOSE) down
	$(TEST_COMPOSE) build eval setup
	$(TEST_COMPOSE) run --rm -T eval score < $(ANSWERS) > docs/eval/report.new
	mv docs/eval/report.new docs/eval/report.md
	$(TEST_COMPOSE) down
	@cat docs/eval/report.md
