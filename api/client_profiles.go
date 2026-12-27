package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sublink/models"
	"sublink/node/protocol"
	"sublink/services"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

var profileBandwidth = regexp.MustCompile(`(?i)^([0-9]+)(?:\s*mbps)?$`)

// Client profiles opt into explicit, complete templates. Unmanaged subscriptions
// keep their original format negotiation and Sub-Store conversion.
func clientProfileTemplate(raw, client, agent string) (path string, profile services.ProfileClient, managed bool, err error) {
	var config protocol.OutputConfig
	if raw != "" && json.Unmarshal([]byte(raw), &config) != nil {
		return "", profile, true, errors.New("invalid subscription configuration")
	}
	if config.ClientTemplates == nil {
		return "", profile, false, nil
	}
	items, err := services.ProfileClients()
	if err != nil {
		return "", profile, true, err
	}
	if client == "auto" {
		client = services.MatchProfileAgent(items, agent)
	}
	for _, v := range items {
		if !v.Enabled || (v.ID != client && !slices.Contains(v.Aliases, client)) {
			continue
		}
		if path, ok := config.ClientTemplates[v.ID]; ok {
			return path, v, true, checkClientProfile(v.Engine, path)
		}
	}
	return "", profile, true, nil
}

func checkClientProfile(client, path string) error {
	if path == services.NodesOnly && (client == "shadowrocket" || client == "quanx") {
		return nil
	}
	var required string
	switch client {
	case "yaml", "stash":
		required = "YAML (.yaml or .yml)"
	case "surge", "shadowrocket", "quanx":
		required = "CONF (.conf)"
	default:
		return errors.New("unknown profile client")
	}
	file, ok := strings.CutPrefix(path, "./template/")
	ext := strings.ToLower(filepath.Ext(file))
	conf := client != "yaml" && client != "stash"
	validExt := (conf && ext == ".conf") || (!conf && (ext == ".yaml" || ext == ".yml"))
	if !ok || file != filepath.Base(file) || strings.ContainsAny(file, "\\\r\n") || !validExt {
		return fmt.Errorf("profile template must be a local %s file", required)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("profile template is unavailable")
	}
	if conf {
		_, err := readNativeProfile(client, path)
		return err
	}
	return nil
}

func readNativeProfile(engine, path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(raw), services.ValidateNativeProfile(engine, string(raw))
}

func renderNativeClient(c *gin.Context, p preparedClientResponse) {
	body, err := readNativeProfile(p.ClientType, p.ProfileTemplate)
	if err != nil {
		c.String(http.StatusServiceUnavailable, "Client profile unavailable")
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": p.Profile.DownloadName(p.ProfileTemplate, p.SubName)}))
	c.Header("Content-Type", "text/plain; charset=utf-8")
	if _, write := prepareRendererResponse(c, p); write {
		writeSubscriptionContent(c, body)
	}
}

func renderManagedSurgeProfile(c *gin.Context, prepared preparedClientResponse) {
	// Never construct a credential-bearing management URL from request headers.
	domain, err := models.GetSetting("system_domain")
	u, parseErr := url.Parse(domain)
	if err != nil || parseErr != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		c.String(http.StatusServiceUnavailable, "An HTTPS system domain is required for the managed Surge profile")
		return
	}
	profile, err := readNativeProfile("surge", prepared.ProfileTemplate)
	if err != nil {
		c.String(http.StatusServiceUnavailable, "Managed Surge profile unavailable")
		return
	}
	u.Path = "/c/"
	u.RawQuery = url.Values{"token": {strings.ToLower(c.Query("token"))}, "client": {prepared.Profile.ID}}.Encode()
	body := fmt.Sprintf("#!MANAGED-CONFIG %s interval=%d strict=false\n%s",
		u.String(), resolveSubscriptionUpdateIntervalSeconds(prepared.Subscription.UpdateInterval), profile)
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": prepared.Profile.DownloadName(prepared.ProfileTemplate, prepared.SubName)}))
	c.Header("Content-Type", "text/plain; charset=utf-8")
	_, shouldWriteBody := prepareRendererResponse(c, prepared)
	if shouldWriteBody {
		writeSubscriptionContent(c, body)
	}
}

func validateClientProfileConfig(raw string) error {
	var config protocol.OutputConfig
	if json.Unmarshal([]byte(raw), &config) != nil {
		return errors.New("invalid subscription configuration")
	}
	if config.ClientTemplates == nil {
		return nil
	}
	if len(config.ClientTemplates) == 0 {
		return errors.New("select at least one client template")
	}
	items, err := services.ProfileClients()
	if err != nil {
		return errors.New("client registry unavailable")
	}
	for client, path := range config.ClientTemplates {
		idx := slices.IndexFunc(items, func(v services.ProfileClient) bool { return client == v.ID })
		if idx < 0 {
			return errors.New("unknown profile client")
		}
		if err := checkClientProfile(items[idx].Engine, path); err != nil {
			return err
		}
	}
	return nil
}

func yamlField(node *yaml.Node, key string) *yaml.Node {
	for i := 0; node.Kind == yaml.MappingNode && i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func normalizeStashProfile(body []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 {
		return nil, errors.New("invalid Stash profile")
	}
	proxies := yamlField(doc.Content[0], "proxies")
	if proxies == nil || proxies.Kind != yaml.SequenceNode {
		return nil, errors.New("missing Stash proxies")
	}
	for _, proxy := range proxies.Content {
		kind := yamlField(proxy, "type")
		if kind == nil || kind.Value != "hysteria2" {
			continue
		}
		// The full-template pipeline restores Mihomo names; Stash expects auth
		// and integer Mbps. Keep a template's explicit Stash values if present.
		x := make([]*yaml.Node, 0, len(proxy.Content))
		for i := 0; i+1 < len(proxy.Content); i += 2 {
			key, value := proxy.Content[i], proxy.Content[i+1]
			var target string
			switch key.Value {
			case "password":
				target = "auth"
			case "up":
				target = "up-speed"
			case "down":
				target = "down-speed"
			}
			if target != "" {
				if yamlField(proxy, target) != nil {
					continue
				}
				key.Value = target
				if target != "auth" {
					m := profileBandwidth.FindStringSubmatch(value.Value)
					if len(m) != 2 {
						continue // bandwidth is optional; never send a malformed value
					}
					value.Value, value.Tag, value.Style = m[1], "!!int", 0
				}
			}
			x = append(x, key, value)
		}
		proxy.Content = x
	}
	return yaml.Marshal(&doc)
}

func renderClientProfile(c *gin.Context, prepared preparedClientResponse) {
	switch prepared.ClientType {
	case "surge":
		renderManagedSurgeProfile(c, prepared)
	case "shadowrocket", "quanx":
		if prepared.ProfileTemplate == services.NodesOnly {
			renderPreparedConvertedClient(c, prepared)
		} else {
			renderNativeClient(c, prepared)
		}
	default:
		renderPreparedClash(c, prepared)
	}
}
