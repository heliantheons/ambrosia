package recommend

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"

	"github.com/heliantheons/ambrosia/internal/models"
)

// ScoreInput 确定性推荐打分输入（无外部 AI 调用，纯内存计算）。
type ScoreInput struct {
	MealTime         string
	Season           string
	Weather          *WeatherInfo
	Preferences      *UserPreferenceProfile
	FavoriteIDs      map[string]struct{}
	FavoriteFlavors  map[string]int
	FavoriteCuisines map[string]int
	RecentViewedIDs  map[string]struct{}
	ViewedCuisines   map[string]int
	Category         string
	MaxMinutes       *int
	MaxDifficulty    *int
	Limit            int
	Seed             int64
}

// ScoreOutput 确定性推荐打分与精选输出。
type ScoreOutput struct {
	Recipes       []RecipeWithReason
	Summary       string
	FilteredCount int
}

type scoredCandidate struct {
	recipe  models.Recipe
	score   float64
	reasons []weightedReason
}

type weightedReason struct {
	weight float64
	text   string
}

// RankCandidates 对候选菜谱执行忌口/过敏硬过滤、偏好与场景打分、分类多样性精选与可解释理由生成。
func RankCandidates(candidates []CandidateData, input *ScoreInput) *ScoreOutput {
	limit := input.Limit
	if limit <= 0 {
		limit = 6
	}

	scored := make([]scoredCandidate, 0, len(candidates))
	filteredCount := 0

	for _, cand := range candidates {
		if ViolatesUserRestrictions(cand, input.Preferences) {
			filteredCount++
			continue
		}
		if !matchesExplicitFilters(cand.Recipe, input) {
			continue
		}
		scored = append(scored, scoreSingleCandidate(cand.Recipe, input))
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].recipe.RecipeID < scored[j].recipe.RecipeID
	})

	selected := pickDiverseTop(scored, limit, input.Category != "")
	recipes := make([]RecipeWithReason, 0, len(selected))
	for _, item := range selected {
		recipes = append(recipes, RecipeWithReason{
			Recipe: item.recipe,
			Reason: formatRecipeReason(item.recipe, item.reasons, input),
		})
	}

	return &ScoreOutput{
		Recipes:       recipes,
		Summary:       buildSummary(len(recipes), filteredCount, input),
		FilteredCount: filteredCount,
	}
}

func matchesExplicitFilters(recipe models.Recipe, input *ScoreInput) bool {
	if input.Category != "" && recipe.Category != input.Category {
		return false
	}
	if input.MaxMinutes != nil && *input.MaxMinutes > 0 {
		if recipe.TotalTimeMinutes == nil || *recipe.TotalTimeMinutes > *input.MaxMinutes {
			return false
		}
	}
	if input.MaxDifficulty != nil && *input.MaxDifficulty > 0 {
		if recipe.Difficulty > *input.MaxDifficulty {
			return false
		}
	}
	return true
}

func scoreSingleCandidate(recipe models.Recipe, input *ScoreInput) scoredCandidate {
	sc := scoredCandidate{
		recipe:  recipe,
		reasons: make([]weightedReason, 0, 5),
	}

	scoreUserFlavors(&sc, input.Preferences)
	scoreBehaviorAffinity(&sc, input)
	scoreMealTime(&sc, input.MealTime)
	scoreWeather(&sc, input.Weather)
	scoreSeason(&sc, input.Season)
	scoreEffort(&sc, input.MealTime)
	sc.score += tieBreakJitter(input.Seed, recipe.RecipeID)

	return sc
}

func scoreUserFlavors(sc *scoredCandidate, profile *UserPreferenceProfile) {
	if profile == nil || len(profile.Flavors) == 0 {
		return
	}

	matchedLabels := make([]string, 0, 2)
	for _, pref := range profile.Flavors {
		if recipeHasFlavor(sc.recipe, pref) {
			sc.score += 36
			label := pref.Label
			if label == "" {
				label = pref.Value
			}
			matchedLabels = append(matchedLabels, label)
		}
	}
	if len(matchedLabels) > 0 {
		display := matchedLabels[0]
		if len(matchedLabels) > 1 {
			display = matchedLabels[0] + "、" + matchedLabels[1]
		}
		sc.reasons = append(sc.reasons, weightedReason{
			weight: 40,
			text:   fmt.Sprintf("契合你偏好的「%s」口味", display),
		})
	}
}

