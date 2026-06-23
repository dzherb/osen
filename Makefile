.PHONY: lint fmt build run test run-platformer run-server run-client

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

build:
	go build ./...

test:
	go test ./...

run:
	go run ./examples/showcase/

run-platformer:
	go run ./examples/platformer/

run-server:
	go run ./examples/network/ -mode=server

run-client:
	go run ./examples/network/ -mode=client
