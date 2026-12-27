package recommend

import (
	"strings"
	"unicode/utf8"

	"github.com/heliantheons/ambrosia/internal/models"
)

// PreferenceOption 用户偏好选项（携带 t_tag 的 value 与展示 label）。
type PreferenceOption struct {
	Value string
	Label string
	Type  models.TagType
}

// UserPreferenceProfile 用户饮食偏好画像（来自 t_user_preference）。
type UserPreferenceProfile struct {
	Flavors   []PreferenceOption
	Taboos    []PreferenceOption
	Allergies []PreferenceOption
}

// CandidateIngredient 候选菜谱的轻量食材条目（用于忌口与过敏硬过滤）。
type CandidateIngredient struct {
	Name     string
	Category string
}

// CandidateData 参与过滤与打分的完整菜谱候选数据。
type CandidateData struct {
	Recipe      models.Recipe
	Ingredients []CandidateIngredient
}

type restrictionRule struct {
	triggers             []string
	blockedRecipeCats    []string
	blockedIngredientCat []string
	blockedFlavorTerms   []string
	blockedKeywords      []string
}

var builtInRestrictions = []restrictionRule{
	{
		triggers:        []string{"pork", "no_pork", "halal", "猪", "猪肉", "清真"},
		blockedKeywords: []string{"猪", "五花肉", "排骨", "里脊", "火腿", "培根", "腊肉", "香肠", "猪蹄", "猪肚", "肥肠", "大肠", "猪肝", "猪血", "猪油", "红烧肉", "回锅肉", "叉烧", "肉末", "肉丝", "肉片", "肉沫", "肉臊", "梅花肉", "前腿肉", "后腿肉"},
	},
	{
		triggers:        []string{"beef", "no_beef", "牛", "牛肉"},
		blockedKeywords: []string{"牛", "牛腩", "牛柳", "肥牛", "牛排", "牛肉", "牛肚", "牛百叶", "牛筋", "牛腱"},
	},
	{
		triggers:        []string{"lamb", "mutton", "no_lamb", "羊", "羊肉"},
		blockedKeywords: []string{"羊", "羊排", "羊肉", "羊蝎子", "羊杂", "羊腿"},
	},
	{
		triggers:             []string{"seafood", "no_seafood", "aquatic", "海鲜", "水产"},
		blockedRecipeCats:    []string{"aquatic"},
		blockedIngredientCat: []string{"seafood"},
		blockedKeywords:      []string{"虾", "蟹", "鱼", "贝", "蛤", "蚝", "牡蛎", "鱿鱼", "墨鱼", "章鱼", "扇贝", "花甲", "海螺", "田螺", "海参", "鲍鱼", "龙虾", "鳗", "鲈", "鲫", "带鱼", "三文鱼", "金枪鱼", "海带", "紫菜", "鱼露", "蚝油"},
	},
	{
		triggers:        []string{"shellfish", "crustacean", "shrimp", "crab", "甲壳", "贝类", "虾", "蟹"},
		blockedKeywords: []string{"虾", "蟹", "龙虾", "小龙虾", "基围虾", "明虾", "虾仁", "虾皮", "贝", "蛤", "花甲", "扇贝", "生蚝", "牡蛎", "青口", "蛏子", "海螺"},
	},
	{
		triggers:        []string{"fish", "no_fish", "鱼", "鱼类"},
		blockedKeywords: []string{"鱼", "鲈鱼", "鲫鱼", "草鱼", "带鱼", "三文鱼", "金枪鱼", "鳕鱼", "鳗鱼", "黄鱼", "鲳鱼", "鱼头", "鱼片", "鱼丸", "鱼露"},
	},
	{
		triggers:           []string{"spicy", "no_spicy", "chili", "辣", "不吃辣", "忌辣", "辛辣"},
		blockedFlavorTerms: []string{"辣", "香辣", "麻辣", "酸辣", "微辣", "重辣", "辛辣"},
		blockedKeywords:    []string{"辣椒", "小米辣", "干辣椒", "朝天椒", "泡椒", "剁椒", "花椒", "麻椒", "藤椒", "辣酱", "豆瓣酱", "辣椒油", "辣椒粉", "辣椒面", "尖椒", "二荆条", "野山椒"},
	},
	{
		triggers:        []string{"cilantro", "coriander", "no_cilantro", "香菜", "芫荽"},
		blockedKeywords: []string{"香菜", "芫荽"},
	},
	{
		triggers:        []string{"scallion", "green_onion", "no_scallion", "葱", "小葱", "大葱", "香葱"},
		blockedKeywords: []string{"葱", "小葱", "大葱", "香葱", "葱花", "葱段", "葱白"},
	},
	{
		triggers:        []string{"garlic", "no_garlic", "蒜", "大蒜"},
		blockedKeywords: []string{"蒜", "大蒜", "蒜瓣", "蒜末", "蒜泥", "蒜蓉", "蒜苗", "蒜薹"},
	},
	{
		triggers:        []string{"ginger", "no_ginger", "姜", "生姜"},
		blockedKeywords: []string{"姜", "生姜", "老姜", "嫩姜", "姜片", "姜丝", "姜末"},
	},
	{
		triggers:        []string{"onion", "no_onion", "洋葱"},
		blockedKeywords: []string{"洋葱", "圆葱"},
	},
	{
		triggers:        []string{"offal", "organ", "no_offal", "内脏", "动物内脏"},
		blockedKeywords: []string{"猪肝", "鸡肝", "鸭肝", "鹅肝", "猪肚", "牛肚", "毛肚", "肥肠", "大肠", "小肠", "猪心", "鸡心", "猪腰", "腰花", "猪肺", "鸭血", "猪血", "鸡胗", "鸭胗", "脑花", "黄喉"},
	},
	{
		triggers:        []string{"peanut", "peanuts", "花生"},
		blockedKeywords: []string{"花生", "花生米", "花生碎", "花生酱", "花生油"},
	},
	{
		triggers:        []string{"nut", "nuts", "tree_nut", "坚果", "果仁"},
		blockedKeywords: []string{"花生", "核桃", "杏仁", "腰果", "松子", "榛子", "开心果", "巴旦木", "夏威夷果", "碧根果", "瓜子", "芝麻"},
	},
	{
		triggers:        []string{"egg", "eggs", "蛋", "鸡蛋", "蛋类"},
		blockedKeywords: []string{"鸡蛋", "鸭蛋", "鹌鹑蛋", "咸蛋", "皮蛋", "松花蛋", "蛋黄", "蛋白", "蛋清", "蛋液", "全蛋"},
	},
	{
		triggers:        []string{"milk", "dairy", "lactose", "奶", "牛奶", "乳制品", "奶制品", "乳糖"},
		blockedKeywords: []string{"牛奶", "鲜奶", "淡奶油", "奶油", "黄油", "芝士", "奶酪", "酸奶", "炼乳", "奶粉", "马苏里拉", "帕玛森"},
	},
	{
		triggers:        []string{"soy", "soybean", "大豆", "黄豆", "豆制品"},
		blockedKeywords: []string{"黄豆", "大豆", "豆腐", "豆干", "豆皮", "腐竹", "豆芽", "豆浆", "千张", "百叶", "毛豆", "纳豆"},
	},
	{
		triggers:        []string{"gluten", "wheat", "麸质", "小麦", "面筋"},
		blockedKeywords: []string{"面粉", "小麦", "面条", "馒头", "饺子", "包子", "馄饨", "面包", "吐司", "意面", "乌冬", "挂面", "面筋", "高筋", "低筋", "中筋"},
	},
	{
		triggers:             []string{"vegetarian", "no_meat", "素食", "不吃肉", "吃素"},
		blockedRecipeCats:    []string{"meat_dish", "aquatic"},
		blockedIngredientCat: []string{"meat", "seafood"},
		blockedKeywords:      []string{"猪", "牛", "羊", "鸡", "鸭", "鹅", "排骨", "五花肉", "肉末", "肉丝", "培根", "火腿", "腊肉", "香肠", "虾", "蟹", "鱼", "贝", "鱿鱼", "扇贝", "花甲", "鲍鱼"},
	},
	{
		triggers:             []string{"vegan", "纯素"},
		blockedRecipeCats:    []string{"meat_dish", "aquatic"},
		blockedIngredientCat: []string{"meat", "seafood"},
		blockedKeywords:      []string{"猪", "牛", "羊", "鸡", "鸭", "鹅", "排骨", "五花肉", "培根", "火腿", "虾", "蟹", "鱼", "贝", "鸡蛋", "鸭蛋", "牛奶", "奶油", "黄油", "芝士", "蜂蜜"},
	},
	{
		triggers:        []string{"alcohol", "no_alcohol", "酒", "酒精", "不喝酒", "忌酒"},
		blockedKeywords: []string{"啤酒", "白酒", "红酒", "黄酒", "米酒", "醪糟", "清酒", "朗姆酒", "威士忌", "伏特加", "花雕", "料酒"},
	},
}

