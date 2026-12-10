package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

func RegisterNotificationRoutes(r *gin.RouterGroup, h *handler.NotificationHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	notifications := r.Group("/notifications", g.Viewer())
	{
		notifications.GET("", h.ListNotifications)
		notifications.POST("/read", h.MarkNotificationsRead)
		notifications.DELETE("/read", h.ClearReadNotifications)
	}
}
