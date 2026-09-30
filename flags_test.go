package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAllPageLimit(t *testing.T) {
	var calls atomic.Int32
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		page := 1
		if value := r.URL.Query().Get("page"); value != "" {
			var err error
			page, err = strconv.Atoi(value)
			if err != nil || page < 1 || page > 26 {
				t.Errorf("unexpected page: %q", value)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		if page < 26 {
			w.Header().Set("Link", fmt.Sprintf(`</api/v1/speakers?page=%d>; rel="next"`, page+1))
		}
		fmt.Fprintf(w, `{"data":[{"id":%d}]}`, page)
	})
	for _, tc := range []struct {
		flags []string
		pages int
	}{
		{[]string{"--all"}, 25},
		{[]string{"--all", "--max-pages", "0"}, 26},
		{[]string{"--max-pages=0", "--all"}, 26},
		{[]string{"--all", "--max-pages", "3"}, 3},
	} {
		t.Run(strings.Join(tc.flags, " "), func(t *testing.T) {
			calls.Store(0)
			cli := newCLI()
			cli.SetSignalHandling(false)
			var stdout, stderr bytes.Buffer
			cli.Stdin, cli.Stdout, cli.Stderr = strings.NewReader(""), &stdout, &stderr
			args := append([]string{"faqieh", "list-speakers", "--no-cache", "--retry=0", "--timeout=2s"}, tc.flags...)
			if err := runCLI(cli, args); err != nil {
				t.Fatal(err)
			}
			var pages []json.RawMessage
			if err := json.Unmarshal(stdout.Bytes(), &pages); err != nil || len(pages) != tc.pages || calls.Load() != int32(tc.pages) {
				t.Fatalf("expected %d pages: calls=%d output=%s error=%v", tc.pages, calls.Load(), stdout.String(), err)
			}
			if warned := strings.Contains(stderr.String(), "pagination stopped"); warned != (tc.pages < 26) {
				t.Fatalf("unexpected pagination warning: %q", stderr.String())
			}
		})
	}
}

func TestFriendlyPaginationAndOutput(t *testing.T) {
	var calls atomic.Int32
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		page := r.URL.Query().Get("page")
		if page == "" {
			page = "1"
			w.Header().Set("Link", `</api/v1/speakers?page=2>; rel="next"`)
		}
		fmt.Fprintf(w, `{"data":[{"id":%s,"name":"العلم --all"}],"pagination":{"current_page":%s}}`, page, page)
	})
	for _, tc := range []struct {
		flags []string
		pages int32
		json  bool
	}{
		{nil, 1, true},
		{[]string{"--json"}, 1, true},
		{[]string{"--table"}, 1, false},
		{[]string{"--all"}, 2, true},
		{[]string{"--all", "--table"}, 2, false},
		{[]string{"--all", "--max-pages", "1"}, 1, true},
		{[]string{"--max-pages=1", "--all"}, 1, true},
		{[]string{"--all", "--all=false"}, 1, true},
		{[]string{"--table", "--json"}, 1, true},
		{[]string{"--table", "-ojson"}, 1, true},
		{[]string{"-vo", "table"}, 1, false},
		{[]string{"-votable"}, 1, false},
		{[]string{"-vo=table"}, 1, false},
		{[]string{"--table", "-vo", "json"}, 1, true},
		{[]string{"--table", "-vojson"}, 1, true},
		{[]string{"--table", "-vo=json"}, 1, true},
		{[]string{"--output", "table"}, 1, false},
		{[]string{"--table", "--output=json"}, 1, true},
		{[]string{"--output=table", "--json"}, 1, true},
	} {
		t.Run(strings.Join(tc.flags, " "), func(t *testing.T) {
			calls.Store(0)
			out, err := execute(t, append([]string{"list-speakers"}, tc.flags...)...)
			if err != nil || calls.Load() != tc.pages || !strings.Contains(out, "العلم --all") {
				t.Fatalf("output=%q error=%v pages=%d", out, err, calls.Load())
			}
			if tc.json && (!json.Valid([]byte(out)) || !strings.Contains(out, `"pagination"`)) {
				t.Fatalf("expected JSON page envelopes: %s", out)
			}
			if !tc.json && (json.Valid([]byte(out)) || !strings.Contains(out, "name") || strings.Contains(out, "pagination")) {
				t.Fatalf("expected a table of data: %s", out)
			}
		})
	}
}

func TestTranscriptTablePreservesSegments(t *testing.T) {
	var calls atomic.Int32
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		id, next := "101", "2"
		if r.URL.Query().Get("page") == "2" {
			id, next = "102", "null"
		}
		fmt.Fprintf(w, `{"data":{"medium_id":42,"segments":[{"id":%s,"content":"segment-%s"}]},"pagination":{"next_page":%s}}`, id, id, next)
	})
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprint(all), func(t *testing.T) {
			calls.Store(0)
			out, err := execute(t, "get-transcript", "42", "ar", "--table", "--all="+strconv.FormatBool(all))
			wantCalls := int32(1)
			if all {
				wantCalls = 2
			}
			if err != nil || calls.Load() != wantCalls || json.Valid([]byte(out)) || !strings.Contains(out, "segment-101") ||
				strings.Contains(out, "segment-102") != all || strings.Contains(out, "medium_id") {
				t.Fatalf("transcript table lost segments: output=%q error=%v calls=%d", out, err, calls.Load())
			}
		})
	}
}

