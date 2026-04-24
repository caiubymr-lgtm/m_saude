.PHONY: build test run docker-build

build:
	go build ./cmd/api

test:
	go test ./...

run:
	M_SAUDE_ALLOW_INSECURE_DEV_KEY=true go run ./cmd/api

docker-build:
	docker build -t m-saude-api:local .
