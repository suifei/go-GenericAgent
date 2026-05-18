# go-GenericAgent Makefile
# Targets: build, install, test, vet, clean

GOFLAGS := -trimpath
BINDIR  := bin

.PHONY: all build install test vet clean

all: build

build:
	go build $(GOFLAGS) -o $(BINDIR)/go-GenericAgent$(EXT)     ./cmd/go-GenericAgent
	go build $(GOFLAGS) -o $(BINDIR)/ga$(EXT)           ./cmd/ga
	go build $(GOFLAGS) -o $(BINDIR)/hub$(EXT)          ./cmd/hub
	go build $(GOFLAGS) -o $(BINDIR)/desktoppet$(EXT)   ./cmd/desktoppet

install:
	go install $(GOFLAGS) ./cmd/go-GenericAgent
	go install $(GOFLAGS) ./cmd/ga
	go install $(GOFLAGS) ./cmd/hub
	go install $(GOFLAGS) ./cmd/desktoppet

test:
	go test ./... -count=1 -timeout 60s

vet:
	go vet ./...

clean:
	rm -rf $(BINDIR)
