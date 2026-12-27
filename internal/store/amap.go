package store

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-json-experiment/json"
)

const amapHTTPTimeout = 5 * time.Second

// AmapPOI 高德 POI v5 返回的标准化餐饮门店信息。
type AmapPOI struct {
	POIID         string
	Name          string
	City          string
	Address       string
	Cuisine       string
	Rating        string
	Cost          string
	Distance      *int
	Latitude      *float64
	Longitude     *float64
	SignatureTags []string
}

// AmapClient 高德地图 Web API v5 餐饮门店客户端。
type AmapClient struct {
	apiKey string
	http   *http.Client
}

// NewAmapClient 创建高德门店查询客户端。
func NewAmapClient(apiKey string) *AmapClient {
	return &AmapClient{
		apiKey: strings.TrimSpace(apiKey),
		http:   &http.Client{Timeout: amapHTTPTimeout},
	}
}

// Enabled 返回是否已配置高德 Key。
func (c *AmapClient) Enabled() bool {
	return c.apiKey != ""
}

// DetailByPOIID 通过高德 POI ID 精确查门店详情（v5 + show_fields=business）。
func (c *AmapClient) DetailByPOIID(ctx context.Context, poiID string) ([]AmapPOI, error) {
	if !c.Enabled() || strings.TrimSpace(poiID) == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("key", c.apiKey)
	params.Set("id", strings.TrimSpace(poiID))
	params.Set("show_fields", "business")
	return c.fetchPOIs(ctx, "https://restapi.amap.com/v5/place/detail?"+params.Encode())
}

// SearchText 按店名关键词搜索餐饮门店（v5 + show_fields=business）。
func (c *AmapClient) SearchText(ctx context.Context, keywords, city string) ([]AmapPOI, error) {
	if !c.Enabled() || strings.TrimSpace(keywords) == "" {
		return nil, nil
	}
	params := url.Values{}
	params.Set("key", c.apiKey)
	params.Set("keywords", strings.TrimSpace(keywords))
	params.Set("types", "050000")
	params.Set("page_size", "8")
	params.Set("show_fields", "business")
	if strings.TrimSpace(city) != "" {
		params.Set("region", strings.TrimSpace(city))
	}
	return c.fetchPOIs(ctx, "https://restapi.amap.com/v5/place/text?"+params.Encode())
}

// SearchAround 按 GCJ-02 坐标搜索附近餐厅（按距离从近到远排序，v5 + show_fields=business）。
func (c *AmapClient) SearchAround(ctx context.Context, lng, lat float64, radius int) ([]AmapPOI, error) {
	if !c.Enabled() {
		return nil, nil
	}
	if radius <= 0 {
		radius = 300
	}
	params := url.Values{}
	params.Set("key", c.apiKey)
	params.Set("location", fmt.Sprintf("%.6f,%.6f", lng, lat))
	params.Set("types", "050000")
	params.Set("radius", strconv.Itoa(radius))
	params.Set("sortrule", "distance")
	params.Set("page_size", "10")
	params.Set("show_fields", "business")
	return c.fetchPOIs(ctx, "https://restapi.amap.com/v5/place/around?"+params.Encode())
}

