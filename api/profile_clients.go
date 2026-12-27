package api

import (
	"github.com/gin-gonic/gin"
	"strings"
	"sublink/models"
	"sublink/services"
	"sublink/utils"
)

func ListProfileClients(c *gin.Context) {
	items, err := services.ProfileClients()
	if err != nil {
		utils.FailWithMsg(c, "无法读取客户端列表")
		return
	}
	utils.OkWithData(c, items)
}

func SaveProfileClients(c *gin.Context) {
	username, ok := currentUsernameFromContext(c)
	if !ok {
		return
	}
	user := models.User{Username: username}
	if err := user.Find(); err != nil || !strings.EqualFold(user.Role, "admin") {
		utils.ForbiddenI18n(c, "仅管理员可管理客户端", "profileClients.admin", nil)
		return
	}
	var items []services.ProfileClient
	if c.ShouldBindJSON(&items) != nil {
		utils.FailWithMsg(c, "客户端格式错误")
		return
	}
	for _, item := range items {
		if item.ScriptID > 0 {
			if _, err := models.GetScriptByID(item.ScriptID); err != nil {
				utils.FailWithI18n(c, "客户端脚本不可用", "profileClients.scriptError", nil)
				return
			}
		}
		if item.DefaultTemplate != "" && checkClientProfile(item.Engine, item.DefaultTemplate) != nil {
			utils.FailWithMsg(c, "默认模板不可用或格式不匹配")
			return
		}
	}
	if err := services.SaveProfileClients(items); err != nil {
		utils.FailWithMsg(c, "请检查客户端名称、标识、别名和文件名规则")
		return
	}
	utils.OkWithData(c, items)
}
