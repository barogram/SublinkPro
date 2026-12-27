package probe

import (
	"math"
	"slices"
	"strings"
	"sublink/internal/probewire"
)

func valid(jobs []probewire.Job, rs []probewire.Result) bool {
	if len(jobs) != len(rs) {
		return false
	}
	for i, v := range rs {
		j := jobs[i]
		if j.ID != v.ID || v.Delay < 0 || v.Delay > 32000 || v.Bytes < 0 || v.Bytes > 524288 || math.IsNaN(v.Mbps) || v.Mbps < 0 || v.Mbps > 100000 {
			return false
		}
		if !slices.Contains([]string{"success", "checked", "timeout", "connection", "dns", "http", "short", "adapter", "config"}, v.Status) {
			return false
		}
		if len(j.Providers) > 0 {
			if v.Delay != 0 || v.Bytes != 0 || v.Mbps != 0 || v.Status != "checked" || len(v.Services) != len(j.Providers) {
				return false
			}
			for k, r := range v.Services {
				if !slices.Contains(j.Providers, k) || !slices.Contains([]string{"available", "restricted", "unsupported", "reachable", "error", "unknown", "partial"}, r[0]) || len(r[1]) > 32 || strings.ContainsAny(r[1], "\r\n") {
					return false
				}
			}
		} else if len(v.Services) > 0 || v.Status == "checked" {
			return false
		} else if j.Download {
			if v.Delay != 0 || (v.Status == "success") != (v.Mbps > 0) || v.Mbps > 0 && v.Bytes != 524288 {
				return false
			}
		} else if v.Bytes != 0 || v.Mbps != 0 || (v.Status == "success") != (v.Delay > 0) || v.Delay > 0 && v.Code != 204 {
			return false
		}
	}
	return true
}
