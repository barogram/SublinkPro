package routers

import (
	"sublink/api"
	"sublink/middlewares"

	"github.com/gin-gonic/gin"
)

// NodeCheck 注册节点检测策略相关路由
func NodeCheck(r *gin.Engine) {
	group := r.Group("/api/v1/node-check")
	group.Use(middlewares.AuthToken)
	{
		group.GET("/meta", api.GetNodeCheckMeta)
		group.GET("/jobs", api.ListNodeCheckJobs)
		group.POST("/jobs", middlewares.DemoModeRestrict, api.SaveNodeCheckJob)
		group.PUT("/jobs/:id", middlewares.DemoModeRestrict, api.SaveNodeCheckJob)
		group.DELETE("/jobs/:id", middlewares.DemoModeRestrict, api.DeleteNodeCheckJob)
		group.POST("/jobs/:id/run", middlewares.DemoModeRestrict, api.RunNodeCheckJob)

		// 策略管理
		group.GET("/profiles", api.ListNodeCheckProfiles)
		group.GET("/profiles/:id", api.GetNodeCheckProfile)
		group.POST("/profiles", middlewares.DemoModeRestrict, api.CreateNodeCheckProfile)
		group.PUT("/profiles/:id", middlewares.DemoModeRestrict, api.UpdateNodeCheckProfile)
		group.DELETE("/profiles/:id", middlewares.DemoModeRestrict, api.DeleteNodeCheckProfile)
		group.POST("/profiles/:id/run", middlewares.DemoModeRestrict, api.RunNodeCheckWithProfile)

		// 执行检测
		group.POST("/run", middlewares.DemoModeRestrict, api.RunNodeCheck)

		// 质量筛选与按服务名单
		group.GET("/catalog", api.GetServiceCatalog)
		group.GET("/catalog/versions", api.ListServiceCatalogVersions)
		group.GET("/catalog/version/:version", api.GetServiceCatalogVersion)
		group.PUT("/catalog/policy", middlewares.DemoModeRestrict, api.SaveServiceCatalogPolicy)
		group.POST("/catalog/preview", api.PreviewServiceCatalog)
		group.POST("/catalog/publish", middlewares.DemoModeRestrict, api.PublishServiceCatalog)
	}
}
