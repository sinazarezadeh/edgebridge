.PHONY: test test-race vet build-agent build-controller build-windows-agent web-build compose-config verify

test:
	go test ./...

test-race:
	GOAMD64=v1 go test -race ./...

vet:
	go vet ./...

build-agent:
	mkdir -p dist
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags "-s -w" -o dist/edgebridge-agent ./apps/agent

build-controller:
	mkdir -p dist
	GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags "-s -w" -o dist/edgebridge-controller ./apps/controller

build-windows-agent:
	mkdir -p dist
	GOOS=windows GOARCH=amd64 GOAMD64=v1 go build -trimpath -ldflags "-s -w" -o dist/edgebridge-agent-windows-amd64.exe ./apps/agent

web-build:
	cd apps/web && npm ci --no-audit --no-fund && npm run build

compose-config:
	docker compose -f deploy/compose/docker-compose.yml config

verify: test vet web-build build-agent build-controller build-windows-agent
