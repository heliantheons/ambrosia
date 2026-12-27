package store

import (
	"context"
	"net"
	"reflect"
	"testing"
)

func TestClassifyInput(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	tests := []struct {
		name        string
		raw         string
		wantKind    InputKind
		wantCity    string
		wantKeyword string
		wantPOIID   string
	}{
		{
			name:        "直接搜店名",
			raw:         "陶德砂锅",
			wantKind:    InputShopQuery,
			wantKeyword: "陶德砂锅",
		},
		{
			name:        "点评口令抠出店名与城市",
			raw:         "我在@大众点评 发现一家好店【陶德砂锅(春熙路店)】 成都必吃 https://dpurl.cn/abc123",
			wantKind:    InputShopQuery,
			wantCity:    "成都",
			wantKeyword: "陶德砂锅(春熙路店)",
		},
		{
			name:        "纯中文门牌地址识别为地址模式",
			raw:         "四川省成都市锦江区春熙路东段8号",
			wantKind:    InputAddress,
			wantCity:    "成都",
			wantKeyword: "四川省成都市锦江区春熙路东段8号",
		},
		{
			name:      "高德链接直接带poiid",
			raw:       "https://ditu.amap.com/place/B000A83V6H?poiid=B000A83V6H&poiname=%E9%99%B6%E5%BE%B7%E7%A0%82%E9%94%85",
			wantKind:  InputAmapPOI,
			wantPOIID: "B000A83V6H",
		},
		{
			name:     "验证码短信直接拒识",
			raw:      "您的验证码是 482910，5分钟内有效",
			wantKind: InputRejected,
		},
		{
			name:     "淘宝口令直接拒识",
			raw:      "￥AB12CD34EF￥ 复制打开淘宝领券",
			wantKind: InputRejected,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ClassifyInput(ctx, tt.raw)
			if got.Kind != tt.wantKind {
				t.Fatalf("Kind = %q, want %q (got=%+v)", got.Kind, tt.wantKind, got)
			}
			if tt.wantCity != "" && got.City != tt.wantCity {
				t.Fatalf("City = %q, want %q", got.City, tt.wantCity)
			}
			if tt.wantKeyword != "" && got.Keyword != tt.wantKeyword {
				t.Fatalf("Keyword = %q, want %q", got.Keyword, tt.wantKeyword)
			}
			if tt.wantPOIID != "" && got.AmapPOIID != tt.wantPOIID {
				t.Fatalf("AmapPOIID = %q, want %q", got.AmapPOIID, tt.wantPOIID)
			}
		})
	}
}

func TestParseBusinessTags(t *testing.T) {
	t.Parallel()

	got := ParseBusinessTags("川菜,烤鸭,宫保鸡丁,免费停车,水煮鱼,烤鸭")
	want := []string{"烤鸭", "宫保鸡丁", "水煮鱼"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseBusinessTags() = %v, want %v", got, want)
	}
}

func TestMatchRecipeByDishName(t *testing.T) {
	t.Parallel()

	catalog := []RecipeCandidate{
		{RecipeID: "r1", Name: "宫保鸡丁的做法"},
		{RecipeID: "r2", Name: "蒜蓉粉丝蒸虾"},
		{RecipeID: "r3", Name: "辣椒炒肉"},
	}

	if got := MatchRecipeByDishName("招牌宫保鸡丁(微辣)", catalog); got == nil || *got != "r1" {
		t.Fatalf("expected r1, got %v", got)
	}
	if got := MatchRecipeByDishName("秘制辣椒炒肉", catalog); got == nil || *got != "r3" {
		t.Fatalf("expected r3, got %v", got)
	}
	if got := MatchRecipeByDishName("黑松露鹅肝", catalog); got != nil {
		t.Fatalf("expected nil for unmatched dish, got %v", *got)
	}
}

func TestIsPublicIP(t *testing.T) {
	t.Parallel()

	if isPublicIP(net.ParseIP("127.0.0.1")) {
		t.Fatal("loopback must be blocked")
	}
	if isPublicIP(net.ParseIP("169.254.169.254")) {
		t.Fatal("link-local metadata IP must be blocked")
	}
	if !isPublicIP(net.ParseIP("114.114.114.114")) {
		t.Fatal("public IP should be allowed")
	}
}
