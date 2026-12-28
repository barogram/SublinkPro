package unlock

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sublink/models"
)

const (
	googleRegionProbeBodyLimit = 4 * 1024 * 1024
	googleSearchProbeBodyLimit = 512 * 1024
)

var (
	googleMapsRegionPattern = regexp.MustCompile(`\["en","([a-z]{2})","[^"]{1,80}"\]`)
	googlePlayRegionPattern = regexp.MustCompile(`"(?:fjF0tb|zQmIje)":"([A-Z]{2})"`)
)

func googleProbeHeaders() map[string]string {
	return map[string]string{
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "en-US,en;q=0.9",
	}
}

type googleRegionUnlockChecker struct{}

func (googleRegionUnlockChecker) Key() string { return models.UnlockProviderGoogleRegion }

func (googleRegionUnlockChecker) Aliases() []string { return []string{"google"} }

func (googleRegionUnlockChecker) Meta() models.UnlockProviderMeta {
	return models.UnlockProviderMeta{Value: models.UnlockProviderGoogleRegion, Label: "Google 地区", Description: "核对 Google Maps 与 Play 的地区信号，确认具体地区及是否非 CN", Category: "ai"}
}

func (googleRegionUnlockChecker) RenameVariableMeta() models.UnlockRenameVariableMeta {
	return models.UnlockRenameVariableMeta{Provider: models.UnlockProviderGoogleRegion}
}

func (googleRegionUnlockChecker) Check(runtime UnlockRuntime) models.UnlockProviderResult {
	mapsResp, mapsErr := fetchUnlockProbeWithBodyLimit(runtime, "https://www.google.com/maps?hl=en", googleProbeHeaders(), googleRegionProbeBodyLimit)
	playResp, playErr := fetchUnlockProbeWithBodyLimit(runtime, "https://play.google.com/store/apps?hl=en", googleProbeHeaders(), googleRegionProbeBodyLimit)
	return evaluateGoogleRegionProbes(runtime, mapsResp, playResp, mapsErr, playErr)
}

type googleRegionSignal struct {
	region     string
	available  bool
	consent    bool
	challenged bool
}

func readGoogleRegionSignal(resp *unlockHTTPResponse, pattern *regexp.Regexp) googleRegionSignal {
	if resp == nil {
		return googleRegionSignal{}
	}
	if parsed, err := url.Parse(strings.TrimSpace(resp.FinalURL)); err == nil {
		host := strings.ToLower(parsed.Hostname())
		if host == "google.cn" || strings.HasSuffix(host, ".google.cn") {
			return googleRegionSignal{region: "CN", available: true}
		}
		if isGoogleConsentURL(resp.FinalURL) {
			return googleRegionSignal{consent: true}
		}
	}
	if isCloudflareChallenge(resp) {
		return googleRegionSignal{challenged: true}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return googleRegionSignal{}
	}
	if matches := pattern.FindStringSubmatch(resp.RawBody); len(matches) >= 2 {
		region := strings.ToUpper(strings.TrimSpace(matches[1]))
		if len(region) == 2 {
			return googleRegionSignal{region: region, available: true}
		}
	}
	return googleRegionSignal{}
}

func evaluateGoogleRegionProbes(runtime UnlockRuntime, mapsResp, playResp *unlockHTTPResponse, mapsErr, playErr error) models.UnlockProviderResult {
	result := models.UnlockProviderResult{Provider: models.UnlockProviderGoogleRegion}
	maps := readGoogleRegionSignal(mapsResp, googleMapsRegionPattern)
	play := readGoogleRegionSignal(playResp, googlePlayRegionPattern)

	if maps.consent || play.consent {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "consent_required"
		return result
	}
	if maps.challenged || play.challenged {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "cloudflare_challenge"
		return result
	}
	if !maps.available && !play.available {
		if mapsErr != nil && playErr != nil {
			result.Status = models.UnlockStatusError
			result.Reason = mapsErr.Error()
			return result
		}
		result.Status = models.UnlockStatusUnknown
		result.Reason = "google_region_missing"
		return result
	}
	if !maps.available || !play.available {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "google_region_incomplete"
		return result
	}
	if maps.region != play.region {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "google_region_conflict"
		return result
	}
	if maps.region == "CN" {
		result.Status = models.UnlockStatusRestricted
		result.Region = "CN"
		result.Reason = "region_cn"
		return result
	}
	result.Status = models.UnlockStatusAvailable
	result.Region = maps.region
	return result
}

