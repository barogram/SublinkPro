package api

import (
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"sublink/internal/probewire"
	"sublink/models"
	"sublink/services/probe"
	"sublink/utils"
)

func ProbeAdmin(c *gin.Context) {
	name, ok := currentUsernameFromContext(c)
	user := models.User{Username: name}
	if !ok || user.Find() != nil || !strings.EqualFold(user.Role, "admin") {
		c.Abort()
		if ok {
			utils.ForbiddenI18n(c, "仅管理员可管理检测端", "probe.admin", nil)
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Next()
}
func ProbeState(c *gin.Context) {
	state, err := probe.Snapshot()
	if err != nil {
		utils.FailWithI18n(c, "无法读取检测端", "probe.error", nil)
		return
	}
	utils.OkWithData(c, state)
}
func ProbeSave(c *gin.Context) {
	var input struct {
		Action string
		URL    string
		Name   string
		ID     int
		Policy *models.ProbePolicy
	}
	if c.ShouldBindJSON(&input) != nil {
		utils.FailWithI18n(c, "参数错误", "probe.invalid", nil)
		return
	}
	err := probe.ErrInvalid
	switch input.Action {
	case "url":
		err = probe.SetURL(input.ID, input.URL)
	case "register", "reveal":
		var key string
		if input.Action == "register" {
			key, err = probe.Register(input.Name, input.URL)
		} else {
			key, err = probe.Reveal(input.ID)
		}
		if err == nil {
			utils.OkWithData(c, gin.H{"token": key})
			return
		}
	case "remove":
		if input.ID > 0 {
			err = probe.Configure(models.ProbePolicy{}, input.ID)
		}
	case "save":
		if input.Policy != nil {
			err = probe.Configure(*input.Policy, 0)
		}
	}
	switch {
	case err == nil:
		ProbeState(c)
	case errors.Is(err, probe.ErrURL):
		utils.FailWithI18n(c, "请填写主控 HTTPS 根地址", "probe.invalidURL", nil)
	case errors.Is(err, probe.ErrToken):
		utils.FailWithI18n(c, "密钥不可用，请检查本机加密配置或重新添加检测端", "probe.tokenError", nil)
	case errors.Is(err, probe.ErrOffline):
		utils.FailWithI18n(c, "检测端尚未上线", "probe.offlineError", nil)
	case errors.Is(err, probe.ErrBusy):
		utils.FailWithI18n(c, "请等待检测任务完成", "probe.busy", nil)
	default:
		utils.FailWithI18n(c, "请检查名称和参数", "probe.invalid", nil)
	}
}
func ProbeAuth(c *gin.Context) {
	key, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	id := probe.Authenticate(key)
	if id == 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Set("probeID", id)
	c.Header("Cache-Control", "no-store")
	c.Next()
}
func ProbeExchange(c *gin.Context) {
	var msg probewire.Message
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if c.ShouldBindJSON(&msg) != nil {
		c.AbortWithStatus(400)
		return
	}
	b, err := probe.Exchange(c.GetInt("probeID"), msg)
	if err != nil {
		c.AbortWithStatus(409)
		return
	}
	c.JSON(200, b)
}
