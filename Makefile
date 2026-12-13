TEST_OPT ?=

MOCKGEN_VERSION := v0.6.0
GOLANGCI_LINT_VERSION := v2.15.0

# Modules with Firestore code. They are separate so that the root module,
# which users install, does not require the Firestore SDK.
SUB_MODULES := examples generator/testfiles

BIN := $(CURDIR)/bin

.PHONY: bootstrap
bootstrap:
	@# go install would write through a linked bin into the directory that it points to.
	@if [ -L $(BIN) ]; then echo "$(BIN) is a symbolic link; make it a directory first" >&2; exit 1; fi
	mkdir -p $(BIN)
	GOBIN=$(BIN) go install go.uber.org/mock/mockgen@$(MOCKGEN_VERSION)

.PHONY: bootstrap_golangci_lint
bootstrap_golangci_lint:
	mkdir -p $(BIN)
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

.PHONY: test
test:
	go test ./... -timeout 30m -v $(TEST_OPT)
	@# A fixture module can be left without Go files. One with files runs, so that build tags cannot
	@# skip it silently.
	for m in $(SUB_MODULES); do (cd $$m && { [ -z "$$(find . -name '*.go' -print -quit)" ] || go test ./... -v $(TEST_OPT); }) || exit 1; done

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
gen_samples:
	./scripts/gen_samples.sh
