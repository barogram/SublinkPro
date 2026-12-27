package routers

import (
	"sublink/api"
	"sublink/middlewares"

	"github.com/gin-gonic/gin"
)

func Enhanced(r *gin.Engine) {
	settings := r.Group("/api/v1/settings", middlewares.AuthToken)
	settings.GET("/profile-clients", api.ListProfileClients)
	settings.POST("/profile-clients", middlewares.DemoModeRestrict, api.SaveProfileClients)

	probes := settings.Group("/probes", middlewares.DemoModeRestrict, api.ProbeAdmin)
	probes.GET("", api.ProbeState)
	probes.POST("", api.ProbeSave)
	r.POST("/api/v1/probe/exchange", api.ProbeAuth, middlewares.DemoModeRestrict, api.ProbeExchange)
}