func TestTablePreservesObjectPages(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		name := "first-object"
		if r.URL.Query().Get("page") == "2" {
			name = "second-object"
		} else {
			w.Header().Set("Link", `</api/v1/media/42?page=2>; rel="next"`)
		}
		fmt.Fprintf(w, `{"data":{"id":42,"title":%q}}`, name)
	})
	out, err := execute(t, "get-medium", "42", "--all", "--table")
	if err != nil || !strings.Contains(out, "first-object") || !strings.Contains(out, "second-object") {
		t.Fatalf("table overwrote an object page: output=%q error=%v", out, err)
	}
}

func TestFriendlyFlagsPreserveValuesAndNativeOptions(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "--all" {
			t.Errorf("query changed: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":[{"id":9007199254740993}],"label":"--table --rsh-no-cache"}`)
	})
	for _, args := range [][]string{
		{"--json", "list-speakers", "--q=--all"},
		{"search", "--", "--all"},
		{"list-speakers", "--q=--all", "--include-empty", "--table=false"},
		{"list-speakers", "--q=--all", "--timeout=2s", "--retry", "0", "--no-cache"},
		{"list-speakers", "--q=--all", "-f", `.body.label`, "--table"},
		{"list-speakers", "--q=--all", "--table", "-f", `.body.label`},
		{"list-speakers", "--q=--all", "-vf", `.body.label`, "--table"},
		{"list-speakers", "--q=--all", "--table", "-vf.body.label"},
		{"list-speakers", "--q=--all", "--rsh-output-format=json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, err := execute(t, args...)
			if err != nil || !strings.Contains(out, "--table --rsh-no-cache") {
				t.Fatalf("output=%q error=%v", out, err)
			}
		})
	}
}

func TestFriendlyFlagsRejectInvalidValues(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid flags sent a request: %s", r.URL)
	})
	for _, flags := range [][]string{
		{"--timeout=-1s"}, {"--retry=-1"}, {"--max-pages=-1"},
		{"--all=maybe"}, {"--q", "--all", "value"},
		{"--q", "--json=false", "value"}, {"--unknown"},
	} {
		if _, err := execute(t, append([]string{"list-speakers"}, flags...)...); err == nil {
			t.Errorf("flags %v should fail", flags)
		}
	}
}

func TestShorthandNumericPredicates(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":42,"duration":1.5,"offset":-2,"name":"العلم","reference":"9007199254740993"},{"id":0,"duration":0.25,"offset":0}]}`)
	})
	for _, filter := range []string{
		"body.data[id > 0]", "body.data[id == 42]",
		"body.data[duration > 1]", "body.data[duration == 1.5]", "body.data[offset < 0]",
		`body.data[reference == "9007199254740993"]`,
	} {
		for _, explicit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/explicit=%t", filter, explicit), func(t *testing.T) {
				args := []string{"list-speakers", "-f", filter}
				if explicit {
					args = append(args, "--rsh-filter-lang", "shorthand")
				}
				out, err := execute(t, args...)
				if err != nil {
					t.Fatal(err)
				}
				var rows []map[string]json.RawMessage
				if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || string(rows[0]["id"]) != "42" {
					t.Fatalf("numeric predicate lost its match: output=%q error=%v", out, err)
				}
			})
		}
	}
}

func TestShorthandSafeIntegerBoundary(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":9007199254740991},{"id":-9007199254740991}]}`)
	})
	for _, id := range []string{"9007199254740991", "-9007199254740991"} {
		out, err := execute(t, "list-speakers", "-f", "body.data[id == "+id+"]")
		if err != nil {
			t.Fatal(err)
		}
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || string(rows[0]["id"]) != id {
			t.Fatalf("safe boundary comparison changed: output=%q error=%v", out, err)
		}
	}
}

