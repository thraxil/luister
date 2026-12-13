.PHONY: all build frontend backend deploy clean help test test-frontend lint dev

# Default target
all: build

# Build everything
build: frontend backend

# Build the frontend (Vue.js app)
frontend:
	@echo "Building frontend..."
	cd frontend && npm ci && npm run build

# Build the backend: a statically linked binary with the built frontend
# embedded in it (run `make frontend` first)
backend:
	@echo "Building backend (statically linked)..."
	CGO_ENABLED=0 go build -tags embedfrontend -o luister .

# Run tests
test:
	@echo "Running tests..."
	go test ./...

# Run frontend tests
test-frontend:
	cd frontend && npm test

# Vite dev server for the Vue app at http://localhost:5173/
# (forwards /api to luister on :8009, which must be running)
dev:
	cd frontend && npm run dev

# Run lint
lint:
	@echo "Running linter..."
	golangci-lint run

ANSIBLE_DIR ?= $(HOME)/code/sys/ansible/home

# Deploy a release to thunk with the ansible luister role (only that role
# runs). CI publishes a release for each master commit that passes the tests.
# Deploys the latest release, which must be for the current origin/master;
# VERSION=rNN deploys a particular one.
deploy:
	@version="$(VERSION)"; \
	if [ -z "$$version" ]; then \
		git fetch -q origin master || exit 1; \
		version=$$(gh release view --json tagName -q .tagName) || exit 1; \
		target=$$(gh release view "$$version" --json targetCommitish -q .targetCommitish) || exit 1; \
		head=$$(git rev-parse origin/master); \
		if [ "$$target" != "$$head" ]; then \
			echo "The latest release, $$version, is for $$target, not origin/master ($$head)."; \
			echo "Its release workflow may still be running. To deploy $$version anyway: make deploy VERSION=$$version"; \
			exit 1; \
		fi; \
	fi; \
	echo "Deploying luister $$version"; \
	$(MAKE) -C $(ANSIBLE_DIR) luister VERSION=$$version

# Clean build artifacts
clean:
	@echo "Cleaning up..."
	rm -f luister
	rm -rf frontend/dist
	rm -rf frontend/node_modules

# Help target
help:
	@echo "Available targets:"
	@echo "  all       - Build both frontend and backend (default)"
	@echo "  build     - Alias for all"
	@echo "  frontend  - Install dependencies and build the frontend"
	@echo "  backend   - Build the statically linked Go binary, embedding the built frontend"
	@echo "  test      - Run Go tests"
	@echo "  test-frontend - Run frontend tests"
	@echo "  dev       - Run the Vite dev server (needs luister running on :8009)"
	@echo "  lint      - Run golangci-lint"
	@echo "  deploy    - Deploy the latest release to thunk with ansible (VERSION=rNN for another)"
	@echo "  clean     - Remove binary and build artifacts"
	@echo "  help      - Show this help message"
