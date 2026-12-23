.PHONY: run build fmt

run:
	go run ./cmd/kairo

build:
	go build ./cmd/kairo

fmt:
	gofmt -w cmd internal