func recipeHasFlavor(recipe models.Recipe, pref PreferenceOption) bool {
	valNorm := strings.ToLower(strings.TrimSpace(pref.Value))
	labelNorm := strings.ToLower(strings.TrimSpace(pref.Label))

	for _, t := range recipe.Tags {
		if t.Type != models.TagTypeFlavor {
			continue
		}
		tv := strings.ToLower(strings.TrimSpace(t.Value))
		tl := strings.ToLower(strings.TrimSpace(t.Label))
		if (valNorm != "" && (tv == valNorm || tl == valNorm)) ||
			(labelNorm != "" && (tl == labelNorm || tv == labelNorm)) {
			return true
		}
	}
	return false
}

func scoreBehaviorAffinity(sc *scoredCandidate, input *ScoreInput) {
	_, isFav := input.FavoriteIDs[sc.recipe.RecipeID]
	if isFav {
		// 鼓励探索未收藏的新菜，而不是重复推荐已经收藏的菜
		sc.score -= 12
	} else {
		sc.score += 4
	}

	if _, recentlyViewed := input.RecentViewedIDs[sc.recipe.RecipeID]; recentlyViewed {
		sc.score -= 18
	}

	bonus, bestCuisine := scoreTagAffinity(sc.recipe.Tags, input)
	sc.score += bonus

	if bestCuisine != "" && !isFav {
		sc.reasons = append(sc.reasons, weightedReason{
			weight: 22,
			text:   fmt.Sprintf("贴近你常收藏的%s风味", bestCuisine),
		})
	}
}

func scoreTagAffinity(tags []models.Tag, input *ScoreInput) (float64, string) {
	var bonus float64
	bestCuisine := ""
	bestCuisineHits := 0

	for _, t := range tags {
		if t.Type == models.TagTypeCuisine {
			if hits := input.FavoriteCuisines[t.Label]; hits > 0 {
				bonus += float64(minInt(hits, 3)) * 8
				if hits > bestCuisineHits {
					bestCuisineHits = hits
					bestCuisine = t.Label
				}
			}
			if hits := input.ViewedCuisines[t.Label]; hits > 0 {
				bonus += float64(minInt(hits, 2)) * 3
			}
			continue
		}
		if t.Type == models.TagTypeFlavor {
			if hits := input.FavoriteFlavors[t.Label]; hits > 0 {
				bonus += float64(minInt(hits, 3)) * 6
			}
		}
	}
	return bonus, bestCuisine
}

type mealRule struct {
	primaryCats   []string
	secondaryCats []string
	penaltyCats   []string
	boostTags     []string
	primaryBonus  float64
	tagBonus      float64
	reasonText    string
	reasonWeight  float64
}

var mealRules = map[string]mealRule{
	"breakfast": {
		primaryCats:   []string{"breakfast"},
		secondaryCats: []string{"staple", "drink"},
		penaltyCats:   []string{"meat_dish", "aquatic"},
		primaryBonus:  28,
		reasonText:    "适合清晨早餐，轻松开启一天",
		reasonWeight:  28,
	},
	"lunch": {
		primaryCats:  []string{"meat_dish", "vegetable_dish", "staple", "aquatic"},
		boostTags:    []string{"下饭", "快手", "家常", "工作餐"},
		primaryBonus: 14,
		tagBonus:     10,
		reasonText:   "很适合午餐下饭搭配",
		reasonWeight: 20,
	},
	"afternoon": {
		primaryCats:  []string{"drink", "breakfast", "semi-finished"},
		boostTags:    []string{"甜", "甜品", "小吃", "下午茶"},
		primaryBonus: 24,
		tagBonus:     16,
		reasonText:   "适合午后加餐或下午茶解馋",
		reasonWeight: 24,
	},
	"dinner": {
		primaryCats:  []string{"meat_dish", "vegetable_dish", "aquatic", "soup"},
		boostTags:    []string{"家常", "下饭", "聚餐", "晚餐"},
		primaryBonus: 14,
		tagBonus:     8,
	},
	"night": {
		primaryCats:  []string{"soup", "staple"},
		boostTags:    []string{"夜宵", "香辣", "麻辣", "快手"},
		primaryBonus: 14,
		tagBonus:     14,
		reasonText:   "适合夜宵解馋又不至于太繁琐",
		reasonWeight: 20,
	},
}

