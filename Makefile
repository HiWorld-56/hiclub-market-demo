.PHONY: check build image
VERSION := $(shell git describe --tags --always --dirty)
IMAGE := 192.168.1.65:5000/hiclub-market-demo:$(VERSION)
check:
	go test -race ./...
	go vet ./...
build:
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/market-demo .
image: build
	docker build -t $(IMAGE) .
	docker push $(IMAGE)
