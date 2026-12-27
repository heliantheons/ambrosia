package recommend

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/heliantheons/aegis-go/guard"
	"github.com/heliantheons/ambrosia/internal/dto"
	"github.com/heliantheons/common/logger"
)

// unlimitedRemaining 为兼容旧版前端 `remaining <= 0` 判断保留的充足余量常量（零外部 AI 调用，不限次数）。
const unlimitedRemaining = 999

// Handler 推荐处理器。
type Handler struct {
	service *Service
}

// NewHandler 创建推荐处理器。
func NewHandler(db *gorm.DB) (*Handler, error) {
	service, err := NewService(db)
	if err != nil {
		return nil, err
	}
	return &Handler{service: service}, nil
}

// RecommendRequest 推荐请求（经纬度、分类、耗时与难度均可选，向后兼容）。
type RecommendRequest struct {
	Latitude      *float64 `json:"latitude,omitempty"`
	Longitude     *float64 `json:"longitude,omitempty"`
	Timestamp     int64    `json:"timestamp"`
	ExcludeIDs    []string `json:"exclude_ids,omitempty"`
	Category      string   `json:"category,omitempty"`
	MaxMinutes    *int     `json:"max_minutes,omitempty"`
	MaxDifficulty *int     `json:"max_difficulty,omitempty"`
}

// RecommendRecipeItem 推荐菜品项（包含确定性推荐理由）。
type RecommendRecipeItem struct {
	dto.RecipeListItem
	Reason string `json:"reason"`
}

// RecommendResponse 推荐响应（向后兼容旧字段，追加偏好生效与过滤计数）。
type RecommendResponse struct {
	Recipes            []RecommendRecipeItem `json:"recipes"`
	Summary            string                `json:"summary"`
	Remaining          int                   `json:"remaining"`
	AppliedPreferences *AppliedPreferences   `json:"applied_preferences,omitempty"`
	FilteredCount      int                   `json:"filtered_count,omitempty"`
}

// GetRecommendations 获取个性化推荐菜谱（零外部 AI，基于用户偏好、历史行为与天气时段）。
// @Summary 获取个性化推荐菜谱
// @Description 基于用户饮食偏好（口味/忌口/过敏）、收藏与浏览行为、天气与用餐时段进行确定性推荐
// @Tags recommend
// @Accept json
// @Produce json
// @Param request body RecommendRequest true "推荐请求"
// @Param limit query int false "返回数量" default(6)
// @Success 200 {object} RecommendResponse
// @Failure 400 {object} map[string]string
// @Router /api/recommend [post]
func (h *Handler) GetRecommendations(c *gin.Context) {
	var req RecommendRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "请求参数格式不正确"})
		return
	}

	if errMsg := validateRecommendRequest(&req); errMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": errMsg})
		return
	}

	if req.Timestamp == 0 {
		req.Timestamp = time.Now().UnixMilli()
	}

	limit, err := strconv.Atoi(c.DefaultQuery("limit", "6"))
	if err != nil || limit < 1 {
		limit = 6
	} else if limit > 20 {
		limit = 20
	}

	recCtx := &Context{
		Latitude:      req.Latitude,
		Longitude:     req.Longitude,
		Timestamp:     req.Timestamp,
		ExcludeIDs:    req.ExcludeIDs,
		Category:      strings.TrimSpace(req.Category),
		MaxMinutes:    req.MaxMinutes,
		MaxDifficulty: req.MaxDifficulty,
		UserID:        resolveOptionalUserID(c),
	}

	result, err := h.service.GetRecommendations(c.Request.Context(), recCtx, limit)
	if err != nil {
		logger.Errorf("[RecommendHandler] 获取推荐失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"message": "服务器内部错误"})
		return
	}

	response := RecommendResponse{
		Recipes:            make([]RecommendRecipeItem, len(result.Recipes)),
		Summary:            result.Summary,
		Remaining:          unlimitedRemaining,
		AppliedPreferences: result.AppliedPrefs,
		FilteredCount:      result.FilteredCount,
	}

	for i, r := range result.Recipes {
		response.Recipes[i] = RecommendRecipeItem{
			RecipeListItem: dto.RecipeListItem{
				ID:               r.Recipe.RecipeID,
				Name:             r.Recipe.Name,
				Description:      r.Recipe.Description,
				Category:         r.Recipe.Category,
				Difficulty:       r.Recipe.Difficulty,
				Tags:             dto.GroupTags(r.Recipe.Tags),
				ImagePath:        r.Recipe.GetImagePath(),
				TotalTimeMinutes: r.Recipe.TotalTimeMinutes,
			},
			Reason: r.Reason,
		}
	}

	c.JSON(http.StatusOK, response)
}

// GetContext 获取推荐上下文信息。
// @Summary 获取推荐上下文
// @Description 根据经纬度获取位置、天气、时间信息
// @Tags recommend
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body ContextRequest true "上下文请求"
// @Success 200 {object} ContextResponse
// @Failure 400 {object} map[string]string
// @Router /api/recommend/context [post]
func (h *Handler) GetContext(c *gin.Context) {
	var req ContextRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少必要参数: latitude, longitude"})
		return
	}

	if req.Timestamp == 0 {
		req.Timestamp = time.Now().UnixMilli()
	}

	response := h.service.GetContext(&req)
	c.JSON(http.StatusOK, response)
}

func validateRecommendRequest(req *RecommendRequest) string {
	if (req.Latitude == nil) != (req.Longitude == nil) {
		return "latitude 与 longitude 必须同时提供"
	}
	if req.Latitude != nil && (*req.Latitude < -90 || *req.Latitude > 90) {
		return "latitude 范围必须在 -90 到 90 之间"
	}
	if req.Longitude != nil && (*req.Longitude < -180 || *req.Longitude > 180) {
		return "longitude 范围必须在 -180 到 180 之间"
	}
	if req.MaxMinutes != nil && *req.MaxMinutes <= 0 {
		return "max_minutes 必须大于 0"
	}
	if req.MaxDifficulty != nil && (*req.MaxDifficulty < 1 || *req.MaxDifficulty > 5) {
		return "max_difficulty 范围必须在 1 到 5 之间"
	}
	return ""
}

func resolveOptionalUserID(c *gin.Context) string {
	if tc := guard.GetTokenContext(c.Request.Context()); tc != nil && tc.AccessToken != nil {
		return tc.AccessToken.OpenID()
	}
	if tc, err := guard.Authenticate(c.Request); err == nil && tc != nil && tc.AccessToken != nil {
		return tc.AccessToken.OpenID()
	}
	return ""
}
