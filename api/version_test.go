package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"sublink/internal/restoremode"

	"github.com/gin-gonic/gin"
)

func TestGetVersionReportsRestoreMode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SUBLINK_FEATURE", "")
	t.Setenv(restoremode.EnvName, "")

	router := gin.New()
	router.GET("/api/v1/version", GetVersion("v-test"))

	request := func(t *testing.T) struct {
		Code int `json:"code"`
		Data struct {
			Version     string   `json:"version"`
			Features    []string `json:"features"`
			RestoreMode bool     `json:"restoreMode"`
		} `json:"data"`
	} {
		t.Helper()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/version", nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status=%d", recorder.Code)
		}
		var body struct {
			Code int `json:"code"`
			Data struct {
				Version     string   `json:"version"`
				Features    []string `json:"features"`
				RestoreMode bool     `json:"restoreMode"`
			} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	normal := request(t)
	if normal.Code != 200 || normal.Data.Version != "v-test" || normal.Data.RestoreMode || slices.Contains(normal.Data.Features, "restore_mode") {
		t.Fatalf("unexpected normal response: %+v", normal)
	}

	t.Setenv(restoremode.EnvName, "1")
	restore := request(t)
	if restore.Code != 200 || restore.Data.Version != "v-test" || !restore.Data.RestoreMode || !slices.Contains(restore.Data.Features, "restore_mode") {
		t.Fatalf("unexpected restore response: %+v", restore)
	}
}
