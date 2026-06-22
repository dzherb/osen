.PHONY: lint fmt build run test run-server run-client

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

build:
	go build ./...

test:
	go test ./...

run:
	go run ./examples/basic/

run-server:
	go run ./examples/network/ -mode=server

run-client:
	go run ./examples/network/ -mode=client
