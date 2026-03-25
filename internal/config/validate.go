package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var channelIDRegex = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

type ValidationErrors []string

func (ve ValidationErrors) Error() string {
	return "config validation failed:\n  " + strings.Join(ve, "\n  ")
}

func Validate(cfg *Config) error {
	var errs ValidationErrors

	if cfg.Server.TracksDir == "" {
		errs = append(errs, "server.tracks_dir is required")
	} else if _, err := os.Stat(cfg.Server.TracksDir); err != nil {
		errs = append(errs, fmt.Sprintf("server.tracks_dir %q: %v", cfg.Server.TracksDir, err))
	}

	seen := make(map[string]bool)
	for i, ch := range cfg.Channels {
		prefix := fmt.Sprintf("channels[%d]", i)

		if ch.ID == "" {
			errs = append(errs, prefix+".id is required")
		} else if !channelIDRegex.MatchString(ch.ID) {
			errs = append(errs, fmt.Sprintf("%s.id %q does not match [a-z0-9_-]{1,64}", prefix, ch.ID))
		} else if seen[ch.ID] {
			errs = append(errs, fmt.Sprintf("%s.id %q is a duplicate", prefix, ch.ID))
		} else {
			seen[ch.ID] = true
		}

		if ch.Name == "" {
			errs = append(errs, prefix+".name is required")
		}

		if ch.UpstreamURL == "" {
			errs = append(errs, prefix+".upstream_url is required")
		} else {
			u, err := url.ParseRequestURI(ch.UpstreamURL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
				errs = append(errs, fmt.Sprintf("%s.upstream_url %q must be an absolute http or https URL", prefix, ch.UpstreamURL))
			}
		}
	}

	if len(errs) > 0 {
		return errs
	}

	return nil
}
