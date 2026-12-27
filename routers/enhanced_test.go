package routers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestClientAndProbeRoutes(t *testing.T) {
	r := gin.New()
	var chain string
	r.Use(func(c *gin.Context) { chain = strings.Join(c.HandlerNames(), " ") })
	Enhanced(r)
	for _, tc := range []struct {
		method, path, auth string
		admin, restrict    bool
	}{
		{"GET", "/settings/profile-clients", ".AuthToken", false, false},
		{"POST", "/settings/profile-clients", ".AuthToken", false, true},
		{"GET", "/settings/probes", ".AuthToken", true, true},
		{"POST", "/settings/probes", ".AuthToken", true, true},
		{"POST", "/probe/exchange", ".ProbeAuth", false, true},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tc.method, "/api/v1"+tc.path, nil))
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden || !strings.Contains(chain, tc.auth) {
			t.Fatalf("missing authentication on %s %s", tc.method, tc.path)
		}
		if tc.admin && !strings.Contains(chain, ".ProbeAdmin") {
			t.Fatal("missing admin gate")
		}
		if tc.restrict && strings.Index(chain, ".DemoModeRestrict") <= strings.Index(chain, tc.auth) {
			t.Fatalf("missing demo restriction after authentication on %s %s", tc.method, tc.path)
		}
	}
}
