package unlock

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sublink/models"
)

const museProbeBodyLimit = 2 * 1024 * 1024

var museRegionPattern = regexp.MustCompile(`(?m)^loc=([A-Z]{2})\r?$`)

// Confirmed markets for the generic Muse preset. Unknown exits never become a
// positive result.
var museSupportedRegions = map[string]bool{
	"US": true,
	"CA": true,
	"SG": true,
	"JP": true,
	"MX": true,
	"GB": true,
}

type museUnlockChecker struct{}

func (museUnlockChecker) Key() string { return models.UnlockProviderMuse }

func (museUnlockChecker) Aliases() []string { return []string{"muse", "muse_ai"} }

func (museUnlockChecker) Meta() models.UnlockProviderMeta {
	return models.UnlockProviderMeta{Value: models.UnlockProviderMuse, Label: "Muse", Description: "检测 Muse AI 登录入口及开放地区", Category: "ai"}
}

func (museUnlockChecker) RenameVariableMeta() models.UnlockRenameVariableMeta {
	return models.UnlockRenameVariableMeta{Provider: models.UnlockProviderMuse}
}

func (museUnlockChecker) Check(runtime UnlockRuntime) models.UnlockProviderResult {
	page, err := fetchUnlockProbeWithBodyLimit(runtime, "https://muse.ai/chat", nil, museProbeBodyLimit)
	if err != nil {
		return models.UnlockProviderResult{Provider: models.UnlockProviderMuse, Status: models.UnlockStatusError, Reason: err.Error()}
	}
	if !musePageLoginVisible(page) {
		return evaluateMuseUnlockProbe(runtime, page, nil, nil)
	}
	trace, traceErr := fetchUnlockProbe(runtime, "https://www.cloudflare.com/cdn-cgi/trace", nil)
	return evaluateMuseUnlockProbe(runtime, page, trace, traceErr)
}

func musePageLoginVisible(resp *unlockHTTPResponse) bool {
	if resp == nil || resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return false
	}
	if isCloudflareChallenge(resp) {
		return false
	}
	body := strings.ToLower(resp.Body)
	return strings.Contains(body, "hatch.login") && strings.Contains(body, "landing-hero-login") && strings.Contains(body, "muse")
}

func evaluateMuseUnlockProbe(runtime UnlockRuntime, page, trace *unlockHTTPResponse, traceErr error) models.UnlockProviderResult {
	result := models.UnlockProviderResult{Provider: models.UnlockProviderMuse}
	if page == nil {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "no_response"
		return result
	}
	if page.StatusCode == http.StatusForbidden && isCloudflareChallenge(page) {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "cloudflare_challenge"
		return result
	}
	if isCloudflareChallenge(page) {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "cloudflare_challenge"
		return result
	}
	body := strings.ToLower(page.Body)
	if containsAny(body, []string{
		"not available in your country",
		"not available in your region",
		"isn't available in your",
		"is not available in your",
		"unsupported_country",
		"app-unavailable-in-region",
	}) {
		result.Status = models.UnlockStatusRestricted
		result.Reason = "region_blocked"
		return result
	}
	if !musePageLoginVisible(page) {
		if page.StatusCode >= http.StatusInternalServerError {
			result.Reason = fmt.Sprintf("status_%d", page.StatusCode)
		} else if page.StatusCode < http.StatusOK || page.StatusCode >= http.StatusMultipleChoices {
			result.Reason = fmt.Sprintf("status_%d", page.StatusCode)
		} else {
			result.Reason = "page_marker_missing"
		}
		result.Status = models.UnlockStatusUnknown
		return result
	}
	if traceErr != nil || trace == nil {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "region_trace_missing"
		return result
	}
	if isCloudflareChallenge(trace) {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "region_trace_challenge"
		return result
	}
	matches := museRegionPattern.FindStringSubmatch(trace.RawBody)
	if len(matches) < 2 {
		result.Status = models.UnlockStatusUnknown
		result.Reason = "region_trace_missing"
		return result
	}
	region := strings.ToUpper(strings.TrimSpace(matches[1]))
	if !museSupportedRegions[region] {
		result.Status = models.UnlockStatusUnknown
		result.Region = region
		result.Reason = "region_unconfirmed"
		return result
	}
	result.Status = models.UnlockStatusAvailable
	result.Region = region
	return result
}

func init() {
	RegisterUnlockChecker(museUnlockChecker{})
}
