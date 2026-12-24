package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func runWithBuffers(args ...string) (stdout, stderr string, err error) {
	cli := newCLI()
	cli.SetSignalHandling(false)
	var outBuf, errBuf bytes.Buffer
	cli.Stdin, cli.Stdout, cli.Stderr = strings.NewReader(""), &outBuf, &errBuf
	args = append([]string{"faqieh", "--retry", "0", "--timeout", "2s", "--no-cache"}, args...)
	err = runCLI(cli, args)
	return outBuf.String(), errBuf.String(), err
}

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	stdout, stderr, err := runWithBuffers(args...)
	if stderr != "" {
		t.Log(stderr)
	}
	return stdout, err
}

func scrubRestishEnv(t *testing.T) {
	t.Helper()
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "RSH_") {
			t.Setenv(name, "")
		}
	}
}

func testAPI(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *atomic.Value, *atomic.Int32) {
	t.Helper()
	source, err := os.ReadFile(env("FAQIEH_TEST_SPEC", "testdata/openapi.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec atomic.Value
	spec.Store(string(source))
	var specRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/openapi.yml" {
			specRequests.Add(1)
			w.Header().Set("Content-Type", "application/yaml")
			w.Header().Set("Cache-Control", "public, max-age=3600")
			fmt.Fprint(w, spec.Load().(string))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	scrubRestishEnv(t)
	t.Setenv("RSH_CONFIG_DIR", t.TempDir())
	t.Setenv("RSH_CACHE_DIR", t.TempDir())
	t.Setenv("FAQIEH_BASE_URL", server.URL+"/api/v1")
	t.Setenv("FAQIEH_SPEC_URL", server.URL+"/openapi.yml")
	return server, &spec, &specRequests
}

func TestCommandsUsePublicOpenAPI(t *testing.T) {
	cases := []struct {
		args []string
		path string
	}{
		{[]string{"list-speakers"}, "/speakers"},
		{[]string{"get-speaker", "42"}, "/speakers/42"},
		{[]string{"list-channels"}, "/channels"},
		{[]string{"get-channel", "42"}, "/channels/42"},
		{[]string{"list-playlists"}, "/playlists"},
		{[]string{"get-playlist", "42"}, "/playlists/42"},
		{[]string{"list-media"}, "/media"},
		{[]string{"get-medium", "42"}, "/media/42"},
		{[]string{"list-transcripts", "42"}, "/media/42/transcripts"},
		{[]string{"get-transcript", "42", "ar"}, "/media/42/transcripts/ar"},
		{[]string{"download-transcript", "42", "ar", "txt"}, "/media/42/transcripts/ar/download.txt"},
		{[]string{"search", "العلم"}, "/search"},
	}
	for _, tc := range cases {
		t.Run(tc.args[0], func(t *testing.T) {
			var calls atomic.Int32
			testAPI(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.URL.Path != "/api/v1"+tc.path {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				fmt.Fprint(w, `{"data":[]}`)
			})
			out, err := execute(t, tc.args...)
			if err != nil || out == "" || calls.Load() != 1 {
				t.Fatalf("output=%q error=%v calls=%d", out, err, calls.Load())
			}
		})
	}
}

func TestSearchEncodesUnicodeAndFilters(t *testing.T) {
	want := url.Values{
		"q": {"العلم & النص"}, "speaker_ids[]": {"1", "2", "3"},
		"channel_ids[]": {"4"}, "playlist_ids[]": {"5", "6"},
		"kinds[]": {"course", "qa"}, "categories[]": {"fiqh_general", "aqeedah"},
		"facets": {"false"}, "duration_min": {"0"}, "published_from": {"2026-01-01"},
	}
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query(); !reflect.DeepEqual(got, want) {
			t.Errorf("query=%v, want %v", got, want)
		}
		fmt.Fprint(w, `{"query":"العلم & النص","data":{}}`)
	})
	for _, extra := range [][]string{
		{"--speaker-ids", "1,2,3", "--kinds", "course,qa", "--categories", "fiqh_general,aqeedah"},
		{"--speaker-ids", "1", "--speaker-ids", "2", "--speaker-ids", "3",
			"--kinds", "course", "--kinds", "qa",
			"--categories", "fiqh_general", "--categories", "aqeedah"},
	} {
		args := []string{"search", "العلم & النص", "--channel-ids", "4", "--playlist-ids", "5,6",
			"--facets=false", "--duration-min", "0", "--published-from", "2026-01-01"}
		if _, err := execute(t, append(args, extra...)...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListClassificationFilters(t *testing.T) {
	t.Run("playlists json and table with nulls", func(t *testing.T) {
		testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/playlists" || r.URL.Query().Get("kind") != "course" || r.URL.Query().Get("category") != "aqeedah" {
				t.Errorf("unexpected request: %s", r.URL)
			}
			fmt.Fprint(w, `{"data":[{"id":9007199254740993,"title":"شرح العقيدة","kind":"course","category":"aqeedah"},{"id":9007199254740994,"title":"غير مصنف","kind":null,"category":null}]}`)
		})
		out, err := execute(t, "list-playlists", "--kind", "course", "--category", "aqeedah")
		if err != nil || !strings.Contains(out, `"kind": "course"`) || !strings.Contains(out, `"kind": null`) {
			t.Fatalf("json output=%q error=%v", out, err)
		}
		table, err := execute(t, "list-playlists", "--kind", "course", "--category", "aqeedah", "--table")
		if err != nil || !strings.Contains(table, "9007199254740993") || !strings.Contains(table, "غير مصنف") {
			t.Fatalf("table output=%q error=%v", table, err)
		}
	})
	t.Run("media", func(t *testing.T) {
		testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/media" || r.URL.Query().Get("kind") != "course" || r.URL.Query().Get("category") != "fiqh_general" {
				t.Errorf("unexpected request: %s", r.URL)
			}
			fmt.Fprint(w, `{"data":[{"id":9007199254740993,"title":"درس الزكاة"}]}`)
		})
		out, err := execute(t, "list-media", "--kind", "course", "--category", "fiqh_general", "--table")
		if err != nil || !strings.Contains(out, "9007199254740993") || !strings.Contains(out, "درس الزكاة") {
			t.Fatalf("output=%q error=%v", out, err)
		}
	})
}