func scoreMealTime(sc *scoredCandidate, mealTime string) {
	rule, ok := mealRules[mealTime]
	if !ok {
		return
	}

	matchedPrimary := containsString(rule.primaryCats, sc.recipe.Category)
	if matchedPrimary {
		sc.score += rule.primaryBonus
	} else if containsString(rule.secondaryCats, sc.recipe.Category) {
		sc.score += 12
	} else if containsString(rule.penaltyCats, sc.recipe.Category) {
		sc.score -= 12
	}

	matchedTag := len(rule.boostTags) > 0 && hasAnyTag(sc.recipe, rule.boostTags...)
	if matchedTag {
		sc.score += rule.tagBonus
	}

	if rule.reasonText != "" && (matchedTag || (len(rule.boostTags) == 0 && matchedPrimary)) {
		sc.reasons = append(sc.reasons, weightedReason{
			weight: rule.reasonWeight,
			text:   rule.reasonText,
		})
	}
}

func scoreWeather(sc *scoredCandidate, weather *WeatherInfo) {
	if weather == nil {
		return
	}
	if weather.Temperature < 14 || isRainOrSnowWeather(weather.Weather) {
		scoreColdWeather(sc, weather)
		return
	}
	if weather.Temperature >= 27 {
		scoreHotWeather(sc)
	}
}

func isRainOrSnowWeather(desc string) bool {
	return strings.Contains(desc, "雨") || strings.Contains(desc, "雪")
}

func scoreColdWeather(sc *scoredCandidate, weather *WeatherInfo) {
	warming := sc.recipe.Category == "soup" ||
		hasAnyTag(sc.recipe, "暖胃", "热乎", "香辣", "麻辣") ||
		containsAny(sc.recipe.Name, "汤", "炖", "煲", "砂锅", "焖", "红烧")
	if !warming {
		return
	}

	sc.score += 16
	weatherLabel := "微凉天气"
	if isRainOrSnowWeather(weather.Weather) {
		weatherLabel = weather.Weather + "天"
	} else if weather.Temperature < 5 {
		weatherLabel = "寒冷天气"
	}
	sc.reasons = append(sc.reasons, weightedReason{
		weight: 24,
		text:   fmt.Sprintf("适合%s热乎暖胃", weatherLabel),
	})
}

func scoreHotWeather(sc *scoredCandidate) {
	refreshing := hasAnyTag(sc.recipe, "清淡", "酸甜", "酸辣", "爽口", "开胃") ||
		containsAny(sc.recipe.Name, "凉拌", "凉", "蒸", "白灼", "沙拉", "柠檬") ||
		sc.recipe.Category == "drink" ||
		sc.recipe.Category == "vegetable_dish"
	if !refreshing {
		return
	}

	sc.score += 16
	sc.reasons = append(sc.reasons, weightedReason{
		weight: 24,
		text:   "天热吃起来清爽开胃不油腻",
	})
}

func scoreSeason(sc *scoredCandidate, season string) {
	switch season {
	case "winter":
		if sc.recipe.Category == "soup" || containsAny(sc.recipe.Name, "炖", "煲", "羊肉", "萝卜", "白菜") {
			sc.score += 8
		}
	case "summer":
		if containsAny(sc.recipe.Name, "凉拌", "黄瓜", "苦瓜", "丝瓜", "冬瓜", "绿豆") || sc.recipe.Category == "drink" {
			sc.score += 8
		}
	case "autumn":
		if containsAny(sc.recipe.Name, "莲藕", "南瓜", "山药", "板栗", "菌", "蘑菇") {
			sc.score += 8
		}
	case "spring":
		if containsAny(sc.recipe.Name, "笋", "韭菜", "菠菜", "莴笋", "豌豆", "荠菜") {
			sc.score += 8
		}
	}
}

