# Contributing to ao3-dl

Thanks for your interest in contributing!

## Development Setup

- **Go 1.24+** (pure Go, no Cgo or external ebook tools required).
- Clone the repo and run checks:

```bash
make vet
make test
make build
```

## Guidelines

- Keep all ebook generators **pure Go** so `CGO_ENABLED=0` static single-executable builds continue to work across Linux, Windows, and macOS.
- Be respectful of AO3's servers: do not add aggressive concurrency, scraping loops, or anti-bot bypass mechanisms.
- Add or update unit tests alongside changes, especially for:
  - HTML parsing fixtures in `internal/ao3/testdata/`
  - Strict XML validation for EPUB outputs
  - PalmDB/header verification for AZW3 and MOBI outputs
- Run `gofmt` and `make test` before opening a pull request.
