package config

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	DefaultHost        = "0.0.0.0"
	DefaultPort        = 8765
	DefaultContextPath = "/api/v1"
	DefaultKeyFile     = "authorizedKey.txt"
	DefaultConfigFile  = "application.properties"
)

// Config holds runtime configuration for the system-agent server.
type Config struct {
	Host            string
	Port            int
	ContextPath     string
	KeyFile         string
	ConfigFile      string
	AllowedCommands []string
}

// Address returns the host:port listen address.
func (c Config) Address() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

// Load resolves configuration with precedence:
// CLI flags > environment variables > application.properties > defaults.
func Load(args []string) (Config, error) {
	cfg := Config{
		Host:        DefaultHost,
		Port:        DefaultPort,
		ContextPath: DefaultContextPath,
		KeyFile:     DefaultKeyFile,
		ConfigFile:  DefaultConfigFile,
	}

	// Pre-scan for --config so properties file can be loaded before flag defaults are applied.
	configPath := DefaultConfigFile
	for i := 0; i < len(args); i++ {
		if args[i] == "--config" || args[i] == "-config" {
			if i+1 < len(args) {
				configPath = args[i+1]
			}
		} else if strings.HasPrefix(args[i], "--config=") {
			configPath = strings.TrimPrefix(args[i], "--config=")
		} else if strings.HasPrefix(args[i], "-config=") {
			configPath = strings.TrimPrefix(args[i], "-config=")
		}
	}
	cfg.ConfigFile = configPath

	if err := applyPropertiesFile(configPath, &cfg); err != nil {
		return Config{}, err
	}

	applyEnv(&cfg)

	var allowedCommandsFlag string
	fs := flag.NewFlagSet("system-agent", flag.ContinueOnError)
	fs.StringVar(&cfg.Host, "host", cfg.Host, "host/interface to bind")
	fs.IntVar(&cfg.Port, "port", cfg.Port, "port to listen on")
	fs.StringVar(&cfg.ContextPath, "context-path", cfg.ContextPath, "API base path")
	fs.StringVar(&cfg.KeyFile, "key-file", cfg.KeyFile, "path to authorizedKey.txt")
	fs.StringVar(&cfg.ConfigFile, "config", cfg.ConfigFile, "path to application.properties")
	fs.StringVar(&allowedCommandsFlag, "allowed-commands", strings.Join(cfg.AllowedCommands, ","), "comma-separated list of allowed commands")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	fs.Visit(func(f *flag.Flag) {
		if f.Name == "allowed-commands" {
			cfg.AllowedCommands = parseCommaSeparated(allowedCommandsFlag)
		}
	})

	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("invalid port %d: must be between 1 and 65535", cfg.Port)
	}
	cfg.ContextPath = NormalizeContextPath(cfg.ContextPath)
	return cfg, nil
}

// NormalizeContextPath ensures a leading slash and no trailing slash (or empty string for root).
func NormalizeContextPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

func applyPropertiesFile(path string, cfg *Config) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("open config %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		switch key {
		case "server.port":
			p, err := strconv.Atoi(val)
			if err != nil {
				return fmt.Errorf("invalid server.port %q in %s: %w", val, path, err)
			}
			cfg.Port = p
		case "server.address":
			if val != "" {
				cfg.Host = val
			}
		case "server.servlet.context-path":
			cfg.ContextPath = val
		case "agent.allowed-commands":
			cfg.AllowedCommands = parseCommaSeparated(val)
		}
	}
	return scanner.Err()
}

func applyEnv(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("SERVER_ADDRESS")); v != "" {
		cfg.Host = v
	}
	for _, envKey := range []string{"SERVER_PORT", "PORT"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			if p, err := strconv.Atoi(v); err == nil {
				cfg.Port = p
				break
			}
		}
	}
	if v := strings.TrimSpace(os.Getenv("SERVER_SERVLET_CONTEXT_PATH")); v != "" {
		cfg.ContextPath = v
	}
	if v, ok := os.LookupEnv("AGENT_ALLOWED_COMMANDS"); ok {
		cfg.AllowedCommands = parseCommaSeparated(v)
	}
}

func parseCommaSeparated(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	var out []string
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
