package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

func Load(path string) (*Config, error) {
	config := &Config{}

	if _, err := os.Stat(path); os.IsNotExist(err) {
		return createDefaultConfig(path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	if normalized, changed := config.Mihomo.Routing.Normalized(); changed {
		log.Printf("WARNING: legacy routing tcp=%q udp=%q migrated to single mode %q (tcp and udp must agree; redirect was removed)",
			config.Mihomo.Routing.TCP, config.Mihomo.Routing.UDP, normalized.TCP)
		config.Mihomo.Routing = normalized
	}

	if config.Mihomo.ConfigPath != "" {
		apiURL, secret, err := ParseMihomoConfig(config.Mihomo.ConfigPath)
		if err == nil {
			config.Mihomo.APIURL = apiURL
			config.Mihomo.APISecret = secret
		}
	}

	if strings.TrimSpace(config.API.AuthToken) == "" {
		tok, err := GenerateAuthToken()
		if err != nil {
			return nil, fmt.Errorf("failed to generate auth token: %w", err)
		}
		config.API.AuthToken = tok
		if err := config.Save(path); err != nil {
			return nil, fmt.Errorf("failed to save config with generated auth token: %w", err)
		}
		log.Printf("Generated a random API auth token (shown once): %s -- saved to %s (0600)", tok, path)
	} else {
		// Tighten permissions on configs created by older versions.
		_ = os.Chmod(path, 0600)
	}

	return config, nil
}

// GenerateAuthToken returns 32 random bytes hex-encoded.
func GenerateAuthToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (c *Config) Save(path string) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	dir := filepath.Dir(path)
	err = os.MkdirAll(dir, 0755)
	if err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	err = os.WriteFile(path, data, 0600)
	if err == nil {
		// WriteFile does not change the mode of an existing file.
		err = os.Chmod(path, 0600)
	}
	if err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	return nil
}

func createDefaultConfig(path string) (*Config, error) {
	workingDir := filepath.Dir(path)
	isSystem := workingDir == "/etc/mihombreng"

	var mihomoConfigPath, loggingFile string
	if isSystem {
		mihomoConfigPath = "/etc/mihombreng/configs/config.yaml"
		loggingFile = "/var/log/mihombreng.log"
	} else {
		mihomoConfigPath = filepath.Join(workingDir, "configs", "config.yaml")
		loggingFile = filepath.Join(workingDir, "mihombreng.log")
	}

	config := &Config{
		Version:     getEnv("APP_VERSION", "1.0.0"),
		Environment: getEnv("APP_ENV", "production"),
		Server: ServerConfig{
			Port: getEnv("PORT", "7777"),
			Host: getEnv("HOST", "0.0.0.0"),
			Mode: getEnv("GIN_MODE", "release"),
		},
		Mihomo: MihomoConfig{
			CorePath:    "/usr/bin/mihomo",
			ConfigPath:  mihomoConfigPath,
			WorkingDir:  workingDir,
			AutoRestart: false,
			AutoRestartOpts: AutoRestartSettings{
				OnCrash:          false,
				OnConfigChange:   false,
				OnNetworkChange:  false,
				OnRoutingFailure: false,
				ScheduleEnabled:  false,
				ScheduleInterval: "daily",
				ScheduleTime:     "04:00",
			},
			Routing: RoutingConfig{
				TCP:        RoutingModeTUN,
				UDP:        RoutingModeTUN,
				TunDevice:  "Meta",
				BypassMACs: make([]string, 0),
				BypassIPs:  make([]string, 0),
				BypassIP6s: make([]string, 0),
			},
		},
		Logging: LoggingConfig{
			Level:      getEnv("LOG_LEVEL", "info"),
			File:       loggingFile,
			MaxSize:    100,
			MaxBackups: 3,
			MaxAge:     28,
		},
		API: APIConfig{
			RateLimit:     600, // requests per minute per IP
			Timeout:       30,
			EnableSwagger: false,
		},
	}

	tok, err := GenerateAuthToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate auth token: %w", err)
	}
	config.API.AuthToken = tok

	err = config.Save(path)
	if err != nil {
		return nil, fmt.Errorf("failed to save default config: %w", err)
	}
	log.Printf("Created default config at %s with a random API auth token (shown once): %s", path, tok)

	return config, nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
