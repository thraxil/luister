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

# Deploy to thunk
deploy: build
	@echo "Deploying to thunk..."
	rsync -av luister thunk:/etc/luister/bin/
	ssh -t thunk "sudo systemctl restart luister"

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
	@echo "  deploy    - Build and deploy to thunk"
	@echo "  clean     - Remove binary and build artifacts"
	@echo "  help      - Show this help message"