func scoreEffort(sc *scoredCandidate, mealTime string) {
	if sc.recipe.TotalTimeMinutes != nil && *sc.recipe.TotalTimeMinutes > 0 && *sc.recipe.TotalTimeMinutes <= 20 {
		bonus := 6.0
		if mealTime == "breakfast" || mealTime == "lunch" {
			bonus = 10.0
		}
		sc.score += bonus
		sc.reasons = append(sc.reasons, weightedReason{
			weight: 16,
			text:   fmt.Sprintf("约 %d 分钟快手出锅", *sc.recipe.TotalTimeMinutes),
		})
	} else if sc.recipe.Difficulty > 0 && sc.recipe.Difficulty <= 2 {
		sc.score += 4
		sc.reasons = append(sc.reasons, weightedReason{
			weight: 10,
			text:   "步骤简单，新手也不易翻车",
		})
	}
}

func pickDiverseTop(scored []scoredCandidate, limit int, singleCategory bool) []scoredCandidate {
	if len(scored) <= limit || singleCategory {
		if len(scored) > limit {
			return scored[:limit]
		}
		return scored
	}

	const maxPerCategory = 2
	selected := make([]scoredCandidate, 0, limit)
	used := make([]bool, len(scored))
	catCount := make(map[string]int)

	for i, item := range scored {
		if len(selected) >= limit {
			break
		}
		if catCount[item.recipe.Category] >= maxPerCategory {
			continue
		}
		selected = append(selected, item)
		used[i] = true
		catCount[item.recipe.Category]++
	}

	for i, item := range scored {
		if len(selected) >= limit {
			break
		}
		if used[i] {
			continue
		}
		selected = append(selected, item)
	}
	return selected
}

func formatRecipeReason(recipe models.Recipe, reasons []weightedReason, input *ScoreInput) string {
	if len(reasons) == 0 {
		mealCN := getMealTimeChinese(input.MealTime)
		if recipe.TotalTimeMinutes != nil && *recipe.TotalTimeMinutes > 0 {
			return fmt.Sprintf("约 %d 分钟即可完成，适合今日%s搭配。", *recipe.TotalTimeMinutes, mealCN)
		}
		return fmt.Sprintf("家常稳妥之选，适合今日%s搭配。", mealCN)
	}

	sort.SliceStable(reasons, func(i, j int) bool {
		return reasons[i].weight > reasons[j].weight
	})

	parts := make([]string, 0, 2)
	for _, r := range reasons {
		parts = append(parts, r.text)
		if len(parts) == 2 {
			break
		}
	}
	return strings.Join(parts, "，") + "。"
}

func buildSummary(count, filteredCount int, input *ScoreInput) string {
	mealCN := getMealTimeChinese(input.MealTime)
	if count == 0 {
		if filteredCount > 0 {
			return "当前筛选条件叠加你的忌口/过敏设置后暂无匹配菜品，可放宽筛选条件试试"
		}
		return "当前筛选条件下暂无匹配菜品，可切换分类或放宽耗时限制"
	}

	fragments := make([]string, 0, 3)
	if input.Weather != nil && input.Weather.Weather != "" {
		fragments = append(fragments, fmt.Sprintf("%s %.0f°C", input.Weather.Weather, input.Weather.Temperature))
	}
	fragments = append(fragments, mealCN+"时段")

	if input.Preferences != nil {
		if len(input.Preferences.Flavors) > 0 && filteredCount > 0 {
			fragments = append(fragments, fmt.Sprintf("已按偏好匹配并避开 %d 道忌口/过敏菜", filteredCount))
		} else if filteredCount > 0 {
			fragments = append(fragments, fmt.Sprintf("已自动避开 %d 道忌口/过敏菜", filteredCount))
		} else if len(input.Preferences.Flavors) > 0 {
			fragments = append(fragments, "已结合你的口味偏好")
		}
	}

	return fmt.Sprintf("结合%s，为你精选 %d 道好菜", strings.Join(fragments, " · "), count)
}

func hasAnyTag(recipe models.Recipe, keywords ...string) bool {
	for _, t := range recipe.Tags {
		for _, kw := range keywords {
			if strings.Contains(t.Label, kw) || strings.Contains(t.Value, kw) {
				return true
			}
		}
	}
	return false
}

func containsAny(text string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func tieBreakJitter(seed int64, recipeID string) float64 {
	h := fnv.New64a()
	if _, err := fmt.Fprintf(h, "%d:%s", seed, recipeID); err != nil {
		return 0
	}
	return float64(h.Sum64()%800) / 100.0
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
