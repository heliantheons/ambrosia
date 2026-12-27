// Package recommend 提供零外部 AI、由用户偏好（口味/忌口/过敏）与天气时段驱动的确定性菜谱推荐服务。
package recommend

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/heliantheons/ambrosia/config"
	"github.com/heliantheons/ambrosia/internal/models"
	"github.com/heliantheons/ambrosia/internal/tag"
	"github.com/heliantheons/common/amap"
	"github.com/heliantheons/common/helpers"
	"github.com/heliantheons/common/logger"
)

// Service 确定性推荐服务（零外部 LLM 调用）。
type Service struct {
	db   *gorm.DB
	amap *amap.Client
}

// ContextRequest 上下文请求。
type ContextRequest struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timestamp int64   `json:"timestamp"`
}

// LocationInfo 位置信息。
type LocationInfo struct {
	Province string `json:"province"`
	City     string `json:"city"`
	District string `json:"district"`
	Adcode   string `json:"-"`
}

// TimeInfo 时间信息。
type TimeInfo struct {
	Timestamp int64  `json:"timestamp"`
	MealTime  string `json:"meal_time"`
	Season    string `json:"season"`
	DayOfWeek int    `json:"day_of_week"`
	Hour      int    `json:"hour"`
}

// ContextResponse 上下文响应。
type ContextResponse struct {
	Location *LocationInfo        `json:"location"`
	Weather  *WeatherInfoResponse `json:"weather"`
	Time     *TimeInfo            `json:"time"`
}

// WeatherInfo 天气信息（内部使用）。
type WeatherInfo struct {
	Temperature float64 `json:"temperature"`
	Humidity    int     `json:"humidity"`
	Weather     string  `json:"weather"`
	City        string  `json:"city"`
}

// WeatherInfoResponse 天气信息响应（API 使用）。
type WeatherInfoResponse struct {
	Temperature float64 `json:"temperature"`
	Humidity    int     `json:"humidity"`
	Weather     string  `json:"weather"`
	Icon        string  `json:"icon"`
}

// Context 推荐上下文与显式筛选参数。
type Context struct {
	UserID        string   `json:"user_id,omitempty"`
	Latitude      *float64 `json:"latitude,omitempty"`
	Longitude     *float64 `json:"longitude,omitempty"`
	Timestamp     int64    `json:"timestamp"`
	ExcludeIDs    []string `json:"exclude_ids,omitempty"`
	Category      string   `json:"category,omitempty"`
	MaxMinutes    *int     `json:"max_minutes,omitempty"`
	MaxDifficulty *int     `json:"max_difficulty,omitempty"`
}

// RecipeWithReason 带推荐理由的菜谱。
type RecipeWithReason struct {
	Recipe models.Recipe
	Reason string
}

// AppliedPreferences 本次推荐实际生效的用户偏好摘要。
type AppliedPreferences struct {
	Flavors   []string `json:"flavors"`
	Taboos    []string `json:"taboos"`
	Allergies []string `json:"allergies"`
}

// Result 推荐结果（返回给调用方）。
type Result struct {
	Recipes       []RecipeWithReason
	Summary       string
	AppliedPrefs  *AppliedPreferences
	FilteredCount int
}

// NewService 创建确定性推荐服务（高德 Key 为可选配置，不依赖任何外部 LLM）。
func NewService(db *gorm.DB) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("数据库连接未初始化")
	}

	var amapClient *amap.Client
	if amapKey := strings.TrimSpace(config.Cfg().GetString("amap.api-key")); amapKey != "" {
		amapClient = amap.NewClient(amapKey)
	}

	return &Service{
		db:   db,
		amap: amapClient,
	}, nil
}

