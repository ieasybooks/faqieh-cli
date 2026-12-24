package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func stripQueryParam(t *testing.T, spec, paramName string) string {
	t.Helper()
	lines := strings.Split(spec, "\n")
	var out []string
	removed := 0
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " ")
		if trimmed == "- name: "+paramName && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "in: query" {
			indent := len(lines[i]) - len(trimmed)
			removed++
			for i+1 < len(lines) {
				next := lines[i+1]
				nextTrimmed := strings.TrimLeft(next, " ")
				if nextTrimmed != "" && len(next)-len(nextTrimmed) <= indent {
					break
				}
				i++
			}
			continue
		}
		out = append(out, lines[i])
	}
	if removed == 0 {
		t.Fatalf("query parameter %q not found in spec", paramName)
	}
	return strings.Join(out, "\n")
}

func loadTestSpec(t *testing.T) string {
	t.Helper()
	source, err := os.ReadFile(env("FAQIEH_TEST_SPEC", "testdata/openapi.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(source)
}

func TestUnknownFlagRefreshesSpec(t *testing.T) {
	t.Run("playlists kind and search kinds refresh cached spec once", func(t *testing.T) {
		_, spec, requests := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/playlists":
				if r.URL.Query().Get("kind") != "course" {
					t.Errorf("expected kind=course, got %s", r.URL)
				}
				fmt.Fprint(w, `{"data":[{"id":9007199254740993,"kind":"course"}]}`)
			case "/api/v1/search":
				if r.URL.Query().Get("kinds[]") != "course" {
					t.Errorf("expected kinds[]=course, got %s", r.URL)
				}
				fmt.Fprint(w, `{"query":"العلم","data":{"playlists":{"results":[{"id":9007199254740993}],"next_page":null}}}`)
			default:
				fmt.Fprint(w, `{"data":[]}`)
			}
		})
		fullSpec := spec.Load().(string)
		staleSpec := stripQueryParam(t, stripQueryParam(t, fullSpec, "kind"), "kinds[]")
		spec.Store(staleSpec)

		if _, err := execute(t, "--help"); err != nil || requests.Load() != 1 {
			t.Fatalf("seed cache: requests=%d error=%v", requests.Load(), err)
		}
		spec.Store(fullSpec)

		out, errOut, err := runWithBuffers("list-playlists", "--kind", "course")
		if err != nil || !strings.Contains(out, "9007199254740993") || errOut != "" || requests.Load() != 2 {
			t.Fatalf("list-playlists after refresh: requests=%d stdout=%q stderr=%q error=%v", requests.Load(), out, errOut, err)
		}
		out, errOut, err = runWithBuffers("search", "العلم", "--kinds", "course")
		if err != nil || !strings.Contains(out, "9007199254740993") || errOut != "" || requests.Load() != 2 {
			t.Fatalf("search with refreshed cache: requests=%d stdout=%q stderr=%q error=%v", requests.Load(), out, errOut, err)
		}
		entries, err := os.ReadDir(os.Getenv("RSH_CONFIG_DIR"))
		if err != nil || len(entries) != 0 {
			t.Fatalf("refresh wrote unexpected config files: entries=%v error=%v", entries, err)
		}
	})

	t.Run("help and download paths refresh on unknown flag", func(t *testing.T) {
		_, spec, requests := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, "العلم\n")
		})
		fullSpec := spec.Load().(string)
		staleSpec := stripQueryParam(t, fullSpec, "kind")
		spec.Store(staleSpec)
		if _, err := execute(t, "--help"); err != nil || requests.Load() != 1 {
			t.Fatalf("seed cache: requests=%d error=%v", requests.Load(), err)
		}
		spec.Store(fullSpec)

		out, errOut, err := runWithBuffers("list-playlists", "--kind", "course", "--help")
		if err != nil || !strings.Contains(out, "--kind") || errOut != "" || requests.Load() != 2 {
			t.Fatalf("help after refresh: requests=%d stdout=%q stderr=%q error=%v", requests.Load(), out, errOut, err)
		}

		// Re-seed stale cache and verify `--kind --help` refreshes then returns missing-value error.
		t.Setenv("RSH_CACHE_DIR", t.TempDir())
		requests.Store(0)
		spec.Store(staleSpec)
		if _, err := execute(t, "--help"); err != nil || requests.Load() != 1 {
			t.Fatalf("re-seed cache: requests=%d error=%v", requests.Load(), err)
		}
		spec.Store(fullSpec)
		out, errOut, err = runWithBuffers("list-playlists", "--kind", "--help")
		if err == nil || !strings.Contains(err.Error(), "requires a value") || out != "" || errOut != "" || requests.Load() != 2 {
			t.Fatalf("missing-value help after refresh: requests=%d stdout=%q stderr=%q error=%v", requests.Load(), out, errOut, err)
		}

		// Download command gaining a new query flag refreshes and still validates bytes.
		t.Setenv("RSH_CACHE_DIR", t.TempDir())
		requests.Store(0)
		spec.Store(fullSpec)
		if _, err := execute(t, "--help"); err != nil || requests.Load() != 1 {
			t.Fatalf("seed download cache: requests=%d error=%v", requests.Load(), err)
		}
		withExtraFlag := strings.Replace(fullSpec,
			"        - $ref: \"#/components/parameters/Language\"\n        - name: format",
			"        - $ref: \"#/components/parameters/Language\"\n        - name: extra_flag\n          in: query\n          schema: { type: string }\n        - name: format",
			1)
		if withExtraFlag == fullSpec {
			t.Fatal("failed to inject extra_flag into downloadTranscript")
		}
		spec.Store(withExtraFlag)
		out, errOut, err = runWithBuffers("download-transcript", "42", "ar", "txt", "-o", "download", "--extra-flag", "1")
		if err != nil || out != "العلم\n" || errOut != "" || requests.Load() != 2 {
			t.Fatalf("download after refresh: requests=%d stdout=%q stderr=%q error=%v", requests.Load(), out, errOut, err)
		}
	})

	t.Run("typo guards, truncated spec rejection, and offline fallback", func(t *testing.T) {
		server, spec, requests := testAPI(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("unexpected API request: %s", r.URL)
		})
		fullSpec := spec.Load().(string)
		if _, err := execute(t, "--help"); err != nil || requests.Load() != 1 {
			t.Fatalf("seed cache: requests=%d error=%v", requests.Load(), err)
		}

		// Unknown shorthand and --rsh-* flags must never trigger a spec refresh.
		for _, flag := range []string{"-Z", "--rsh-nope"} {
			out, errOut, err := runWithBuffers("list-playlists", flag)
			if err == nil || out != "" || errOut != "" || requests.Load() != 1 {
				t.Fatalf("flag %s refreshed unexpectedly: requests=%d stdout=%q stderr=%q error=%v", flag, requests.Load(), out, errOut, err)
			}
		}

		// Genuine unknown long flags (including misspelled friendly flags) refresh at most once.
		for i, flag := range []string{"--does-not-exist", "--tabl"} {
			out, errOut, err := runWithBuffers("list-playlists", flag)
			wantRequests := int32(2 + i)
			if err == nil || !strings.Contains(err.Error(), "unknown flag: "+flag) || out != "" || errOut != "" || requests.Load() != wantRequests {
				t.Fatalf("flag %s: requests=%d (want %d) stdout=%q stderr=%q error=%v", flag, requests.Load(), wantRequests, out, errOut, err)
			}
		}

		// A truncated spec (zero operations or missing the requested operation)
		// must never replace a working cache.
		pathsIdx := strings.Index(fullSpec, "\npaths:")
		playlistsIdx := strings.Index(fullSpec, "\n  /playlists:")
		if pathsIdx < 0 || playlistsIdx < 0 {
			t.Fatal("failed to locate paths: or /playlists: in spec")
		}
		for _, tc := range []struct {
			name, truncated string
		}{
			{"zero operations", fullSpec[:pathsIdx] + "\n"},
			{"partial operations missing playlists", fullSpec[:playlistsIdx] + "\n"},
		} {
			before := requests.Load()
			spec.Store(tc.truncated)
			out, errOut, err := runWithBuffers("list-playlists", "--tabl")
			if err == nil || !strings.Contains(err.Error(), "unknown flag: --tabl") || out != "" || errOut != "" || requests.Load() != before+1 {
				t.Fatalf("%s refresh: requests=%d (want %d) stdout=%q stderr=%q error=%v", tc.name, requests.Load(), before+1, out, errOut, err)
			}
		}

		// Offline server fails cleanly and preserves cached spec (proving truncated
		// refresh did not wipe existing commands).
		server.Close()
		out, errOut, err := runWithBuffers("list-playlists", "--still-unknown")
		if err == nil || !strings.Contains(err.Error(), "unknown flag: --still-unknown") || out != "" || errOut != "" {
			t.Fatalf("offline unknown flag: stdout=%q stderr=%q error=%v", out, errOut, err)
		}
		helpOut, err := execute(t, "list-playlists", "--help")
		if err != nil || !strings.Contains(helpOut, "--kind") {
			t.Fatalf("cached spec lost after truncated/offline refresh failure: output=%q error=%v", helpOut, err)
		}
	})

	t.Run("explicit --rsh-config and -p profile refresh their selected cache", func(t *testing.T) {
		fullSpec := loadTestSpec(t)
		staleSpec := stripQueryParam(t, fullSpec, "kind")
		var customSpec atomic.Value
		customSpec.Store(staleSpec)
		var customSpecRequests, defaultSpecRequests atomic.Int32

		defaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defaultSpecRequests.Add(1)
			http.Error(w, "default server must not be contacted", http.StatusInternalServerError)
		}))
		t.Cleanup(defaultSrv.Close)

		customSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Profile") != "staging" {
				http.Error(w, "missing staging profile header", http.StatusForbidden)
				return
			}
			switch r.URL.Path {
			case "/staging-openapi.yml":
				customSpecRequests.Add(1)
				w.Header().Set("Content-Type", "application/yaml")
				w.Header().Set("Cache-Control", "public, max-age=3600")
				fmt.Fprint(w, customSpec.Load().(string))
			case "/api/v1/playlists":
				if r.URL.Query().Get("kind") != "course" {
					t.Errorf("unexpected staging request: %s", r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"data":[{"id":77,"kind":"course"}]}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(customSrv.Close)

		cfgDir := t.TempDir()
		cfgPath := filepath.Join(cfgDir, "custom.json")
		cfgJSON := fmt.Sprintf(`{
			"apis": {
				"faqieh": {
					"base_url": %q,
					"spec_url": %q,
					"profiles": {
						"staging": {
							"base_url": %q,
							"headers": ["X-Profile: staging"]
						}
					}
				}
			}
		}`, defaultSrv.URL+"/wrong", customSrv.URL+"/staging-openapi.yml", customSrv.URL+"/api/v1")
		if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
			t.Fatal(err)
		}

		scrubRestishEnv(t)
		defaultCache := t.TempDir()
		t.Setenv("RSH_CONFIG_DIR", t.TempDir())
		t.Setenv("XDG_CACHE_HOME", defaultCache)
		t.Setenv("FAQIEH_BASE_URL", defaultSrv.URL+"/api/v1")
		t.Setenv("FAQIEH_SPEC_URL", defaultSrv.URL+"/openapi.yml")

		// Seed explicit-config cache with staleSpec (no RSH_CACHE_DIR, so Restish
		// stores it under <cfgDir>/cache/specs/configs/<hash>/faqieh.cbor).
		for _, profileFlag := range [][]string{{"-p", "staging"}, {"-p=staging"}, {"-pstaging"}} {
			customSpecRequests.Store(0)
			if err := os.RemoveAll(filepath.Join(cfgDir, "cache")); err != nil {
				t.Fatal(err)
			}
			customSpec.Store(staleSpec)
			if _, err := execute(t, "--rsh-config", cfgPath, "-p", "staging", "--help"); err != nil {
				t.Fatalf("seed explicit config cache (%v): %v", profileFlag, err)
			}
			customSpec.Store(fullSpec)

			runArgs := append([]string{"--rsh-config", cfgPath}, append(profileFlag, "list-playlists", "--kind", "course")...)
			out, errOut, err := runWithBuffers(runArgs...)
			if err != nil || !strings.Contains(out, `"id": 77`) || errOut != "" {
				t.Fatalf("explicit config/profile refresh (%v) failed: stdout=%q stderr=%q error=%v", profileFlag, out, errOut, err)
			}
			if defaultSpecRequests.Load() != 0 || customSpecRequests.Load() != 2 {
				t.Fatalf("unexpected spec requests (%v): default=%d custom=%d", profileFlag, defaultSpecRequests.Load(), customSpecRequests.Load())
			}
		}
		if entries, err := os.ReadDir(defaultCache); err != nil || len(entries) != 0 {
			t.Fatalf("explicit config refresh polluted default cache: entries=%v error=%v", entries, err)
		}
	})

	t.Run("trusted project config promotes project-scoped spec cache", func(t *testing.T) {
		fullSpec := loadTestSpec(t)
		staleSpec := stripQueryParam(t, fullSpec, "kind")
		var spec atomic.Value
		spec.Store(staleSpec)
		var specRequests atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/project-openapi.yml" {
				specRequests.Add(1)
				w.Header().Set("Content-Type", "application/yaml")
				w.Header().Set("Cache-Control", "public, max-age=3600")
				fmt.Fprint(w, spec.Load().(string))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"id":88,"kind":"course"}]}`)
		}))
		t.Cleanup(server.Close)

		projectDir := t.TempDir()
		projectCfgPath := filepath.Join(projectDir, ".restish.json")
		projectJSON := fmt.Sprintf(`{"apis":{"faqieh":{"base_url":%q,"spec_url":%q}}}`, server.URL+"/api/v1", server.URL+"/project-openapi.yml")
		if err := os.WriteFile(projectCfgPath, []byte(projectJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		canonicalProjectPath, err := filepath.EvalSymlinks(projectCfgPath)
		if err != nil {
			canonicalProjectPath = projectCfgPath
		}
		sum := sha256.Sum256([]byte(projectJSON))
		trustDoc, err := json.Marshal(map[string]any{
			"projects": map[string]any{
				canonicalProjectPath: map[string]string{"sha256": hex.EncodeToString(sum[:])},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		configDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(configDir, "project-trust.json"), trustDoc, 0o600); err != nil {
			t.Fatal(err)
		}

		scrubRestishEnv(t)
		t.Setenv("RSH_CONFIG_DIR", configDir)
		t.Setenv("RSH_CACHE_DIR", t.TempDir())
		t.Setenv("FAQIEH_BASE_URL", "http://127.0.0.1:1/unused")
		t.Setenv("FAQIEH_SPEC_URL", "http://127.0.0.1:1/unused")

		origWD, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(projectDir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(origWD) })

		if _, err := execute(t, "--help"); err != nil || specRequests.Load() != 1 {
			t.Fatalf("seed project cache: requests=%d error=%v", specRequests.Load(), err)
		}
		spec.Store(fullSpec)

		out, errOut, err := runWithBuffers("list-playlists", "--kind", "course")
		if err != nil || !strings.Contains(out, `"id": 88`) || errOut != "" || specRequests.Load() != 2 {
			t.Fatalf("trusted project refresh failed: requests=%d stdout=%q stderr=%q error=%v", specRequests.Load(), out, errOut, err)
		}
	})

	t.Run("stalled spec server cancels at Restish deadline and leaves no temp dirs", func(t *testing.T) {
		baseSpec := loadTestSpec(t)
		var stall atomic.Bool
		canceled := make(chan struct{})

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/openapi.yml" {
				if stall.CompareAndSwap(true, false) {
					select {
					case <-r.Context().Done():
						close(canceled)
					case <-time.After(10 * time.Second):
					}
					return
				}
				w.Header().Set("Content-Type", "application/yaml")
				w.Header().Set("Cache-Control", "public, max-age=3600")
				fmt.Fprint(w, baseSpec)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[]}`)
		}))
		t.Cleanup(server.Close)

		scrubRestishEnv(t)
		t.Setenv("RSH_CONFIG_DIR", t.TempDir())
		t.Setenv("RSH_CACHE_DIR", t.TempDir())
		t.Setenv("FAQIEH_BASE_URL", server.URL+"/api/v1")
		t.Setenv("FAQIEH_SPEC_URL", server.URL+"/openapi.yml")

		if _, err := execute(t, "--help"); err != nil {
			t.Fatalf("seed cache: %v", err)
		}

		syncTmp := t.TempDir()
		t.Setenv("TMPDIR", syncTmp)
		t.Setenv("TMP", syncTmp)
		t.Setenv("TEMP", syncTmp)

		stall.Store(true)
		start := time.Now()
		_, errOut, err := runWithBuffers("list-playlists", "--does-not-exist")
		elapsed := time.Since(start)
		if err == nil || !strings.Contains(err.Error(), "unknown flag: --does-not-exist") || errOut != "" {
			t.Fatalf("expected clean unknown flag error, got stderr=%q error=%v", errOut, err)
		}
		if elapsed > 6*time.Second {
			t.Fatalf("expected Restish 3s context cancellation, took %v", elapsed)
		}
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("stalled spec request was not canceled by Restish discovery timeout")
		}
		// Cleanup must already be finished synchronously before return (no leak on os.Exit).
		if entries, readErr := os.ReadDir(syncTmp); readErr != nil || len(entries) != 0 {
			t.Fatalf("temp dir leaked after stalled refresh: entries=%v error=%v", entries, readErr)
		}

		server.Close()
		helpOut, err := execute(t, "list-playlists", "--help")
		if err != nil || !strings.Contains(helpOut, "--kind") {
			t.Fatalf("cached spec lost after stalled refresh: output=%q error=%v", helpOut, err)
		}
	})
}