func TestSearchTableAndAllPagination(t *testing.T) {
	t.Run("multi-section order omits facets and preserves 64-bit ids", func(t *testing.T) {
		testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{
				"query": "الزكاة",
				"data": {
					"transcripts": {"results": [{"id": 9007199254740995, "content": "نص التفريغ"}], "next_page": 2, "facets": {"kinds": [{"value": "course", "count": 4}]}},
					"books": {"results": [{"id": 9007199254740996, "title": "كتاب مستقبلي"}], "next_page": null},
					"speakers": {"results": [{"id": 9007199254740993, "name": "الشيخ الأول"}], "next_page": null},
					"playlists": {"results": [{"id": 9007199254740994, "title": "شرح الفقه", "kind": "course", "type": "overwritten"}], "next_page": null, "facets": {"categories": []}}
				}
			}`)
		})
		out, err := execute(t, "search", "الزكاة", "--table")
		if err != nil {
			t.Fatalf("output=%q error=%v", out, err)
		}
		if strings.Contains(out, "next_page") || strings.Contains(out, "facets") || strings.Contains(out, "map[") || strings.Contains(out, "overwritten") {
			t.Fatalf("search table leaked metadata or clobbered type: %s", out)
		}
		for _, section := range []string{"speakers", "playlists", "transcripts", "books"} {
			if !strings.Contains(out, section) {
				t.Fatalf("search table missing injected type %q:\n%s", section, out)
			}
		}
		speakerIdx := strings.Index(out, "9007199254740993")
		playlistIdx := strings.Index(out, "9007199254740994")
		transcriptIdx := strings.Index(out, "9007199254740995")
		bookIdx := strings.Index(out, "9007199254740996")
		if !(speakerIdx >= 0 && speakerIdx < playlistIdx && playlistIdx < transcriptIdx && transcriptIdx < bookIdx) {
			t.Fatalf("unexpected section order in table:\n%s", out)
		}
	})

	t.Run("empty results and empty data", func(t *testing.T) {
		for _, tc := range []struct {
			name, body string
		}{
			{"empty sections", `{"query":"الزكاة","data":{"playlists":{"results":[],"next_page":null}}}`},
			{"empty data object", `{"query":"الزكاة","data":{}}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testAPI(t, func(w http.ResponseWriter, r *http.Request) {
					fmt.Fprint(w, tc.body)
				})
				out, err := execute(t, "search", "الزكاة", "--table")
				if err != nil || strings.Contains(out, "next_page") || strings.Contains(out, "map[") {
					t.Fatalf("output=%q error=%v", out, err)
				}
			})
		}
	})

	t.Run("all pagination follows mixed section next_page and stops on guard", func(t *testing.T) {
		var calls atomic.Int32
		testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			q := r.URL.Query()
			if q.Get("q") != "الزكاة" || !reflect.DeepEqual(q["kinds[]"], []string{"course"}) {
				t.Errorf("pagination lost filters: %s", r.URL)
			}
			switch q.Get("page") {
			case "", "1":
				fmt.Fprint(w, `{"query":"الزكاة","data":{"playlists":{"results":[{"id":9007199254740993,"title":"أول"}],"next_page":2},"media":{"results":[{"id":10,"title":"مادة 1"}],"next_page":3}}}`)
			case "2":
				fmt.Fprint(w, `{"query":"الزكاة","data":{"playlists":{"results":[{"id":9007199254740994,"title":"ثاني"}],"next_page":null},"media":{"results":[{"id":11,"title":"مادة 2"}],"next_page":3}}}`)
			case "3":
				fmt.Fprint(w, `{"query":"الزكاة","data":{"playlists":{"results":[],"next_page":null},"media":{"results":[{"id":12,"title":"مادة 3"}],"next_page":3}}}`)
			default:
				t.Errorf("unexpected page: %s", r.URL)
			}
		})
		out, err := execute(t, "search", "الزكاة", "--kinds", "course", "--all", "--table")
		if err != nil || calls.Load() != 3 {
			t.Fatalf("calls=%d output=%q error=%v", calls.Load(), out, err)
		}
		for _, want := range []string{"9007199254740993", "9007199254740994", "مادة 1", "مادة 2", "مادة 3"} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %q in paginated search table:\n%s", want, out)
			}
		}
		calls.Store(0)
		if _, err := execute(t, "search", "الزكاة", "--kinds", "course", "--page", "3", "--all"); err != nil || calls.Load() != 1 {
			t.Fatalf("non-advancing next_page did not stop: calls=%d error=%v", calls.Load(), err)
		}
	})

	t.Run("all pagination falls through empty top-level pagination object to section cursors", func(t *testing.T) {
		var calls atomic.Int32
		testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Query().Get("page") == "2" {
				fmt.Fprint(w, `{"query":"الزكاة","pagination":{},"data":{"playlists":{"results":[{"id":2,"title":"ثاني"}],"next_page":null}}}`)
				return
			}
			fmt.Fprint(w, `{"query":"الزكاة","pagination":{},"data":{"playlists":{"results":[{"id":1,"title":"أول"}],"next_page":2}}}`)
		})
		out, err := execute(t, "search", "الزكاة", "--all", "--table")
		if err != nil || calls.Load() != 2 || !strings.Contains(out, "أول") || !strings.Contains(out, "ثاني") {
			t.Fatalf("empty pagination object stopped search --all: calls=%d output=%q error=%v", calls.Load(), out, err)
		}
	})
}