// Geocode 将纯中文地址转为 GCJ-02 经纬度（供地址周边找餐厅使用）。
func (c *AmapClient) Geocode(ctx context.Context, address, city string) (float64, float64, bool, error) {
	if !c.Enabled() || strings.TrimSpace(address) == "" {
		return 0, 0, false, nil
	}
	params := url.Values{}
	params.Set("key", c.apiKey)
	params.Set("address", strings.TrimSpace(address))
	if strings.TrimSpace(city) != "" {
		params.Set("city", strings.TrimSpace(city))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://restapi.amap.com/v3/geocode/geo?"+params.Encode(), nil)
	if err != nil {
		return 0, 0, false, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, 0, false, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	var payload struct {
		Status   string `json:"status"`
		Geocodes []struct {
			Location string `json:"location"`
		} `json:"geocodes"`
	}
	if err := json.UnmarshalRead(resp.Body, &payload); err != nil {
		return 0, 0, false, err
	}
	if payload.Status != "1" || len(payload.Geocodes) == 0 {
		return 0, 0, false, nil
	}
	lng, lat, ok := parseLngLat(payload.Geocodes[0].Location)
	return lng, lat, ok, nil
}

type amapV5Response struct {
	Status string `json:"status"`
	Info   string `json:"info"`
	POIs   []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		Address  any    `json:"address"`
		CityName string `json:"cityname"`
		Location string `json:"location"`
		Distance string `json:"distance"`
		Business *struct {
			Tag    any `json:"tag"`
			Rating any `json:"rating"`
			Cost   any `json:"cost"`
		} `json:"business"`
	} `json:"pois"`
}

func (c *AmapClient) fetchPOIs(ctx context.Context, endpoint string) ([]AmapPOI, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	var payload amapV5Response
	if err := json.UnmarshalRead(resp.Body, &payload); err != nil {
		return nil, err
	}
	if payload.Status != "1" {
		return nil, fmt.Errorf("高德 POI 查询失败: %s", payload.Info)
	}

	result := make([]AmapPOI, 0, len(payload.POIs))
	for _, raw := range payload.POIs {
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			continue
		}
		poi := AmapPOI{
			POIID:   strings.TrimSpace(raw.ID),
			Name:    name,
			City:    strings.TrimSpace(raw.CityName),
			Address: anyToString(raw.Address),
			Cuisine: extractCuisine(raw.Type),
		}
		if lng, lat, ok := parseLngLat(raw.Location); ok {
			poi.Longitude = &lng
			poi.Latitude = &lat
		}
		if d, err := strconv.Atoi(strings.TrimSpace(raw.Distance)); err == nil && d >= 0 {
			poi.Distance = &d
		}
		if raw.Business != nil {
			poi.Rating = anyToString(raw.Business.Rating)
			poi.Cost = anyToString(raw.Business.Cost)
			poi.SignatureTags = ParseBusinessTags(anyToString(raw.Business.Tag))
		}
		result = append(result, poi)
	}
	return result, nil
}

// ParseBusinessTags 解析高德 business.tag 字段，过滤泛标签，提取真实特色菜名。
func ParseBusinessTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	replacer := strings.NewReplacer("、", ",", "，", ",", ";", ",", "；", ",", "/", ",")
	parts := strings.Split(replacer.Replace(raw), ",")

	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		dish := strings.TrimSpace(p)
		if dish == "" || len([]rune(dish)) < 2 || len([]rune(dish)) > 20 {
			continue
		}
		if isGenericCuisineTag(dish) {
			continue
		}
		if _, ok := seen[dish]; ok {
			continue
		}
		seen[dish] = struct{}{}
		out = append(out, dish)
	}
	return out
}

func isGenericCuisineTag(tag string) bool {
	generics := map[string]struct{}{
		"美食": {}, "餐饮": {}, "中餐": {}, "西餐": {}, "快餐": {}, "川菜": {}, "湘菜": {},
		"粤菜": {}, "鲁菜": {}, "苏菜": {}, "浙菜": {}, "闽菜": {}, "徽菜": {}, "东北菜": {},
		"火锅": {}, "烧烤": {}, "小吃": {}, "甜品": {}, "奶茶": {}, "咖啡": {}, "团购": {},
		"外卖": {}, "免费停车": {}, "可停车": {}, "包间": {}, "WiFi": {}, "wifi": {},
	}
	_, ok := generics[tag]
	return ok
}

func extractCuisine(amapType string) string {
	parts := strings.Split(amapType, ";")
	for i := len(parts) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(parts[i])
		if seg != "" && seg != "餐饮服务" && seg != "中餐厅" {
			return seg
		}
	}
	return ""
}

func parseLngLat(raw string) (float64, float64, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	lng, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	lat, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return lng, lat, true
}

func anyToString(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}
