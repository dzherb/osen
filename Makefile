.PHONY: lint fmt build run test run-platformer run-server run-client \
	run-roguelike run-roguelike-server run-roguelike-client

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

run-roguelike:
	go run ./examples/roguelike/

run-roguelike-server:
	go run ./examples/roguelike/ -mode=server

run-roguelike-client:
	go run ./examples/roguelike/ -mode=client