func TestIntegerPrecision(t *testing.T) {
	for _, id := range []string{"9007199254740993", "9223372036854775807", "9223372036854775808", "-9223372036854775808"} {
		t.Run(id, func(t *testing.T) {
			testAPI(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"data":[{"id":%s,"name":"العلم"}]}`, id)
			})
			for _, flags := range [][]string{
				{}, {"-o", "json"}, {"-o", "json", "-f", ".body.data[0].id"}, {"--table"},
				{"-o", "table", "-f", "body.data"},
				{"--rsh-filter-lang", "shorthand", "-f", "body.data[0].id"},
			} {
				t.Run(strings.Join(flags, " "), func(t *testing.T) {
					out, err := execute(t, append([]string{"list-speakers"}, flags...)...)
					if err != nil || !strings.Contains(out, id) {
						t.Fatalf("integer lost: output=%q error=%v", out, err)
					}
				})
			}
		})
	}
}

func TestTranscriptCursorPagination(t *testing.T) {
	var calls atomic.Int32
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		query := r.URL.Query()
		if query.Get("q") != "العلم" || query.Get("per_page") != "1" {
			t.Errorf("pagination lost query: %s", r.URL)
		}
		next := "null"
		switch query.Get("page") {
		case "99":
			next = "100"
		case "100":
		default:
			t.Errorf("unexpected page: %s", r.URL)
		}
		fmt.Fprintf(w, `{"data":{"segments":[{"id":9007199254740993}]},"pagination":{"next_page":%s}}`, next)
	})
	out, err := execute(t, "get-transcript", "42", "ar", "--q", "العلم", "--per-page", "1", "--page", "99",
		"--all", "-f", ".body | map(.data.segments) | add", "--json")
	if err != nil || calls.Load() != 2 || strings.Count(out, "9007199254740993") != 2 {
		t.Fatalf("output=%q error=%v calls=%d", out, err, calls.Load())
	}

	calls.Store(0)
	_, err = execute(t, "get-transcript", "42", "ar", "--q", "العلم", "--per-page", "1", "--page", "99",
		"--json")
	if err != nil || calls.Load() != 1 {
		t.Fatalf("single page: error=%v calls=%d", err, calls.Load())
	}
}

func TestCheckedDownloads(t *testing.T) {
	cases := []struct {
		name, format, contentType, body, errorText string
		status                                     int
	}{
		{"PDF", "pdf", "application/pdf", "%PDF-1.7\n\x00\xff\nRestish --rsh-no-cache\n%%EOF\n", "", 200},
		{"TXT", "txt", "text/plain; charset=utf-8", "العلم\n", "", 200},
		{"SRT", "srt", "text/plain; charset=utf-8", "1\n00:00:01,000 --> 00:00:02,000\nالعلم\n", "", 200},
		{"pending", "pdf", "application/json", `{"status":"preparing"}`, "being prepared", 202},
		{"not found", "pdf", "application/json", `{"error":{"code":"not_found"}}`, "HTTP 404", 404},
		{"unexpected JSON", "pdf", "application/json", `{"data":{}}`, "content type", 200},
		{"unexpected text", "pdf", "text/plain", "not a PDF", "content type", 200},
		{"empty 204", "pdf", "application/pdf", "", "not validated", 204},
		{"empty 200", "pdf", "application/pdf", "", "not validated", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testAPI(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			out, err := execute(t, "download-transcript", "42", "ar", tc.format, "-o", "download")
			if tc.errorText == "" {
				if err != nil || out != tc.body {
					t.Fatalf("output=%q error=%v", out, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.errorText) || out != "" {
				t.Fatalf("failed download wrote output=%q error=%v", out, err)
			}
		})
	}
}

func TestDownloadsCannotBypassValidation(t *testing.T) {
	for _, flags := range [][]string{
		{"-S"}, {"-vS"}, {"--rsh-silent"},
		{"--rsh-print", "h"}, {"--rsh-print", "hb"}, {"--rsh-headers"},
		{"-f", ".body"},
		{"-h", "--help=false", "-S"}, {"--help-all", "--help-all=false", "-S"},
	} {
		for _, pending := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/pending=%t", strings.Join(flags, " "), pending), func(t *testing.T) {
				testAPI(t, func(w http.ResponseWriter, r *http.Request) {
					if pending {
						w.WriteHeader(http.StatusAccepted)
					}
					fmt.Fprint(w, `{"status":"preparing"}`)
				})
				args := append([]string{"download-transcript", "42", "ar", "pdf", "-o", "download"}, flags...)
				out, err := execute(t, args...)
				if err == nil || out != "" {
					t.Fatalf("unchecked download: output=%q error=%v", out, err)
				}
			})
		}
	}
}

func TestDownloadOutputOptions(t *testing.T) {
	const body = "%PDF-1.7\n\x00\xff\n%%EOF\n"
	testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		io.WriteString(w, body)
	})
	for _, tc := range []struct {
		flags []string
		valid bool
	}{
		{[]string{"-S"}, false},
		{[]string{"--rsh-print", "h"}, false},
		{[]string{"-f", ".body"}, false},
		{[]string{"--rsh-print", "hb"}, true},
		{[]string{"-S=false"}, true},
		{[]string{"--table", "-vodownload"}, true},
		{[]string{"-h", "--help=false"}, true},
		{[]string{"--help-all", "--help-all=false"}, true},
	} {
		t.Run(strings.Join(tc.flags, " "), func(t *testing.T) {
			args := append([]string{"download-transcript", "42", "ar", "pdf", "-o", "download"}, tc.flags...)
			out, err := execute(t, args...)
			if tc.valid {
				if err != nil || out != body {
					t.Fatalf("download bytes changed: output=%q error=%v", out, err)
				}
			} else if err == nil || out != "" {
				t.Fatalf("unchecked download: output=%q error=%v", out, err)
			}
		})
	}
	for _, setting := range []struct{ name, value string }{
		{"RSH_FILTER", ".body"}, {"RSH_PRINT", "h"},
	} {
		t.Run(setting.name, func(t *testing.T) {
			t.Setenv(setting.name, setting.value)
			out, err := execute(t, "download-transcript", "42", "ar", "pdf", "-o", "download")
			if err == nil || out != "" {
				t.Fatalf("unchecked download: output=%q error=%v", out, err)
			}
		})
	}
}

func TestHTTPFailuresReturnErrors(t *testing.T) {
	for _, status := range []int{404, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			testAPI(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":{"message":"request failed"}}`)
			})
			out, err := execute(t, "get-medium", "42", "-o", "json")
			if err == nil || !strings.Contains(out, "request failed") {
				t.Fatalf("output=%q error=%v", out, err)
			}
		})
	}
}

func TestSpecRefreshAndOfflineHelp(t *testing.T) {
	server, spec, requests := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"id":42}}`)
	})
	out, err := execute(t, "--help")
	if err != nil || !strings.Contains(out, "get-speaker") || requests.Load() != 1 {
		t.Fatalf("initial discovery: output=%q error=%v requests=%d", out, err, requests.Load())
	}
	spec.Store(strings.Replace(spec.Load().(string), "operationId: getSpeaker", "operationId: getPerson", 1))
	if _, err := execute(t, "get-person", "42"); err != nil {
		t.Fatalf("new command should refresh the remote spec: %v", err)
	}
	if requests.Load() != 2 {
		t.Fatalf("expected one spec refresh, requests=%d", requests.Load())
	}
	server.Close()
	out, err = execute(t, "--help")
	if err != nil || !strings.Contains(out, "get-person") || requests.Load() != 2 {
		t.Fatalf("cached offline help: output=%q error=%v requests=%d", out, err, requests.Load())
	}
}
