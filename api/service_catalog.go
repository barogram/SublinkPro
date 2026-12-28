package api

import (
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"sublink/models"
	"sublink/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type serviceCatalogBuildRequest struct {
	Policy *models.ServiceCatalogPolicy `json:"policy"`
}

type serviceCatalogSnapshotMeta struct {
	Version   int                           `json:"version"`
	Active    bool                          `json:"active"`
	CreatedAt time.Time                     `json:"createdAt"`
	CreatedBy string                        `json:"createdBy"`
	Summary   *models.ServiceCatalogSummary `json:"summary,omitempty"`
}

func serviceCatalogMetaFromRow(row models.ServiceCatalogSnapshot) serviceCatalogSnapshotMeta {
	meta := serviceCatalogSnapshotMeta{
		Version:   row.Version,
		Active:    row.Active,
		CreatedAt: row.CreatedAt,
		CreatedBy: row.CreatedBy,
	}
	if strings.TrimSpace(row.SummaryJSON) != "" {
		var summary models.ServiceCatalogSummary
		if json.Unmarshal([]byte(row.SummaryJSON), &summary) == nil {
			meta.Summary = &summary
		}
	}
	return meta
}

func resolveServiceCatalogPolicy(c *gin.Context) (models.ServiceCatalogPolicy, bool) {
	var request serviceCatalogBuildRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
			utils.FailWithMsg(c, "参数错误")
			return models.ServiceCatalogPolicy{}, false
		}
	}
	if request.Policy != nil {
		normalized, err := models.NormalizeServiceCatalogPolicy(*request.Policy)
		if err != nil {
			utils.FailWithMsg(c, err.Error())
			return models.ServiceCatalogPolicy{}, false
		}
		return normalized, true
	}
	policy, err := models.LoadServiceCatalogPolicy()
	if err != nil {
		utils.FailWithMsg(c, "无法读取服务名单策略")
		return models.ServiceCatalogPolicy{}, false
	}
	return policy, true
}

func GetServiceCatalog(c *gin.Context) {
	policy, err := models.LoadServiceCatalogPolicy()
	if err != nil {
		utils.FailWithMsg(c, "无法读取服务名单策略")
		return
	}
	var active *serviceCatalogSnapshotMeta
	row, err := models.ActiveServiceCatalogSnapshot()
	if err == nil {
		meta := serviceCatalogMetaFromRow(row)
		active = &meta
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		utils.FailWithMsg(c, "无法读取服务名单")
		return
	}
	utils.OkDetailed(c, "获取成功", gin.H{"policy": policy, "active": active})
}

func ListServiceCatalogVersions(c *gin.Context) {
	rows, err := models.ListServiceCatalogSnapshots()
	if err != nil {
		utils.FailWithMsg(c, "无法读取服务名单版本")
		return
	}
	items := make([]serviceCatalogSnapshotMeta, 0, len(rows))
	for _, row := range rows {
		items = append(items, serviceCatalogMetaFromRow(row))
	}
	utils.OkDetailed(c, "获取成功", gin.H{"items": items})
}

func GetServiceCatalogVersion(c *gin.Context) {
	version, err := strconv.Atoi(c.Param("version"))
	if err != nil || version <= 0 {
		utils.FailWithMsg(c, "无效的版本")
		return
	}
	row, err := models.GetServiceCatalogSnapshot(version)
	if err != nil {
		utils.FailWithMsg(c, "服务名单版本不存在")
		return
	}
	policy, summary, entries, err := models.ParseServiceCatalogSnapshot(row)
	if err != nil {
		utils.FailWithMsg(c, "服务名单快照损坏")
		return
	}
	utils.OkDetailed(c, "获取成功", gin.H{
		"version":   row.Version,
		"active":    row.Active,
		"createdAt": row.CreatedAt,
		"createdBy": row.CreatedBy,
		"policy":    policy,
		"summary":   summary,
		"entries":   entries,
	})
}

func SaveServiceCatalogPolicy(c *gin.Context) {
	var policy models.ServiceCatalogPolicy
	if err := c.ShouldBindJSON(&policy); err != nil {
		utils.FailWithMsg(c, "参数错误")
		return
	}
	saved, err := models.SaveServiceCatalogPolicy(policy)
	if err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}
	utils.OkDetailed(c, "保存成功", saved)
}

func PreviewServiceCatalog(c *gin.Context) {
	policy, ok := resolveServiceCatalogPolicy(c)
	if !ok {
		return
	}
	nodes, err := models.ListServiceCatalogNodes()
	if err != nil {
		utils.FailWithMsg(c, "读取节点失败")
		return
	}
	data, err := models.BuildServiceCatalog(nodes, policy, time.Now())
	if err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}
	utils.OkDetailed(c, "预览已生成", data)
}

func PublishServiceCatalog(c *gin.Context) {
	username, ok := currentUsernameFromContext(c)
	if !ok {
		return
	}
	policy, ok := resolveServiceCatalogPolicy(c)
	if !ok {
		return
	}
	nodes, err := models.ListServiceCatalogNodes()
	if err != nil {
		utils.FailWithMsg(c, "读取节点失败")
		return
	}
	data, err := models.BuildServiceCatalog(nodes, policy, time.Now())
	if err != nil {
		utils.FailWithMsg(c, err.Error())
		return
	}
	if _, err := models.SaveServiceCatalogPolicy(policy); err != nil {
		utils.FailWithMsg(c, "保存服务名单策略失败")
		return
	}
	row, err := models.SaveServiceCatalogSnapshot(policy, data.Summary, data.Entries, username)
	if err != nil {
		utils.FailWithMsg(c, "保存服务名单版本失败")
		return
	}
	meta := serviceCatalogMetaFromRow(row)
	utils.OkDetailed(c, "发布成功", gin.H{"snapshot": meta, "summary": data.Summary, "policy": policy})
}
