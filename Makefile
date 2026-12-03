TEST_OPT ?=

MOCKGEN_VERSION := v0.6.0
GOLANGCI_LINT_VERSION := v2.15.0

BIN := $(CURDIR)/bin
export PATH := $(BIN):$(PATH)

.PHONY: bootstrap
bootstrap:
	mkdir -p $(BIN)
	GOBIN=$(BIN) go install go.uber.org/mock/mockgen@$(MOCKGEN_VERSION)

.PHONY: bootstrap_golangci_lint
bootstrap_golangci_lint:
	mkdir -p $(BIN)
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

.PHONY: test
test:
	go test ./... -v $(TEST_OPT)

.PHONY: code_clean
code_clean:
	cd generator/testfiles && rm -rf */*_gen.go

.PHONY: lint
lint: lint_golangci_lint

.PHONY: lint_golangci_lint
lint_golangci_lint: bootstrap_golangci_lint
	$(BIN)/golangci-lint run --config=.github/.golangci.yml ./...

.PHONY: build
build:
	go build -buildvcs=false -o $(BIN)/volcago ./cmd/volcago

.PHONY: gen_samples
gen_samples: build bootstrap
	go generate ./examples
	go test ./generator
