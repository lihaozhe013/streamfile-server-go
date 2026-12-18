package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

func tempHome(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func noBundledEnvironment(home string) *PublicSourceEnvironment {
	return &PublicSourceEnvironment{EntryDir: filepath.Join(home, "missing-entry"), Embedded: false}
}

func loadWithHome(t *testing.T, home string) model.RuntimeConfig {
	t.Helper()
	runtime, err := LoadRuntimeConfig(LoadOptions{
		HomeDir:      home,
		PublicSource: noBundledEnvironment(home),
	})
	if err != nil {
		t.Fatalf("LoadRuntimeConfig failed: %v", err)
	}
	return runtime
}

func writeFile(t *testing.T, target, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testPathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestGeneratesDefaultConfigAndRuntimeDirectories(t *testing.T) {
	home := tempHome(t)
	runtime := loadWithHome(t, home)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	dataRoot := filepath.Join(home, ".local", "stream-file-server")

	if runtime.ConfigPath != configPath {
		t.Fatalf("ConfigPath = %q, want %q", runtime.ConfigPath, configPath)
	}
	if runtime.Server.Port != 3000 {
		t.Fatalf("port = %d, want 3000", runtime.Server.Port)
	}
	wantFeatures := model.Features{Upload: true, PrivateFiles: true, HomePage: true, PublicTrafficLimits: false}
	if runtime.Features != wantFeatures {
		t.Fatalf("features = %+v, want %+v", runtime.Features, wantFeatures)
	}
	if runtime.Paths.DataRoot != dataRoot {
		t.Fatalf("DataRoot = %q, want %q", runtime.Paths.DataRoot, dataRoot)
	}
	if runtime.Paths.PublicDir != filepath.Join(dataRoot, "public") || runtime.Paths.PublicEmbedded {
		t.Fatalf("unexpected public source: %+v", runtime.Paths)
	}
	if runtime.Paths.FilesDir != filepath.Join(dataRoot, "files") {
		t.Fatalf("FilesDir = %q", runtime.Paths.FilesDir)
	}
	contents, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`directories:\r?\n  public: "~/.local/stream-file-server/public"`).Match(contents) {
		t.Fatalf("default config template missing expected public directory: %s", contents)
	}

	if err := EnsureRuntimeDirectories(runtime); err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{runtime.Paths.FilesDir, runtime.Paths.IncomingDir, runtime.Paths.PrivateDir} {
		if !testPathExists(directory) {
			t.Fatalf("runtime directory %q was not created", directory)
		}
	}
	logContents, err := os.ReadFile(filepath.Join(dataRoot, "debug.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logContents), "[backend_config] Generated config.yaml") {
		t.Fatalf("debug.log missing config generation entry: %s", logContents)
	}
}

func TestHonorsExplicitConfigPath(t *testing.T) {
	home := tempHome(t)
	runtimeDir := filepath.Join(home, "runtime")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(runtimeDir, "custom-config.yaml")
	runtime, err := LoadRuntimeConfig(LoadOptions{
		HomeDir:      home,
		ConfigPath:   configPath,
		PublicSource: noBundledEnvironment(home),
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.ConfigPath != configPath || !testPathExists(configPath) {
		t.Fatalf("explicit config path was not honored: %+v", runtime)
	}
	if testPathExists(filepath.Join(home, ".config", "stream-file-server", "config.yaml")) {
		t.Fatal("default config path should not be created when explicit path is used")
	}
}

func TestExpandsHomeAndRelativeDirectories(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	absolutePrivate := filepath.Join(home, "absolute-private")
	writeFile(t, configPath, `server:
  host: "127.0.0.1"
  port: 4310

directories:
  public: "~/custom-public"
  upload: "files"
  incoming: "files/incoming"
  private: `+quote(absolutePrivate)+`
`)
	runtime := loadWithHome(t, home)
	dataRoot := filepath.Join(home, ".local", "stream-file-server")
	if runtime.Server.Port != 4310 {
		t.Fatalf("port = %d", runtime.Server.Port)
	}
	wantFeatures := model.Features{Upload: true, PrivateFiles: true, HomePage: true, PublicTrafficLimits: false}
	if runtime.Features != wantFeatures {
		t.Fatalf("features = %+v", runtime.Features)
	}
	if runtime.Paths.PublicDir != filepath.Join(home, "custom-public") {
		t.Fatalf("PublicDir = %q", runtime.Paths.PublicDir)
	}
	if runtime.Paths.FilesDir != filepath.Join(dataRoot, "files") ||
		runtime.Paths.IncomingDir != filepath.Join(dataRoot, "files", "incoming") ||
		runtime.Paths.PrivateDir != absolutePrivate {
		t.Fatalf("unexpected paths: %+v", runtime.Paths)
	}
}

func quote(value string) string {
	return `"` + strings.ReplaceAll(value, `\`, `\\`) + `"`
}

func TestUsesExistingPublicDirectoryFromDisk(t *testing.T) {
	home := tempHome(t)
	publicDir := filepath.Join(home, ".local", "stream-file-server", "public")
	writeFile(t, filepath.Join(publicDir, "index.html"), "<!doctype html><title>SPA</title>")
	runtime := loadWithHome(t, home)
	if runtime.Paths.PublicDir != publicDir || runtime.Paths.PublicEmbedded {
		t.Fatalf("unexpected public source: %+v", runtime.Paths)
	}
	if runtime.Paths.SpaShellPath != filepath.Join(publicDir, "index.html") {
		t.Fatalf("SpaShellPath = %q", runtime.Paths.SpaShellPath)
	}
}

func TestSkipsDevStubDirectoriesInFavorOfBundledAssets(t *testing.T) {
	home := tempHome(t)
	entryDir := filepath.Join(home, "bundled")
	bundledPublic := filepath.Join(entryDir, "public")
	writeFile(t, filepath.Join(bundledPublic, "index.html"), "<!doctype html><title>Bundled</title>")
	stubDir := filepath.Join(home, ".local", "stream-file-server", "public")
	writeFile(t, filepath.Join(stubDir, "index.html"), "<!doctype html><title>Stub</title>")
	writeFile(t, filepath.Join(stubDir, DevStubMarkerFilename), "created by dev\n")

	runtime, err := LoadRuntimeConfig(LoadOptions{
		HomeDir:      home,
		PublicSource: &PublicSourceEnvironment{EntryDir: entryDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Paths.PublicDir != bundledPublic || runtime.Paths.PublicEmbedded {
		t.Fatalf("unexpected public source: %+v", runtime.Paths)
	}
}

func TestKeepsDevStubDirectoryWhenNoBundledSourceExists(t *testing.T) {
	home := tempHome(t)
	stubDir := filepath.Join(home, ".local", "stream-file-server", "public")
	writeFile(t, filepath.Join(stubDir, "index.html"), "<!doctype html><title>Stub</title>")
	writeFile(t, filepath.Join(stubDir, DevStubMarkerFilename), "created by dev\n")
	runtime := loadWithHome(t, home)
	if runtime.Paths.PublicDir != stubDir || runtime.Paths.PublicEmbedded {
		t.Fatalf("unexpected public source: %+v", runtime.Paths)
	}
}

func TestPrefersEmbeddedAssetsInStandaloneBuilds(t *testing.T) {
	home := tempHome(t)
	stubDir := filepath.Join(home, ".local", "stream-file-server", "public")
	writeFile(t, filepath.Join(stubDir, "index.html"), "<!doctype html><title>Stub</title>")
	writeFile(t, filepath.Join(stubDir, DevStubMarkerFilename), "created by dev\n")
	entryDir := filepath.Join(home, "entry")
	runtime, err := LoadRuntimeConfig(LoadOptions{
		HomeDir:      home,
		PublicSource: &PublicSourceEnvironment{EntryDir: entryDir, Embedded: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Paths.PublicDir != filepath.Join(entryDir, "public") || !runtime.Paths.PublicEmbedded {
		t.Fatalf("unexpected public source: %+v", runtime.Paths)
	}
}

func TestSkipsOverrideDirectoriesWithoutIndex(t *testing.T) {
	home := tempHome(t)
	entryDir := filepath.Join(home, "bundled")
	bundledPublic := filepath.Join(entryDir, "public")
	writeFile(t, filepath.Join(bundledPublic, "index.html"), "<!doctype html><title>Bundled</title>")
	partialDir := filepath.Join(home, ".local", "stream-file-server", "public")
	writeFile(t, filepath.Join(partialDir, "style.css"), "body {}")
	runtime, err := LoadRuntimeConfig(LoadOptions{
		HomeDir:      home,
		PublicSource: &PublicSourceEnvironment{EntryDir: entryDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Paths.PublicDir != bundledPublic {
		t.Fatalf("PublicDir = %q, want %q", runtime.Paths.PublicDir, bundledPublic)
	}
}

func TestDefaultsMissingPublicDirectory(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	writeFile(t, configPath, `server:
  host: "0.0.0.0"
  port: 3000

directories:
  upload: "files"
  incoming: "files/incoming"
  private: "files/private-files"
`)
	runtime := loadWithHome(t, home)
	if runtime.Paths.PublicDir != filepath.Join(home, ".local", "stream-file-server", "public") {
		t.Fatalf("PublicDir = %q", runtime.Paths.PublicDir)
	}
}

func TestDoesNotOverwriteExistingConfig(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	config := `server:
  host: "127.0.0.1"
  port: 4310

directories:
  public: "~/custom-public"
  upload: "shared-files"
  incoming: "shared-files/incoming"
  private: "shared-files/private-files"
`
	writeFile(t, configPath, config)
	runtime := loadWithHome(t, home)
	if runtime.Server.Host != "127.0.0.1" || runtime.Server.Port != 4310 {
		t.Fatalf("unexpected server config: %+v", runtime.Server)
	}
	contents, _ := os.ReadFile(configPath)
	if string(contents) != config {
		t.Fatal("existing config was modified")
	}
	if testPathExists(filepath.Join(runtime.Paths.DataRoot, "debug.log")) {
		t.Fatal("reading an existing config should not write debug.log")
	}
}

func TestLoadsIndependentFeatureFlagsWithoutRewriting(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	config := `server:
  host: "127.0.0.1"
  port: 3000
features:
  upload: false
  privateFiles: false
directories:
  upload: "files"
  incoming: "files/incoming"
  private: "files/private-files"
`
	writeFile(t, configPath, config)
	runtime := loadWithHome(t, home)
	want := model.Features{Upload: false, PrivateFiles: false, HomePage: true, PublicTrafficLimits: false}
	if runtime.Features != want {
		t.Fatalf("features = %+v, want %+v", runtime.Features, want)
	}
	contents, _ := os.ReadFile(configPath)
	if string(contents) != config {
		t.Fatal("config was rewritten")
	}
	writeFile(t, configPath, strings.Replace(config, "  upload: false\n  privateFiles: false", "  homePage: false", 1))
	runtime = loadWithHome(t, home)
	want = model.Features{Upload: true, PrivateFiles: true, HomePage: false, PublicTrafficLimits: false}
	if runtime.Features != want {
		t.Fatalf("features = %+v, want %+v", runtime.Features, want)
	}
}

func TestRejectsNonBooleanFeatureFlags(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	base := `server:
  host: "127.0.0.1"
  port: 3000
directories:
  upload: "files"
  incoming: "files/incoming"
  private: "files/private-files"
`
	for _, field := range []string{"upload", "privateFiles", "homePage", "publicTrafficLimits"} {
		writeFile(t, configPath, base+"features:\n  "+field+": \"false\"\n")
		_, err := LoadRuntimeConfig(LoadOptions{HomeDir: home, PublicSource: noBundledEnvironment(home)})
		if err == nil || !strings.Contains(err.Error(), "features."+field) {
			t.Fatalf("field %s: err = %v", field, err)
		}
	}
	writeFile(t, configPath, base+"features: null\n")
	_, err := LoadRuntimeConfig(LoadOptions{HomeDir: home, PublicSource: noBundledEnvironment(home)})
	if err == nil || !regexp.MustCompile(`Invalid config field: features$`).MatchString(err.Error()) {
		t.Fatalf("features null: err = %v", err)
	}
}

func TestEnablesPublicTrafficLimitsOnlyWhenConfigured(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	writeFile(t, configPath, `server:
  host: "127.0.0.1"
  port: 3000
features:
  publicTrafficLimits: true
directories:
  upload: "files"
  incoming: "files/incoming"
  private: "files/private-files"
`)
	runtime := loadWithHome(t, home)
	if !runtime.Features.PublicTrafficLimits || !runtime.Features.Upload {
		t.Fatalf("unexpected features: %+v", runtime.Features)
	}
}

func TestPreservesInvalidExistingConfig(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	invalid := "server: []\n"
	writeFile(t, configPath, invalid)
	_, err := LoadRuntimeConfig(LoadOptions{HomeDir: home, PublicSource: noBundledEnvironment(home)})
	if err == nil || !strings.Contains(err.Error(), "Invalid config: server and directories are required") {
		t.Fatalf("err = %v", err)
	}
	contents, _ := os.ReadFile(configPath)
	if string(contents) != invalid {
		t.Fatal("invalid config was modified")
	}
}

func TestRejectsNonStringPublicDirectory(t *testing.T) {
	home := tempHome(t)
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	writeFile(t, configPath, `server:
  host: "0.0.0.0"
  port: 3000

directories:
  public: 123
  upload: "files"
  incoming: "files/incoming"
  private: "files/private-files"
`)
	_, err := LoadRuntimeConfig(LoadOptions{HomeDir: home, PublicSource: noBundledEnvironment(home)})
	if err == nil || !strings.Contains(err.Error(), "Invalid config field: directories.public") {
		t.Fatalf("err = %v", err)
	}
}

func TestHandlesConcurrentFirstStartConfigGeneration(t *testing.T) {
	home := tempHome(t)
	var waitGroup sync.WaitGroup
	errorsChannel := make(chan error, 2)
	for index := 0; index < 2; index++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			_, err := LoadRuntimeConfig(LoadOptions{HomeDir: home, PublicSource: noBundledEnvironment(home)})
			errorsChannel <- err
		}()
	}
	waitGroup.Wait()
	close(errorsChannel)
	for err := range errorsChannel {
		if err != nil {
			t.Fatalf("concurrent load failed: %v", err)
		}
	}
	configPath := filepath.Join(home, ".config", "stream-file-server", "config.yaml")
	contents, err := os.ReadFile(configPath)
	if err != nil || len(contents) == 0 {
		t.Fatalf("config file missing or empty: %v", err)
	}
}
