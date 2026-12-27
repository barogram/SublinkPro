package services

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sublink/models"
	"sync"
)

const profileKey = "managed_profile_clients"

const NodesOnly = "@nodes"

type ProfileClient struct {
	AgentKeywords []string `json:"agent_keywords,omitempty"`
	ScriptID      int      `json:"script_id,omitempty"`

	Platforms       []string `json:"platforms,omitempty"`
	DefaultTemplate string   `json:"default_template,omitempty"`

	ID       string   `json:"client"`
	Name     string   `json:"name"`
	Engine   string   `json:"engine"`
	Enabled  bool     `json:"enabled"`
	Aliases  []string `json:"aliases"`
	Filename string   `json:"filename"`
}

func defaultClients() []ProfileClient {
	return []ProfileClient{
		{ID: "clash", Name: "Clash", Engine: "yaml", Enabled: true},
		{ID: "mihomo", Name: "Mihomo Core", Engine: "yaml", Enabled: true, Platforms: []string{"Linux", "Windows", "macOS", "FreeBSD"}},
		{ID: "stash", Name: "Stash", Engine: "stash", Enabled: true, Platforms: []string{"iOS", "macOS", "Windows", "Android"}},
		{ID: "openclash", Name: "OpenClash", Engine: "yaml", Enabled: true, Platforms: []string{"OpenWrt"}},
		{ID: "surge", Name: "Surge Mac", Engine: "surge", Enabled: true, Aliases: []string{"surge-mac"}, Platforms: []string{"macOS"}},
		{ID: "surge-ios", Name: "Surge iOS", Engine: "surge", Enabled: true, Platforms: []string{"iOS"}},
		{ID: "clash-verge", Name: "Clash Verge Rev", Engine: "yaml", Enabled: true, Platforms: []string{"Windows", "macOS", "Linux"}},
		{ID: "flclash", Name: "FlClash", Engine: "yaml", Enabled: true, Platforms: []string{"Windows", "macOS", "Linux", "Android"}},
		{ID: "clashmi", Name: "Clash Mi", Engine: "yaml", Platforms: []string{"iOS", "Android", "macOS", "Windows", "Linux"}},
		{ID: "shadowrocket", Name: "Shadowrocket", Engine: "shadowrocket", Enabled: true, DefaultTemplate: NodesOnly, Platforms: []string{"iOS", "macOS"}},
		{ID: "quanx", Name: "Quantumult X", Engine: "quanx", Enabled: true, Aliases: []string{"qx", "quantumultx", "quantumult-x"}, DefaultTemplate: NodesOnly, Platforms: []string{"iOS", "macOS"}},
	}
}

// A saved alias must never grant access to a different built-in client.
func reservedClientIDs(defaults []ProfileClient) map[string]bool {
	ids := make(map[string]bool, len(defaults))
	for _, v := range defaults {
		ids[v.ID] = true
	}
	return ids
}

func withProfileDefaults(items []ProfileClient) []ProfileClient {
	defaults := defaultClients()
	reserved := reservedClientIDs(defaults)
	ids, names := map[string]bool{}, map[string]bool{}
	for i := range items {
		v := &items[i]
		v.Aliases = slices.DeleteFunc(v.Aliases, func(id string) bool { return reserved[id] })
		ids[v.ID] = true
		names[strings.ToLower(v.Name)] = true
		for _, alias := range v.Aliases {
			ids[alias] = true
		}
	}
	for _, v := range defaults {
		if ids[v.ID] || names[strings.ToLower(v.Name)] {
			continue
		}
		v.Aliases = slices.DeleteFunc(v.Aliases, func(id string) bool { return ids[id] })
		items = append(items, v)
	}
	return items
}

func ProfileClients() ([]ProfileClient, error) {
	settings, err := models.GetSettings([]string{profileKey})
	if err != nil {
		return nil, err
	}
	raw, ok := settings[profileKey]
	if !ok {
		return defaultClients(), nil
	}
	var items []ProfileClient
	if err = json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, err
	}
	return withProfileDefaults(items), nil
}

