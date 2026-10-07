package config

import (
	"fmt"
	"os"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	Mountpoint string             `yaml:"mountpoint"`
	IMAP       IMAPConfig         `yaml:"imap"`
	Pagination PagedInboxSettings `yaml:"pagination"`
}

type IMAPConfig struct {
	Addr  string `yaml:"addr"`
	Login string `yaml:"login"`
	Pass  string `yaml:"pass"`
}

type PagedInboxSettings struct {
	PageSize int `yaml:"pageSize"`
}

func Load(path string) (*Config, error) {
	var cfg Config

	err := cleanenv.ReadConfig(path, &cfg)
	return &cfg, err
}

func DefaultPath() string {
	if cfgDir, ok := os.LookupEnv("XDG_CONFIG_HOME"); ok {
		return fmt.Sprintf("%s/muse/config.yaml", cfgDir)
	}

	if homeDir, ok := os.LookupEnv("HOME"); ok {
		return fmt.Sprintf("%s/.config/muse/config.yaml", homeDir)
	}

	return ""
}
