# notify-me-bot — build locally, deploy to alwaysdata.
# The alwaysdata services ("redis" and "notify-me-bot") are started from the panel.

HOST    ?= notify-me-bot
APP_DIR ?= notify-me-bot
BIN     := dist/notify-me

.PHONY: help build test run deploy redis-check logs ssh clean

help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-12s %s\n", $$1, $$2}'

build: ## Build a static Linux binary into dist/
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o $(BIN) .

test: ## Run tests (set REDIS_TEST_ADDR to include the Redis store test)
	go test ./...

run: ## Run the bot locally (reads .env, needs a local Redis)
	go run .

deploy: build ## Build, pull the repo on the server and upload the binary
	ssh $(HOST) 'cd ~/$(APP_DIR) && git pull -q --ff-only'
	scp -q $(BIN) $(HOST):$(APP_DIR)/notify-me.new
	ssh $(HOST) 'cd ~/$(APP_DIR) && chmod 755 notify-me.new && mv notify-me.new notify-me'
	@echo "Uploaded. Restart the 'notify-me-bot' service in the alwaysdata panel (Advanced → Services)."

redis-check: ## Check that Redis on alwaysdata answers
	ssh $(HOST) '~/redis/check.sh && echo "redis: OK" || { echo "redis: NOT responding"; exit 1; }'

logs: ## Tail alwaysdata service logs
	ssh -t $(HOST) 'tail -n 50 -F ~/admin/logs/services/*.log'

ssh: ## Open a shell in the project dir on the server
	ssh -t $(HOST) 'cd ~/$(APP_DIR) && exec bash -l'

clean: ## Remove build output
	rm -rf dist
