.PHONY: test test-race vet build-agent build-controller web-build compose-config

test:
	go test ./...

test-race:
	GOAMD64=v1 go test -race ./...

vet:
	go vet ./...

build-agent:
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags "-s -w" -o dist/edgebridge-agent ./apps/agent

build-controller:
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags "-s -w" -o dist/edgebridge-controller ./apps/controller

web-build:
	cd apps/web && npm ci --no-audit --no-fund && npm run build

compose-config:
	docker compose -f deploy/compose/docker-compose.yml config
