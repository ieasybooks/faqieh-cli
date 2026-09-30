package main

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func assertPublicHelp(t *testing.T, text string) {
	t.Helper()
	for _, removed := range []string{"Restish", "restish", "--rsh-", "RSH_CONFIG", "\n  auth ", "\n  config ", "\n  cache ", "\n  doctor "} {
		if strings.Contains(text, removed) {
			t.Errorf("help still contains %q: %s", removed, text)
		}
	}
}

func TestCompletionInstallPreservesPaths(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("completion installation sent an API request: %s", r.URL)
	})
	dir := filepath.Join(t.TempDir(), "restish")
	t.Setenv("RSH_CONFIG_DIR", dir)
	t.Setenv("ZDOTDIR", t.TempDir())
	out, err := execute(t, "completion", "install", "zsh", "--dry-run")
	if err != nil || !strings.Contains(out, dir) {
		t.Fatalf("installation path changed: output=%q error=%v", out, err)
	}
}

func TestSupportCommandsRemoved(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("support command sent an API request: %s", r.URL)
	})
	for _, command := range []string{"auth", "config", "cache", "doctor"} {
		for _, args := range [][]string{{command}, {command, "--help"}, {"help", command}} {
			if out, err := execute(t, args...); err == nil || out != "" {
				t.Errorf("removed command %v: output=%q error=%v", args, out, err)
			}
		}
	}
	// Reusing an instance after utility help must not restore support commands.
	cli := newCLI()
	var stdout, stderr bytes.Buffer
	cli.Stdout, cli.Stderr = &stdout, &stderr
	for _, args := range [][]string{{"version", "--help"}, {"help", "version"}, {"completion", "--help"}, {"completion", "bash", "--help"}, {"--help"}, {"__complete", ""}} {
		stdout.Reset()
		if err := runCLI(cli, append([]string{"faqieh"}, args...)); err != nil {
			t.Fatal(err)
		}
		out := stdout.String()
		assertPublicHelp(t, out)
		if strings.Contains(out, "Usage:\n  Faqieh") || strings.Count(out, "\n  completion ") > 1 || strings.Count(out, "completion\t") > 1 {
			t.Errorf("invalid help/completion: %s", out)
		}
	}
	if err := runCLI(cli, []string{"faqieh", "config", "show"}); err == nil {
		t.Fatal("utility restored config command")
	}
}

func TestPlainRequestAndFilterFlags(t *testing.T) {
	const label = "Restish restish --rsh-no-cache"
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") != "--table" || r.URL.Query().Get("extra") != "--all" {
			t.Errorf("literal flag values changed: headers=%v query=%s", r.Header, r.URL.RawQuery)
		}
		fmt.Fprintf(w, `{"data":[{"id":42,"label":%q}]}`, label)
	})
	for _, flags := range [][]string{
		{"--filter-lang", "shorthand", "--filter", "body.data[id == 42]"},
		{"--filter-lang=jq", "--filter=.body.data[] | select(.id == 42)"},
		{"--table", "--columns", "label", "--sort-by", "id"},
	} {
		args := append([]string{"list-speakers", "--header", "X-Test: --table", "--query=extra=--all"}, flags...)
		out, err := execute(t, args...)
		if err != nil || !strings.Contains(out, label) {
			t.Fatalf("flags %v: output=%q error=%v", flags, out, err)
		}
	}
}

func TestQuietDiagnostics(t *testing.T) {
	var output bytes.Buffer
	writer := quietDiagnostics{&output}
	for _, text := range []string{"tip: restish shell setup zsh\n", "hint: use Restish\n", "\x1b[33mtip:\x1b[0m restish shell setup zsh\n"} {
		if n, err := writer.Write([]byte(text)); n != len(text) || err != nil || output.Len() != 0 {
			t.Fatalf("tip reached stderr: n=%d error=%v output=%q", n, err, output.String())
		}
	}
	for _, text := range []string{"warning: pagination stopped; change --rsh-max-pages\n", "error: request failed\n", "HTTP/2 500\n"} {
		output.Reset()
		if n, err := writer.Write([]byte(text)); n != len(text) || err != nil || output.String() != publicText(text) {
			t.Fatalf("diagnostic lost: n=%d error=%v output=%q", n, err, output.String())
		}
	}
}

func TestHelpColors(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("help sent an API request: %s", r.URL)
	})
	for _, tc := range []struct {
		name, color, noColor, noColorLegacy string
		wantColor                           bool
	}{
		{"redirected", "", "", "", false},
		{"forced", "1", "", "", true},
		{"disabled", "1", "1", "", false},
		{"disabled legacy", "1", "", "1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COLOR", tc.color)
			t.Setenv("NO_COLOR", tc.noColor)
			t.Setenv("NOCOLOR", tc.noColorLegacy)
			for _, args := range [][]string{{"--help"}, {"list-speakers", "--help-all"}, {"completion", "--help"}, {"version", "--help"}} {
				out, err := execute(t, args...)
				if err != nil || ansiColor.MatchString(out) != tc.wantColor {
					t.Fatalf("help %v: output=%q error=%v", args, out, err)
				}
				plain := ansiColor.ReplaceAllString(out, "")
				assertPublicHelp(t, plain)
				if !strings.Contains(plain, "\nUsage:\n  faqieh") {
					t.Fatalf("help layout changed: %s", out)
				}
			}
			for _, args := range [][]string{{"--version"}, {"completion", "bash"}} {
				out, err := execute(t, args...)
				if err != nil || ansiColor.MatchString(out) {
					t.Fatalf("colored non-help output %v: output=%q error=%v", args, out, err)
				}
			}
		})
	}
}
