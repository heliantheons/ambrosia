// Package store 提供零外部 AI 的门店搜索（高德 POI v5）、地址识别、用户收藏与确定性菜谱匹配能力。
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/heliantheons/ambrosia/config"
	"github.com/heliantheons/ambrosia/internal/models"
	"github.com/heliantheons/common/logger"
)

// ErrStoreNotFound 门店不存在。
var ErrStoreNotFound = errors.New("门店不存在")

// Service 门店搜索（高德 v5）、用户收藏与菜谱关联服务（零外部 AI）。
type Service struct {
	db   *gorm.DB
	amap *AmapClient
}

// NewService 创建门店服务。
func NewService(db *gorm.DB) (*Service, error) {
	if db == nil {
		return nil, fmt.Errorf("数据库连接未初始化")
	}
	amapKey := strings.TrimSpace(config.Cfg().GetString("amap.api-key"))
	return &Service{
		db:   db,
		amap: NewAmapClient(amapKey),
	}, nil
}

// SuggestRequest 搜店/附近门店/剪贴板识别统一查询参数。
type SuggestRequest struct {
	Query     string
	City      string
	Latitude  *float64
	Longitude *float64
}

// StoreCandidate 返回给前端的候选门店条目。
type StoreCandidate struct {
	StoreID   string             `json:"store_id,omitempty"`
	AmapPOIID string             `json:"amap_poi_id,omitempty"`
	Name      string             `json:"name"`
	City      string             `json:"city"`
	Address   string             `json:"address"`
	Cuisine   string             `json:"cuisine"`
	Rating    string             `json:"rating,omitempty"`
	Cost      string             `json:"cost,omitempty"`
	Distance  *int               `json:"distance,omitempty"`
	Latitude  *float64           `json:"latitude,omitempty"`
	Longitude *float64           `json:"longitude,omitempty"`
	Dishes    []models.StoreDish `json:"dishes"`
}

// SuggestResponse 门店联想/识别响应（结构唯一稳定）。
type SuggestResponse struct {
	InputKind string           `json:"input_kind"`
	City      string           `json:"city,omitempty"`
	Keyword   string           `json:"keyword,omitempty"`
	Hint      string           `json:"hint,omitempty"`
	Items     []StoreCandidate `json:"items"`
}

// SaveUserStoreRequest 收藏/手动录入门店请求。
type SaveUserStoreRequest struct {
	AmapPOIID *string            `json:"amap_poi_id,omitempty"`
	Name      string             `json:"name" binding:"required"`
	City      string             `json:"city,omitempty"`
	Address   string             `json:"address,omitempty"`
	Cuisine   string             `json:"cuisine,omitempty"`
	Rating    string             `json:"rating,omitempty"`
	Cost      string             `json:"cost,omitempty"`
	Latitude  *float64           `json:"latitude,omitempty"`
	Longitude *float64           `json:"longitude,omitempty"`
	Notes     string             `json:"notes,omitempty"`
	Dishes    []models.StoreDish `json:"dishes,omitempty"`
}

// UpdateUserStoreRequest 更新我的门店收藏状态/备注请求。
type UpdateUserStoreRequest struct {
	Status string `json:"status,omitempty"`
	Notes  string `json:"notes,omitempty"`
}

// UpsertDishRequest 给门店追加菜品或绑定菜谱 ID。
type UpsertDishRequest struct {
	Name     string  `json:"name" binding:"required"`
	RecipeID *string `json:"recipe_id,omitempty"`
}

