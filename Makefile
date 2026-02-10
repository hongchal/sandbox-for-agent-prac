.PHONY: help dev dev-k8s build test deploy clean k8s-local k8s-deploy k8s-delete swagger setup-hooks test-pre-commit

# Variables
HELM_RELEASE := agent-sandbox
HELM_NAMESPACE := agent-sandbox
K8S_CONTEXT := orbstack

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

# =============================================================================
# Development
# =============================================================================

dev: ## Start local development environment
	@echo "Starting local development environment..."
	docker-compose up -d
	@echo "Waiting for PostgreSQL..."
	@sleep 3
	cd backend && go run ./cmd/api-server

dev-db: ## Start only database for development
	docker-compose up -d postgres

dev-frontend: ## Start frontend development server
	cd frontend && npm run dev

dev-k8s: ## Full local K8s deploy via OrbStack: build → secrets → deploy → status
	@echo "=========================================="
	@echo " Agent Sandbox - OrbStack K8s Deploy"
	@echo "=========================================="
	@if [ ! -f .env ]; then \
		echo "Error: .env not found. Run: cp .env.example .env"; \
		exit 1; \
	fi
	@echo ""
	@echo "[1/4] Switching to OrbStack K8s context..."
	@kubectl config use-context $(K8S_CONTEXT)
	@echo ""
	@echo "[2/4] Building Docker images..."
	@docker build -t agent-sandbox/api-server:latest -f backend/Dockerfile .
	@docker build -t agent-sandbox/frontend:latest -f frontend/Dockerfile frontend/
	@docker build -t agent-runtime:latest runtime/
	@docker build -t agent-worker:latest -f runtime/Dockerfile.agent-worker .
	@echo ""
	@echo "[3/4] Creating namespace & secrets (managed outside Helm)..."
	@kubectl create namespace $(HELM_NAMESPACE) 2>/dev/null || true
	@kubectl create secret generic $(HELM_RELEASE)-secrets \
		--from-env-file=.env \
		--namespace $(HELM_NAMESPACE) \
		--dry-run=client -o yaml | kubectl apply -f -
	@echo ""
	@echo "[4/4] Deploying with Helm (base + local overrides)..."
	@helm upgrade --install $(HELM_RELEASE) ./helm/agent-sandbox \
		--namespace $(HELM_NAMESPACE) \
		--create-namespace \
		--values ./helm/agent-sandbox/values.yaml \
		--values ./helm/agent-sandbox/values-local.yaml
	@echo ""
	@echo "=========================================="
	@echo " Deploy complete! Checking status..."
	@echo "=========================================="
	@sleep 3
	@kubectl get pods -n $(HELM_NAMESPACE)
	@kubectl get svc -n $(HELM_NAMESPACE)
	@echo ""
	@echo "Run 'make k8s-logs' to view API server logs"
	@echo "Run 'make k8s-status' to check pod status"

# =============================================================================
# Build
# =============================================================================

build: build-backend build-frontend ## Build all components

build-backend: ## Build backend
	cd backend && go build -o bin/api-server ./cmd/api-server

build-frontend: ## Build frontend
	cd frontend && npm run build

build-agent-worker: ## Build agent-worker binary
	cd backend && go build -o bin/agent-worker ./cmd/agent-worker

build-images: ## Build Docker images
	docker build -t agent-sandbox/api-server:latest -f backend/Dockerfile .
	docker build -t agent-sandbox/frontend:latest -f frontend/Dockerfile frontend/
	docker build -t agent-runtime:latest runtime/
	docker build -t agent-worker:latest -f runtime/Dockerfile.agent-worker .

# =============================================================================
# Swagger
# =============================================================================

swagger: ## Regenerate Swagger docs from handler annotations
	cd backend && swag init -g cmd/api-server/main.go -o docs
	@echo "Swagger docs generated at backend/docs/"

swagger-install: ## Install swag CLI tool
	go install github.com/swaggo/swag/cmd/swag@latest

# =============================================================================
# Test
# =============================================================================

test: test-backend test-frontend ## Run all tests

test-backend: ## Run backend tests
	cd backend && go test -v ./...

test-frontend: ## Run frontend tests
	cd frontend && npm test

lint: ## Run linters
	cd backend && golangci-lint run
	cd frontend && npm run lint

# =============================================================================
# Git Hooks / Pre-commit
# =============================================================================

