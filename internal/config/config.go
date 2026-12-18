package config

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lihaozhe013/streamfile-server-go/internal/logging"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
	"gopkg.in/yaml.v3"
)

const (
	AppDirectoryName      = "stream-file-server"
	DevStubMarkerFilename = ".streamfile-dev-stub"
)

//go:embed default.yaml
var defaultConfigTemplate string

type LoadOptions struct {
	HomeDir      string
	ConfigPath   string
	PublicSource *PublicSourceEnvironment
}

// PublicSourceEnvironment describes the packaged SPA source available to this
// process. Tests inject it to isolate public asset resolution.
type PublicSourceEnvironment struct {
	EntryDir string
	Embedded bool
}

func DefaultPublicSourceEnvironment() PublicSourceEnvironment {
	entryDir := "."
	if executable, err := os.Executable(); err == nil {
		entryDir = filepath.Dir(executable)
	}
	return PublicSourceEnvironment{EntryDir: entryDir}
}

func isRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	return record, ok
}

func readString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("Invalid config field: %s", field)
	}
	return text, nil
}

func readPort(value any) (int, error) {
	var port int64
	switch number := value.(type) {
	case int:
		port = int64(number)
	case int64:
		port = number
	case uint64:
		if number > math.MaxInt64 {
			return 0, errors.New("Invalid config field: server.port")
		}
		port = int64(number)
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number {
			return 0, errors.New("Invalid config field: server.port")
		}
		port = int64(number)
	default:
		return 0, errors.New("Invalid config field: server.port")
	}
	if port < 1 || port > 65535 {
		return 0, errors.New("Invalid config field: server.port")
	}
	return int(port), nil
}

func defaultFeatures() model.Features {
	return model.Features{
		Upload:              true,
		PrivateFiles:        true,
		HomePage:            true,
		PublicTrafficLimits: false,
	}
}

func readFeatures(value any, present bool) (model.Features, error) {
	if !present {
		return defaultFeatures(), nil
	}
	record, ok := isRecord(value)
	if !ok {
		return model.Features{}, errors.New("Invalid config field: features")
	}
	readFlag := func(name string, defaultValue bool) (bool, error) {
		flag, exists := record[name]
		if !exists {
			return defaultValue, nil
		}
		value, ok := flag.(bool)
		if !ok {
			return false, fmt.Errorf("Invalid config field: features.%s", name)
		}
		return value, nil
	}
	upload, err := readFlag("upload", true)
	if err != nil {
		return model.Features{}, err
	}
	privateFiles, err := readFlag("privateFiles", true)
	if err != nil {
		return model.Features{}, err
	}
	homePage, err := readFlag("homePage", true)
	if err != nil {
		return model.Features{}, err
	}
	publicTrafficLimits, err := readFlag("publicTrafficLimits", false)
	if err != nil {
		return model.Features{}, err
	}
	return model.Features{
		Upload:              upload,
		PrivateFiles:        privateFiles,
		HomePage:            homePage,
		PublicTrafficLimits: publicTrafficLimits,
	}, nil
}

