# make            build ./scrinia and ./regulus
# make install    build both into $(go env GOPATH)/bin
# make check      what CI runs: build, vet, format, generated files, tests
.PHONY: build install test check generate

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)
LDFLAGS := -X main.version=$(VERSION)

build:
	go build -ldflags "$(LDFLAGS)" -o scrinia ./cmd/scrinia
	go build -o regulus ./cmd/regulus

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/scrinia
	go install ./cmd/regulus

# cmd/scrinia and gql need more than Go's default ten minutes on a runner of a few cores
TEST_TIMEOUT ?= 30m

test:
	go test -timeout $(TEST_TIMEOUT) ./...

generate:
	go generate ./internal/model

check:
	go build ./...
	go vet ./...
	@out=$$(gofmt -l cmd fanout gql held indexer internal libfetch scope verification | grep -vE '/testdata/|/third_party/|/heldfixture/libs/'); \
	  if [ -n "$$out" ]; then echo "gofmt:"; echo "$$out"; exit 1; fi
	go run ./internal/internal/modelgen -dir internal/model -check
	go test -timeout $(TEST_TIMEOUT) ./...
