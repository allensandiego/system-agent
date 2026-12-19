package config

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"slices"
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

// AppConfig defines a server-configured application or script.
type AppConfig struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	WorkingDir string   `json:"workingDir,omitempty"`
	Match      string   `json:"match,omitempty"`
}

// Config holds runtime configuration for the system-agent server.
type Config struct {
	Host            string
	Port            int
	ContextPath     string
	KeyFile         string
	ConfigFile      string
	AllowedCommands []string
	Apps            map[string]AppConfig
}

// EffectiveAllowedCommands returns AllowedCommands plus configured app commands when AllowedCommands is non-empty.
func (c Config) EffectiveAllowedCommands() []string {
	if len(c.AllowedCommands) == 0 {
		return nil
	}
	out := append([]string(nil), c.AllowedCommands...)
	for _, app := range c.Apps {
		if app.Command != "" {
			out = append(out, app.Command)
		}
	}
	return out
}

// EffectiveProcessPatterns returns process allowlist patterns when AllowedCommands is non-empty.
func (c Config) EffectiveProcessPatterns() []string {
	if len(c.AllowedCommands) == 0 {
		return nil
	}
	out := append([]string(nil), c.AllowedCommands...)
	for _, app := range c.Apps {
		if app.Command != "" {
			out = append(out, app.Command)
		}
		if app.Match != "" {
			out = append(out, app.Match)
		}
	}
	return out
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
		default:
			if rest, ok := strings.CutPrefix(key, "agent.apps."); ok {
				if id, field, ok := strings.Cut(rest, "."); ok && id != "" {
					if cfg.Apps == nil {
						cfg.Apps = make(map[string]AppConfig)
					}
					app := cfg.Apps[id]
					app.ID = id
					switch field {
					case "name":
						app.Name = val
					case "command":
						app.Command = val
					case "args":
						app.Args = parseCommaSeparated(val)
					case "working-dir":
						app.WorkingDir = val
					case "match":
						app.Match = val
					}
					cfg.Apps[id] = app
				}
			}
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

// SaveProperties writes the server, allowlist, and managed app settings to a properties file.
func SaveProperties(path string, cfg Config) error {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("server.port=%d\n", cfg.Port))
	if cfg.Host != "" && cfg.Host != DefaultHost {
		b.WriteString(fmt.Sprintf("server.address=%s\n", cfg.Host))
	}
	b.WriteString(fmt.Sprintf("server.servlet.context-path=%s\n", cfg.ContextPath))
	b.WriteString("\n# Only allow configured commands/processes to be controlled by clients\n")
	if len(cfg.AllowedCommands) > 0 {
		b.WriteString("agent.allowed-commands=" + strings.Join(cfg.AllowedCommands, ",") + "\n")
	} else {
		b.WriteString("# agent.allowed-commands=\n")
	}

	if len(cfg.Apps) > 0 {
		b.WriteString("\n# Managed apps exposed at " + cfg.ContextPath + "/apps\n")
		ids := make([]string, 0, len(cfg.Apps))
		for id := range cfg.Apps {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			app := cfg.Apps[id]
			prefix := "agent.apps." + id + "."
			if app.Name != "" {
				b.WriteString(prefix + "name=" + app.Name + "\n")
			}
			b.WriteString(prefix + "command=" + app.Command + "\n")
			if len(app.Args) > 0 {
				b.WriteString(prefix + "args=" + strings.Join(app.Args, ",") + "\n")
			}
			if app.WorkingDir != "" {
				b.WriteString(prefix + "working-dir=" + app.WorkingDir + "\n")
			}
			if app.Match != "" {
				b.WriteString(prefix + "match=" + app.Match + "\n")
			}
		}
	}

	return os.WriteFile(path, []byte(b.String()), 0o644)
}