// ViolatesUserRestrictions 检查候选菜谱是否触犯用户的任一过敏或忌口约束。
func ViolatesUserRestrictions(cand CandidateData, profile *UserPreferenceProfile) bool {
	if profile == nil {
		return false
	}
	for _, item := range profile.Allergies {
		if matchesRestriction(cand, item) {
			return true
		}
	}
	for _, item := range profile.Taboos {
		if matchesRestriction(cand, item) {
			return true
		}
	}
	return false
}

func matchesRestriction(cand CandidateData, restriction PreferenceOption) bool {
	valNorm := strings.ToLower(strings.TrimSpace(restriction.Value))
	labelNorm := strings.ToLower(strings.TrimSpace(restriction.Label))

	matchedBuiltIn := false
	for _, rule := range builtInRestrictions {
		if ruleTriggered(rule.triggers, valNorm, labelNorm) {
			matchedBuiltIn = true
			if matchesRule(cand, rule) {
				return true
			}
		}
	}
	if matchedBuiltIn {
		return false
	}

	// 兜底：对后台新配置的自定义忌口/过敏标签，提取核心词直接匹配菜名与食材
	for _, term := range extractFallbackTerms(restriction.Value, restriction.Label) {
		if containsCandidateTerm(cand, term) {
			return true
		}
	}
	return false
}