// Suggest 统一门店搜索与地址识别（支持定位搜附近、关键词搜店、高德短链与纯中文地址）。
func (s *Service) Suggest(ctx context.Context, req *SuggestRequest) (*SuggestResponse, error) {
	if !s.amap.Enabled() {
		return &SuggestResponse{
			InputKind: "manual",
			Hint:      "未配置高德 API Key，可直接手动录入门店与菜品",
			Items:     []StoreCandidate{},
		}, nil
	}

	// 模式 1：人在店里，按坐标查附近餐厅
	if strings.TrimSpace(req.Query) == "" && req.Latitude != nil && req.Longitude != nil {
		pois, err := s.amap.SearchAround(ctx, *req.Longitude, *req.Latitude, 300)
		if err != nil {
			logger.Warnf("[Store] 高德周边搜索失败: %v", err)
			return nil, fmt.Errorf("附近门店查询失败: %w", err)
		}
		items := s.enrichCandidates(ctx, pois)
		hint := ""
		if len(items) == 0 {
			hint = "附近 300 米未找到餐厅，可直接输入店名搜索或手动填写"
		}
		return &SuggestResponse{
			InputKind: "nearby",
			Hint:      hint,
			Items:     items,
		}, nil
	}

	// 模式 2：输入搜索或剪贴板文本识别
	parsed := ClassifyInput(ctx, req.Query)
	if parsed.Kind == InputRejected {
		return &SuggestResponse{
			InputKind: string(InputRejected),
			Hint:      parsed.Reason,
			Items:     []StoreCandidate{},
		}, nil
	}

	city := strings.TrimSpace(req.City)
	if parsed.City != "" {
		city = parsed.City
	}

	pois, err := s.queryAmapByParsed(ctx, parsed, city)
	if err != nil {
		logger.Warnf("[Store] 高德门店查询失败: %v", err)
		return nil, fmt.Errorf("搜索门店失败: %w", err)
	}

	items := s.enrichCandidates(ctx, pois)
	hint := ""
	if len(items) == 0 {
		hint = "未搜到对应门店，可直接点击下方「手动录入门店」自己填写"
	}

	return &SuggestResponse{
		InputKind: string(parsed.Kind),
		City:      city,
		Keyword:   parsed.Keyword,
		Hint:      hint,
		Items:     items,
	}, nil
}

// GetStore 获取公共门店信息与招牌菜列表。
func (s *Service) GetStore(ctx context.Context, storeID string) (*models.Store, error) {
	var st models.Store
	err := s.db.WithContext(ctx).Where("store_id = ?", storeID).First(&st).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// UpsertStoreDish 为门店新增一道菜或给已有菜绑定 recipe_id（若未传 recipe_id 则自动匹配本地菜谱库）。
func (s *Service) UpsertStoreDish(ctx context.Context, storeID string, req *UpsertDishRequest) (*models.Store, error) {
	st, err := s.GetStore(ctx, storeID)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	recipeID := trimStrPtr(req.RecipeID)
	if recipeID == nil {
		catalog := s.loadRecipeCatalog(ctx)
		recipeID = MatchRecipeByDishName(name, catalog)
	}

	st.Dishes = mergeStoreDishes(st.Dishes, []models.StoreDish{{Name: name, RecipeID: recipeID}})
	if err := s.db.WithContext(ctx).Model(st).Update("dishes", st.Dishes).Error; err != nil {
		return nil, fmt.Errorf("更新门店菜品失败: %w", err)
	}
	return st, nil
}

// SaveUserStore 收藏门店到用户的想吃列表（按 amap_poi_id 去重并自动匹配已有菜谱）。
func (s *Service) SaveUserStore(ctx context.Context, userID string, req *SaveUserStoreRequest) (*models.UserStore, error) {
	normalizedDishes := s.normalizeStoreDishes(ctx, req.Dishes)
	poiID := trimStrPtr(req.AmapPOIID)

	st, err := s.upsertStoreRecord(ctx, poiID, req, normalizedDishes)
	if err != nil {
		return nil, err
	}

	userStore := models.UserStore{
		UserID:  userID,
		StoreID: st.StoreID,
		Status:  models.StoreStatusWant,
		Notes:   strings.TrimSpace(req.Notes),
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "store_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"notes", "updated_at"}),
	}).Create(&userStore).Error; err != nil {
		return nil, fmt.Errorf("收藏门店失败: %w", err)
	}

	userStore.Store = st
	return &userStore, nil
}

