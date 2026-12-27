package routers

import (
	"github.com/gin-gonic/gin"
	"sublink/api"
	"sublink/middlewares"
)

func Probes(r *gin.Engine) {
	admin := r.Group("/api/v1/settings/probes", middlewares.AuthToken, middlewares.DemoModeRestrict, api.ProbeAdmin)
	admin.GET("", api.ProbeState)
	admin.POST("", api.ProbeSave)
	r.POST("/api/v1/probe/exchange", api.ProbeAuth, middlewares.DemoModeRestrict, api.ProbeExchange)
}
