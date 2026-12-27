package routers

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProfileClientRoutes(t *testing.T) {
	r := gin.New()
	var chain string
	r.Use(func(c *gin.Context) { chain = strings.Join(c.HandlerNames(), " ") })
	Settings(r)
	for _, method := range []string{"GET", "POST"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/settings/profile-clients", nil))
		if w.Code != http.StatusForbidden || !strings.Contains(chain, ".AuthToken") {
			t.Fatalf("missing authentication on %s", method)
		}
		if method == "POST" && strings.Index(chain, ".DemoModeRestrict") <= strings.Index(chain, ".AuthToken") {
			t.Fatal("missing demo restriction after authentication")
		}
	}
}
