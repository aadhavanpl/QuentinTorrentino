.PHONY: run build clean format

BINARY = quentin-torrentino

run:
	go run . $(ARGS)

build:
	go build -o $(BINARY)

clean:
	rm -f $(BINARY)

format:
	gofmt -s -w .