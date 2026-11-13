.PHONY: build check fmt-check test race cover bench vet fmt lint doctor run-hello grove-version tidy build-cli

build:
	go build ./...

check: fmt-check vet test build

fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "$$unformatted"; \
		echo "run 'gofmt -w .' to fix formatting" >&2; \
		exit 1; \
	fi

# build-cli stamps the release version into the binary.
# VERSION defaults to dev; releases pass VERSION=vX.Y.Z.
VERSION ?= dev
build-cli:
	go build -ldflags "-X github.com/brandonbert8/grove/packages/cli.versionOverride=$(VERSION)" -o grove ./cmd/grove

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

bench:
	go test -run '^$$' -bench . -benchmem ./packages/...

vet:
	go vet ./...

doctor:
	go run ./cmd/grove doctor

fmt:
	gofmt -l -w .

tidy:
	go mod tidy

run-hello:
	go run ./examples/hello

grove-version:
	go run ./cmd/grove version