setup-hooks: ## Setup git hooks and pre-commit
	@echo "Setting up git hooks..."
	@git config --unset-all core.hooksPath 2>/dev/null || true
	@if command -v pre-commit &> /dev/null; then \
		pre-commit install; \
		pre-commit install --hook-type commit-msg; \
		pre-commit install --hook-type pre-push; \
		echo "pre-commit hooks installed"; \
	else \
		echo "pre-commit not found. Install: pip install pre-commit"; \
		git config core.hooksPath .githooks; \
		echo "Using .githooks directory as fallback"; \
	fi
	@echo "Done! Git hooks are active."

test-pre-commit: ## Test pre-commit hooks without committing
	pre-commit run --all-files

# =============================================================================
# Kubernetes - Local (OrbStack)
# =============================================================================

k8s-context: ## Switch to OrbStack K8s context
	kubectl config use-context $(K8S_CONTEXT)
	@echo "Switched to OrbStack K8s context"

k8s-port-forward-frontend: ## Port-forward frontend (localhost:3000)
	@echo "Frontend: http://localhost:3000"
	kubectl port-forward svc/$(HELM_RELEASE)-frontend -n $(HELM_NAMESPACE) 3000:3000

k8s-port-forward-backend: ## Port-forward backend API (localhost:8080)
	@echo "API: http://localhost:8080"
	@echo "Swagger: http://localhost:8080/swagger/"
	kubectl port-forward svc/$(HELM_RELEASE)-api -n $(HELM_NAMESPACE) 8080:8080

k8s-port-forward: ## Port-forward frontend + backend (background)
	@echo "Starting port-forwards..."
	@echo "  Frontend: http://localhost:3000"
	@echo "  API:      http://localhost:8080"
	@echo "  Swagger:  http://localhost:8080/swagger/"
	@echo "Press Ctrl+C to stop"
	@kubectl port-forward svc/$(HELM_RELEASE)-frontend -n $(HELM_NAMESPACE) 3000:3000 &
	@kubectl port-forward svc/$(HELM_RELEASE)-api -n $(HELM_NAMESPACE) 8080:8080

# =============================================================================
# Kubernetes - Deployment
# =============================================================================

k8s-deploy: ## Deploy to Kubernetes using Helm
	@echo "Deploying Agent Sandbox Platform..."
	helm upgrade --install $(HELM_RELEASE) ./helm/agent-sandbox \
		--namespace $(HELM_NAMESPACE) \
		--create-namespace \
		--values ./helm/agent-sandbox/values.yaml \
		--set-file secrets.env=.env 2>/dev/null || \
	helm upgrade --install $(HELM_RELEASE) ./helm/agent-sandbox \
		--namespace $(HELM_NAMESPACE) \
		--create-namespace \
		--values ./helm/agent-sandbox/values.yaml
	@echo "Deployment complete!"

k8s-delete: ## Delete Helm release
	helm uninstall $(HELM_RELEASE) --namespace $(HELM_NAMESPACE)

k8s-status: ## Show deployment status
	kubectl get pods -n $(HELM_NAMESPACE)
	kubectl get svc -n $(HELM_NAMESPACE)

k8s-logs: ## Show API server logs
	kubectl logs -n $(HELM_NAMESPACE) -l app.kubernetes.io/component=api-server -f

k8s-secrets: ## Create K8s secrets from .env file
	@echo "Creating secrets from .env..."
	@if [ -f .env ]; then \
		kubectl create secret generic $(HELM_RELEASE)-secrets \
			--from-env-file=.env \
			--namespace $(HELM_NAMESPACE) \
			--dry-run=client -o yaml | kubectl apply -f -; \
	else \
		echo "Error: .env file not found. Copy .env.example to .env and fill in values."; \
		exit 1; \
	fi

# =============================================================================
# Database
# =============================================================================

db-migrate: ## Run database migrations
	cd backend && go run ./cmd/migrate

db-reset: ## Reset database
	docker-compose down -v
	docker-compose up -d postgres
	@sleep 3
	$(MAKE) db-migrate

# =============================================================================
# Clean
# =============================================================================

clean: ## Clean build artifacts
	rm -rf backend/bin
	rm -rf frontend/dist
	rm -rf frontend/node_modules

clean-all: clean k8s-delete ## Clean everything including K8s deployment
	docker-compose down -v
