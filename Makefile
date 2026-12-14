APP      := claude-tg-bot
SERVICE  := $(APP).service
UNIT     := /etc/systemd/system/$(SERVICE)
GOFLAGS  := -ldflags="-s -w"

# PATH for the service: folders that hold claude and go, then the system ones.
CLAUDE_DIR := $(dir $(shell command -v claude))
GO_DIR     := $(dir $(shell command -v go))
SVC_PATH   := $(CLAUDE_DIR):$(GO_DIR):/usr/local/bin:/usr/bin:/bin

.DEFAULT_GOAL := build
.PHONY: help build run env setup install uninstall start stop restart status logs enable disable mcp mcp-remove clean

help: ## Show this list
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-10s %s\n", $$1, $$2}'

build: ## Build the binary
	go build $(GOFLAGS) -o $(APP) .

run: build ## Build and run in the foreground (Ctrl+C to stop)
	./$(APP)

env: ## Create .env from .env.example if missing
	@if [ -f .env ]; then echo ".env already exists"; \
	else cp .env.example .env && chmod 600 .env && echo ".env created: fill TELEGRAM_TOKEN and ALLOWED_USER_IDS"; fi

setup: env build ## First-time setup: .env, build, install and start the service
	@grep -Eq '^TELEGRAM_TOKEN=.+' .env && grep -Eq '^ALLOWED_USER_IDS=.+' .env || \
		{ echo "Fill TELEGRAM_TOKEN and ALLOWED_USER_IDS in .env, then run 'make setup' again."; exit 1; }
	@$(MAKE) --no-print-directory install

install: build ## Install the systemd service, enable it at boot and start it
	sed -e 's#@USER@#$(USER)#g' -e 's#@DIR@#$(CURDIR)#g' \
	    -e 's#@HOME@#$(HOME)#g' -e 's#@PATH@#$(SVC_PATH)#g' \
	    $(SERVICE).in > $(SERVICE)
	sudo install -m 644 $(SERVICE) $(UNIT)
	rm -f $(SERVICE)
	sudo systemctl daemon-reload
	sudo systemctl enable --now $(SERVICE)
	@echo "Installed. 'make logs' to watch."

uninstall: ## Stop, disable and remove the systemd service
	-sudo systemctl disable --now $(SERVICE)
	sudo rm -f $(UNIT)
	sudo systemctl daemon-reload

start: ## Start the service
	sudo systemctl start $(SERVICE)

stop: ## Stop the service
	sudo systemctl stop $(SERVICE)

restart: build ## Rebuild and restart the service (after code or .env changes)
	sudo systemctl restart $(SERVICE)

status: ## Show service status
	-systemctl status $(SERVICE) --no-pager

logs: ## Follow service logs
	journalctl -u $(SERVICE) -f

enable: ## Start at boot
	sudo systemctl enable $(SERVICE)

disable: ## Do not start at boot
	sudo systemctl disable $(SERVICE)

mcp: build ## Register the telegram MCP server in Claude Code (all projects)
	claude mcp remove --scope user telegram >/dev/null 2>&1 || true
	claude mcp add --scope user telegram -- $(CURDIR)/$(APP) mcp
	@echo "Done. In Claude Code: '... natijani telegramga yubor'."

mcp-remove: ## Unregister the telegram MCP server
	claude mcp remove --scope user telegram

clean: ## Remove the binary
	rm -f $(APP)
