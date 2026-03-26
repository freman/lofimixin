package config

import (
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type ServerConfig struct {
	Listen              string            `yaml:"listen"`
	TracksDir           string            `yaml:"tracks_dir"`
	ClientBufferBytes   int               `yaml:"client_buffer_bytes"`
	UpstreamDialTimeout Duration          `yaml:"upstream_dial_timeout"`
	UpstreamIdleTimeout Duration          `yaml:"upstream_idle_timeout"`
	LogLevel            string            `yaml:"log_level"`
	PassThroughHeaders  bool              `yaml:"pass_through_headers"`
	MaxUpstreams        int               `yaml:"max_upstreams"`
	Headers             map[string]string `yaml:"headers"`
}

type ChannelConfig struct {
	ID                 string            `yaml:"id"`
	Name               string            `yaml:"name"`
	Description        string            `yaml:"description"`
	UpstreamURL        string            `yaml:"upstream_url"`
	Headers            map[string]string `yaml:"headers"`
	PassThroughHeaders *bool             `yaml:"pass_through_headers"` // nil = use global default
}

type Config struct {
	Server   ServerConfig    `yaml:"server"`
	Channels []ChannelConfig `yaml:"channels"`
}

// Duration is a yaml-deserializable time.Duration.
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	dur, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = dur

	return nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	defaultPassThrough := true
	cfg := &Config{
		Server: ServerConfig{
			Listen:              ":8080",
			ClientBufferBytes:   524288,
			UpstreamDialTimeout: Duration{15 * time.Second},
			UpstreamIdleTimeout: Duration{30 * time.Second},
			LogLevel:            "info",
			PassThroughHeaders:  defaultPassThrough,
			MaxUpstreams:        4,
		},
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	if err := Validate(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}