// ListUserStores 列出当前用户收藏的想吃门店。
func (s *Service) ListUserStores(ctx context.Context, userID, status string) ([]models.UserStore, error) {
	query := s.db.WithContext(ctx).
		Preload("Store").
		Where("user_id = ?", userID)
	if status == models.StoreStatusWant || status == models.StoreStatusCooked {
		query = query.Where("status = ?", status)
	}

	var items []models.UserStore
	if err := query.Order("created_at DESC").Limit(50).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// UpdateUserStore 更新用户收藏的门店状态（want/cooked）或备注。
func (s *Service) UpdateUserStore(ctx context.Context, userID, storeID string, req *UpdateUserStoreRequest) (*models.UserStore, error) {
	var item models.UserStore
	err := s.db.WithContext(ctx).
		Preload("Store").
		Where("user_id = ? AND store_id = ?", userID, storeID).
		First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrStoreNotFound
	}
	if err != nil {
		return nil, err
	}

	updates := map[string]any{}
	if req.Status == models.StoreStatusWant || req.Status == models.StoreStatusCooked {
		updates["status"] = req.Status
		item.Status = req.Status
	}
	if req.Notes != "" {
		updates["notes"] = strings.TrimSpace(req.Notes)
		item.Notes = strings.TrimSpace(req.Notes)
	}
	if len(updates) > 0 {
		if err := s.db.WithContext(ctx).Model(&item).Updates(updates).Error; err != nil {
			return nil, err
		}
	}
	return &item, nil
}