func readOptionalDirectory(value any, present bool) (*string, error) {
	if !present || value == nil {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, errors.New("Invalid config field: directories.public")
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	return &text, nil
}

func parseConfig(value any) (model.Config, error) {
	root, ok := isRecord(value)
	if !ok {
		return model.Config{}, errors.New("Invalid config: expected an object")
	}
	serverRecord, serverOK := isRecord(root["server"])
	directoriesRecord, directoriesOK := isRecord(root["directories"])
	if !serverOK || !directoriesOK {
		return model.Config{}, errors.New("Invalid config: server and directories are required")
	}

	host, err := readString(serverRecord["host"], "server.host")
	if err != nil {
		return model.Config{}, err
	}
	port, err := readPort(serverRecord["port"])
	if err != nil {
		return model.Config{}, err
	}
	featuresValue, featuresPresent := root["features"]
	features, err := readFeatures(featuresValue, featuresPresent)
	if err != nil {
		return model.Config{}, err
	}
	publicValue, publicPresent := directoriesRecord["public"]
	public, err := readOptionalDirectory(publicValue, publicPresent)
	if err != nil {
		return model.Config{}, err
	}
	uploadValue, err := readString(directoriesRecord["upload"], "directories.upload")
	if err != nil {
		return model.Config{}, err
	}
	incomingValue, err := readString(directoriesRecord["incoming"], "directories.incoming")
	if err != nil {
		return model.Config{}, err
	}
	privateValue, err := readString(directoriesRecord["private"], "directories.private")
	if err != nil {
		return model.Config{}, err
	}

	return model.Config{
		Server:   model.ServerConfig{Host: host, Port: port},
		Features: features,
		Directories: model.Directories{
			Public:   public,
			Upload:   uploadValue,
			Incoming: incomingValue,
			Private:  privateValue,
		},
	}, nil
}

func expandHomePath(value, home string) string {
	if value == "~" {
		return home
	}
	if strings.HasPrefix(value, "~/") || strings.HasPrefix(value, "~\\") {
		return filepath.Join(home, value[2:])
	}
	return value
}

func resolveConfiguredDirectory(value, home, dataRoot string) string {
	expanded := expandHomePath(value, home)
	if filepath.IsAbs(expanded) {
		return filepath.Clean(expanded)
	}
	absolute, err := filepath.Abs(filepath.Join(dataRoot, filepath.FromSlash(expanded)))
	if err != nil {
		return filepath.Clean(filepath.Join(dataRoot, expanded))
	}
	return absolute
}

func resolveHomeDirectory(explicitHomeDir string) (string, error) {
	home := strings.TrimSpace(explicitHomeDir)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil || home == "" {
			return "", errors.New("Unable to determine the home directory for config resolution")
		}
	}
	absolute, err := filepath.Abs(home)
	if err != nil {
		return "", err
	}
	return absolute, nil
}

func pathExists(candidate string) bool {
	_, err := os.Stat(candidate)
	return err == nil
}

func isUsableOverrideDirectory(publicDir string) bool {
	return pathExists(filepath.Join(publicDir, "index.html")) &&
		!pathExists(filepath.Join(publicDir, DevStubMarkerFilename))
}

func resolvePublicSource(configuredValue *string, home, dataRoot string, environment PublicSourceEnvironment) (string, bool) {
	configuredDir := filepath.Join(dataRoot, "public")
	if configuredValue != nil {
		configuredDir = resolveConfiguredDirectory(*configuredValue, home, dataRoot)
	}
	if isUsableOverrideDirectory(configuredDir) {
		return configuredDir, false
	}
	bundledDir := filepath.Join(environment.EntryDir, "public")
	if environment.Embedded || pathExists(bundledDir) {
		return bundledDir, environment.Embedded
	}
	return configuredDir, false
}

func toRuntimePaths(config model.Config, home, dataRoot string, environment PublicSourceEnvironment) model.RuntimePaths {
	publicDir, publicEmbedded := resolvePublicSource(config.Directories.Public, home, dataRoot, environment)
	return model.RuntimePaths{
		DataRoot:       dataRoot,
		PublicDir:      publicDir,
		PublicEmbedded: publicEmbedded,
		FilesDir:       resolveConfiguredDirectory(config.Directories.Upload, home, dataRoot),
		IncomingDir:    resolveConfiguredDirectory(config.Directories.Incoming, home, dataRoot),
		PrivateDir:     resolveConfiguredDirectory(config.Directories.Private, home, dataRoot),
		SpaShellPath:   filepath.Join(publicDir, "index.html"),
		NotFoundPath:   filepath.Join(publicDir, "404-index.html"),
	}
}

