package routers

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeRoutes(t *testing.T) {
	r := gin.New()
	var chain string
	r.Use(func(c *gin.Context) { chain = strings.Join(c.HandlerNames(), " ") })
	Probes(r)
	for _, route := range r.Routes() {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), route.Method, route.Path, nil))
		auth := ".AuthToken"
		if route.Path == "/api/v1/probe/exchange" {
			auth = ".ProbeAuth"
		} else if !strings.Contains(chain, ".ProbeAdmin") {
			t.Fatal("missing admin gate")
		}
		if w.Code != 401 && w.Code != 403 || !strings.Contains(chain, auth) || strings.Index(chain, auth) >= strings.Index(chain, ".DemoModeRestrict") {
			t.Fatalf("unprotected %s", route.Path)
		}
	}
}
