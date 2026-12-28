package unlock

import (
	"errors"
	"net/http"
	"testing"

	"sublink/models"
)

func googleMapsPage(region string) *unlockHTTPResponse {
	return unlockTestResponse(http.StatusOK, "https://www.google.com/maps?hl=en", `[["en","`+region+`","United States"]]`)
}

func googlePlayPage(region string) *unlockHTTPResponse {
	return unlockTestResponse(http.StatusOK, "https://play.google.com/store/apps?hl=en", `{"fjF0tb":"`+region+`"}`)
}

func TestEvaluateGoogleRegionProbes(t *testing.T) {
	runtime := UnlockRuntime{LandingCountry: "US"}
	tests := []struct {
		name       string
		maps, play *unlockHTTPResponse
		mapsErr    error
		playErr    error
		wantStatus string
		wantRegion string
		wantReason string
	}{
		{name: "matching non-cn", maps: googleMapsPage("us"), play: googlePlayPage("US"), wantStatus: models.UnlockStatusAvailable, wantRegion: "US"},
		{name: "both cn", maps: googleMapsPage("cn"), play: googlePlayPage("CN"), wantStatus: models.UnlockStatusRestricted, wantRegion: "CN", wantReason: "region_cn"},
		{name: "conflict", maps: googleMapsPage("us"), play: googlePlayPage("JP"), wantStatus: models.UnlockStatusUnknown, wantReason: "google_region_conflict"},
		{name: "single signal is incomplete", maps: googleMapsPage("us"), wantStatus: models.UnlockStatusUnknown, wantReason: "google_region_incomplete"},
		{name: "single cn does not prove cn", maps: googleMapsPage("cn"), wantStatus: models.UnlockStatusUnknown, wantReason: "google_region_incomplete"},
		{name: "google.cn redirect", maps: unlockTestResponse(http.StatusOK, "https://www.google.cn/maps", ""), play: unlockTestResponse(http.StatusOK, "https://play.google.cn/store", ""), wantStatus: models.UnlockStatusRestricted, wantRegion: "CN", wantReason: "region_cn"},
		{name: "consent", maps: unlockTestResponse(http.StatusOK, "https://consent.google.com/v?gl=DE", ""), play: googlePlayPage("DE"), wantStatus: models.UnlockStatusUnknown, wantReason: "consent_required"},
		{name: "challenge", maps: unlockTestResponse(http.StatusOK, "https://www.google.com/maps", "Checking your browser"), play: googlePlayPage("US"), wantStatus: models.UnlockStatusUnknown, wantReason: "cloudflare_challenge"},
		{name: "both failed", mapsErr: errors.New("dial failed"), playErr: errors.New("dial failed"), wantStatus: models.UnlockStatusError, wantReason: "dial failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := evaluateGoogleRegionProbes(runtime, tt.maps, tt.play, tt.mapsErr, tt.playErr)
			assertUnlockResult(t, result, models.UnlockProviderGoogleRegion, tt.wantStatus, tt.wantRegion, tt.wantReason, "")
		})
	}
}

func TestEvaluateGoogleSearchProbe(t *testing.T) {
	runtime := UnlockRuntime{LandingCountry: "JP"}
	tests := []struct {
		name       string
		resp       *unlockHTTPResponse
		wantStatus string
		wantRegion string
		wantReason string
	}{
		{name: "available", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `<div id="search">results</div>`), wantStatus: models.UnlockStatusAvailable, wantRegion: "JP"},
		{name: "js shell entry", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `<html><head><title>Google Search</title></head><body><div id="yvlrue"></div><a href="/httpservice/retry/enablejs">enablejs</a></body></html>`), wantStatus: models.UnlockStatusUnknown, wantReason: "search_marker_missing"},
		{name: "empty main shell", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `<html><body><div id="main"></div></body></html>`), wantStatus: models.UnlockStatusUnknown, wantReason: "search_marker_missing"},
		{name: "title only shell", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `<html><head><title>Google Search</title></head><body></body></html>`), wantStatus: models.UnlockStatusUnknown, wantReason: "search_marker_missing"},
		{name: "enablejs only shell", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `<html><body><a href="/httpservice/retry/enablejs?sei=abc">enablejs</a></body></html>`), wantStatus: models.UnlockStatusUnknown, wantReason: "search_marker_missing"},
		{name: "google cn host", resp: unlockTestResponse(http.StatusOK, "https://www.google.cn/search?q=github", `<div id="search"></div>`), wantStatus: models.UnlockStatusRestricted, wantRegion: "CN", wantReason: "google_cn"},
		{name: "body google cn marker", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `see www.google.cn`), wantStatus: models.UnlockStatusRestricted, wantRegion: "CN", wantReason: "google_cn"},
		{name: "consent", resp: unlockTestResponse(http.StatusOK, "https://consent.google.com/v?gl=DE", ""), wantStatus: models.UnlockStatusUnknown, wantReason: "consent_required"},
		{name: "sorry page", resp: unlockTestResponse(http.StatusTooManyRequests, "https://www.google.com/sorry/index", ""), wantStatus: models.UnlockStatusUnknown, wantReason: "challenge"},
		{name: "rate limited", resp: unlockTestResponse(http.StatusTooManyRequests, "https://www.google.com/search?q=github", ""), wantStatus: models.UnlockStatusUnknown, wantReason: "status_429"},
		{name: "legal block", resp: unlockTestResponse(http.StatusUnavailableForLegalReasons, "https://www.google.com/search?q=github", ""), wantStatus: models.UnlockStatusRestricted, wantReason: "status_451"},
		{name: "marker missing", resp: unlockTestResponse(http.StatusOK, "https://www.google.com/search?q=github", `<html>empty shell</html>`), wantStatus: models.UnlockStatusUnknown, wantReason: "search_marker_missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := evaluateGoogleSearchProbe(runtime, tt.resp)
			assertUnlockResult(t, result, models.UnlockProviderGoogleSearch, tt.wantStatus, tt.wantRegion, tt.wantReason, "")
		})
	}
}