func TestShorthandRejectsUnsafeNumbers(t *testing.T) {
	for _, tc := range []struct{ number, filter string }{
		{"9007199254740992", "body.data[id > 0]"},
		{"9007199254740993", "body.data[id == 9007199254740992]"},
		{"-9007199254740993", "body.data[id < 0]"},
		{"9223372036854775808", "body.data[id > 0]"},
		{"9.007199254740993e15", "body.data[id > 0]"},
		{"42", "body.data[id < 9007199254740993]"},
		{"42", "body.data[id < 9_007_199_254_740_993]"},
		{"42", "body.data[id > -9007199254740993]"},
	} {
		t.Run(tc.number+"/"+tc.filter, func(t *testing.T) {
			testAPI(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"data":[{"id":%s}]}`, tc.number)
			})
			for _, flags := range [][]string{
				{"-f", tc.filter},
				{"--rsh-filter-lang=shorthand", "-vf" + tc.filter},
			} {
				out, err := execute(t, append([]string{"list-speakers"}, flags...)...)
				if err == nil || !strings.Contains(err.Error(), "use jq") || out != "" {
					t.Fatalf("unsafe shorthand comparison: output=%q error=%v", out, err)
				}
			}
		})
	}
}

func TestFilterPrecisionAndPrecedence(t *testing.T) {
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":9007199254740992,"name":"even"},{"id":9007199254740993,"name":"odd"}]}`)
	})
	const jq = ".body.data | map(select(.id == 9007199254740993))"
	for _, flags := range [][]string{
		{"-f", jq},
		{"--rsh-filter-lang=shorthand", "--rsh-filter-lang=jq", "-f", jq},
		{"--rsh-filter-lang", "jq", "-f", "[.body.data[] | select(.id > 9007199254740992)]"},
		{"-f", "body.data[id > 0]", "-vf" + jq},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			out, err := execute(t, append([]string{"list-speakers"}, flags...)...)
			if err != nil || !strings.Contains(out, "9007199254740993") || strings.Contains(out, "9007199254740992") {
				t.Fatalf("jq rounded its comparison: output=%q error=%v", out, err)
			}
		})
	}
	t.Run("environment", func(t *testing.T) {
		t.Setenv("RSH_FILTER", "body.data[id > 0]")
		out, err := execute(t, "list-speakers")
		if err == nil || !strings.Contains(err.Error(), "use jq") || out != "" {
			t.Fatalf("environment bypassed precision guard: output=%q error=%v", out, err)
		}
		out, err = execute(t, "list-speakers", "-f", jq)
		if err != nil || !strings.Contains(out, "9007199254740993") || strings.Contains(out, "9007199254740992") {
			t.Fatalf("explicit filter did not override environment: output=%q error=%v", out, err)
		}
	})
}

func TestFriendlyHelpAndCompletion(t *testing.T) {
	server, _, _ := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("help/completion sent an API request: %s", r.URL)
	})
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"--help", "--version"}, {"--version", "--help"}, {"--version", "--version=false", "--help"},
		{"--help-all"}, {"list-speakers", "--help"}, {"help", "list-speakers"}, {"list-speakers", "--help-all"},
		{"download-transcript", "-o", "download", "--help"}, {"download-transcript", "-hvodownload"},
		{"download-transcript", "-o", "download", "--help=true"}, {"download-transcript", "-o", "download", "--help-all=true", "-h=false"}} {
		out, err := execute(t, args...)
		if err != nil || !strings.Contains(out, "--all") || !strings.Contains(out, "--table") {
			t.Fatalf("help %v: output=%q error=%v", args, out, err)
		}
		assertPublicHelp(t, out)
	}
	server.Close() // Cached spec still supplies parameter help and completion.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"__complete", "list-speakers", "--ta"}, "--table\t"},
		{[]string{"__completeNoDesc", "list-speakers", "--ta"}, "--table\n"},
		{[]string{"__complete", "list-speakers", "--all", "--per"}, "--per-page\t"},
		{[]string{"__complete", "list-speakers", "--table", "--"}, "--timeout\t"},
		{[]string{"__complete", "list-speakers", "-o", "j"}, "json\n"},
		{[]string{"__complete", "list-speakers", "-vo", "j"}, "json\n"},
		{[]string{"__complete", "list-speakers", "--col"}, "--columns\t"},
		{[]string{"__complete", "list-speakers", "--filter-lang", "j"}, "jq\n"},
		{[]string{"__complete", "list-speakers", "--filter-lang=j"}, "jq\n"},
		{[]string{"__complete", "list-speakers", "--output", "j"}, "json\n"},
		{[]string{"__complete", "list-speakers", "--output=j"}, "json\n"},
		{[]string{"__complete", "ver"}, "version\tPrint the Faqieh version\n"},
		{[]string{"__complete", "--timeout=2s", "ver"}, "version\tPrint the Faqieh version\n"},
		{[]string{"__complete", "completion", ""}, "install\t"},
		{[]string{"__complete", "--timeout", "2s", "completion", ""}, "install\t"},
	} {
		out, err := execute(t, tc.args...)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Fatalf("completion %v: output=%q error=%v", tc.args, out, err)
		}
		assertPublicHelp(t, out)
	}
	out, err := execute(t, "__complete", "search", "--", "--ta")
	if err != nil || strings.Contains(out, "--table") {
		t.Fatalf("completion after '--': output=%q error=%v", out, err)
	}
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		out, err := execute(t, "completion", shell)
		if err != nil || !strings.Contains(out, "__complete") {
			t.Fatalf("completion script %s: output=%q error=%v", shell, out, err)
		}
		assertPublicHelp(t, out)
	}
	for _, args := range [][]string{{"version"}, {"--version"}} {
		out, err := execute(t, args...)
		if err != nil || !strings.Contains(out, "dev") || strings.Contains(out, "--all") {
			t.Fatalf("version: output=%q error=%v", out, err)
		}
	}
}
