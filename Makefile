default: dev

format:
	bun run format

dev:
	bun run dev

dev-frontend:
	bun run dev:frontend

dev-backend:
	bun run dev:backend

typecheck:
	bun run typecheck

test:
	bun run test

test-e2e:
	bun run test:e2e

build:
	bun run build

build-binaries:
	bun run build:binaries
