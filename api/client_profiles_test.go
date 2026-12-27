package api

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sublink/models"
	"sublink/services"
	"testing"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

func TestManagedClientProfileShares(t *testing.T) {
	setupClientsAPITestDB(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("template", 0700); err != nil {
		t.Fatal(err)
	}
	for _, client := range []string{"clash", "stash", "openclash"} {
		if err := os.WriteFile(filepath.Join("template", client+".yaml"), []byte("mode: rule\n# "+client+"\nrules: [MATCH,DIRECT]\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	managed := `./template/clash.yaml","client_templates":{"clash":"./template/clash.yaml","stash":"./template/stash.yaml","openclash":"./template/openclash.yaml"},"unused":"`
	limited := `./template/clash.yaml","client_templates":{"stash":"./template/stash.yaml"},"unused":"`
	createClientSubscriptionFixture(t, managed, "", "managed", "profiles-test", "ss-test")
	createClientSubscriptionFixture(t, limited, "", "limited", "stash-only-test", "private-test")

	if err := services.DeleteTemplateFile("template", "stash.yaml", true); err != services.ErrTemplateInUse {
		t.Fatalf("bound template deletion: %v", err)
	}
	for _, tc := range []struct {
		method, token, query, file string
		status                     int
	}{
		{"GET", "profiles-test", "&client=clash", "clash.yaml", http.StatusOK},
		{"GET", "profiles-test", "&client=mihomo", "", http.StatusBadRequest},
		{"GET", "profiles-test", "&client=stash", "stash.yaml", http.StatusOK},
		{"GET", "profiles-test", "&client=openclash", "openclash.yaml", http.StatusOK},
		{"HEAD", "profiles-test", "&client=stash", "stash.yaml", http.StatusOK},
		{"GET", "profiles-test", "", "", http.StatusBadRequest},
		{"GET", "profiles-test", "&client=invalid", "", http.StatusBadRequest},
		{"GET", "stash-only-test", "&client=clash", "", http.StatusBadRequest},
	} {
		t.Run(fmt.Sprintf("%s/%s/%s", tc.method, tc.token, tc.query), func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequestWithContext(t.Context(), tc.method, "/c/?token="+tc.token+tc.query, nil)
			c.Request.Header.Set("User-Agent", "Clash/Mihomo")
			GetClient(c)
			if w.Code != tc.status {
				t.Fatalf("status %d; expected %d", w.Code, tc.status)
			}
			if tc.file == "" {
				if strings.Contains(w.Body.String(), "ss-test") || strings.Contains(w.Body.String(), "private-test") {
					t.Fatal("unsupported client received nodes")
				}
			} else {
				_, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
				if err != nil || params["filename"] != tc.file {
					t.Fatalf("wrong profile filename %q", w.Header().Get("Content-Disposition"))
				}
				if tc.method == "GET" && (!strings.Contains(w.Body.String(), "ss-test") || !strings.Contains(w.Body.String(), "mode: rule")) {
					t.Fatal("did not render a full configuration")
				}
				if tc.method == "HEAD" && w.Body.Len() != 0 {
					t.Fatal("HEAD downloaded a profile")
				}
			}
		})
	}

	expireClientSubscriptionShare(t, "profiles-test")
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/c/?token=profiles-test&client=stash", nil)
	GetClient(c)
	if w.Code != http.StatusForbidden || w.Body.Len() != 0 {
		t.Fatalf("expired managed link returned %d or exposed a body", w.Code)
	}
}

func TestStashHysteriaNormalization(t *testing.T) {
	body, err := normalizeStashProfile([]byte(`proxies:
- {name: A, type: hysteria2, password: "22", up: "50 Mbps", down: 100}
- {name: B, type: hysteria2, password: replace-me, auth: native, up: bad}
- {name: C, type: ss, password: keep}
rules: ["MATCH,DIRECT"]
`))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Proxies []map[string]any `yaml:"proxies"`
		Rules   []string         `yaml:"rules"`
	}
	if err := yaml.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Proxies) != 3 || len(out.Rules) != 1 || out.Rules[0] != "MATCH,DIRECT" {
		t.Fatal("full profile was not preserved")
	}
	a, b, c := out.Proxies[0], out.Proxies[1], out.Proxies[2]
	if a["auth"] != "22" || a["up-speed"] != 50 || a["down-speed"] != 100 || a["password"] != nil || b["auth"] != "native" || b["up-speed"] != nil || b["up"] != nil || c["password"] != "keep" {
		t.Fatal("invalid protocol-specific field mapping")
	}
}

func TestManagedSurgeProfile(t *testing.T) {
	setupClientsAPITestDB(t)
	t.Chdir(t.TempDir())
	const profile = "[General]\r\n[Proxy]\nPrivate = direct\n[Rule]\nFINAL,Private\n"
	if err := os.Mkdir("template", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("template/Studio-Surge.conf", []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := services.ValidateNativeProfile("surge", "#!MANAGED-CONFIG https://other.invalid/\n"+profile); err == nil {
		t.Fatal("accepted an existing managed URL")
	}
	if err := models.SetSetting("system_domain", "https://profiles.example"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = models.SetSetting("system_domain", "") })
	cfg := `./template/unneeded.yaml","client_templates":{"surge":"./template/Studio-Surge.conf"},"unused":"`
	createClientSubscriptionFixture(t, cfg, "", "managed-surge", "surge-profile-token", "private-node-list")
	legacy := `./template/unneeded.yaml","client_templates":{"clash":"./template/unneeded.yaml"},"unused":"`
	createClientSubscriptionFixture(t, legacy, "", "managed-other", "other-profile-token", "other-node-list")

	request := func(method, token string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), method,
			"http://untrusted.example/c/?token="+token+"&client=surge&extra=discard", nil)
		c.Request.Header.Set("X-Forwarded-Host", "untrusted.example")
		GetClient(c)
		return w
	}
	w := request(http.MethodGet, "surge-profile-token")
	header, content, _ := strings.Cut(w.Body.String(), "\n")
	if w.Code != http.StatusOK || !strings.HasPrefix(header, "#!MANAGED-CONFIG https://profiles.example/c/?client=surge&token=surge-profile-token interval=") ||
		!strings.HasSuffix(header, " strict=false") || content != profile || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("did not return the exact profile with a canonical managed URL")
	}
	w = request(http.MethodHead, "surge-profile-token")
	if w.Code != http.StatusOK || w.Body.Len() != 0 || !strings.Contains(w.Header().Get("Content-Disposition"), "Studio-Surge.conf") {
		t.Fatal("invalid HEAD response for a managed Surge profile")
	}
	w = request(http.MethodGet, "other-profile-token")
	if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "Private =") {
		t.Fatal("Surge profile exposed to other users")
	}
	expireClientSubscriptionShare(t, "surge-profile-token")
	w = request(http.MethodGet, "surge-profile-token")
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "Private =") {
		t.Fatal("expired share exposed a private Surge profile")
	}
}

