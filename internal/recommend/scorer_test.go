package recommend

import (
	"strings"
	"testing"

	"github.com/heliantheons/ambrosia/internal/models"
)

func intPtr(v int) *int {
	return &v
}

func sampleCandidates() []CandidateData {
	return []CandidateData{
		{
			Recipe: models.Recipe{
				RecipeID:         "rec_pork_spicy",
				Name:             "回锅肉",
				Category:         "meat_dish",
				Difficulty:       3,
				TotalTimeMinutes: intPtr(30),
				Tags: []models.Tag{
					{Type: models.TagTypeCuisine, Value: "川菜", Label: "川菜"},
					{Type: models.TagTypeFlavor, Value: "香辣", Label: "香辣"},
					{Type: models.TagTypeScene, Value: "下饭", Label: "下饭"},
				},
			},
			Ingredients: []CandidateIngredient{
				{Name: "五花肉", Category: "meat"},
				{Name: "青蒜", Category: "vegetable"},
				{Name: "郫县豆瓣酱", Category: "condiment"},
			},
		},
		{
			Recipe: models.Recipe{
				RecipeID:         "rec_shrimp_light",
				Name:             "白灼虾",
				Category:         "aquatic",
				Difficulty:       1,
				TotalTimeMinutes: intPtr(15),
				Tags: []models.Tag{
					{Type: models.TagTypeCuisine, Value: "粤菜", Label: "粤菜"},
					{Type: models.TagTypeFlavor, Value: "清淡", Label: "清淡"},
				},
			},
			Ingredients: []CandidateIngredient{
				{Name: "基围虾", Category: "seafood"},
				{Name: "生姜", Category: "condiment"},
			},
		},
		{
			Recipe: models.Recipe{
				RecipeID:         "rec_tomato_egg",
				Name:             "西红柿炒鸡蛋",
				Category:         "vegetable_dish",
				Difficulty:       1,
				TotalTimeMinutes: intPtr(12),
				Tags: []models.Tag{
					{Type: models.TagTypeFlavor, Value: "酸甜", Label: "酸甜"},
					{Type: models.TagTypeScene, Value: "快手", Label: "快手"},
				},
			},
			Ingredients: []CandidateIngredient{
				{Name: "西红柿", Category: "vegetable"},
				{Name: "鸡蛋", Category: "egg"},
			},
		},
		{
			Recipe: models.Recipe{
				RecipeID:         "rec_beef_soup",
				Name:             "番茄炖牛腩",
				Category:         "soup",
				Difficulty:       3,
				TotalTimeMinutes: intPtr(60),
				Tags: []models.Tag{
					{Type: models.TagTypeFlavor, Value: "酸甜", Label: "酸甜"},
					{Type: models.TagTypeFlavor, Value: "暖胃", Label: "暖胃"},
				},
			},
			Ingredients: []CandidateIngredient{
				{Name: "牛腩", Category: "meat"},
				{Name: "西红柿", Category: "vegetable"},
			},
		},
		{
			Recipe: models.Recipe{
				RecipeID:         "rec_peanut_chicken",
				Name:             "宫保鸡丁",
				Category:         "meat_dish",
				Difficulty:       2,
				TotalTimeMinutes: intPtr(20),
				Tags: []models.Tag{
					{Type: models.TagTypeCuisine, Value: "川菜", Label: "川菜"},
					{Type: models.TagTypeFlavor, Value: "香辣", Label: "香辣"},
					{Type: models.TagTypeFlavor, Value: "酸甜", Label: "酸甜"},
				},
			},
			Ingredients: []CandidateIngredient{
				{Name: "鸡胸肉", Category: "meat"},
				{Name: "花生米", Category: "nut"},
				{Name: "干辣椒", Category: "condiment"},
			},
		},
		{
			Recipe: models.Recipe{
				RecipeID:         "rec_mango_drink",
				Name:             "杨枝甘露",
				Category:         "drink",
				Difficulty:       2,
				TotalTimeMinutes: intPtr(15),
				Tags: []models.Tag{
					{Type: models.TagTypeFlavor, Value: "甜", Label: "甜"},
				},
			},
			Ingredients: []CandidateIngredient{
				{Name: "芒果", Category: "fruit"},
				{Name: "西米", Category: "staple"},
			},
		},
	}
}

func TestRankCandidates_FiltersAllergiesAndTaboos(t *testing.T) {
	t.Parallel()

	input := &ScoreInput{
		MealTime: "dinner",
		Season:   "autumn",
		Preferences: &UserPreferenceProfile{
			Allergies: []PreferenceOption{
				{Value: "seafood", Label: "海鲜过敏", Type: models.TagTypeAllergy},
				{Value: "peanut", Label: "花生过敏", Type: models.TagTypeAllergy},
				{Value: "mango", Label: "芒果过敏", Type: models.TagTypeAllergy},
			},
			Taboos: []PreferenceOption{
				{Value: "no_pork", Label: "不吃猪肉", Type: models.TagTypeTaboo},
			},
		},
		Limit: 6,
		Seed:  42,
	}

	out := RankCandidates(sampleCandidates(), input)
	if out.FilteredCount != 4 {
		t.Fatalf("FilteredCount = %d, want 4", out.FilteredCount)
	}
	if len(out.Recipes) != 2 {
		t.Fatalf("len(Recipes) = %d, want 2", len(out.Recipes))
	}
	for _, r := range out.Recipes {
		if r.Recipe.RecipeID == "rec_pork_spicy" ||
			r.Recipe.RecipeID == "rec_shrimp_light" ||
			r.Recipe.RecipeID == "rec_peanut_chicken" ||
			r.Recipe.RecipeID == "rec_mango_drink" {
			t.Fatalf("restricted recipe leaked into results: %s", r.Recipe.RecipeID)
		}
	}
	if !strings.Contains(out.Summary, "避开 4 道忌口/过敏菜") {
		t.Fatalf("expected summary to report filtered count, got %q", out.Summary)
	}
}

