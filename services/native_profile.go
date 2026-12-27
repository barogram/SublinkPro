package services

import (
	"errors"
	"strings"
)

// Native CONF files are prebuilt. Never inject a Surge refresh URL or a YAML template.
func ValidateNativeProfile(engine, content string) error {
	sections := map[string]bool{}
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#!MANAGED-CONFIG") {
			return errors.New("unexpected managed URL")
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sections[strings.ToLower(line)] = true
		}
	}
	if sections["[general]"] {
		if engine == "surge" && sections["[proxy]"] && sections["[rule]"] {
			return nil
		}
		if engine == "quanx" && (sections["[filter_local]"] || sections["[filter_remote]"]) && (sections["[server_local]"] || sections["[server_remote]"]) {
			return nil
		}
		if engine == "shadowrocket" && sections["[rule]"] && !sections["[filter_local]"] {
			return nil
		}
	}
	return errors.New("invalid native profile sections")
}