// RemoveUserStore 取消收藏某家门店。
func (s *Service) RemoveUserStore(ctx context.Context, userID, storeID string) error {
	res := s.db.WithContext(ctx).Where("user_id = ? AND store_id = ?", userID, storeID).Delete(&models.UserStore{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrStoreNotFound
	}
	return nil
}

func (s *Service) queryAmapByParsed(ctx context.Context, parsed ParsedInput, city string) ([]AmapPOI, error) {
	switch parsed.Kind {
	case InputAmapPOI:
		return s.amap.DetailByPOIID(ctx, parsed.AmapPOIID)
	case InputAddress:
		lng, lat, ok, err := s.amap.Geocode(ctx, parsed.Address, city)
		if err == nil && ok {
			pois, aroundErr := s.amap.SearchAround(ctx, lng, lat, 120)
			if aroundErr == nil && len(pois) > 0 {
				return pois, nil
			}
		}
		return s.amap.SearchText(ctx, parsed.Address, city)
	default:
		return s.amap.SearchText(ctx, parsed.Keyword, city)
	}
}

func (s *Service) normalizeStoreDishes(ctx context.Context, raw []models.StoreDish) []models.StoreDish {
	if len(raw) == 0 {
		return []models.StoreDish{}
	}
	catalog := s.loadRecipeCatalog(ctx)
	normalized := make([]models.StoreDish, 0, len(raw))
	for _, d := range raw {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		rid := trimStrPtr(d.RecipeID)
		if rid == nil {
			rid = MatchRecipeByDishName(name, catalog)
		}
		normalized = append(normalized, models.StoreDish{
			Name:     name,
			RecipeID: rid,
		})
	}
	return normalized
}

func (s *Service) upsertStoreRecord(ctx context.Context, poiID *string, req *SaveUserStoreRequest, dishes []models.StoreDish) (*models.Store, error) {
	if poiID != nil {
		var existing models.Store
		err := s.db.WithContext(ctx).Where("amap_poi_id = ?", *poiID).First(&existing).Error
		if err == nil {
			existing.Dishes = mergeStoreDishes(existing.Dishes, dishes)
			if updateErr := s.db.WithContext(ctx).Model(&existing).Updates(map[string]any{
				"name":    pickStr(strings.TrimSpace(req.Name), existing.Name),
				"city":    pickStr(strings.TrimSpace(req.City), existing.City),
				"address": pickStr(strings.TrimSpace(req.Address), existing.Address),
				"cuisine": pickStr(strings.TrimSpace(req.Cuisine), existing.Cuisine),
				"rating":  pickStr(strings.TrimSpace(req.Rating), existing.Rating),
				"cost":    pickStr(strings.TrimSpace(req.Cost), existing.Cost),
				"dishes":  existing.Dishes,
			}).Error; updateErr != nil {
				return nil, fmt.Errorf("更新门店信息失败: %w", updateErr)
			}
			return &existing, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("查询门店信息失败: %w", err)
		}
	}

	st := models.Store{
		StoreID:   generateStoreID(),
		AmapPOIID: poiID,
		Name:      strings.TrimSpace(req.Name),
		City:      strings.TrimSpace(req.City),
		Address:   strings.TrimSpace(req.Address),
		Cuisine:   strings.TrimSpace(req.Cuisine),
		Rating:    strings.TrimSpace(req.Rating),
		Cost:      strings.TrimSpace(req.Cost),
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		Dishes:    dishes,
	}
	if err := s.db.WithContext(ctx).Create(&st).Error; err != nil {
		return nil, fmt.Errorf("保存门店失败: %w", err)
	}
	return &st, nil
}

func (s *Service) loadExistingStoresByPOI(ctx context.Context, pois []AmapPOI) map[string]models.Store {
	poiIDs := make([]string, 0, len(pois))
	for _, p := range pois {
		if p.POIID != "" {
			poiIDs = append(poiIDs, p.POIID)
		}
	}
	existingByPOI := make(map[string]models.Store, len(poiIDs))
	if len(poiIDs) == 0 {
		return existingByPOI
	}

	var saved []models.Store
	if err := s.db.WithContext(ctx).Where("amap_poi_id IN ?", poiIDs).Find(&saved).Error; err != nil {
		return existingByPOI
	}
	for _, st := range saved {
		if st.AmapPOIID != nil {
			existingByPOI[*st.AmapPOIID] = st
		}
	}
	return existingByPOI
}

func (s *Service) enrichCandidates(ctx context.Context, pois []AmapPOI) []StoreCandidate {
	if len(pois) == 0 {
		return []StoreCandidate{}
	}

	existingByPOI := s.loadExistingStoresByPOI(ctx, pois)
	catalog := s.loadRecipeCatalog(ctx)
	candidates := make([]StoreCandidate, 0, len(pois))
	for _, p := range pois {
		dishes := make([]models.StoreDish, 0, len(p.SignatureTags))
		for _, tag := range p.SignatureTags {
			dishes = append(dishes, models.StoreDish{
				Name:     tag,
				RecipeID: MatchRecipeByDishName(tag, catalog),
			})
		}

		storeID := ""
		if existing, ok := existingByPOI[p.POIID]; ok {
			storeID = existing.StoreID
			dishes = mergeStoreDishes(existing.Dishes, dishes)
		}

		candidates = append(candidates, StoreCandidate{
			StoreID:   storeID,
			AmapPOIID: p.POIID,
			Name:      p.Name,
			City:      p.City,
			Address:   p.Address,
			Cuisine:   p.Cuisine,
			Rating:    p.Rating,
			Cost:      p.Cost,
			Distance:  p.Distance,
			Latitude:  p.Latitude,
			Longitude: p.Longitude,
			Dishes:    dishes,
		})
	}
	return candidates
}

func (s *Service) loadRecipeCatalog(ctx context.Context) []RecipeCandidate {
	var rows []models.Recipe
	if err := s.db.WithContext(ctx).Select("recipe_id, name").Find(&rows).Error; err != nil {
		return nil
	}
	out := make([]RecipeCandidate, len(rows))
	for i, r := range rows {
		out[i] = RecipeCandidate{RecipeID: r.RecipeID, Name: r.Name}
	}
	return out
}

func mergeStoreDishes(existing, incoming []models.StoreDish) models.StoreDishSlice {
	out := make(models.StoreDishSlice, 0, len(existing)+len(incoming))
	indexByName := make(map[string]int, len(existing)+len(incoming))

	for _, d := range existing {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		indexByName[name] = len(out)
		out = append(out, models.StoreDish{Name: name, RecipeID: trimStrPtr(d.RecipeID)})
	}

	for _, d := range incoming {
		name := strings.TrimSpace(d.Name)
		if name == "" {
			continue
		}
		rid := trimStrPtr(d.RecipeID)
		if idx, exists := indexByName[name]; exists {
			if rid != nil {
				out[idx].RecipeID = rid
			}
			continue
		}
		indexByName[name] = len(out)
		out = append(out, models.StoreDish{Name: name, RecipeID: rid})
	}
	return out
}

func generateStoreID() string {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("st_%x", time.Now().UnixNano())
	}
	return "st_" + hex.EncodeToString(buf)
}

func trimStrPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func pickStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
