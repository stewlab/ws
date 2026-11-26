.PHONY: build test install

build:
	./scripts/build.sh .

test:
	GOWORK=off go test ./...

install: build
	mkdir -p ~/.local/bin && install -m 755 bin/ws ~/.local/bin/ws
