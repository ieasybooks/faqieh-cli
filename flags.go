package main

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	restish "github.com/rest-sh/restish/v2"
)

// These names belong to the CLI; API parameters continue to come from OpenAPI.
var friendlyFlags = []struct{ name, target, usage string }{
	{"all", "", "Fetch multiple pages (up to 25; --max-pages 0 for unlimited)"},
	{"json", "--rsh-output-format=json", "Output JSON (default)"},
	{"table", "--rsh-output-format=table", "Show data as a table; -f overrides the projection"},
	{"timeout", "--rsh-timeout", "Request timeout, e.g. --timeout 30s"},
	{"no-cache", "--rsh-no-cache", "Bypass the HTTP response cache"},
	{"max-pages", "--rsh-max-pages", "Limit --all to this many pages (default: 25; 0 = unlimited)"},
	{"retry", "--rsh-retry", "Retry attempts (0 = disable)"},
}

const tableProjection = `[.body | (if type == "array" then .[] else . end) | .data |
	if type == "array" then .[]
	elif type == "object" and (.segments | type) == "array" then .segments[]
	else . end]`

const nativeValueFlags = "Hqsocftp"

func runCLI(cli *restish.CLI, args []string) error {
	args, command, format, all, help, filter, err := friendlyArgs(args)
	if err != nil {
		return err
	}
	if command == "__complete" || command == "__completeNoDesc" {
		return completeCLI(cli, args, command == "__completeNoDesc")
	}
	switch command {
	case "", "help", "auth", "cache", "completion", "config", "doctor", "version":
	default:
		if !help {
			guarded, err := filter.guardNumbers()
			if err != nil {
				return err
			}
			cli.AddContentType(jsonContentType(guarded))
		}
		defaults := []string{args[0], "--rsh-output-format=" + format, "--rsh-no-paginate=" + strconv.FormatBool(!all)}
		if all {
			defaults = append(defaults, "--rsh-collect")
		}
		if format == "table" {
			defaults = append(defaults, "-f", env("RSH_FILTER", tableProjection))
		}
		args = append(defaults, args[1:]...)
		if format == "download" && !help {
			return runDownload(cli, args)
		}
	}
	if err := cli.Run(args); err != nil {
		return err
	}
	if help || command == "" || command == "help" {
		fmt.Fprintln(cli.Stdout, "\nFaqieh options (one page of JSON by default):")
		for _, flag := range friendlyFlags {
			fmt.Fprintf(cli.Stdout, "  --%-12s %s\n", flag.name, flag.usage)
		}
		fmt.Fprintln(cli.Stdout, "  -o FORMAT      Other formats, including yaml and download\n  -f EXPRESSION  Filter the response with jq or shorthand")
	}
	return nil
}

// Restish requires API values starting with '-' to use --name=value. Preserve
// those tokens, everything after '--', and values of its native global flags.
func friendlyArgs(args []string) (out []string, command, format string, all, help bool, filter filterOptions, err error) {
	var helpAll, versionFlag bool
	format = env("RSH_OUTPUT_FORMAT", "json")
	filter.expression = env("RSH_FILTER", "")
	out = []string{"faqieh"}
	if len(args) > 0 {
		out[0] = args[0]
	}
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || (strings.HasPrefix(command, "__complete") && i == len(args)-1) {
			out = append(out, args[i:]...)
			break
		}
		// Split shorthand groups before tracking values: -votable becomes
		// -v -otable. A value-taking flag consumes the remaining suffix.
		for strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 &&
			arg[2] != '=' && !strings.ContainsRune(nativeValueFlags, rune(arg[1])) {
			out = append(out, arg[:2])
			help = help || arg[:2] == "-h"
			arg = "-" + arg[2:]
		}
		name, value, hasValue := strings.Cut(arg, "=")
		for _, flag := range friendlyFlags {
			if name != "--"+flag.name {
				continue
			}
			if flag.name == "all" || strings.Contains(flag.target, "=") {
				enabled := true
				if hasValue {
					enabled, err = strconv.ParseBool(value)
					if err != nil {
						return nil, "", "", false, false, filter, fmt.Errorf("%s expects true or false", name)
					}
				}
				if flag.name == "all" {
					all = enabled
					arg = "--rsh-no-paginate=" + strconv.FormatBool(!all)
				} else if enabled {
					arg = flag.target
				} else {
					arg = "--rsh-output-format=" + format
				}
			} else {
				arg = flag.target
				if hasValue {
					arg += "=" + value
				}
			}
			break
		}
		out = append(out, arg)
		switch name {
		case "--help", "-h", "--help-all", "--version":
			target := &help
			if name == "--help-all" {
				target = &helpAll
			} else if name == "--version" {
				target = &versionFlag
			}
			*target = true
			if hasValue {
				*target, _ = strconv.ParseBool(value) // Restish reports invalid values.
			}
		}
		if !strings.HasPrefix(arg, "-") && command == "" {
			command = arg
		}
		name, value, hasValue = strings.Cut(arg, "=")
		if len(arg) > 2 && arg[0] == '-' && strings.ContainsRune(nativeValueFlags, rune(arg[1])) {
			name, value, hasValue = arg[:2], strings.TrimPrefix(arg[2:], "="), true
		}
		if nativeFlagTakesValue(arg) && i+1 < len(args) {
			i++
			out = append(out, args[i])
			value, hasValue = args[i], true
		}
		if hasValue {
			switch name {
			case "-o", "--rsh-output-format":
				format = value
			case "-f", "--rsh-filter":
				filter.expression = value
			case "--rsh-filter-lang":
				filter.language = value
			}
		}
	}
	help = help || helpAll
	if versionFlag {
		command = "version"
	}
	return
}

func nativeFlagTakesValue(arg string) bool {
	if strings.Contains(arg, "=") {
		return false
	}
	if strings.HasPrefix(arg, "--rsh-") {
		switch arg {
		case "--rsh-silent", "--rsh-headers", "--rsh-status", "--rsh-verbose", "--rsh-insecure",
			"--rsh-ignore-status-code", "--rsh-no-cache", "--rsh-no-browser", "--rsh-retry-unsafe",
			"--rsh-no-paginate", "--rsh-collect":
			return false
		}
		return true
	}
	return len(arg) == 2 && arg[0] == '-' && strings.ContainsRune(nativeValueFlags, rune(arg[1]))
}

// Cobra's shell scripts call this protocol for dynamic completions. Only this
// metadata is buffered; API responses and downloads always keep their bytes.
func completeCLI(cli *restish.CLI, args []string, noDescription bool) error {
	stdout := cli.Stdout
	var output bytes.Buffer
	cli.Stdout = &output
	defer func() { cli.Stdout = stdout }()
	if err := cli.Run(args); err != nil {
		return err
	}
	prefix := args[len(args)-1]
	flags := strings.HasPrefix(prefix, "-") && !strings.Contains(prefix, "=") &&
		!nativeFlagTakesValue(args[len(args)-2]) && !slices.Contains(args[:len(args)-1], "--")
	for _, line := range strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n") {
		if flags && strings.HasPrefix(line, "--rsh-") && !strings.HasPrefix(prefix, "--rsh-") {
			continue
		}
		if flags && strings.HasPrefix(line, ":") {
			for _, flag := range friendlyFlags {
				if strings.HasPrefix("--"+flag.name, prefix) {
					fmt.Fprint(stdout, "--"+flag.name)
					if !noDescription {
						fmt.Fprint(stdout, "\t"+flag.usage)
					}
					fmt.Fprintln(stdout)
				}
			}
		}
		fmt.Fprintln(stdout, line)
	}
	return nil
}