// GetContext 获取推荐上下文信息（位置、天气、时间）。
func (s *Service) GetContext(req *ContextRequest) *ContextResponse {
	response := &ContextResponse{}

	if s.amap != nil {
		logger.Debugf("[Recommend] 获取位置 - Lat: %.6f, Lng: %.6f", req.Latitude, req.Longitude)
		location, err := s.amap.GetLocation(req.Latitude, req.Longitude)
		if err != nil {
			logger.Errorf("[Recommend] 高德逆地理编码失败 - Lat: %.6f, Lng: %.6f, Error: %v", req.Latitude, req.Longitude, err)
		} else {
			response.Location = &LocationInfo{
				Province: location.Province,
				City:     location.City,
				District: location.District,
				Adcode:   location.Adcode,
			}

			if location.Adcode != "" {
				if weather, weatherErr := s.amap.GetWeatherByAdcode(location.Adcode); weatherErr == nil {
					response.Weather = &WeatherInfoResponse{
						Temperature: weather.Temperature,
						Humidity:    weather.Humidity,
						Weather:     weather.Weather,
						Icon:        "",
					}
				}
			}
		}
	}

	t := time.UnixMilli(req.Timestamp)
	response.Time = &TimeInfo{
		Timestamp: req.Timestamp,
		MealTime:  helpers.GetMealTime(t),
		Season:    helpers.GetSeason(t),
		DayOfWeek: int(t.Weekday()),
		Hour:      t.Hour(),
	}

	return response
}

// GetRecommendations 基于用户偏好（t_user_preference）、收藏/浏览行为与天气时段执行确定性推荐。
func (s *Service) GetRecommendations(requestCtx context.Context, ctx *Context, limit int) (*Result, error) {
	weather := s.resolveWeather(ctx)
	now := time.UnixMilli(ctx.Timestamp)

	candidates, err := s.loadCandidates(requestCtx, ctx.ExcludeIDs)
	if err != nil {
		return nil, fmt.Errorf("加载候选菜谱失败: %w", err)
	}

	scoreInput := &ScoreInput{
		MealTime:         helpers.GetMealTime(now),
		Season:           helpers.GetSeason(now),
		Weather:          weather,
		FavoriteIDs:      make(map[string]struct{}),
		FavoriteFlavors:  make(map[string]int),
		FavoriteCuisines: make(map[string]int),
		RecentViewedIDs:  make(map[string]struct{}),
		ViewedCuisines:   make(map[string]int),
		Category:         strings.TrimSpace(ctx.Category),
		MaxMinutes:       ctx.MaxMinutes,
		MaxDifficulty:    ctx.MaxDifficulty,
		Limit:            limit,
		Seed:             time.Now().UnixNano(),
	}

	var appliedPrefs *AppliedPreferences
	if ctx.UserID != "" {
		profile, prefErr := s.loadUserPreferences(requestCtx, ctx.UserID)
		if prefErr != nil {
			logger.Warnf("[Recommend] 加载用户偏好失败 (user=%s): %v", ctx.UserID, prefErr)
		} else {
			scoreInput.Preferences = profile
			appliedPrefs = toAppliedPreferences(profile)
		}

		s.populateUserBehavior(requestCtx, ctx.UserID, now, scoreInput)
	}

	ranked := RankCandidates(candidates, scoreInput)

	logger.Infof("[Recommend] 确定性推荐完成 - UserID: %s, 候选: %d, 忌口过敏过滤: %d, 返回: %d",
		ctx.UserID, len(candidates), ranked.FilteredCount, len(ranked.Recipes))

	return &Result{
		Recipes:       ranked.Recipes,
		Summary:       ranked.Summary,
		AppliedPrefs:  appliedPrefs,
		FilteredCount: ranked.FilteredCount,
	}, nil
}

func (s *Service) resolveWeather(ctx *Context) *WeatherInfo {
	if s.amap == nil || ctx.Latitude == nil || ctx.Longitude == nil {
		return nil
	}
	weather, err := s.amap.GetWeather(*ctx.Latitude, *ctx.Longitude)
	if err != nil {
		logger.Warnf("[Recommend] 获取天气失败，跳过天气加权: %v", err)
		return nil
	}
	return &WeatherInfo{
		Temperature: weather.Temperature,
		Humidity:    weather.Humidity,
		Weather:     weather.Weather,
	}
}

