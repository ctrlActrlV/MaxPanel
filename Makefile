VERSION ?= v0.5.1
export VERSION

.PHONY: build test vet release clean
build:
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.Version=$(VERSION)" -o bin/maxpanel ./cmd/maxpanel

test:
	go test -race ./...

vet:
	go vet ./...
	shellcheck scripts/*.sh

release:
	python3 scripts/release.py

clean:
	rm -rf bin dist
