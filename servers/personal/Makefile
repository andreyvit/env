BLOG_DIR ?= ../../../Developer/pub/tarantsov
GOOS ?= linux
GOARCH ?= amd64

.PHONY: build site test run
build:
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) go build -trimpath -o bin/personal-$(GOOS)-$(GOARCH) .

site:
	cd $(BLOG_DIR) && go run . -w

test:
	go test -race ./...

run:
	go run .
