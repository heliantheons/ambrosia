package store

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/heliantheons/aegis-go/guard"
	"github.com/heliantheons/common/logger"
)

// Handler 门店搜索、收藏与菜品绑定 HTTP 处理器。
type Handler struct {
	service *Service
}

// NewHandler 创建门店处理器。
func NewHandler(db *gorm.DB) (*Handler, error) {
	service, err := NewService(db)
	if err != nil {
		return nil, err
	}
	return &Handler{service: service}, nil
}

// Suggest 搜店 / 定位搜附近 / 剪贴板地址识别统一入口。
func (h *Handler) Suggest(c *gin.Context) {
	req := &SuggestRequest{
		Query: c.Query("q"),
		City:  c.Query("city"),
	}

	if latStr, lngStr := c.Query("lat"), c.Query("lng"); latStr != "" && lngStr != "" {
		lat, err1 := strconv.ParseFloat(latStr, 64)
		lng, err2 := strconv.ParseFloat(lngStr, 64)
		if err1 != nil || err2 != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": "经纬度格式不正确"})
			return
		}
		req.Latitude = &lat
		req.Longitude = &lng
	}

	if req.Query == "" && (req.Latitude == nil || req.Longitude == nil) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请提供搜索关键词 q 或定位坐标 lat/lng"})
		return
	}

	res, err := h.service.Suggest(c.Request.Context(), req)
	if err != nil {
		logger.Errorf("[StoreHandler] 搜索门店失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "搜索门店失败，请稍后重试"})
		return
	}
	c.JSON(http.StatusOK, res)
}

// GetStore 查询单个公共门店信息。
func (h *Handler) GetStore(c *gin.Context) {
	st, err := h.service.GetStore(c.Request.Context(), c.Param("store_id"))
	if errors.Is(err, ErrStoreNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if err != nil {
		logger.Errorf("[StoreHandler] 获取门店失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "获取门店失败"})
		return
	}
	c.JSON(http.StatusOK, st)
}

// UpsertStoreDish 为门店新增菜品或绑定菜谱 ID。
func (h *Handler) UpsertStoreDish(c *gin.Context) {
	var req UpsertDishRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请填写菜品名称"})
		return
	}

	st, err := h.service.UpsertStoreDish(c.Request.Context(), c.Param("store_id"), &req)
	if errors.Is(err, ErrStoreNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if err != nil {
		logger.Errorf("[StoreHandler] 更新门店菜品失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "保存门店菜品失败"})
		return
	}
	c.JSON(http.StatusOK, st)
}

// ListUserStores 查询当前用户收藏的门店列表。
func (h *Handler) ListUserStores(c *gin.Context) {
	openID := guard.GetTokenContext(c.Request.Context()).AccessToken.OpenID()
	items, err := h.service.ListUserStores(c.Request.Context(), openID, c.Query("status"))
	if err != nil {
		logger.Errorf("[StoreHandler] 获取用户门店失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "获取门店列表失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// SaveUserStore 收藏或手动录入一家门店。
func (h *Handler) SaveUserStore(c *gin.Context) {
	openID := guard.GetTokenContext(c.Request.Context()).AccessToken.OpenID()
	var req SaveUserStoreRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请填写门店名称"})
		return
	}

	saved, err := h.service.SaveUserStore(c.Request.Context(), openID, &req)
	if err != nil {
		logger.Errorf("[StoreHandler] 收藏门店失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "收藏门店失败"})
		return
	}
	c.JSON(http.StatusCreated, saved)
}

// UpdateUserStore 更新用户收藏的门店状态或备注。
func (h *Handler) UpdateUserStore(c *gin.Context) {
	openID := guard.GetTokenContext(c.Request.Context()).AccessToken.OpenID()
	var req UpdateUserStoreRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数格式不正确"})
		return
	}

	updated, err := h.service.UpdateUserStore(c.Request.Context(), openID, c.Param("store_id"), &req)
	if errors.Is(err, ErrStoreNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if err != nil {
		logger.Errorf("[StoreHandler] 更新收藏门店失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "更新失败"})
		return
	}
	c.JSON(http.StatusOK, updated)
}

// RemoveUserStore 取消收藏门店。
func (h *Handler) RemoveUserStore(c *gin.Context) {
	openID := guard.GetTokenContext(c.Request.Context()).AccessToken.OpenID()
	err := h.service.RemoveUserStore(c.Request.Context(), openID, c.Param("store_id"))
	if errors.Is(err, ErrStoreNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if err != nil {
		logger.Errorf("[StoreHandler] 移除收藏门店失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "移除失败"})
		return
	}
	c.Status(http.StatusNoContent)
}
