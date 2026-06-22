.PHONY: lint fmt build run

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

build:
	go build ./...

run:
	go run ./examples/basic/