func (s *Service) loadCandidates(ctx context.Context, excludeIDs []string) ([]CandidateData, error) {
	var recipes []models.Recipe
	query := s.db.WithContext(ctx).
		Select("recipe_id, name, description, images, category, difficulty, total_time_minutes")
	if len(excludeIDs) > 0 {
		query = query.Where("recipe_id NOT IN ?", excludeIDs)
	}
	if err := query.Limit(500).Find(&recipes).Error; err != nil {
		return nil, err
	}
	if len(recipes) == 0 {
		return []CandidateData{}, nil
	}

	if err := s.fillTags(ctx, recipes); err != nil {
		logger.Warnf("[Recommend] 批量填充菜谱标签失败: %v", err)
	}

	recipeIDs := make([]string, len(recipes))
	for i, r := range recipes {
		recipeIDs[i] = r.RecipeID
	}
	ingredientsByRecipe := s.loadIngredientsMap(ctx, recipeIDs)

	candidates := make([]CandidateData, len(recipes))
	for i, r := range recipes {
		candidates[i] = CandidateData{
			Recipe:      r,
			Ingredients: ingredientsByRecipe[r.RecipeID],
		}
	}
	return candidates, nil
}

func (s *Service) loadIngredientsMap(ctx context.Context, recipeIDs []string) map[string][]CandidateIngredient {
	result := make(map[string][]CandidateIngredient, len(recipeIDs))
	if len(recipeIDs) == 0 {
		return result
	}

	var rows []models.Ingredient
	if err := s.db.WithContext(ctx).
		Select("recipe_id, name, category").
		Where("recipe_id IN ?", recipeIDs).
		Find(&rows).Error; err != nil {
		logger.Warnf("[Recommend] 批量加载候选菜谱食材失败: %v", err)
		return result
	}

	for _, row := range rows {
		cat := ""
		if row.Category != nil {
			cat = *row.Category
		}
		result[row.RecipeID] = append(result[row.RecipeID], CandidateIngredient{
			Name:     row.Name,
			Category: cat,
		})
	}
	return result
}

func (s *Service) loadUserPreferences(ctx context.Context, userID string) (*UserPreferenceProfile, error) {
	var rows []models.UserPreference
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, err
	}

	profile := &UserPreferenceProfile{
		Flavors:   make([]PreferenceOption, 0),
		Taboos:    make([]PreferenceOption, 0),
		Allergies: make([]PreferenceOption, 0),
	}
	if len(rows) == 0 {
		return profile, nil
	}

	db := s.db.WithContext(ctx)
	tagCache := tag.GetTagCache()
	for _, row := range rows {
		label := row.TagValue
		if t, err := tagCache.Get(row.TagType, row.TagValue, db); err == nil && t != nil && t.Label != "" {
			label = t.Label
		}
		opt := PreferenceOption{
			Value: row.TagValue,
			Label: label,
			Type:  row.TagType,
		}
		switch row.TagType {
		case models.TagTypeFlavor:
			profile.Flavors = append(profile.Flavors, opt)
		case models.TagTypeTaboo:
			profile.Taboos = append(profile.Taboos, opt)
		case models.TagTypeAllergy:
			profile.Allergies = append(profile.Allergies, opt)
		}
	}
	return profile, nil
}

