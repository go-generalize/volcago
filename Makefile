TEST_OPT ?=

MOCKGEN_VERSION := v0.6.0
GOLANGCI_LINT_VERSION := v2.15.0

# Modules with Firestore code. They are separate so that the root module,
# which users install, does not require the Firestore SDK.
SUB_MODULES := examples generator/testfiles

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
	for m in $(SUB_MODULES); do (cd $$m && go test ./... -v $(TEST_OPT)) || exit 1; done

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

# The go:generate volcago directives in examples and generator/testfiles are the source of
# truth. TestGolden renders them in memory and -update writes the files. Then go generate runs
# the same directives with the built CLI, which must write the same files (CI checks that the
# tree stays clean), and finally only the mockgen directives in the generated files.
MOCKGEN_DIRECTIVE := ^//go:generate ([^[:space:]]*/)?mockgen[[:space:]]

.PHONY: gen_samples
gen_samples: build bootstrap
	go test ./generator -run '^TestGolden$$' -count=1 -update
	for m in $(SUB_MODULES); do (cd $$m && go generate -skip '$(MOCKGEN_DIRECTIVE)' ./...) || exit 1; done
	for m in $(SUB_MODULES); do (cd $$m && go generate -run '$(MOCKGEN_DIRECTIVE)' ./...) || exit 1; done
