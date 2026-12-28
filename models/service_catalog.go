package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"sublink/database"

	"gorm.io/gorm"
)

const ServiceCatalogPolicySettingKey = "service_catalog_policy"

const (
	DefaultServiceCatalogServicePattern = `{lock}{region} {service}{exit}{index}`
	DefaultServiceCatalogGenericPattern = `{lock}{region} {exit}{index}`
)

// CatalogService describes one service list. Provider supplies the
// authoritative status and region; SupportProviders must also be available;
// NonCNProviders must be available and report a region that is not CN.
type CatalogService struct {
	Key              string   `json:"key"`
	Label            string   `json:"label"`
	Provider         string   `json:"provider"`
	SupportProviders []string `json:"supportProviders,omitempty"`
	NonCNProviders   []string `json:"nonCNProviders,omitempty"`
	Enabled          bool     `json:"enabled"`
}

// ServiceCatalogPolicy is the persisted configuration for generated service
// lists and their display names. Empty optional fields normalize to defaults.
type ServiceCatalogPolicy struct {
	MinSpeedKiBps           int               `json:"minSpeedKiBps"`
	MaxSpeedAgeHours        int               `json:"maxSpeedAgeHours"`
	MaxConnectivityAgeHours int               `json:"maxConnectivityAgeHours"`
	MaxUnlockAgeHours       int               `json:"maxUnlockAgeHours"`
	EvidenceExecutor        string            `json:"evidenceExecutor,omitempty"`
	Services                []CatalogService  `json:"services"`
	RegionNames             map[string]string `json:"regionNames,omitempty"`
	RegionOrder             []string          `json:"regionOrder,omitempty"`
	LockedSources           []string          `json:"lockedSources,omitempty"`
	LockedGroups            []string          `json:"lockedGroups,omitempty"`
	LockedTags              []string          `json:"lockedTags,omitempty"`
	LockMarker              string            `json:"lockMarker,omitempty"`
	ServiceNamePattern      string            `json:"serviceNamePattern,omitempty"`
	GenericNamePattern      string            `json:"genericNamePattern,omitempty"`
}

// ServiceCatalogEntry is one generated output name. It references a source
// line without storing connection details or secrets.
type ServiceCatalogEntry struct {
	LineID      int               `json:"lineId"`
	Fingerprint string            `json:"fingerprint"`
	Name        string            `json:"name"`
	Service     string            `json:"service,omitempty"`
	Region      string            `json:"region"`
	ExitType    string            `json:"exitType,omitempty"`
	Locked      bool              `json:"locked"`
	Index       int               `json:"index"`
	Source      string            `json:"source,omitempty"`
	Protocol    string            `json:"protocol,omitempty"`
	Group       string            `json:"group,omitempty"`
	Evidence    map[string]string `json:"evidence,omitempty"`
	ExpiresAt   string            `json:"expiresAt,omitempty"`
}

type ServiceCatalogServiceSummary struct {
	Key           string `json:"key"`
	Label         string `json:"label"`
	Enabled       bool   `json:"enabled"`
	PlannedLines  int    `json:"plannedLines"`
	ActualLines   int    `json:"actualLines"`
	ValidReceipts int    `json:"validReceipts"`
	EntryCount    int    `json:"entryCount"`
	Missing       int    `json:"missing"`
	ManualOnly    int    `json:"manualOnly"`
	ManualLineIDs []int  `json:"manualLineIds,omitempty"`
}

type ServiceCatalogSummary struct {
	TotalLines        int                            `json:"totalLines"`
	Isolated          int                            `json:"isolated"`
	Unreachable       int                            `json:"unreachable"`
	StaleConnectivity int                            `json:"staleConnectivity"`
	NotMeasured       int                            `json:"notMeasured"`
	StaleSpeed        int                            `json:"staleSpeed"`
	LowSpeed          int                            `json:"lowSpeed"`
	Qualified         int                            `json:"qualified"`
	GenericEntries    int                            `json:"genericEntries"`
	ServiceEntries    int                            `json:"serviceEntries"`
	TotalEntries      int                            `json:"totalEntries"`
	Services          []ServiceCatalogServiceSummary `json:"services"`
}

