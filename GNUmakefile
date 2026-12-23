# golangci-lint version; CI pins the same one in .github/workflows/test.yml.
GOLANGCI_LINT_VERSION ?= 2.16.0

default: fmt lint install generate

build:
	go build -v ./...

install: build
	go install -v ./...

# Full local gate, the same commands CI runs. Changes no files unless docs are stale.
check: lint tidy-check generate-check test

# golangci-lint (format check included) and go vet, as in CI.
lint: golangci-version
	golangci-lint run
	go vet ./...

tidy-check:
	go mod tidy -diff

# Fails when docs/ or examples/ do not match the schema, templates/ and examples/.
# Needs the terraform CLI; without it the check is skipped with a notice (CI always runs it).
generate-check:
	@command -v terraform >/dev/null || { echo "generate-check skipped: terraform CLI not found"; exit 0; }; \
	before=$$(git status --porcelain -- docs examples | sha256sum); \
	$(MAKE) --no-print-directory generate >/dev/null || exit 1; \
	after=$$(git status --porcelain -- docs examples | sha256sum); \
	[ "$$before" = "$$after" ] || { echo "Generated docs were stale; make generate has rewritten them. Review and commit the result."; exit 1; }

# Formats examples and regenerates docs/ from the schema, templates/ and examples/.
generate:
	cd tools; go generate ./...

fmt: golangci-version
	golangci-lint fmt

# Runs every test against the in-memory fake API. No account or network needed.
test:
	go test -v -cover -timeout=10m ./...

# Runs the same tests against the real NodeRings API. Needs NODERINGS_TOKEN,
# and NODERINGS_ACC_DOMAIN (a domain the account may create test zones under)
# for the DNS tests. Creates and deletes real resources.
testacc:
	TF_ACC=1 NODERINGS_ACC=1 go test -v -cover -timeout 120m ./...

# Reinstalls one VM through every distro and checks each guest over SSH.
# Needs the NODERINGS_ACC_VM_* variables; about an hour of one billed VM.
testacc-os:
	TF_ACC=1 NODERINGS_ACC=1 NODERINGS_ACC_OS_MATRIX=1 go test -v -timeout 180m ./internal/service/compute -run TestVirtualMachineGuestOSMatrix

# Run once per clone: lint before every push.
hooks:
	git config core.hooksPath .githooks

golangci-version:
	@v=$$(golangci-lint version --short 2>/dev/null) || { echo "golangci-lint is not installed; install v$(GOLANGCI_LINT_VERSION): https://golangci-lint.run/docs/welcome/install/"; exit 1; }; \
	[ "$$v" = "$(GOLANGCI_LINT_VERSION)" ] || { echo "golangci-lint v$(GOLANGCI_LINT_VERSION) is required (the version CI runs), found v$$v"; exit 1; }

.PHONY: fmt lint test testacc testacc-os build install generate check tidy-check generate-check hooks golangci-version
