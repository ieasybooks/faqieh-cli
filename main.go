package main

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	restish "github.com/rest-sh/restish/v2"
)

var version = "dev"

func main() {
	if err := runCLI(newCLI(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "faqieh:", err)
		os.Exit(1)
	}
}

func newCLI() *restish.CLI {
	cli := restish.New()
	cli.SetCommandName("faqieh")
	cli.SetCommandDescription("Browse Faqieh's public API", "Browse Faqieh's public API: speakers, channels, playlists, media, and transcripts.")
	cli.SetVersion(version)
	cli.SetDefaultConfig(&restish.Config{APIs: map[string]*restish.APIConfig{
		"faqieh": {
			BaseURL: env("FAQIEH_BASE_URL", "https://faqieh.com/api/v1"),
			SpecURL: env("FAQIEH_SPEC_URL", "https://faqieh.com/api-docs/openapi.yml"),
		},
	}})
	cli.SetCommandSurface(restish.CommandSurface{PromotedAPI: "faqieh", HideSupportCommands: true})
	cli.AddContentType(jsonContentType(false))
	cli.AddLinkParser(paginationLinks{})
	cli.AddFormatter("download", &transcriptDownload{})
	return cli
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

type paginationLinks struct{}

// Transcript and cross-type search responses paginate via JSON cursors rather
// than RFC 5988 Link headers.
func (paginationLinks) ParseLinks(base *url.URL, _ http.Header, body any) []restish.Link {
	if base == nil {
		return nil
	}
	envelope, _ := body.(map[string]any)
	if pagination, ok := envelope["pagination"].(map[string]any); ok {
		if page, ok := pagination["next_page"].(int); ok && page >= 1 {
			return nextPageLink(base, page)
		}
	}
	if _, ok := envelope["query"].(string); !ok {
		return nil
	}
	sections, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil
	}
	current := 1
	if raw := base.Query().Get("page"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 {
			current = parsed
		}
	}
	next := 0
	for _, value := range sections {
		section, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if page, ok := section["next_page"].(int); ok && page > current && (next == 0 || page < next) {
			next = page
		}
	}
	if next < 1 {
		return nil
	}
	return nextPageLink(base, next)
}

func nextPageLink(base *url.URL, page int) []restish.Link {
	link := *base
	query := link.Query()
	query.Set("page", strconv.Itoa(page))
	link.RawQuery = query.Encode()
	return []restish.Link{{Rel: "next", URI: link.String()}}
}

// Restish can skip formatters for silent, body-free, and empty responses. Require
// validation on every checked download, and emit only its original file bytes.
func runDownload(cli *restish.CLI, args []string) error {
	stdout := cli.Stdout
	cli.Stdout = io.Discard
	defer func() { cli.Stdout = stdout }()
	download := &transcriptDownload{}
	cli.AddFormatter("download", download)
	if err := cli.Run(args); err != nil {
		return err
	}
	if !download.validated {
		return fmt.Errorf("download failed: response was not validated (empty body or incompatible silent/filter/print options)")
	}
	_, err := stdout.Write(download.body)
	return err
}

type transcriptDownload struct {
	body      []byte
	validated bool
}

// Use -o download to validate the response before writing any file bytes.
func (download *transcriptDownload) Format(_ io.Writer, response *restish.Response, _ bool) error {
	if response.Status == http.StatusAccepted {
		return fmt.Errorf("transcript PDF is being prepared; retry this command shortly")
	}
	u, err := url.Parse(response.URL)
	if err != nil {
		return err
	}
	expected := "text/plain"
	if strings.HasSuffix(u.Path, ".pdf") {
		expected = "application/pdf"
	}
	contentType, _, err := mime.ParseMediaType(http.Header(response.Headers).Get("Content-Type"))
	if response.Status != http.StatusOK || err != nil || contentType != expected {
		return fmt.Errorf("download failed: HTTP %d, content type %q (expected %s)", response.Status, contentType, expected)
	}
	download.body, download.validated = response.Raw, true
	return nil
}
