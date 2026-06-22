.PHONY: lint fmt build run test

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
