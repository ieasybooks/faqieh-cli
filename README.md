# Faqieh CLI

A standalone Go binary powered by [Restish](https://github.com/rest-sh/restish).
It reads the [public OpenAPI document](https://faqieh.com/api-docs/openapi.yml)
at runtime and generates commands, arguments, flags, and help. No login or API
key is required. There is no generated Go code or bundled copy of the spec.

## Download

Download a binary and `SHA256SUMS` from the [latest release](https://github.com/ieasybooks/faqieh-cli/releases/latest).
Releases include Linux, macOS, and Windows binaries for x86-64 (`amd64`) and
ARM64 (`arm64`). macOS uses the name `darwin`; Windows binaries end in `.exe`.
Linux and macOS downloads need `chmod +x` before use. Copy the binary onto your
`PATH` as `faqieh` (`faqieh.exe` on Windows). It runs without Go, Rails, or Mise.

This repository is currently private, so downloading requires repository access.
For example, with an authenticated GitHub CLI on Apple Silicon:

```sh
gh release download --repo ieasybooks/faqieh-cli \
  --pattern faqieh-darwin-arm64 --pattern SHA256SUMS
shasum -a 256 faqieh-darwin-arm64
# Compare the hash with its entry in SHA256SUMS.
chmod +x faqieh-darwin-arm64
./faqieh-darwin-arm64 --version
```

Once the repository is public, these links allow direct downloads without login:

```text
https://github.com/ieasybooks/faqieh-cli/releases/latest/download/faqieh-darwin-arm64
https://github.com/ieasybooks/faqieh-cli/releases/download/v0.0.1/faqieh-darwin-arm64
```

## Build with Mise

From the repository root:

```sh
mise install go
mise deps
mise build
./tmp/faqieh --help
```

Mise pins Go and runs dependency installation, builds, lint, and tests. Go modules
are pinned in `go.mod` and verified with `go.sum`. Restish is the only direct
library dependency and brings its own transitive
dependencies.

`mise build` creates `tmp/faqieh` for the current machine with CGO disabled.
`mise build:all` cross-compiles all six platforms into `dist/` with SHA-256 checksums.
`VERSION=0.0.1 mise build:all` embeds a specific version; release builds set it automatically.

## Commands

```sh
faqieh list-speakers --q 'العلم' --include-empty
faqieh get-speaker 42
faqieh list-channels
faqieh get-channel 42
faqieh list-playlists --speaker-id 42
faqieh get-playlist 42
faqieh list-media --speaker-id 42 --page 2 --per-page 100 --embed speakers
faqieh get-medium 123 --locale en
faqieh list-transcripts 123
faqieh get-transcript 123 ar --full
faqieh search 'العلم' --types media,transcripts --speaker-ids 1,2,3 --facets
faqieh download-transcript 123 ar txt -o download > transcript.txt
```

The spec's `operationId` defines each command name: `listSpeakers` becomes
`list-speakers`. Required parameters become positional arguments, including
the query in `search`. Query parameter underscores become dashes; array flags
omit `[]` and accept either repeated values (`--speaker-ids 1 --speaker-ids 2`)
or one comma-separated value (`--speaker-ids 1,2`). Do not mix the two forms.
Use a command's `--help` for its parameters and Faqieh options, or `--help-all`
to include every advanced Restish flag. The friendly CLI options are reserved
names; if a future API parameter has the same name, pass it with Restish's
generic query option, such as `-q 'all=true'`. Values beginning with a dash use
`--q=--all` for an API flag or `search -- --all` for a positional search query.

Command names and new operations follow the **published** spec. When developing
unpublished API documentation, point `FAQIEH_SPEC_URL` at a local docs server.

## Output and pagination

Commands return **one page of JSON by default**, both in a terminal and when
redirected. `--all` fetches multiple pages, capped at **25 pages** by default.
Use `--all --max-pages 0` to explicitly fetch all pages the API exposes. Restish
still handles requests, spec caching, output formats, filters, and shell completion;
a small argument adapter supplies the friendly flags and defaults.

```sh
faqieh list-speakers --per-page 10 --table
faqieh list-speakers --all --json > speakers.json
faqieh list-speakers --all --max-pages 3 --table
faqieh list-speakers --all --max-pages 0 --json > all-speakers.json
faqieh get-transcript 123 ar --all --table
faqieh get-medium 123 -f '.body.data.id'
faqieh list-channels -o yaml
faqieh completion bash
```

`--json` explicitly selects JSON; `--table` selects a table and projects the
response's `data` automatically. Use `-f` to override that projection. `-o` and
`-f` retain Restish's other formats and jq/shorthand filters. Help and dynamic
shell completion include the friendly options; native `--rsh-*` flags remain
available for advanced use. `RSH_OUTPUT_FORMAT` can override the default format.

JSON rendering and field/index projections preserve integer IDs, including
integers larger than `2^53`. Shorthand numeric predicates support ordinary
integers and fractions, but their evaluator uses floating-point math. The CLI
rejects predicates with numeric literals or response numbers outside
`±(2^53-1)`. This conservative guard also applies to ambiguous auto-detected
bracket filters and shorthand array constructions such as
`[body.data[0].id, body.data[0].name]`. Use explicit jq mode for projections of
large IDs, large-ID comparisons, or arithmetic that needs exact integers:

```sh
faqieh list-speakers --rsh-filter-lang shorthand -f 'body.data[id > 0]'
faqieh list-speakers --rsh-filter-lang jq \
  -f '.body.data | map(select(.id == 9007199254740993))'
```

With `--all`, Restish follows `Link: rel=next`; the wrapper also translates
Faqieh's numeric `pagination.next_page` into a next link, including transcript
searches. It stops when the API returns no next page or the page limit is reached,
respecting the search page-100 boundary.

- `--page` chooses the starting page; without `--all`, only that page is fetched.
- `--all` collects up to **25 pages** before formatting. Multiple pages produce
  an array of page envelopes; a single page retains its original envelope.
  Collection uses memory proportional to the fetched results.
- `--all --max-pages N` overrides the default cap; `--all --max-pages 0` explicitly
  removes it. The limit counts fetched pages, starting at the requested `--page`.
  Reaching the limit prints a warning and exits successfully with partial results.
- `--table` combines the `data` arrays from collected pages into one table.
  Transcript responses display their `segments` as rows across all fetched pages;
  other objects remain separate rows. JSON preserves pagination metadata; use a
  filter if you want a flat array.

```sh
faqieh get-transcript 123 ar --q 'العلم' --all
faqieh list-speakers --per-page 100 --all \
  -f '.body | if type == "array" then map(.data) | add else .data end'
```

## Transcript downloads

Use `-o download` for TXT, SRT, and PDF files. Download mode requires validation
of HTTP 200 and the expected content type before emitting the original bytes.
An empty response or an output mode that skips validation returns an error. A PDF's
`202 preparing` response fails with a retry message and writes no file bytes.
It does not poll for PDF completion.

```sh
faqieh download-transcript 123 ar srt -o download > transcript.srt
faqieh download-transcript 123 ar pdf -o download > transcript.pdf.part &&
  mv transcript.pdf.part transcript.pdf
```

The second example replaces an existing PDF only after a successful download.
Shell redirection itself creates or truncates its target, so use a temporary
destination when replacing a file. Use download mode without filters, silent mode
(`-S` / `--rsh-silent`), or header-only output; those options cannot produce a
validated file and return an error. Download mode emits only the original file
bytes, even when headers are requested alongside the body. Omitting `-o download`
can write JSON for a pending PDF; checked download mode is required for file output.

## Configuration and errors

The bundled defaults are `https://faqieh.com/api/v1` and
`https://faqieh.com/api-docs/openapi.yml`. Override them with `FAQIEH_BASE_URL`
and `FAQIEH_SPEC_URL`:

```sh
FAQIEH_BASE_URL=http://localhost:3000/api/v1 \
FAQIEH_SPEC_URL=http://localhost:3000/api-docs/openapi.yml \
  faqieh list-speakers
```

Restish user configuration can override bundled defaults. `faqieh config path`
locates that configuration; `RSH_CONFIG_DIR` and `RSH_CACHE_DIR` select isolated
directories when needed.

The first use of generated commands needs the documentation server. Restish
caches the spec, normally for 24 hours, refreshes expired definitions, and tries
a refresh when an unknown command is requested. Cached help works offline;
if a refresh fails, Restish can warn and use previously cached definitions.
`--no-cache` controls HTTP response caching, not the spec cache.

Errors exit with status **1** and a diagnostic on stderr. API error responses
can also appear on stdout in normal JSON/raw modes. Check the exit status before
consuming saved output; streamed output can be partial on failure. Restish retries
transient GET failures; use `--retry 0` to disable retries and
`--timeout 2m` to allow a longer request. Ctrl+C cancels requests.

## Development

```sh
mise lint
mise test
mise test:release
mise spec:check # Optional: verify compatibility with the published API document.
```

Tests serve the versioned spec in `testdata/openapi.yml` and mock API responses locally;
they do not require Rails or production. They cover the 12 documented routes,
Arabic filters, integer precision, cursor pagination, downloads, HTTP failures,
friendly flags, completion, spec refresh, and offline help. API additions normally
only require publishing the updated API document. Keep operation IDs stable
because they form the CLI interface. See [the fixture notes](testdata/README.md)
for updating the test snapshot.

## Automatic releases

Every push to `main`, including documentation changes, runs formatting/vet,
the integration/race suite, versioning tests, and a local build. A successful run
then builds all six release binaries and publishes a GitHub Release with checksums
and generated release notes. Pull requests validate all six builds without publishing.
Runtime tests execute on Linux; macOS and Windows binaries are cross-compiled.

The first release is **v0.0.1**. Each new release increments the patch number:
**v0.0.2**, **v0.0.3**, and so on. Tags are the version source; no version-file
commits or manual tags are needed. Builds embed the version for `faqieh --version`.
Main workflows run serially to avoid competing version increments. Releases stay
drafts until every binary and checksum is uploaded, and release assets have no
automatic expiry.

Re-running a workflow for the same commit reuses its tag and resumes an incomplete
draft, or skips publication if that release is already published. The workflow can
also be started manually on `main` to retry a release. Changing repository visibility
to public will make the existing release links public too.