// ServiceCatalogSnapshot stores an immutable generated catalog version.
type ServiceCatalogSnapshot struct {
	ID          int       `gorm:"primaryKey" json:"-"`
	Version     int       `gorm:"uniqueIndex;not null" json:"version"`
	Active      bool      `gorm:"index;not null;default:false" json:"active"`
	CreatedAt   time.Time `json:"createdAt"`
	CreatedBy   string    `gorm:"size:64" json:"createdBy"`
	PolicyJSON  string    `gorm:"type:text" json:"-"`
	SummaryJSON string    `gorm:"type:text" json:"-"`
	EntriesJSON string    `gorm:"type:text" json:"-"`
}

func (ServiceCatalogSnapshot) TableName() string { return "service_catalog_snapshots" }

func defaultRegionNames() map[string]string {
	return map[string]string{
		"US": "美国", "JP": "日本", "SG": "新加坡", "HK": "香港", "TW": "台湾",
		"KR": "韩国", "GB": "英国", "DE": "德国", "CA": "加拿大", "AU": "澳大利亚",
		"FR": "法国", "NL": "荷兰", "IT": "意大利", "ES": "西班牙", "CH": "瑞士",
		"SE": "瑞典", "FI": "芬兰", "NO": "挪威", "DK": "丹麦", "IE": "爱尔兰",
		"AT": "奥地利", "BE": "比利时", "PL": "波兰", "PT": "葡萄牙", "CZ": "捷克",
		"IN": "印度", "BR": "巴西", "MX": "墨西哥", "AR": "阿根廷", "TR": "土耳其",
		"AE": "阿联酋", "IL": "以色列", "TH": "泰国", "VN": "越南", "MY": "马来西亚",
		"ID": "印度尼西亚", "PH": "菲律宾", "NZ": "新西兰", "RU": "俄罗斯",
		"CN": "中国", "MO": "澳门",
	}
}

// DefaultServiceCatalogPolicy returns the generic defaults. Detection
// thresholds are opt-in so existing data does not silently change.
func DefaultServiceCatalogPolicy() ServiceCatalogPolicy {
	return ServiceCatalogPolicy{
		MaxSpeedAgeHours:        48,
		MaxConnectivityAgeHours: 48,
		MaxUnlockAgeHours:       48,
		LockMarker:              "🔒",
		RegionNames:             defaultRegionNames(),
		RegionOrder:             []string{"US", "JP", "SG"},
		ServiceNamePattern:      DefaultServiceCatalogServicePattern,
		GenericNamePattern:      DefaultServiceCatalogGenericPattern,
		Services: []CatalogService{
			{Key: "youtube", Label: "YouTube", Provider: "youtube_premium", NonCNProviders: []string{"google_region"}, Enabled: true},
			{Key: "google", Label: "Google", Provider: "google_region", SupportProviders: []string{"google_search"}, NonCNProviders: []string{"google_region"}, Enabled: true},
			{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true},
			{Key: "gemini", Label: "Gemini", Provider: "gemini", Enabled: true},
			{Key: "claude", Label: "Claude", Provider: "claude", Enabled: true},
			{Key: "muse", Label: "Muse", Provider: "muse", Enabled: true},
			{Key: "netflix", Label: "Netflix", Provider: "netflix", Enabled: true},
			{Key: "disney", Label: "Disney+", Provider: "disney", Enabled: true},
		},
	}
}

func normalizeCatalogStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func normalizeProviderList(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		key := NormalizeUnlockProvider(value)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// NormalizeServiceCatalogPolicy validates and fills defaults without mutating
// the caller's maps or slices.
func NormalizeServiceCatalogPolicy(input ServiceCatalogPolicy) (ServiceCatalogPolicy, error) {
	policy := input
	if policy.MinSpeedKiBps < 0 || policy.MinSpeedKiBps > 1<<30 {
		return policy, errors.New("速度门槛必须在 0 到 1 GiB/s 之间")
	}
	if policy.MaxSpeedAgeHours < 0 || policy.MaxSpeedAgeHours > 24*30 {
		return policy, errors.New("速度有效期必须在 0 到 720 小时之间")
	}
	if policy.MaxConnectivityAgeHours < 0 || policy.MaxConnectivityAgeHours > 24*30 {
		return policy, errors.New("连通性有效期必须在 0 到 720 小时之间")
	}
	if policy.MaxUnlockAgeHours < 0 || policy.MaxUnlockAgeHours > 24*30 {
		return policy, errors.New("解锁结果有效期必须在 0 到 720 小时之间")
	}
	if policy.MaxSpeedAgeHours == 0 {
		policy.MaxSpeedAgeHours = 48
	}
	if policy.MaxConnectivityAgeHours == 0 {
		policy.MaxConnectivityAgeHours = 48
	}
	if policy.MaxUnlockAgeHours == 0 {
		policy.MaxUnlockAgeHours = 48
	}
	if strings.TrimSpace(policy.LockMarker) == "" {
		policy.LockMarker = "🔒"
	}
	if strings.TrimSpace(policy.ServiceNamePattern) == "" {
		policy.ServiceNamePattern = DefaultServiceCatalogServicePattern
	}
	if strings.TrimSpace(policy.GenericNamePattern) == "" {
		policy.GenericNamePattern = DefaultServiceCatalogGenericPattern
	}
	for _, pattern := range []string{policy.ServiceNamePattern, policy.GenericNamePattern} {
		if !strings.Contains(pattern, "{region}") || !strings.Contains(pattern, "{index}") {
			return policy, errors.New("命名模板必须包含 {region} 和 {index}")
		}
	}
	names := defaultRegionNames()
	for key, value := range input.RegionNames {
		code := strings.ToUpper(strings.TrimSpace(key))
		if code == "" || strings.TrimSpace(value) == "" {
			continue
		}
		names[code] = strings.TrimSpace(value)
	}
	policy.RegionNames = names
	order := make([]string, 0, len(input.RegionOrder))
	for _, code := range input.RegionOrder {
		code = strings.ToUpper(strings.TrimSpace(code))
		if code == "" {
			continue
		}
		order = append(order, code)
	}
	if len(order) == 0 {
		order = []string{"US", "JP", "SG"}
	}
	policy.RegionOrder = normalizeCatalogStrings(order)
	policy.EvidenceExecutor = strings.TrimSpace(policy.EvidenceExecutor)
	policy.LockedSources = normalizeCatalogStrings(policy.LockedSources)
	policy.LockedGroups = normalizeCatalogStrings(policy.LockedGroups)
	policy.LockedTags = normalizeCatalogStrings(policy.LockedTags)

	if len(policy.Services) == 0 {
		policy.Services = DefaultServiceCatalogPolicy().Services
	}
	services := make([]CatalogService, 0, len(policy.Services))
	seen := map[string]bool{}
	for _, item := range policy.Services {
		item.Key = NormalizeUnlockProvider(item.Key)
		if item.Key == "" || len(item.Key) > 48 {
			return policy, fmt.Errorf("服务标识无效: %q", item.Key)
		}
		if seen[item.Key] {
			return policy, fmt.Errorf("服务标识重复: %s", item.Key)
		}
		seen[item.Key] = true
		item.Provider = NormalizeUnlockProvider(item.Provider)
		if item.Provider == "" {
			return policy, fmt.Errorf("服务 %s 缺少检测 Provider", item.Key)
		}
		item.Label = strings.TrimSpace(item.Label)
		if item.Label == "" {
			item.Label = item.Key
		}
		if len(item.Label) > 48 {
			return policy, fmt.Errorf("服务 %s 的显示名称过长", item.Key)
		}
		item.SupportProviders = normalizeProviderList(item.SupportProviders)
		item.NonCNProviders = normalizeProviderList(item.NonCNProviders)
		services = append(services, item)
	}
	policy.Services = services
	return policy, nil
}

func LoadServiceCatalogPolicy() (ServiceCatalogPolicy, error) {
	settings, err := GetSettings([]string{ServiceCatalogPolicySettingKey})
	if err != nil {
		return ServiceCatalogPolicy{}, err
	}
	raw, ok := settings[ServiceCatalogPolicySettingKey]
	if !ok || strings.TrimSpace(raw) == "" {
		return NormalizeServiceCatalogPolicy(DefaultServiceCatalogPolicy())
	}
	policy := DefaultServiceCatalogPolicy()
	if err := json.Unmarshal([]byte(raw), &policy); err != nil {
		return ServiceCatalogPolicy{}, errors.New("服务名单策略配置已损坏")
	}
	return NormalizeServiceCatalogPolicy(policy)
}

func SaveServiceCatalogPolicy(policy ServiceCatalogPolicy) (ServiceCatalogPolicy, error) {
	normalized, err := NormalizeServiceCatalogPolicy(policy)
	if err != nil {
		return policy, err
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return policy, err
	}
	if err := SetSetting(ServiceCatalogPolicySettingKey, string(data)); err != nil {
		return policy, err
	}
	return normalized, nil
}

func SaveServiceCatalogSnapshot(policy ServiceCatalogPolicy, summary ServiceCatalogSummary, entries []ServiceCatalogEntry, createdBy string) (ServiceCatalogSnapshot, error) {
	policyJSON, err := json.Marshal(policy)
	if err != nil {
		return ServiceCatalogSnapshot{}, err
	}
	summaryJSON, err := json.Marshal(summary)
	if err != nil {
		return ServiceCatalogSnapshot{}, err
	}
	entriesJSON, err := json.Marshal(entries)
	if err != nil {
		return ServiceCatalogSnapshot{}, err
	}
	if database.DB == nil {
		return ServiceCatalogSnapshot{}, errors.New("数据库未初始化")
	}
	var snapshot ServiceCatalogSnapshot
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		var maxVersion int
		if err := tx.Model(&ServiceCatalogSnapshot{}).Select("COALESCE(MAX(version), 0)").Scan(&maxVersion).Error; err != nil {
			return err
		}
		if err := tx.Model(&ServiceCatalogSnapshot{}).Where("active = ?", true).Update("active", false).Error; err != nil {
			return err
		}
		snapshot = ServiceCatalogSnapshot{
			Version:     maxVersion + 1,
			Active:      true,
			CreatedAt:   time.Now(),
			CreatedBy:   strings.TrimSpace(createdBy),
			PolicyJSON:  string(policyJSON),
			SummaryJSON: string(summaryJSON),
			EntriesJSON: string(entriesJSON),
		}
		return tx.Create(&snapshot).Error
	})
	return snapshot, err
}

func ListServiceCatalogSnapshots() ([]ServiceCatalogSnapshot, error) {
	rows := make([]ServiceCatalogSnapshot, 0)
	err := database.DB.Select("id", "version", "active", "created_at", "created_by", "summary_json").
		Order("version DESC").Find(&rows).Error
	return rows, err
}

func GetServiceCatalogSnapshot(version int) (ServiceCatalogSnapshot, error) {
	var row ServiceCatalogSnapshot
	err := database.DB.Where("version = ?", version).First(&row).Error
	return row, err
}

func ActiveServiceCatalogSnapshot() (ServiceCatalogSnapshot, error) {
	var row ServiceCatalogSnapshot
	err := database.DB.Where("active = ?", true).Order("version DESC").First(&row).Error
	return row, err
}

// ListServiceCatalogNodes reads all lines directly so a preview or publish
// always evaluates the committed database state.
func ListServiceCatalogNodes() ([]Node, error) {
	nodes := make([]Node, 0)
	err := database.DB.Order("id ASC").Find(&nodes).Error
	return nodes, err
}
