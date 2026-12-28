package unlock

import (
	"errors"
	"net/http"
	"testing"

	"sublink/models"
)

func museLoginPage() *unlockHTTPResponse {
	return unlockTestResponse(http.StatusOK, "https://muse.ai/chat", `<html><script src="/hatch.login.js"></script><body><main class="landing-hero-login">Muse</main></body></html>`)
}

func museTrace(region string) *unlockHTTPResponse {
	return unlockTestResponse(http.StatusOK, "https://www.cloudflare.com/cdn-cgi/trace", "ip=203.0.113.10\nloc="+region+"\n")
}

func TestEvaluateMuseUnlockProbe(t *testing.T) {
	runtime := UnlockRuntime{LandingCountry: "US"}
	tests := []struct {
		name       string
		page       *unlockHTTPResponse
		trace      *unlockHTTPResponse
		traceErr   error
		wantStatus string
		wantRegion string
		wantReason string
	}{
		{name: "verified us", page: museLoginPage(), trace: museTrace("US"), wantStatus: models.UnlockStatusAvailable, wantRegion: "US"},
		{name: "verified jp", page: museLoginPage(), trace: museTrace("JP"), wantStatus: models.UnlockStatusAvailable, wantRegion: "JP"},
		{name: "unconfirmed region", page: museLoginPage(), trace: museTrace("IN"), wantStatus: models.UnlockStatusUnknown, wantRegion: "IN", wantReason: "region_unconfirmed"},
		{name: "trace fails", page: museLoginPage(), traceErr: errors.New("timeout"), wantStatus: models.UnlockStatusUnknown, wantReason: "region_trace_missing"},
		{name: "blocked region", page: unlockTestResponse(http.StatusOK, "https://muse.ai/chat", "Muse is not available in your region"), wantStatus: models.UnlockStatusRestricted, wantReason: "region_blocked"},
		{name: "marker missing", page: unlockTestResponse(http.StatusOK, "https://muse.ai/chat", "<html>landing</html>"), wantStatus: models.UnlockStatusUnknown, wantReason: "page_marker_missing"},
		{name: "challenge", page: unlockTestResponse(http.StatusOK, "https://muse.ai/chat", "<title>Just a moment...</title> Checking your browser"), wantStatus: models.UnlockStatusUnknown, wantReason: "cloudflare_challenge"},
		{name: "server error", page: unlockTestResponse(http.StatusBadGateway, "https://muse.ai/chat", ""), wantStatus: models.UnlockStatusUnknown, wantReason: "status_502"},
		{name: "missing trace", page: unlockTestResponse(http.StatusOK, "https://muse.ai/chat", `<script>hatch.login</script><div class="landing-hero-login">Muse</div>`), trace: unlockTestResponse(http.StatusOK, "https://www.cloudflare.com/cdn-cgi/trace", "ip=203.0.113.10\n"), wantStatus: models.UnlockStatusUnknown, wantReason: "region_trace_missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := evaluateMuseUnlockProbe(runtime, tt.page, tt.trace, tt.traceErr)
			assertUnlockResult(t, result, models.UnlockProviderMuse, tt.wantStatus, tt.wantRegion, tt.wantReason, "")
		})
	}
}
