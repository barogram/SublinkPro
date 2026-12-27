package services

import "testing"

func TestProfileClientRegistry(t *testing.T) {
	old := defaultClients()
	items := append(defaultClients(), ProfileClient{ID: "verge", Name: "Clash Verge", Engine: "yaml", Enabled: true, Aliases: []string{"verge-rev"}, Filename: "{client}-{name}"})
	if err := validateClients(items, old); err != nil {
		t.Fatal(err)
	}
	if got := items[len(items)-1].DownloadName("./template/mobile.yaml", "Studio"); got != "verge-Studio.yaml" {
		t.Fatal(got)
	}
	for _, edit := range []func(*ProfileClient){
		func(v *ProfileClient) { v.Aliases = []string{"mihomo"} },
		func(v *ProfileClient) { v.Filename = "../{name}" },
		func(v *ProfileClient) { v.Engine = "surge" },
		func(v *ProfileClient) { v.Name = "Stash" },
	} {
		clients := defaultClients()
		edit(&clients[0])
		if validateClients(clients, old) == nil {
			t.Fatal("invalid registry accepted")
		}
	}
}

func TestProfileDefaultsRespectSavedClients(t *testing.T) {
	saved := []ProfileClient{{ID: "private", Name: "Desktop", Engine: "yaml", Aliases: []string{"qx", "flclash"}}, {ID: "clash", Name: "Legacy", Engine: "yaml", Enabled: false}}
	items := withProfileDefaults(saved)
	if err := validateClients(items, saved); err != nil {
		t.Fatal(err)
	}
	if items[1].Enabled || items[1].Name != "Legacy" || len(withProfileDefaults(items)) != len(items) {
		t.Fatal("overwrote local settings")
	}
	for _, v := range items {
		if v.ID == "flclash" {
			t.Error("alias collision")
		}
	}
	items[0].Platforms = []string{"unknown"}
	if validateClients(items, saved) == nil {
		t.Error("invalid platform")
	}
}

func TestMatchProfileAgent(t *testing.T) {
	items := []ProfileClient{{ID: "verge", Enabled: true, AgentKeywords: []string{"Clash-Verge"}}, {ID: "core", Enabled: true, AgentKeywords: []string{"Mihomo/"}}}
	for agent, want := range map[string]string{"clash-verge/2": "verge", "other": "", "Mihomo/1": "core", "Clash-Verge Mihomo/1": ""} {
		if MatchProfileAgent(items, agent) != want {
			t.Fatal(agent)
		}
	}
	items[0].Enabled = false
	if MatchProfileAgent(items, "Clash-Verge") != "" {
		t.Fatal("disabled client matched")
	}
}