func ruleTriggered(triggers []string, valNorm, labelNorm string) bool {
	for _, tr := range triggers {
		if valNorm == tr || labelNorm == tr {
			return true
		}
		if utf8.RuneCountInString(tr) >= 2 && (strings.Contains(valNorm, tr) || strings.Contains(labelNorm, tr)) {
			return true
		}
	}
	return false
}

func matchesRule(cand CandidateData, rule restrictionRule) bool {
	for _, cat := range rule.blockedRecipeCats {
		if cand.Recipe.Category == cat {
			return true
		}
	}
	if matchesBlockedIngredientCat(cand.Ingredients, rule.blockedIngredientCat) {
		return true
	}
	if matchesBlockedFlavor(cand.Recipe.Tags, rule.blockedFlavorTerms) {
		return true
	}
	for _, kw := range rule.blockedKeywords {
		if containsCandidateTerm(cand, kw) {
			return true
		}
	}
	return false
}

func matchesBlockedIngredientCat(ingredients []CandidateIngredient, blockedCats []string) bool {
	if len(blockedCats) == 0 {
		return false
	}
	for _, ing := range ingredients {
		for _, cat := range blockedCats {
			if strings.EqualFold(ing.Category, cat) {
				return true
			}
		}
	}
	return false
}

func matchesBlockedFlavor(tags []models.Tag, blockedTerms []string) bool {
	if len(blockedTerms) == 0 {
		return false
	}
	for _, t := range tags {
		if t.Type != models.TagTypeFlavor {
			continue
		}
		v := strings.ToLower(t.Value)
		l := strings.ToLower(t.Label)
		for _, term := range blockedTerms {
			if strings.Contains(v, term) || strings.Contains(l, term) {
				return true
			}
		}
	}
	return false
}

func containsCandidateTerm(cand CandidateData, term string) bool {
	if term == "" {
		return false
	}
	lowerTerm := strings.ToLower(term)
	if strings.Contains(strings.ToLower(cand.Recipe.Name), lowerTerm) {
		return true
	}
	for _, ing := range cand.Ingredients {
		if strings.Contains(strings.ToLower(ing.Name), lowerTerm) {
			return true
		}
	}
	return false
}

func extractFallbackTerms(value, label string) []string {
	prefixes := []string{"no_", "avoid_", "allergy_", "taboo_", "不吃", "忌吃", "禁食", "无", "忌"}
	suffixes := []string{"_allergy", "过敏", "忌口", "不耐受"}

	out := make([]string, 0, 2)
	seen := make(map[string]struct{}, 2)
	for _, raw := range []string{label, value} {
		s := strings.ToLower(strings.TrimSpace(raw))
		for _, p := range prefixes {
			s = strings.TrimPrefix(s, p)
		}
		for _, suf := range suffixes {
			s = strings.TrimSuffix(s, suf)
		}
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) < 2 {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
