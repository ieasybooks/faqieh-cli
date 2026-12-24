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
	{"output", "--rsh-output-format", "Output format (-o), e.g. json, table, yaml, download"},
	{"filter", "--rsh-filter", "Filter expression (-f)"},
	{"filter-lang", "--rsh-filter-lang", "Filter language: jq or shorthand"},
	{"columns", "--rsh-columns", "Table columns, e.g. id,name"},
	{"sort-by", "--rsh-sort-by", "Sort table rows by this column"},
	{"verbose", "--rsh-verbose", "Show request/response headers (-v); -vv adds TLS details"},
	{"silent", "--rsh-silent", "Suppress output (-S); use the exit status"},
	{"header", "--rsh-header", "Request header (-H), e.g. 'Name: Value' (repeatable)"},
	{"query", "--rsh-query", "Extra query parameter (-q), e.g. 'key=value' (repeatable)"},
	{"server", "--rsh-server", "Override the API scheme and host (-s)"},
	{"print", "--rsh-print", "Output parts: h=headers, b=body, p=pretty, c=color"},
	{"headers", "--rsh-headers", "Show response headers"},
	{"status", "--rsh-status", "Show the HTTP status"},
	{"max-items", "--rsh-max-items", "Maximum items to fetch (0 = unlimited)"},
	{"max-body-size", "--rsh-max-body-size", "Maximum response size in MiB (0 = default)"},
	{"retry-max-wait", "--rsh-retry-max-wait", "Maximum retry delay, e.g. 1m"},
}

const tableProjection = `[.body | (if type == "array" then .[] else . end) |
	if (.query | type) == "string" and (.data | type) == "object" then
		(.data as $d | ["speakers","channels","playlists","media","transcripts"] as $order |
			($order + ($d | keys - $order))[]
			| . as $type | $d[$type] | select(type == "object" and (.results | type) == "array")
			| .results[] | . + {type: $type})
	else
		.data |
		if type == "array" then .[]
		elif type == "object" and (.segments | type) == "array" then .segments[]
		else . end
	end]`

const nativeValueFlags = "Hqsocftp"

func isAPICommand(command string) bool {
	switch command {
	case "", "help", "completion", "version", "--version", "__complete", "__completeNoDesc":
		return false
	default:
		return true
	}
}

func runCLI(cli *restish.CLI, args []string) (err error) {
	stderr := cli.Stderr
	cli.Stderr = quietDiagnostics{stderr}
	defer func() {
		cli.Stderr = stderr
		cli.SetCommandSurface(restish.CommandSurface{PromotedAPI: "faqieh", HideSupportCommands: true})
		if err != nil {
			err = fmt.Errorf("%s", publicFlags.Replace(err.Error()))
		}
	}()
	args, command, format, all, help, filter, err := friendlyArgs(args)
	if err != nil {
		return err
	}
	switch command {
	case "auth", "cache", "config", "doctor":
		return fmt.Errorf("unknown command %q; run faqieh --help", command)
	}
	if command == "__complete" || command == "__completeNoDesc" {
		return completeCLI(cli, args, command == "__completeNoDesc")
	}
	if command == "completion" || command == "version" {
		// Enable only the requested utility; the API surface has no support commands.
		cli.SetCommandSurface(restish.CommandSurface{PromotedAPI: "faqieh"})
	}
	if command == "completion" && !help && slices.Contains(args, "install") {
		// Installation prompts must stream, and actual filesystem paths stay intact.
		return cli.Run(args)
	}
	if !isAPICommand(command) {
		return runInfo(cli, args, command, help)
	}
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
	execute := func() error {
		switch {
		case help:
			return runInfo(cli, args, command, true)
		case format == "download":
			return runDownload(cli, args)
		default:
			return cli.Run(args)
		}
	}
	err = execute()
	if flagName, ok := isRefreshableUnknownFlag(err); ok && refreshSpecCache(cli, args, command, flagName) {
		err = execute()
	}
	return err
}

// Restish requires API values starting with '-' to use --name=value. Preserve
// those tokens, everything after '--', and values of its native global flags.
func friendlyArgs(args []string) (out []string, command, format string, all, help bool, filter filterOptions, err error) {
	var helpAll, helpCommand, versionFlag bool
	versionIndex := 0
	format = env("RSH_OUTPUT_FORMAT", "json")
	filter.expression = env("RSH_FILTER", "")
	out = []string{"faqieh"}
	if len(args) > 0 {
		out[0] = args[0]
	}
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || (strings.HasPrefix(command, "__complete") && i == len(args)-1) {
			// Translate attached value completions without evaluating partial flags.
			for _, flag := range friendlyFlags {
				prefix := "--" + flag.name + "="
				if flag.target != "" && !strings.Contains(flag.target, "=") && strings.HasPrefix(arg, prefix) {
					arg = flag.target + "=" + strings.TrimPrefix(arg, prefix)
					break
				}
			}
			out = append(out, arg)
			out = append(out, args[i+1:]...)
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
		// Restish's pre-Cobra arg scanner keeps the '=' in -p=name; normalize so
		// promoted-API discovery and Cobra agree on the selected profile.
		if strings.HasPrefix(arg, "-p=") && len(arg) > 3 {
			arg = "--rsh-profile=" + strings.TrimPrefix(arg, "-p=")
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
			if name == "--version" {
				versionIndex = len(out) - 1
				if !hasValue {
					out[versionIndex] = "--version=true"
				}
			}
		}
		if !strings.HasPrefix(arg, "-") && (command == "" || command == "help") {
			command = arg
			helpCommand = helpCommand || command == "help"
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
	help = help || helpAll || helpCommand
	if versionFlag && !help {
		command = "--version"
		// Only a live version request may skip loading the API command tree.
		out[versionIndex] = "--version"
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
	target := ""
	for i := 1; i < len(args)-1; i++ {
		arg := args[i]
		if nativeFlagTakesValue(arg) {
			i++
		} else if !strings.HasPrefix(arg, "-") && arg != "__complete" && arg != "__completeNoDesc" {
			target = arg
			break
		}
	}
	if target == "completion" || target == "version" {
		cli.SetCommandSurface(restish.CommandSurface{PromotedAPI: "faqieh"})
	}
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
		if strings.HasPrefix(line, "--rsh-") {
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
		if target == "" && !slices.Contains(args[:len(args)-1], "--") && strings.HasPrefix(line, ":") && strings.HasPrefix("version", prefix) {
			fmt.Fprint(stdout, "version")
			if !noDescription {
				fmt.Fprint(stdout, "\tPrint the Faqieh version")
			}
			fmt.Fprintln(stdout)
		}
		fmt.Fprintln(stdout, publicText(line))
	}
	return nil
}
