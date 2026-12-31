.PHONY: run build install clean format

BINARY = qt
INSTALL_DIR = $(HOME)/.local/bin

run:
	go run . $(ARGS)

build:
	go build -o $(BINARY)

install:
	mkdir -p $(INSTALL_DIR)
	go build -o $(INSTALL_DIR)/$(BINARY)

clean:
	rm -f $(BINARY)

format:
	gofmt -s -w .