var clientID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
var fileRule = regexp.MustCompile(`^(?:[\p{L}\p{N} _.()-]|\{name\}|\{client\})+$`)
var clientMu sync.Mutex

func validateClients(items, previous []ProfileClient) error {
	reserved := reservedClientIDs(defaultClients())
	seen := map[string]bool{"auto": true, "constructor": true, "prototype": true}
	names := map[string]bool{}
	engines := map[string]string{}
	for _, v := range items {
		for i, id := range append([]string{v.ID}, v.Aliases...) {
			if !clientID.MatchString(id) || seen[id] || i > 0 && reserved[id] {
				return errors.New("invalid or duplicate client ID or alias")
			}
			seen[id] = true
		}
		name := strings.ToLower(strings.TrimSpace(v.Name))
		if name == "" || len(name) > 100 || names[name] || name == "__proto__" {
			return errors.New("invalid or duplicate client name")
		}
		names[name] = true
		switch v.Engine {
		case "yaml", "stash", "surge", "shadowrocket", "quanx":
		default:
			return errors.New("unknown renderer")
		}
		if v.ScriptID < 0 || (v.ScriptID > 0 && v.Engine != "yaml" && v.Engine != "stash") {
			return errors.New("invalid script binding")
		}
		for _, keyword := range v.AgentKeywords {
			if len(strings.TrimSpace(keyword)) < 2 || len(keyword) > 120 || strings.ContainsAny(keyword, "\r\n") {
				return errors.New("invalid agent keyword")
			}
		}
		for _, platform := range v.Platforms {
			if !slices.Contains([]string{"Windows", "macOS", "Linux", "iOS", "Android", "OpenWrt", "tvOS", "FreeBSD"}, platform) {
				return errors.New("invalid platform")
			}
		}
		engines[v.ID] = v.Engine
		if v.Filename != "" && (!fileRule.MatchString(v.Filename) || len(v.Filename) > 120 || strings.Trim(v.Filename, " .") == "") {
			return errors.New("invalid filename rule")
		}
	}
	for _, v := range previous {
		if engines[v.ID] != v.Engine {
			return errors.New("existing client IDs and renderers cannot be removed or changed")
		}
	}
	return nil
}

func SaveProfileClients(items []ProfileClient) error {
	clientMu.Lock()
	defer clientMu.Unlock()
	old, err := ProfileClients()
	if err != nil {
		return err
	}
	if err = validateClients(items, old); err != nil {
		return err
	}
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return models.SetSetting(profileKey, string(data))
}

func (v ProfileClient) DownloadName(path, owner string) string {
	file := filepath.Base(path)
	ext := filepath.Ext(file)
	if v.Filename != "" {
		safe := strings.Map(func(r rune) rune {
			if r < ' ' || r == '/' || r == '\\' || r == 127 {
				return '_'
			}
			return r
		}, owner)
		return strings.NewReplacer("{name}", safe, "{client}", v.ID).Replace(v.Filename) + ext
	}
	label := map[string]string{"clash": "Clash", "mihomo": "Mihomo", "stash": "Stash", "openclash": "OpenClash"}[v.ID]
	if label != "" && file == owner+"-"+label+".yaml" {
		return label + "-" + owner + ".yaml"
	}
	return file
}

// Match before checking bindings. An ambiguous or disabled client must not
// silently select another profile with a less specific user-agent match.
func MatchProfileAgent(items []ProfileClient, agent string) string {
	agent = strings.ToLower(agent)
	match := ""
	for _, item := range items {
		for _, keyword := range item.AgentKeywords {
			if keyword != "" && strings.Contains(agent, strings.ToLower(keyword)) {
				if match != "" || !item.Enabled {
					return ""
				}
				match = item.ID
				break
			}
		}
	}
	return match
}
