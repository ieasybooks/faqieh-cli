package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/mattn/go-isatty"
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

// Style the cleaned help using the real destination, not the capture buffer.
// Keep Restish's color policy and leave fenced API examples untouched.
func colorHelp(stdout io.Writer, text string) string {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("NOCOLOR") != "" {
		return text
	}
	if os.Getenv("COLOR") == "" {
		file, ok := stdout.(*os.File)
		if !ok || !(isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd())) {
			return text
		}
	}
	lines := strings.Split(text, "\n")
	inCode := false
	for i, line := range lines {
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
		}
		if !inCode && line != "" && line == strings.TrimSpace(line) &&
			(strings.HasSuffix(line, ":") || i+1 < len(lines) && strings.HasPrefix(lines[i+1], "  ")) {
			lines[i] = "\x1b[36m" + line + "\x1b[0m"
		}
	}
	return strings.Join(lines, "\n")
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
	output.Reset()
	output.WriteString(publicText(text))
	if isHelp && command != "completion" && command != "version" {
		fmt.Fprintln(&output, "\nFaqieh options (one page of JSON by default):")
		for _, flag := range friendlyFlags {
			fmt.Fprintf(&output, "  --%-16s %s\n", flag.name, flag.usage)
		}
		fmt.Fprintln(&output, "  --help, -h         Show help\n  --help-all         Show full API documentation and options\n  --version          Print the Faqieh version")
	}
	text = output.String()
	if isHelp {
		text = colorHelp(stdout, text)
	}
	_, err := io.WriteString(stdout, text)
	return err
}
