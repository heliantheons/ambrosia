package store

import (
	"regexp"
	"strings"
)

// RecipeCandidate 用于确定性菜名匹配的轻量菜谱条目。
type RecipeCandidate struct {
	RecipeID string
	Name     string
}

var (
	dishParenRegex  = regexp.MustCompile(`[（(][^（）()]*[）)]`)
	dishPrefixTerms = []string{
		"招牌", "秘制", "老坛", "古法", "特色", "必点", "手工", "鲜嫩",
		"经典", "特制", "金牌", "秘方", "现炒", "正宗", "家常", "老北京",
		"传统", "私房", "镇店", "极品", "优选",
	}
	dishSuffixTerms = []string{"的做法", "大份", "中份", "小份", "一份", "例份"}
)

// NormalizeDishName 去除餐厅营销修饰词与括号备注，便于与菜谱库确定性匹配。
func NormalizeDishName(raw string) string {
	s := strings.TrimSpace(raw)
	s = dishParenRegex.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	for _, suffix := range dishSuffixTerms {
		s = strings.TrimSuffix(s, suffix)
	}
	for _, prefix := range dishPrefixTerms {
		s = strings.TrimPrefix(s, prefix)
	}
	return strings.TrimSpace(s)
}

// MatchRecipeByDishName 纯确定性匹配菜谱库：精确命中 → 归一化命中 → 包含命中。
func MatchRecipeByDishName(dishName string, catalog []RecipeCandidate) *string {
	target := NormalizeDishName(dishName)
	if target == "" || len([]rune(target)) < 2 || len(catalog) == 0 {
		return nil
	}

	var substringID string
	bestDiff := 1 << 30

	for _, rec := range catalog {
		recNorm := NormalizeDishName(rec.Name)
		if recNorm == "" {
			continue
		}
		if recNorm == target {
			id := rec.RecipeID
			return &id
		}
		if len([]rune(recNorm)) >= 2 && (strings.Contains(target, recNorm) || strings.Contains(recNorm, target)) {
			diff := absInt(len([]rune(recNorm)) - len([]rune(target)))
			if diff < bestDiff {
				bestDiff = diff
				substringID = rec.RecipeID
			}
		}
	}

	if substringID != "" && bestDiff <= 4 {
		return &substringID
	}
	return nil
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