func ensureConfigFile(configPath, dataRoot string) error {
	if pathExists(configPath) {
		return nil
	}
	configDirectory := filepath.Dir(configPath)
	if err := os.MkdirAll(configDirectory, 0o777); err != nil {
		return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, err)
	}

	// Stage the full template before making it visible under config.yaml, so a
	// concurrent first start never observes a partially written file.
	var tempPath string
	var file *os.File
	var err error
	for attempt := 0; attempt < 100; attempt++ {
		tempPath = filepath.Join(
			configDirectory,
			fmt.Sprintf(".config.yaml-%d-%d-%d.tmp", os.Getpid(), time.Now().UnixNano(), attempt),
		)
		file, err = os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, err)
		}
	}
	if file == nil {
		return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, err)
	}
	_, writeErr := file.WriteString(defaultConfigTemplate)
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, writeErr)
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, closeErr)
	}

	linkErr := os.Link(tempPath, configPath)
	if linkErr == nil {
		_ = os.Remove(tempPath)
	} else if errors.Is(linkErr, os.ErrExist) || pathExists(configPath) {
		_ = os.Remove(tempPath)
		return nil
	} else {
		// Filesystems without hard links fall back to exclusive creation.
		_ = os.Remove(tempPath)
		direct, directErr := os.OpenFile(configPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if directErr != nil {
			if errors.Is(directErr, os.ErrExist) && pathExists(configPath) {
				return nil
			}
			return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, directErr)
		}
		_, directWriteErr := direct.WriteString(defaultConfigTemplate)
		directCloseErr := direct.Close()
		if directWriteErr != nil {
			_ = os.Remove(configPath)
			return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, directWriteErr)
		}
		if directCloseErr != nil {
			_ = os.Remove(configPath)
			return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, directCloseErr)
		}
	}

	if err := os.MkdirAll(dataRoot, 0o777); err != nil {
		return fmt.Errorf("Unable to create config.yaml at %s: %w", configPath, err)
	}
	logging.AppendDebugLog(dataRoot, fmt.Sprintf("[backend_config] Generated config.yaml at %s", configPath))
	return nil
}

func LoadRuntimeConfig(options LoadOptions) (model.RuntimeConfig, error) {
	home, err := resolveHomeDirectory(options.HomeDir)
	if err != nil {
		return model.RuntimeConfig{}, err
	}
	configPath := filepath.Join(home, ".config", AppDirectoryName, "config.yaml")
	if options.ConfigPath != "" {
		absolute, err := filepath.Abs(options.ConfigPath)
		if err != nil {
			return model.RuntimeConfig{}, err
		}
		configPath = absolute
	}
	dataRoot := filepath.Join(home, ".local", AppDirectoryName)

	if err := ensureConfigFile(configPath, dataRoot); err != nil {
		return model.RuntimeConfig{}, err
	}
	contents, err := os.ReadFile(configPath)
	if err != nil {
		return model.RuntimeConfig{}, err
	}
	var value any
	if err := yaml.Unmarshal(contents, &value); err != nil {
		return model.RuntimeConfig{}, err
	}
	parsed, err := parseConfig(value)
	if err != nil {
		return model.RuntimeConfig{}, err
	}
	environment := DefaultPublicSourceEnvironment()
	if options.PublicSource != nil {
		environment = *options.PublicSource
	}
	return model.RuntimeConfig{
		Server:     parsed.Server,
		Features:   parsed.Features,
		Paths:      toRuntimePaths(parsed, home, dataRoot, environment),
		ConfigPath: configPath,
	}, nil
}

func EnsureRuntimeDirectories(runtime model.RuntimeConfig) error {
	paths := runtime.Paths
	for _, directory := range []string{paths.FilesDir, paths.IncomingDir, paths.PrivateDir} {
		if err := os.MkdirAll(directory, 0o777); err != nil {
			return err
		}
	}

	var contents []byte
	if paths.PublicEmbedded {
		if runtime.Assets == nil || !runtime.Assets.Has("404-index.html") {
			return nil
		}
		data, err := runtime.Assets.ReadFile("404-index.html")
		if err != nil {
			return err
		}
		contents = data
	} else {
		if _, err := os.Stat(paths.NotFoundPath); err != nil {
			return nil
		}
		data, err := os.ReadFile(paths.NotFoundPath)
		if err != nil {
			return err
		}
		contents = data
	}

	for _, directory := range []string{paths.IncomingDir, paths.PrivateDir} {
		if err := ensureNotFoundPage(directory, contents); err != nil {
			return err
		}
	}
	return nil
}

func ensureNotFoundPage(directory string, contents []byte) error {
	destination := filepath.Join(directory, "index.html")
	if _, err := os.Stat(destination); err == nil {
		return nil
	}
	return os.WriteFile(destination, contents, 0o666)
}

func GetLocalIP() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "0.0.0.0"
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			var ip net.IP
			switch value := address.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if ipv4 := ip.To4(); ipv4 != nil && !ipv4.IsLoopback() {
				return ipv4.String()
			}
		}
	}
	return "0.0.0.0"
}
