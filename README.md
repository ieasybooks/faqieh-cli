# Faqieh CLI

A standalone CLI for [Faqieh](https://faqieh.com), powered by [Restish](https://github.com/rest-sh/restish).
Commands follow the [public API spec](https://faqieh.com/api-docs/openapi.yml). No API key needed.

## Install

Homebrew (macOS/Linux):

```sh
brew install ieasybooks/tap/faqieh
```

Scoop (Windows):

```powershell
scoop bucket add ieasybooks https://github.com/ieasybooks/scoop-bucket
scoop install ieasybooks/faqieh
```

Download your binary and `SHA256SUMS` from the [latest release](https://github.com/ieasybooks/faqieh-cli/releases/latest).

| Platform | File |
| --- | --- |
| Linux | `faqieh-linux-amd64` or `faqieh-linux-arm64` |
| macOS | `faqieh-darwin-amd64` (Intel) or `faqieh-darwin-arm64` (Apple Silicon) |
| Windows | `faqieh-windows-amd64.exe` or `faqieh-windows-arm64.exe` |

Rename it to `faqieh` (`faqieh.exe` on Windows) and put it on your `PATH`.
On Linux/macOS, run `chmod +x faqieh`. No Go, Rails, or Mise needed to run it.

## Use

```sh
faqieh list-speakers --table
faqieh list-playlists --kind course --category fiqh_general --fields id,title,kind,category --table
faqieh list-media --speaker-id 42 --page 2
faqieh search 'العلم' --types media,transcripts --kinds course,qa --categories fiqh_general --table
faqieh get-transcript 123 ar --full
faqieh get-medium 123 -f '.body.data.id'
faqieh --help
faqieh search --help
```

**Default: one page of JSON.**

| Option | Behavior |
| --- | --- |
| `--table` | Show rows; transcripts show segments; search flattens sections (omits `facets` and `next_page`) |
| `--all` | Fetch up to 25 pages |
| `--all --max-pages N` | Set the page limit; `0` means unlimited |
| `-f 'EXPRESSION'` | Filter with jq or shorthand |
| `--help-all` | Show full API documentation and options |

Multiple pages keep their JSON envelopes. Reaching the cap warns and returns successful partial results.
For large IDs, use `--filter-lang jq`; shorthand can reject them, including in array projections.

## Download transcripts

```sh
faqieh download-transcript 123 ar pdf -o download > transcript.pdf.part &&
  mv transcript.pdf.part transcript.pdf
```

Supports `txt`, `srt`, and `pdf`. Pending PDFs fail with a retry message.
Keep `-o download` to validate the file; don't combine it with filters, silent mode, or header-only output.

## Develop

```sh
mise install
mise deps
mise build           # tmp/faqieh
mise lint
mise test
mise test:release
mise build:all       # Six binaries + checksums in dist/
```

Tests use a [local API fixture](testdata/README.md). `mise spec:check` tests the published spec.
Override `FAQIEH_BASE_URL` and `FAQIEH_SPEC_URL` to use a local API.
Keep API operation IDs stable: they define command names.

## Releases

Every successful `main` push publishes the next patch: **0.0.1 → 0.0.2 → 0.0.3**.
Releases include six binaries, checksums, and release notes, with no automatic expiry.
PRs only run checks. Retrying the same commit reuses its version.
Each release also updates the [Homebrew tap](https://github.com/ieasybooks/homebrew-tap) and [Scoop bucket](https://github.com/ieasybooks/scoop-bucket) with its version and checksums.
