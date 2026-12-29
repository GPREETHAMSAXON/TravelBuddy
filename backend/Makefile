# Developer commands. On Windows, run these from Git Bash or WSL,
# or copy the command lines into PowerShell.

COMPOSE := docker compose
PSQL    := $(COMPOSE) exec -T postgres psql -U travelbuddy -d travelbuddy -v ON_ERROR_STOP=1

.PHONY: help up down logs seed psql tidy test test-int lint run routes contract dart-client ai-test ai-eval assistant-smoke ci keys grant-admin purge-kyc

help:            ## list commands
	@grep -E '^[a-z-]+:.*##' $(MAKEFILE_LIST) | sed 's/:.*##/\t/'

up:              ## start the local stack (builds images, runs migrations)
	@test -f .env || cp .env.example .env
	$(COMPOSE) up --build -d
	@echo "API:  http://localhost:8080/v1/ready"

down:            ## stop the stack (keeps the database volume)
	$(COMPOSE) down

logs:            ## follow API logs
	$(COMPOSE) logs -f api

seed:            ## load Visakhapatnam catalog data (safe to repeat)
	$(PSQL) < api/seeds/visakhapatnam.sql

psql:            ## open a SQL shell
	$(COMPOSE) exec postgres psql -U travelbuddy -d travelbuddy

tidy:            ## resolve Go dependencies and write go.sum
	cd api && go mod tidy

test:            ## run Go tests with the race detector
	cd api && go test -race -count=1 ./...

test-int:        ## integration + end-to-end tests against the compose stack (truncates identity tables)
	cd api && TEST_DATABASE_URL="postgres://travelbuddy:travelbuddy@localhost:5432/travelbuddy?sslmode=disable" \
		TEST_S3_ENDPOINT=http://localhost:8333 TEST_S3_BUCKET=travelbuddy-test \
		go test -p 1 -race -count=1 ./internal/identity/... ./internal/app/...

keys:            ## print fresh secret values for a .env or Secrets Manager
	@echo "JWT_SIGNING_KEY=$$(openssl rand -base64 32)"
	@echo "OTP_SECRET=$$(openssl rand -base64 32)"
	@echo "KYC_ID_HASH_SECRET=$$(openssl rand -base64 32)"

grant-admin:     ## make an account a KYC reviewer: make grant-admin EMAIL=you@example.com
	@test -n "$(EMAIL)" || { echo "usage: make grant-admin EMAIL=you@example.com"; exit 1; }
	$(COMPOSE) run --rm --no-deps --entrypoint /usr/local/bin/admin api grant-admin $(EMAIL)

purge-kyc:       ## delete identity-document images past retention (runs daily in AWS)
	$(COMPOSE) run --rm --no-deps --entrypoint /usr/local/bin/admin api purge-kyc

lint:            ## vet and format-check Go code
	cd api && go vet ./... && test -z "$$(gofmt -l .)"

run:             ## run the API on the host against the compose database
	@test -f .env || cp .env.example .env
	set -a && . ./.env && set +a && cd api && go run ./cmd/api

routes:          ## print the API's registered routes
	cd api && go run ./cmd/api -routes

contract:        ## check Go routes match the OpenAPI spec
	cd api && go run ./cmd/api -routes > ../.routes.txt
	python3 scripts/check_routes.py openapi/travelbuddy.yaml .routes.txt
	@rm -f .routes.txt

dart-client:     ## generate the Flutter API client from the OpenAPI spec
	./scripts/gen-dart-client.sh

ai-test:         ## run the AI service tests and the eval set (scripted model)
	cd ai && python3 -m pytest -q && python3 -m evals.run

ai-eval:         ## run the eval set with the model in ai/.env-style variables, e.g. LLM_PROVIDER=anthropic
	cd ai && python3 -m evals.run

assistant-smoke: ## press the six quick actions against the running stack
	python3 scripts/assistant_smoke.py http://localhost:8080

ci: lint test contract ai-test  ## everything CI runs
