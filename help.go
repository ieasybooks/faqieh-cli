package main

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"

	restish "github.com/rest-sh/restish/v2"
)

var ansiColor = regexp.MustCompile(`\x1b\[[0-9;]*m`)
var publicFlags = strings.NewReplacer("--rsh-output-format", "--output", "--rsh-", "--")

func publicText(text string) string {
	return strings.NewReplacer(
		"Show all inherited Restish flags in help", "Show full API documentation and options",
		"restish shell completion", "faqieh completion",
		"faqieh shell completion", "faqieh completion",
		"restish.bash", "faqieh.bash", "restish.fish", "faqieh.fish", "_restish", "_faqieh",
		"the faqieh version", "the Faqieh version",
		"Restish", "Faqieh",
	).Replace(publicFlags.Replace(text))
}

// Suppress advisory tips, including the TTY-only shell setup prompt. Warnings
// and errors still reach stderr; API output never passes through this writer.
type quietDiagnostics struct{ io.Writer }

func (w quietDiagnostics) Write(data []byte) (int, error) {
	text := ansiColor.ReplaceAllString(string(data), "")
	if strings.HasPrefix(text, "tip:") || strings.HasPrefix(text, "hint:") {
		return len(data), nil
	}
	if strings.HasPrefix(text, "warning:") {
		_, err := io.WriteString(w.Writer, publicFlags.Replace(string(data)))
		return len(data), err
	}
	return w.Writer.Write(data)
}

// Only help, version text, and completion scripts are buffered for presentation.
func runInfo(cli *restish.CLI, args []string, command string, help bool) error {
	stdout := cli.Stdout
	var output bytes.Buffer
	cli.Stdout = &output
	defer func() { cli.Stdout = stdout }()
	if err := cli.Run(args); err != nil {
		return err
	}
	text := ansiColor.ReplaceAllString(output.String(), "")
	isHelp := help || command == "" || command == "help" || strings.Contains(text, "\nUsage:\n")
	if isHelp {
		text, _, _ = strings.Cut(text, "\nGlobal Flags:\n")
		if strings.Contains(text, "\n  faqieh [command]\n") {
			text, _, _ = strings.Cut(text, "\nFlags:\n")
			text = strings.TrimRight(text, "\n") + "\n\nUtilities\n  version             Print the Faqieh version\n"
		}
	}
	if command == "--version" && !isHelp {
		text = strings.ReplaceAll(text, "faqieh version ", "Faqieh version ")
	}
	if _, err := io.WriteString(stdout, publicText(text)); err != nil {
		return err
	}
	if isHelp && command != "completion" && command != "version" {
		fmt.Fprintln(stdout, "\nFaqieh options (one page of JSON by default):")
		for _, flag := range friendlyFlags {
			fmt.Fprintf(stdout, "  --%-16s %s\n", flag.name, flag.usage)
		}
		fmt.Fprintln(stdout, "  --help, -h         Show help\n  --help-all         Show full API documentation and options\n  --version          Print the Faqieh version")
	}
	return nil
}
