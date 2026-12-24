package main

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	restish "github.com/rest-sh/restish/v2"
)

var specSyncEnvMu sync.Mutex

func isRefreshableUnknownFlag(err error) bool {
	if err == nil {
		return false
	}
	name, ok := strings.CutPrefix(err.Error(), "unknown flag: --")
	if !ok {
		return false
	}
	name, _, _ = strings.Cut(name, ";")
	return name != "" && !strings.HasPrefix(name, "rsh-")
}

// Restish caches discovered specs and auto-refreshes only on unknown commands.
// Run promoted-API discovery synchronously against an empty isolated cache dir
// (`__completeNoDesc ""` uses Restish's 3s cancellable discovery context,
// preserves Cache-Control TTLs, never writes restish.json, and lists the
// generated commands so an empty/truncated spec never replaces a working cache).
func refreshSpecCache(target *restish.CLI, args []string) bool {
	if target == nil || target.Paths == nil {
		return false
	}
	destSpecDir := target.Paths.SpecCache()
	if destSpecDir == "" {
		return false
	}
	tempCacheDir, err := os.MkdirTemp("", "faqieh-spec-sync-*")
	if err != nil {
		return false
	}
	defer os.RemoveAll(tempCacheDir)

	syncArgs := buildRefreshArgs(args)

	specSyncEnvMu.Lock()
	defer specSyncEnvMu.Unlock()

	prev, hadPrev := os.LookupEnv("RSH_CACHE_DIR")
	defer func() {
		if hadPrev {
			_ = os.Setenv("RSH_CACHE_DIR", prev)
		} else {
			_ = os.Unsetenv("RSH_CACHE_DIR")
		}
	}()
	_ = os.Setenv("RSH_CACHE_DIR", tempCacheDir)

	syncCLI := newCLI()
	syncCLI.SetSignalHandling(false)
	var out bytes.Buffer
	syncCLI.Stdin = strings.NewReader("")
	syncCLI.Stdout = &out
	syncCLI.Stderr = io.Discard

	if err := syncCLI.Run(syncArgs); err != nil {
		return false
	}
	if !hasGeneratedOperations(out.String()) {
		return false
	}
	return promoteSpecCache(syncCLI.Paths.SpecCache(), destSpecDir)
}

// Preserve invocation-level config and profile selection so refresh fetches
// from the same spec source and caches under the same explicit-config path.
func buildRefreshArgs(args []string) []string {
	var configPath, profileName string
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		switch {
		case strings.HasPrefix(arg, "--rsh-config="):
			configPath = strings.TrimPrefix(arg, "--rsh-config=")
		case arg == "--rsh-config":
			if i+1 < len(args) {
				i++
				if args[i] != "" {
					configPath = args[i]
				}
			}
		case strings.HasPrefix(arg, "--rsh-profile="):
			if value := strings.TrimPrefix(arg, "--rsh-profile="); value != "" {
				profileName = value
			}
		case arg == "--rsh-profile" || arg == "-p":
			if i+1 < len(args) {
				i++
				if args[i] != "" {
					profileName = args[i]
				}
			}
		case strings.HasPrefix(arg, "-p") && len(arg) > 2:
			if value := strings.TrimPrefix(arg, "-p"); value != "" {
				profileName = value
			}
		case nativeFlagTakesValue(arg):
			if i+1 < len(args) {
				i++
			}
		}
	}
	syncArgs := []string{"faqieh"}
	if configPath != "" {
		syncArgs = append(syncArgs, "--rsh-config="+configPath)
	}
	if profileName != "" {
		syncArgs = append(syncArgs, "--rsh-profile="+profileName)
	}
	return append(syncArgs, "__completeNoDesc", "")
}

func hasGeneratedOperations(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ":") || line == "help" || line == "completion" {
			continue
		}
		return true
	}
	return false
}

func isFaqiehSpecCacheFile(name string) bool {
	return name == "faqieh.cbor" || (strings.HasPrefix(name, "project-") && strings.HasSuffix(name, "-faqieh.cbor"))
}

func promoteSpecCache(srcDir, dstDir string) bool {
	promoted := false
	err := filepath.WalkDir(srcDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !isFaqiehSpecCacheFile(entry.Name()) {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dstDir, rel)
		if err := atomicWriteFile(dstPath, data, 0o600); err != nil {
			return err
		}
		promoted = true
		return nil
	})
	return err == nil && promoted
}

func atomicWriteFile(dstPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".faqieh-spec-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