func TestClientProfileValidation(t *testing.T) {
	for _, raw := range []string{
		`{"client_templates":{}}`,
		`{"client_templates":{"clash":"./template/../other.yaml"}}`,
		`{"client_templates":{"surge":"./template/mobile.yaml"}}`,
		`{"client_templates":{"unknown":"./template/desktop.yaml"}}`,
		`{"client_templates":{"clash":false}}`,
	} {
		if validateClientProfileConfig(raw) == nil {
			t.Errorf("unexpectedly accepted %s", raw)
		}
	}
	if _, _, managed, err := clientProfileTemplate(`{"client_templates":{"clash":false}}`, "clash", ""); !managed || err == nil {
		t.Fatal("invalid bindings must not fall back to automatic conversion")
	}
	if _, _, managed, err := clientProfileTemplate(`{"udp":true}`, "clash", ""); managed || err != nil {
		t.Fatal("ordinary subscriptions must keep client detection")
	}
}

func TestSeparateClientDownloads(t *testing.T) {
	setupClientsAPITestDB(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("template", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"clash", "mihomo"} {
		if err := os.WriteFile("template/isolated-"+name+".yaml", []byte("mode: rule\nproxies: []\nrules: ['MATCH,"+name+"']\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `./template/isolated-clash.yaml","client_templates":{"clash":"./template/isolated-clash.yaml","mihomo":"./template/isolated-mihomo.yaml"},"unused":"`
	createClientSubscriptionFixture(t, cfg, "", "independent", "independent-token", "ss-test")
	for _, name := range []string{"clash", "mihomo"} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/c/?token=independent-token&client="+name, nil)
		GetClient(c)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "MATCH,"+name) {
			t.Fatalf("%s: wrong profile (status %d)", name, w.Code)
		}
	}
}

func TestMobileProfileDispatch(t *testing.T) {
	setupClientsAPITestDB(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("template", 0700); err != nil {
		t.Fatal(err)
	}
	const sr = "[General]\r\n[Rule]\r\nFINAL,DIRECT\r\n"
	const qx = "[general]\n[server_local]\n[filter_local]\nfinal,direct\n"
	for name, body := range map[string]string{"rocket": sr, "qx": qx} {
		if err := os.WriteFile("template/"+name+".conf", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, pair := range [][2]string{{"quanx", "./template/rocket.conf"}, {"shadowrocket", "./template/qx.conf"}, {"yaml", "@nodes"}, {"surge", "@nodes"}, {"quanx", "./template/../qx.conf"}} {
		if checkClientProfile(pair[0], pair[1]) == nil {
			t.Errorf("invalid binding %v", pair)
		}
	}
	cfg := "missing.yaml\",\"client_templates\":{\"shadowrocket\":\"./template/rocket.conf\",\"quanx\":\"./template/qx.conf\"},\"unused\":\""
	createClientSubscriptionFixture(t, cfg, "", "mobile", "native-only", "native-studio")
	cfg = "missing.yaml\",\"client_templates\":{\"shadowrocket\":\"@nodes\",\"quanx\":\"@nodes\"},\"unused\":\""
	createClientSubscriptionFixture(t, cfg, "", "nodes", "node-only", "node-studio")
	request := func(method, token, client string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), method, "/c/?token="+token+"&client="+client, nil)
		GetClient(c)
		return w
	}
	for client, body := range map[string]string{"shadowrocket": sr, "quanx": qx, "qx": qx} {
		w := request("GET", "native-only", client)
		if w.Code != 200 || w.Body.String() != body {
			t.Errorf("%s native status %d", client, w.Code)
		}
		w = request("HEAD", "native-only", client)
		if w.Code != 200 || w.Body.Len() != 0 {
			t.Error("incorrect HEAD")
		}
	}
	if w := request("GET", "node-only", "clash"); w.Code != 400 {
		t.Fatal("unexpected fallback")
	}
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Client, Data string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		var config map[string]any
		if yaml.Unmarshal([]byte(payload.Data), &config) != nil || len(config) != 1 || config["proxies"] == nil {
			t.Error("template data sent to converter")
		}
		if payload.Client == "QX" {
			http.Error(w, "sensitive payload", http.StatusBadGateway)
			return
		}
		if payload.Client != "Shadowrocket" {
			t.Error("unexpected converter")
		}
		_, _ = w.Write([]byte("{\"status\":\"success\",\"data\":{\"par_res\":\"converted\"}}"))
	}))
	defer sidecar.Close()
	saveSubStoreSettings(t, sidecar.URL, []string{"quanx", "shadowrocket"})
	w := request("GET", "node-only", "shadowrocket")
	if w.Code != 200 || w.Body.String() != "converted" || !strings.Contains(w.Header().Get("Content-Disposition"), "shadowrocket.txt") {
		t.Errorf("invalid converted response %d", w.Code)
	}
	w = request("GET", "node-only", "qx")
	if w.Code != 502 || strings.Contains(w.Body.String(), "sensitive") {
		t.Error("conversion failed open or leaked upstream body")
	}
}

