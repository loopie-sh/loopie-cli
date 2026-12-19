# Loopie CLI

Official open-source CLI for [Loopie](https://loopie.sh) — a native Go command-line tool for privacy-first web analytics onboarding, semantic context extraction, local dashboard preview, and AI-assisted product analytics workflows.

[Website](https://loopie.sh) · [GitHub Organization](https://github.com/loopie-sh) · [SDK Repository](https://github.com/loopie-sh/loopie-sdk) · [npm (`@loopie-sh/cli`)](https://www.npmjs.com/package/@loopie-sh/cli)

## Core Capabilities

- **Automated SDK Onboarding (`loopie init`)**: Detects Next.js, Vite, React, Vue, and static HTML projects, injects `@loopie-sh/sdk`, creates local project configuration (`.loopie.json`), and updates `.gitignore` safely.
- **Native Semantic Extraction (`loopie context generate`)**: Scans frontend routes and interactive UI elements in pure Go to produce structured semantic context and event contracts without requiring Python or external runtimes.
- **Local Analytics Dashboard & Manual (`loopie dashboard`, `loopie manual`)**: Serves a localized 11-language developer manual and local analytics dashboard preview on loopback (`127.0.0.1`).
- **Product & Traffic Queries**: Query traffic summaries (`loopie summary`), top pages (`loopie pages`), navigation paths (`loopie paths`), click heatmaps (`loopie heatmap`), and custom analytics queries directly from the terminal.
- **AI Agent Integration (`loopie skill`)**: Ships with an embedded Loopie AI Skill and deterministic `--json` output with structured exit codes designed for AI coding agents and automation pipelines.

## Installation

### Quick Install (Standalone Native Binary)

No Node.js runtime is required. The official installers detect your platform, download the matching release binary from GitHub Releases, verify its SHA-256 checksum, register `loopie` on your `PATH`, install the Loopie AI Skill, and launch the local user manual.

- **Windows (PowerShell)**:
  ```powershell
  irm https://raw.githubusercontent.com/loopie-sh/loopie-cli/main/init.ps1 | iex
  ```
- **macOS / Linux**:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/loopie-sh/loopie-cli/main/init.sh | bash
  ```

### npm / npx

```bash
# Run directly with npx
npx @loopie-sh/cli version --json

# Or install globally
npm install -g @loopie-sh/cli
```

Pre-compiled native binaries are published for six platforms:

- Windows (`amd64`, `arm64`)
- macOS (`amd64`, `arm64`)
- Linux (`amd64`, `arm64`)

## Quick Start

```bash
# Verify installation and version
loopie version --json

# Check environment and connectivity
loopie doctor --json

# Initialize Loopie in your web application directory
loopie init

# Generate frontend semantic context and event contracts
loopie context generate

# Open the interactive local user manual
loopie manual

# Query analytics summaries from the terminal
loopie summary --json
loopie pages --json
loopie paths --json
```

## Using Loopie CLI with AI Agents

Loopie CLI is designed to work alongside AI coding agents (such as Antigravity, Cursor, Claude Code, Codex, and Windsurf):

1. **Install the embedded AI Skill**:
   ```bash
   loopie skill install --global
   ```
   (This is also performed automatically by `init.ps1` and `init.sh`.)
2. **Structured JSON Mode**: Pass `--json` to commands (`loopie version --json`, `loopie doctor --json`, `loopie summary --json`, `loopie pages --json`, `loopie paths --json`) for machine-readable output.
3. **Guided Onboarding & Instrumentation**: AI agents can run `loopie init`, `loopie context generate`, and `loopie dashboard init` to inspect project routes, identify missing business tracking events, and prepare an application for data collection.

## Building from Source

### Prerequisites

- Go 1.24+ (matching `go.mod`)

### Build for Your Current Platform

```bash
git clone https://github.com/loopie-sh/loopie-cli.git
cd loopie-cli

# Build production binary (embedded manual, locales, and skill assets)
go build -trimpath -o loopie ./main.go

# Verify the binary
./loopie version --json
```

### Cross-Compile Release Binaries

```bash
# Example: Linux AMD64
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/loopie-linux-amd64 ./main.go

# Example: macOS ARM64
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/loopie-darwin-arm64 ./main.go

# Example: Windows AMD64
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/loopie-windows-amd64.exe ./main.go
```

### Run Tests

```bash
go vet ./...
go test ./...
```

## Data Collection & Privacy

- **Local Code Scanning**: `loopie init` and `loopie context generate` analyze your frontend project locally to detect frameworks, routes, and UI actions.
- **Privacy-First Telemetry Model**: Together with [`@loopie-sh/sdk`](https://github.com/loopie-sh/loopie-sdk), Loopie uses structural DOM hashes and abstract grayscale layout skeletons rather than pixel screenshots, supports `data-loopie-ignore` for excluding sensitive regions, and separates anonymous and authenticated states.
- **Local Configuration Security**: Project settings are stored in `.loopie.json` (with restricted file permissions `0600` on Unix systems) and automatically added to `.gitignore`.
- **Encrypted Transport**: API communication uses HTTPS (`https://loopie.one` by default; HTTPS is enforced for non-loopback hosts).
- **Binary Integrity**: Both `init.ps1` and `init.sh` verify SHA-256 checksums before installing downloaded release binaries.

## Related Repositories

- **Loopie Web SDK**: [https://github.com/loopie-sh/loopie-sdk](https://github.com/loopie-sh/loopie-sdk) (`@loopie-sh/sdk`)
- **npm Organization**: [https://www.npmjs.com/org/loopie-sh](https://www.npmjs.com/org/loopie-sh)

## License

Licensed under the [Apache License, Version 2.0](./LICENSE). See [NOTICE](./NOTICE) for third-party software attributions.
