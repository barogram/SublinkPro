package mihomo

// ProbeMetadata runs only the controller checks omitted by the remote worker.
func ProbeMetadata(link string, d CheckDialer, country, quality bool, ipURL, qualityURL string) (string, *QualityCheckResult) {
	if !country && !quality {
		return "", nil
	}
	p, err := GetMihomoAdapterForCheck(link, d)
	if err != nil {
		return "", nil
	}
	defer func() { _ = p.Close() }()
	var ip string
	var q *QualityCheckResult
	if country {
		ip = fetchLandingIPWithAdapter(p, ipURL)
	}
	if quality {
		q = FetchQualityWithAdapter(p, qualityURL)
	}
	return ip, q
}