func TestBoundClientOverrideAndAgent(t *testing.T) {
	setupClientsAPITestDB(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("template", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("template/agent.yaml", []byte("mode: rule\nproxies: []\nrules: ['MATCH,DIRECT']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	script := models.Script{Name: "Selected client", Content: "function subMod(s,c){return s+'\\n# client '+c+'\\n'}"}
	if err := script.Add(); err != nil {
		t.Fatal(err)
	}
	items, err := services.ProfileClients()
	if err != nil {
		t.Fatal(err)
	}
	original := append([]services.ProfileClient{}, items...)
	t.Cleanup(func() {
		if err := services.SaveProfileClients(original); err != nil {
			t.Error(err)
		}
	})
	for i, v := range items {
		if v.ID == "clash-verge" {
			items[i].AgentKeywords = []string{"Desktop-Verge"}
			items[i].ScriptID = script.ID
		}
		if v.ID == "flclash" {
			items[i].AgentKeywords = []string{"FlClash"}
		}
	}
	if err := services.SaveProfileClients(items); err != nil {
		t.Fatal(err)
	}
	cfg := "missing.yaml\",\"client_templates\":{\"clash-verge\":\"./template/agent.yaml\"},\"unused\":\""
	createClientSubscriptionFixture(t, cfg, "", "agent-test", "agent-token", "studio")
	for _, tc := range []struct {
		client, agent string
		status        int
	}{
		{"auto", "desktop-verge/2", 200}, {"auto", "FlClash", 400}, {"auto", "Desktop-Verge FlClash", 400}, {"", "Desktop-Verge", 400}, {"flclash", "Desktop-Verge", 400}, {"clash-verge", "", 200},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), "GET", "/c/?token=agent-token&client="+tc.client, nil)
		c.Request.Header.Set("User-Agent", tc.agent)
		GetClient(c)
		if w.Code != tc.status || (w.Code == 200 && strings.Count(w.Body.String(), "# client clash-verge") != 1) {
			t.Fatalf("%v: status %d or wrong override", tc, w.Code)
		}
	}
}
