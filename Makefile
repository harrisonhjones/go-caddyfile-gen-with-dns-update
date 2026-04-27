BINARY := caddy-gen

## Run all tests
.PHONY: test
test:
	go test ./...

## Run all tests with verbose output
.PHONY: test-verbose
test-verbose:
	go test -v ./...

## Run go vet
.PHONY: vet
vet:
	go vet ./...

## Format all Go files
.PHONY: fmt
fmt:
	gofmt -w .

## Tidy module dependencies
.PHONY: tidy
tidy:
	go mod tidy

## Build for the current platform
.PHONY: build
build:
	go build -o $(BINARY) .

## Build for Linux (amd64)
.PHONY: build-linux
build-linux:
	GOOS=linux GOARCH=amd64 go build -o $(BINARY) .

## Build for Windows (amd64)
.PHONY: build-windows
build-windows:
	GOOS=windows GOARCH=amd64 go build -o $(BINARY).exe .

## Remove build artifacts
.PHONY: clean
clean:
	rm -f $(BINARY) $(BINARY).exe
