# ============================================================
#  Fireneb Ops (databak) - build entry
#  Run `make` (or `make help`) to list targets.
#
#  KEEP THIS FILE PURE ASCII. GNU Make on Windows (4.4.1 mingw64)
#  transcodes non-ASCII text read from the makefile, so UTF-8
#  comments and strings come out as mojibake in `make help`.
#  Check: LC_ALL=C grep -c '[^ -~	]' Makefile   # must be 0
# ============================================================

# --- Windows shell bootstrap (do not remove) -----------------------------
# Git for Windows ships sh.exe / rm.exe / mkdir.exe in <Git>\usr\bin, but only
# <Git>\cmd (git.exe only) is on PATH by default. With no sh.exe on PATH, GNU
# Make silently falls back to cmd.exe: recipes needing a POSIX shell break and
# `echo "x"` prints the quotes literally.
ifeq ($(OS),Windows_NT)
  sp       := $(subst ,, )
  GIT_ROOT := $(patsubst %/cmd,%,$(firstword $(filter %/cmd,$(subst ;, ,$(subst \,/,$(PATH))))))
  ifeq ($(wildcard $(GIT_ROOT)/usr/bin/sh.exe),)
    GIT_ROOT := $(firstword $(foreach d,C:/Program$(sp)Files/Git C:/Program$(sp)Files$(sp)(x86)/Git,\
                  $(if $(wildcard $(d)/usr/bin/sh.exe),$(d))))
  endif
  ifneq ($(GIT_ROOT),)
    PATH_SEP := $(if $(findstring ;,$(PATH)),;,:)
    SHELL    := $(GIT_ROOT)/usr/bin/sh.exe
    export PATH := $(GIT_ROOT)/usr/bin$(PATH_SEP)$(PATH)
  endif
endif

# ============================================================
#  CONFIG - edit this block per project
# ============================================================
BINARY := databak
GOEXE  := $(shell go env GOEXE)
BIN    := bin/$(BINARY)$(GOEXE)

PLATFORMS := linux/amd64 linux/arm64
AGENT_PLATFORMS := windows/amd64 linux/amd64 linux/arm64 darwin/arm64
CONFIG    ?= config.yaml

# ============================================================
.DEFAULT_GOAL := help

.PHONY: help build run dist agent agent-dist clean web build-web

help:
	@echo "$(BINARY) - available commands"
	@echo ""
	@echo "  make build       Build $(BIN)"
	@echo "  make run         Build, then start with $(CONFIG)"
	@echo "  make agent       Build bin/fireneb-ops-agent$(GOEXE) (local platform)"
	@echo "  make agent-dist  Cross-compile $(words $(AGENT_PLATFORMS)) agent targets into dist/"
	@echo "  make web         Run the Vite dev server on :5173 (needs Node)"
	@echo "  make build-web   Build the Vue admin UI into web/dist"
	@echo "  make dist        Cross-compile $(words $(PLATFORMS)) linux targets into dist/"
	@echo "  make clean       Remove bin/ and dist/"
	@echo ""
	@echo "  Tests: type 'go test ./...' directly."
	@echo "  UI changes: run make build-web before make build/dist."
	@echo "  First run: cp config.yaml.example config.yaml && cp agent.example.yaml agent.yaml"

build:
	@go build -trimpath -o $(BIN) ./cmd/databak
	@echo "[ok] built $(BIN)"

run: build
	@./$(BIN) -config $(CONFIG)

# Dev server with HMR. /api is proxied to a running databak instance on
# :8095 (override with DATABAK_DEV_URL).
web:
	@cd web && npm run dev

# Build the embedded UI. web/dist is a git-ignored artifact, so run this
# once after cloning and again after editing web/src before `make build`.
build-web:
	@cd web && npm ci --silent
	@cd web && npm run build
	@echo "[ok] web/dist"

dist:
	@rm -rf dist && mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		out=dist/$(BINARY)-$$os-$$arch; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$$(git describe --tags --always 2>/dev/null || echo dev)" -o $$out ./cmd/databak || exit 1; \
		echo "[ok] $$out"; \
	done

agent:
	@go build -trimpath -ldflags "-s -w -X main.version=$$(git describe --tags --always 2>/dev/null || echo dev)" -o bin/fireneb-ops-agent$(GOEXE) ./cmd/agent
	@echo "[ok] built bin/fireneb-ops-agent$(GOEXE)"

agent-dist:
	@mkdir -p dist
	@for p in $(AGENT_PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		ext=$$( [ "$$os" = "windows" ] && echo .exe || echo "" ); \
		ver=$$(git describe --tags --always 2>/dev/null || echo dev); \
		ver=$${ver#v}; \
		out=dist/fireneb-ops-agent-$$ver-$$os-$$arch$$ext; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$$ver" -o $$out ./cmd/agent || exit 1; \
		echo "[ok] $$out"; \
	done

clean:
	@rm -rf bin dist
	@echo "[ok] cleaned bin/ dist/"
