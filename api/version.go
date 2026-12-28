package api

import (
	"slices"
	"sublink/config"
	"sublink/internal/restoremode"
	"sublink/utils"

	"github.com/gin-gonic/gin"
)

// GetVersion 返回当前版本号和启用的功能列表。
func GetVersion(version string) gin.HandlerFunc {
	return func(c *gin.Context) {
		restoreMode := restoremode.Enabled()
		features := config.GetEnabledFeatures()
		if restoreMode && !slices.Contains(features, "restore_mode") {
			features = append(features, "restore_mode")
		}
		utils.OkDetailed(c, "获取版本成功", gin.H{
			"version":     version,
			"features":    features,
			"restoreMode": restoreMode,
		})
	}
}