type googleSearchUnlockChecker struct{}

func (googleSearchUnlockChecker) Key() string { return models.UnlockProviderGoogleSearch }

func (googleSearchUnlockChecker) Aliases() []string { return []string{"google_search"} }

func (googleSearchUnlockChecker) Meta() models.UnlockProviderMeta {
	return models.UnlockProviderMeta{Value: models.UnlockProviderGoogleSearch, Label: "Google 搜索", Description: "检测普通 Google 搜索入口是否可用", Category: "search"}
}

func (googleSearchUnlockChecker) RenameVariableMeta() models.UnlockRenameVariableMeta {
	return models.UnlockRenameVariableMeta{Provider: models.UnlockProviderGoogleSearch}
}

func (googleSearchUnlockChecker) Check(runtime UnlockRuntime) models.UnlockProviderResult {
	resp, err := fetchUnlockProbeWithBodyLimit(runtime, "https://www.google.com/search?q=github&hl=en&num=10", googleProbeHeaders(), googleSearchProbeBodyLimit)
	if err != nil {
		return models.UnlockProviderResult{Provider: models.UnlockProviderGoogleSearch, Status: models.UnlockStatusError, Reason: err.Error()}
	}
	return evaluateGoogleSearchProbe(runtime, resp)
}

func evaluateGoogleSearchProbe(runtime UnlockRuntime, resp *unlockHTTPResponse) models.UnlockProviderResult {
	result := models.UnlockProviderResult{Provider: models.UnlockProviderGoogleSearch}
	if resp == nil {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "no_response"
		return result
	}
	if parsed, err := url.Parse(strings.TrimSpace(resp.FinalURL)); err == nil {
		host := strings.ToLower(parsed.Hostname())
		if host == "google.cn" || strings.HasSuffix(host, ".google.cn") {
			result.Status = models.UnlockStatusRestricted
			result.Region = "CN"
			result.Reason = "google_cn"
			return result
		}
		if strings.EqualFold(host, "consent.google.com") {
			result.Status = models.UnlockStatusUnknown
			result.Reason = "consent_required"
			return result
		}
		if strings.Contains(strings.ToLower(parsed.Path), "/sorry") {
			result.Status = models.UnlockStatusUnknown
			result.Reason = "challenge"
			return result
		}
	}
	if strings.Contains(resp.Body, "www.google.cn") {
		result.Status = models.UnlockStatusRestricted
		result.Region = "CN"
		result.Reason = "google_cn"
		return result
	}
	if isCloudflareChallenge(resp) || strings.Contains(resp.Body, "unusual traffic") || strings.Contains(resp.Body, "/sorry/") {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "challenge"
		return result
	}
	switch {
	case resp.StatusCode == http.StatusUnavailableForLegalReasons:
		result.Status = models.UnlockStatusRestricted
		result.Reason = "status_451"
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		result.Status = models.UnlockStatusUnknown
		result.Reason = fmt.Sprintf("status_%d", resp.StatusCode)
	case resp.StatusCode >= http.StatusInternalServerError:
		result.Status = models.UnlockStatusUnknown
		result.Reason = fmt.Sprintf("status_%d", resp.StatusCode)
	case resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices:
		result.Status = models.UnlockStatusUnknown
		result.Reason = fmt.Sprintf("status_%d", resp.StatusCode)
	case !googleSearchMarkersPresent(resp.Body):
		result.Status = models.UnlockStatusUnknown
		result.Reason = "search_marker_missing"
	default:
		result.Status = models.UnlockStatusAvailable
		result.Region = runtime.LandingCountry
	}
	return result
}

func googleSearchMarkersPresent(body string) bool {
	// Google answers non-JS clients with a 200 "Google Search" shell that
	// points at /httpservice/retry/enablejs and id="yvlrue". It still proves
	// the search entry is reachable without a consent/captcha/region block.
	for _, marker := range []string{
		`id="search"`, `id="rso"`, `id="result-stats"`, `id="main"`,
		`enablejs`, `id="yvlrue"`, `<title>google search`,
	} {
		if strings.Contains(body, marker) {
			return true
		}
	}
	return false
}

func init() {
	RegisterUnlockChecker(googleRegionUnlockChecker{})
	RegisterUnlockChecker(googleSearchUnlockChecker{})
}