func TestRankCandidates_PrefersUserFlavorsAndNovelty(t *testing.T) {
	t.Parallel()

	input := &ScoreInput{
		MealTime: "dinner",
		Season:   "winter",
		Preferences: &UserPreferenceProfile{
			Flavors: []PreferenceOption{
				{Value: "香辣", Label: "香辣", Type: models.TagTypeFlavor},
			},
		},
		FavoriteIDs: map[string]struct{}{
			"rec_pork_spicy": {},
		},
		FavoriteCuisines: map[string]int{"川菜": 3},
		Limit:            3,
		Seed:             7,
	}

	out := RankCandidates(sampleCandidates(), input)
	if len(out.Recipes) != 3 {
		t.Fatalf("len(Recipes) = %d, want 3", len(out.Recipes))
	}
	// 宫保鸡丁同样是川菜+香辣且未被收藏，应排在已收藏的回锅肉前面
	if out.Recipes[0].Recipe.RecipeID != "rec_peanut_chicken" {
		t.Fatalf("top recipe = %s, want rec_peanut_chicken", out.Recipes[0].Recipe.RecipeID)
	}
	if !strings.Contains(out.Recipes[0].Reason, "香辣") {
		t.Fatalf("expected reason to cite matched flavor, got %q", out.Recipes[0].Reason)
	}
}

func TestRankCandidates_ExplicitFiltersAndWeather(t *testing.T) {
	t.Parallel()

	input := &ScoreInput{
		MealTime: "lunch",
		Season:   "winter",
		Weather: &WeatherInfo{
			Temperature: 6,
			Weather:     "小雨",
		},
		MaxMinutes:    intPtr(20),
		MaxDifficulty: intPtr(2),
		Limit:         6,
		Seed:          99,
	}

	out := RankCandidates(sampleCandidates(), input)
	for _, r := range out.Recipes {
		if r.Recipe.TotalTimeMinutes == nil || *r.Recipe.TotalTimeMinutes > 20 {
			t.Fatalf("recipe %s exceeded MaxMinutes", r.Recipe.RecipeID)
		}
		if r.Recipe.Difficulty > 2 {
			t.Fatalf("recipe %s exceeded MaxDifficulty", r.Recipe.RecipeID)
		}
	}
	if len(out.Recipes) != 4 {
		t.Fatalf("len(Recipes) = %d, want 4", len(out.Recipes))
	}
}

func TestRankCandidates_NoSpicyTabooFiltersSpicyDishes(t *testing.T) {
	t.Parallel()

	input := &ScoreInput{
		MealTime: "dinner",
		Season:   "spring",
		Preferences: &UserPreferenceProfile{
			Taboos: []PreferenceOption{
				{Value: "no_spicy", Label: "不吃辣", Type: models.TagTypeTaboo},
			},
		},
		Limit: 6,
		Seed:  1,
	}

	out := RankCandidates(sampleCandidates(), input)
	for _, r := range out.Recipes {
		if r.Recipe.RecipeID == "rec_pork_spicy" || r.Recipe.RecipeID == "rec_peanut_chicken" {
			t.Fatalf("spicy dish should have been filtered: %s", r.Recipe.RecipeID)
		}
	}
}

func TestRankCandidates_RecentViewCooldownAndCategoryDiversity(t *testing.T) {
	t.Parallel()

	input := &ScoreInput{
		MealTime: "dinner",
		Season:   "winter",
		Weather: &WeatherInfo{
			Temperature: 4,
			Weather:     "小雪",
		},
		RecentViewedIDs: map[string]struct{}{
			"rec_beef_soup": {},
		},
		Limit: 4,
		Seed:  11,
	}

	out := RankCandidates(sampleCandidates(), input)
	if len(out.Recipes) != 4 {
		t.Fatalf("len(Recipes) = %d, want 4", len(out.Recipes))
	}
	if out.Recipes[0].Recipe.RecipeID == "rec_beef_soup" {
		t.Fatalf("recently viewed recipe should be demoted from rank 0")
	}

	catCounts := make(map[string]int)
	for _, r := range out.Recipes {
		catCounts[r.Recipe.Category]++
		if catCounts[r.Recipe.Category] > 2 {
			t.Fatalf("category %s exceeded diversity cap 2", r.Recipe.Category)
		}
	}
}

func TestValidateRecommendRequest(t *testing.T) {
	t.Parallel()

	lat := 31.23
	lng := 121.47
	badLat := 99.0
	badDiff := 6

	if msg := validateRecommendRequest(&RecommendRequest{}); msg != "" {
		t.Fatalf("empty request without coordinates should be allowed, got %q", msg)
	}
	if msg := validateRecommendRequest(&RecommendRequest{Latitude: &lat}); msg == "" {
		t.Fatal("latitude without longitude should fail")
	}
	if msg := validateRecommendRequest(&RecommendRequest{Latitude: &badLat, Longitude: &lng}); msg == "" {
		t.Fatal("out-of-range latitude should fail")
	}
	if msg := validateRecommendRequest(&RecommendRequest{MaxDifficulty: &badDiff}); msg == "" {
		t.Fatal("out-of-range max_difficulty should fail")
	}
}
