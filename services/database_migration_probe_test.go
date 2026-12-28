package services

import (
	"reflect"
	"strings"
	"testing"

	"sublink/internal/testutil"
	"sublink/models"

	"gorm.io/gorm"
)

func TestDatabaseMigrationRestoresProbeData(t *testing.T) {
	for _, tc := range []struct {
		name           string
		sourceAgents   bool
		sourcePolicies bool
	}{
		{"agents-and-policy", true, true},
		{"legacy-missing-tables", false, false},
		{"policy-only", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := testutil.OpenMemoryDB(t, "probe_source")
			target := testutil.OpenMemoryDB(t, "probe_target")
			t.Cleanup(func() {
				testutil.CloseDB(t, source)
				testutil.CloseDB(t, target)
			})
			if err := target.AutoMigrate(&models.ProbeAgent{}, &models.ProbePolicy{}); err != nil {
				t.Fatal(err)
			}
			if err := target.Create(&models.ProbeAgent{
				Name: "stale", URL: "https://stale.example", EncryptedToken: "stale-token", Digest: strings.Repeat("f", 64),
			}).Error; err != nil {
				t.Fatal(err)
			}
			if err := target.Create(&models.ProbePolicy{ID: 1, Agent: 99, Timeout: 1, Parallel: 1, LastDownload: 42}).Error; err != nil {
				t.Fatal(err)
			}

			wantAgents := []models.ProbeAgent{
				{ID: 5, Name: "NAS", URL: "https://probe.example", EncryptedToken: "unreadable-ciphertext", Digest: strings.Repeat("a", 64)},
				{ID: 9, Name: "Mac mini", URL: "http://probe.internal:8080", EncryptedToken: "second-ciphertext", Digest: strings.Repeat("b", 64)},
			}
			wantPolicies := []models.ProbePolicy{
				{ID: 1, Agent: 9, Timeout: 8, Parallel: 3, Download: true, Supplement: true, LastDownload: 1700000000},
			}
			if tc.sourceAgents {
				if err := source.AutoMigrate(&models.ProbeAgent{}); err != nil {
					t.Fatal(err)
				}
				if err := source.Create(&wantAgents).Error; err != nil {
					t.Fatal(err)
				}
			}
			if tc.sourcePolicies {
				if err := source.AutoMigrate(&models.ProbePolicy{}); err != nil {
					t.Fatal(err)
				}
				if err := source.Create(&wantPolicies).Error; err != nil {
					t.Fatal(err)
				}
			}

			state := &databaseMigrationState{
				source: source,
				result: &DatabaseMigrationResult{Imported: make(map[string]int)},
			}
			if err := target.Transaction(func(tx *gorm.DB) error {
				state.tx = tx
				if err := clearTargetBusinessData(tx); err != nil {
					return err
				}
				return importProbes(state)
			}); err != nil {
				t.Fatal(err)
			}

			wantAgentCount := 0
			wantPoliciesLen := 0
			if tc.sourceAgents {
				wantAgentCount = len(wantAgents)
			}
			if tc.sourcePolicies {
				wantPoliciesLen = len(wantPolicies)
			}
			if state.result.Imported["probe_agents"] != wantAgentCount || state.result.Imported["probe_policies"] != wantPoliciesLen {
				t.Fatalf("unexpected imported result: %+v", state.result.Imported)
			}

			var agents []models.ProbeAgent
			if err := target.Order("id").Find(&agents).Error; err != nil {
				t.Fatal(err)
			}
			if !tc.sourceAgents {
				if len(agents) != 0 {
					t.Fatalf("legacy restore kept probe agents: %+v", agents)
				}
			} else if !reflect.DeepEqual(agents, wantAgents) {
				t.Fatalf("restored agents = %+v, want %+v", agents, wantAgents)
			}

			var policies []models.ProbePolicy
			if err := target.Order("id").Find(&policies).Error; err != nil {
				t.Fatal(err)
			}
			if !tc.sourcePolicies {
				if len(policies) != 0 {
					t.Fatalf("legacy restore kept probe policies: %+v", policies)
				}
			} else if !reflect.DeepEqual(policies, wantPolicies) {
				t.Fatalf("restored policies = %+v, want %+v", policies, wantPolicies)
			}
		})
	}
}