func (s *Service) populateUserBehavior(ctx context.Context, userID string, now time.Time, input *ScoreInput) {
	db := s.db.WithContext(ctx)

	var favorites []models.Favorite
	if err := db.Where("user_id = ?", userID).Order("created_at DESC").Limit(30).Find(&favorites).Error; err == nil && len(favorites) > 0 {
		favIDs := make([]string, len(favorites))
		for i, f := range favorites {
			favIDs[i] = f.RecipeID
			input.FavoriteIDs[f.RecipeID] = struct{}{}
		}
		s.collectTagAffinity(ctx, favIDs, input.FavoriteCuisines, input.FavoriteFlavors)
	}

	sevenDaysAgo := now.Add(-7 * 24 * time.Hour)
	oneDayAgo := now.Add(-24 * time.Hour)
	var views []models.ViewHistory
	if err := db.Where("user_id = ? AND viewed_at >= ?", userID, sevenDaysAgo).
		Order("viewed_at DESC").
		Limit(30).
		Find(&views).Error; err == nil && len(views) > 0 {
		viewIDs := make([]string, 0, len(views))
		for _, v := range views {
			viewIDs = append(viewIDs, v.RecipeID)
			if v.ViewedAt.After(oneDayAgo) {
				input.RecentViewedIDs[v.RecipeID] = struct{}{}
			}
		}
		s.collectTagAffinity(ctx, viewIDs, input.ViewedCuisines, nil)
	}
}

func (s *Service) collectTagAffinity(ctx context.Context, recipeIDs []string, cuisines, flavors map[string]int) {
	if len(recipeIDs) == 0 {
		return
	}
	db := s.db.WithContext(ctx)
	var rTags []models.RecipeTag
	if err := db.Where("recipe_id IN ?", recipeIDs).Find(&rTags).Error; err != nil {
		return
	}

	tagCache := tag.GetTagCache()
	for _, rt := range rTags {
		t, err := tagCache.Get(rt.TagType, rt.TagValue, db)
		if err != nil || t == nil {
			continue
		}
		if rt.TagType == models.TagTypeCuisine && cuisines != nil {
			cuisines[t.Label]++
		}
		if rt.TagType == models.TagTypeFlavor && flavors != nil {
			flavors[t.Label]++
		}
	}
}

// fillTags 填充菜谱的标签信息（内存组装，避免 JOIN）。
func (s *Service) fillTags(ctx context.Context, recipes []models.Recipe) error {
	if len(recipes) == 0 {
		return nil
	}

	recipeIDs := make([]string, len(recipes))
	for i, r := range recipes {
		recipeIDs[i] = r.RecipeID
	}

	var recipeTags []models.RecipeTag
	db := s.db.WithContext(ctx)
	if err := db.Where("recipe_id IN ?", recipeIDs).Find(&recipeTags).Error; err != nil {
		return err
	}

	if len(recipeTags) == 0 {
		for i := range recipes {
			recipes[i].Tags = []models.Tag{}
		}
		return nil
	}

	tagCache := tag.GetTagCache()
	recipeTagsMap := make(map[string][]models.Tag, len(recipes))
	for _, rt := range recipeTags {
		t, err := tagCache.Get(rt.TagType, rt.TagValue, db)
		if err == nil && t != nil {
			recipeTagsMap[rt.RecipeID] = append(recipeTagsMap[rt.RecipeID], *t)
		}
	}

	for i := range recipes {
		if tags, ok := recipeTagsMap[recipes[i].RecipeID]; ok {
			recipes[i].Tags = tags
		} else {
			recipes[i].Tags = []models.Tag{}
		}
	}
	return nil
}

func toAppliedPreferences(profile *UserPreferenceProfile) *AppliedPreferences {
	if profile == nil {
		return nil
	}
	extract := func(opts []PreferenceOption) []string {
		labels := make([]string, 0, len(opts))
		for _, opt := range opts {
			if opt.Label != "" {
				labels = append(labels, opt.Label)
			} else if opt.Value != "" {
				labels = append(labels, opt.Value)
			}
		}
		return labels
	}
	return &AppliedPreferences{
		Flavors:   extract(profile.Flavors),
		Taboos:    extract(profile.Taboos),
		Allergies: extract(profile.Allergies),
	}
}

func getMealTimeChinese(mealTime string) string {
	names := map[string]string{
		"breakfast": "早餐",
		"lunch":     "午餐",
		"afternoon": "下午茶",
		"dinner":    "晚餐",
		"night":     "夜宵",
	}
	if name, ok := names[mealTime]; ok {
		return name
	}
	return "用餐"
}
