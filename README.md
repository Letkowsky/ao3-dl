I survived the Great Ao3 outage of 2026. Now Ao3 is back and I need to download my fics somehow.
While we wait for the admins to repair downloads I present a temporary solution:
# ao3-dl

A single-executable CLI tool that downloads works from [Archive of Our Own (AO3)](https://archiveofourown.org) (either the entire work or specific chapters) and converts them natively into **EPUB**, **AZW3**, **MOBI**, or standalone offline **HTML**.

## Features

- **4 built-in output formats (pure Go):**
  - `EPUB` (`.epub`, default): EPUB 3.2 with EPUB 2 `toc.ncx` compatibility (Kobo, Apple Books, mobile readers, Send to Kindle)
  - `AZW3` (`.azw3`): Kindle Format 8 / KF8 with CSS & rich formatting
  - `MOBI` (`.mobi`): Classic Mobipocket (MOBI 6) for legacy Kindles and Mobipocket readers
  - `HTML` (`.html`): Single-file offline HTML5 webpage with dark-mode support
- **Interactive chapter selection:** Download the entire work (default), type flexible chapter ranges (`1-5`, `1, 3, 7-`, etc.), or pick specific chapters from a checklist showing titles and publication dates.
- **Inline images (included by default):** Interactively asks whether to download and embed inline illustrations/dividers offline (default: yes), or use `--no-images` for smaller text-only files. Supports PNG, JPEG, GIF, and WebP.
- **Mature/sensitive content confirmation:** Automatically detects works rated `Mature`, `Explicit`, or `Not Rated`, or carrying AO3 Archive Warnings, and asks for confirmation before continuing (default: yes; use `-y` / `--yes` to auto-confirm).
- **AO3-friendly fetching:** Fetches primarily from AO3's nginx-cached `download.archiveofourown.org` HTML endpoint (1 fast cached request containing full metadata and all chapters for minimal load on AO3's Rails servers), with automatic fallback to `/works/{id}` when needed (e.g. restricted works). Uses HTTPS by default and falls back to HTTP only on non-timeout TLS/connection errors. Honors `HTTP 429` / `Retry-After` headers with bounded backoff.
- **Works with adult gates, restricted works, and saved HTML:** Automatically passes `view_adult=true`, supports `--cookie` for login-restricted works, and supports `--from-html` for offline conversion.
- **Single static binary:** Cross-compiles cleanly to standalone executables for Linux, Windows (`.exe`), and macOS.

## Installation

### Download a prebuilt binary

