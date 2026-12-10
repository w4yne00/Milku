package handler

import (
	stderrors "errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
)

type NotificationHandler struct {
	notifications *service.NotificationService
}

func NewNotificationHandler(notifications *service.NotificationService) *NotificationHandler {
	return &NotificationHandler{notifications: notifications}
}

func (h *NotificationHandler) fail(c *gin.Context, err error) {
	var appErr *errors.AppError
	if stderrors.As(err, &appErr) {
		_ = c.Error(appErr)
		return
	}
	logger.ErrorWithFields(c.Request.Context(), err, nil)
	_ = c.Error(errors.NewInternalServerError("Unable to process notifications. Try again."))
}

// ListNotifications godoc
// @Summary      列出我的通知
// @Tags         通知
// @Produce      json
// @Param        limit   query     int   false  "条数，最多 100"
// @Param        cursor  query     string  false  "上一页返回的 next_cursor"
// @Param        unread  query     bool  false  "只看未读"
// @Success      200     {object}  map[string]interface{}  "{items, pending, unread, read_count, next_cursor}"
// @Security     Bearer
// @Router       /notifications [get]
func (h *NotificationHandler) ListNotifications(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	page, err := h.notifications.List(c.Request.Context(), limit, c.Query("unread") == "true", c.Query("cursor"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": page})
}

type markNotificationsReadRequest struct {
	IDs []string `json:"ids"`
}

// MarkNotificationsRead godoc
// @Summary      标记通知已读
// @Description  ids 为空时将全部通知记录标为已读，不改变待处理事项
// @Tags         通知
// @Accept       json
// @Produce      json
// @Param        request  body      object  false  "{ids}"
// @Success      200      {object}  map[string]interface{}  "结果"
// @Security     Bearer
// @Router       /notifications/read [post]
func (h *NotificationHandler) MarkNotificationsRead(c *gin.Context) {
	var req markNotificationsReadRequest
	_ = c.ShouldBindJSON(&req)
	if err := h.notifications.MarkRead(c.Request.Context(), req.IDs); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ClearReadNotifications removes read notification history without changing work.
// @Summary      清理已读通知
// @Tags         通知
// @Produce      json
// @Success      200 {object} map[string]interface{}
// @Security     Bearer
// @Router       /notifications/read [delete]
func (h *NotificationHandler) ClearReadNotifications(c *gin.Context) {
	if err := h.notifications.ClearRead(c.Request.Context()); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
