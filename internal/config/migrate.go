package config

import "strings"

func Migrate(cfg Config) Config {
	if len(cfg.ExcludedGroupings) > 0 {
		seen := make(map[string]struct{}, len(cfg.ExcludedGroupings))
		migrated := make([]string, 0, len(cfg.ExcludedGroupings))
		for _, entry := range cfg.ExcludedGroupings {
			if parts := strings.Split(entry, ":"); len(parts) == 3 && parts[0] != "" && parts[0] == parts[1] && parts[2] == "unknown" {
				entry = parts[0] + ":unknown"
			}
			if _, ok := seen[entry]; ok {
				continue
			}
			seen[entry] = struct{}{}
			migrated = append(migrated, entry)
		}
		cfg.ExcludedGroupings = migrated
	}
	cfg.normalize()
	return cfg
}