Download the executable for your platform from the [Releases](https://github.com/letkowsky/ao3-dl/releases) page, make it executable (Linux/macOS), and run it:

```bash
chmod +x ao3-dl-linux-amd64
./ao3-dl-linux-amd64
```

### Install with Go

```bash
go install github.com/letkowsky/ao3-dl/cmd/ao3-dl@latest
```

### Build from source

Requires Go 1.24+ (no C compiler or extra libraries needed):

```bash
git clone https://github.com/letkowsky/ao3-dl.git
cd ao3-dl
make build
./dist/ao3-dl
```

To cross-compile standalone release executables for Linux (`amd64`, `arm64`), Windows (`amd64`), and macOS (`amd64`, `arm64`):

```bash
make release
```

Outputs and `SHA256SUMS` are placed in `./dist/`.

## Usage

### Interactive mode (recommended)

Pass a work URL (or run `ao3-dl` with no arguments to be prompted for it):

```bash
./dist/ao3-dl "https://archiveofourown.org/works/12345678?view_full_work=true"
```

You will be shown the work summary and prompted for:
1. **Output format** (`epub`, `azw3`, `mobi`, or `html`)
2. **Which parts/chapters to download** (entire work, chapter range, or multi-select checklist)
3. **Whether to include inline images** (embed offline or text-only)

### Non-interactive / flagged usage

Any prompt answered via CLI flags is skipped; unspecified options still prompt interactively:

```bash
# Download chapters 1-5 and 8 as EPUB, skipping images
./dist/ao3-dl -f epub -c "1-5, 8" --no-images 12345678

# Download an entire work as AZW3 with images and a custom filename
./dist/ao3-dl -f azw3 -c all --images -o my_book.azw3 "https://archiveofourown.org/works/12345678"

# Convert a work HTML page saved from your browser (works offline)
./dist/ao3-dl --from-html saved_work.html -f mobi

# Download a restricted (login-only) work using your own browser cookie
./dist/ao3-dl --cookie "_otwarchive_session=YOUR_SESSION_VALUE" "https://archiveofourown.org/works/123456"
```

### Chapter Selection Syntax

| Input | Meaning |
| --- | --- |
| `all` or `*` | Every posted chapter |
| `3` | Chapter 3 only |
| `2-5` | Chapters 2, 3, 4, and 5 |
| `7-` | Chapter 7 through the last posted chapter |
| `1, 3-5, 8` | Chapters 1, 3, 4, 5, and 8 (deduplicated & sorted) |

### CLI Flags

| Flag | Description |
| --- | --- |
| `-f, --format <fmt>` | Output format: `epub` (default), `azw3`, `mobi`, or `html` |
| `-c, --chapters <sel>` | Chapters to download: `all` (default) or range expression (e.g. `1-5, 8`) |
| `-o, --output <path>` | Custom output file path (default: `<Title> - <Author>.<ext>`) |
| `--images` | Include and embed inline images without prompting (default behavior) |
| `--no-images` | Exclude inline images without prompting |
| `--no-workskin` | Omit the creator's custom AO3 Work Skin CSS (included by default) |
| `--cookie <string>` | Session cookie header for login-restricted works |
| `--from-html <file>` | Convert a locally saved AO3 `.html` file offline |
| `--delay <duration>` | Delay between individual chapter requests (default: `1.2s`) |
| `--no-pause` | Exit immediately without waiting for Enter on Windows |
| `-y, --yes` | Automatically confirm mature or sensitive content prompt |
| `--version` | Print version and exit |

## Supported AO3 URLs

- `https://archiveofourown.org/works/<id>`
- `https://archiveofourown.org/works/<id>?view_full_work=true`
- `https://archiveofourown.org/works/<id>/chapters/<chapter_id>`
- `https://archiveofourown.org/collections/<collection>/works/<id>`
- `https://ao3.org/works/<id>`
- Bare numeric work IDs (e.g. `12345678`)

## AO3 Rate Limits & Etiquette

AO3 is a volunteer-run non-profit archive. Please use `ao3-dl` considerately:
- Keep the default `--delay` (`1.2s`) or increase it for long sessions.
- AO3 routes automated/CLI tools to a dedicated bot-server pool, which may return `HTTP 429` (`"The bot servers are currently overloaded"`) during peak traffic even without a VPN. Try again later during off-peak hours, or open the work's **Entire Work** page (or **Download → HTML**) in your browser, save it locally, and convert it offline using `--from-html <saved_work.html>`.
- `ao3-dl` is intended for personal offline reading and archival. Please respect authors and visit the original work on AO3 to leave kudos and comments.

## Project Structure

```text
cmd/ao3-dl/          CLI entrypoint and flag handling
internal/ao3/        AO3 URL normalizer, HTML parser, XHTML sanitizer, HTTP client
internal/ebook/      Pure-Go EPUB, AZW3 (KF8), MOBI 6, and HTML writers
internal/model/      Format-agnostic work/chapter types & chapter range parser
internal/prompt/     Interactive TUI prompts (with non-TTY stdin fallback)
.github/workflows/   CI and automated multi-platform GitHub Release workflows
```

For full technical details, see [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

## Development

```bash
make vet     # Run go vet
make test    # Run unit and integration tests with race detector
make build   # Compile static single-file executable to dist/ao3-dl
make release # Cross-compile Linux, Windows, and macOS release binaries
```

Contributions are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
