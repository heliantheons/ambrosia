package store

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// InputKind 输入文本分类结果。
type InputKind string

const (
	InputRejected  InputKind = "rejected"
	InputAmapPOI   InputKind = "amap_poi"
	InputAddress   InputKind = "address"
	InputShopQuery InputKind = "shop_query"
)

// ParsedInput 剪贴板/搜索输入清洗与分类结果。
type ParsedInput struct {
	Kind      InputKind
	AmapPOIID string
	City      string
	Keyword   string
	Address   string
	Reason    string
}

var (
	urlRegex         = regexp.MustCompile(`https?://[^\s<>"{}|\\^` + "`" + `\[\]（）【】「」，。！？、；]+`)
	bracketRegex     = regexp.MustCompile(`[【「\[]([^】」\]]{2,40})[】」\]]`)
	phoneRegex       = regexp.MustCompile(`(?:\+?86[-\s]?)?1[3-9]\d{9}|0\d{2,3}-?\d{7,8}`)
	hashtagRegex     = regexp.MustCompile(`#[^\s#]+`)
	amapPOIIDRegex   = regexp.MustCompile(`\b(B0[0-9A-Za-z]{6,12})\b`)
	pureDigitsRegex  = regexp.MustCompile(`^[\d\s\-+*#]+$`)
	taobaoTokenRegex = regexp.MustCompile(`[￥$€₤₳¢¤][A-Za-z0-9]{6,20}[￥$€₤₳¢¤]`)
	spaceRegex       = regexp.MustCompile(`\s+`)
	addrSuffixRegex  = regexp.MustCompile(`(?:大道|大街|街道|路|街|巷|弄|道|胡同|广场|大厦|商城|中心|百货|万达|银泰|太古里|小区|园区|号|楼|层|室)`)
	branchRegex      = regexp.MustCompile(`[（(][^（）()]{1,16}店[）)]`)
)

var noisePhrases = []string{
	"复制打开抖音", "复制本条信息", "打开小红书App查看", "打开小红书", "打开大众点评",
	"我在@大众点评", "发现一家好店", "发现了一家好餐厅", "点击链接查看",
	"高德地图分享", "分享了位置", "长按复制", "快来看看", "地址：", "地址:",
}

var otpKeywords = []string{"验证码", "动态码", "校验码", "取件码", "核销码", "口令红包"}

// chinaCities 常见直辖市、省会及热门地级市列表（按常见前缀匹配，用于零依赖提取城市）。
var chinaCities = []string{
	"北京", "上海", "天津", "重庆",
	"广州", "深圳", "珠海", "佛山", "东莞", "中山", "惠州", "汕头", "湛江", "江门", "茂名", "肇庆", "潮州", "揭阳",
	"杭州", "宁波", "温州", "嘉兴", "湖州", "绍兴", "金华", "衢州", "舟山", "台州", "丽水",
	"南京", "无锡", "徐州", "常州", "苏州", "南通", "连云港", "淮安", "盐城", "扬州", "镇江", "泰州", "宿迁",
	"成都", "绵阳", "德阳", "宜宾", "泸州", "南充", "乐山", "眉山", "自贡", "达州", "内江",
	"武汉", "宜昌", "襄阳", "荆州", "黄石", "十堰", "孝感", "黄冈", "咸宁", "恩施",
	"长沙", "株洲", "湘潭", "衡阳", "邵阳", "岳阳", "常德", "张家界", "益阳", "郴州", "永州", "怀化",
	"西安", "宝鸡", "咸阳", "渭南", "延安", "汉中", "榆林",
	"郑州", "开封", "洛阳", "平顶山", "安阳", "新乡", "焦作", "许昌", "南阳", "商丘", "信阳",
	"济南", "青岛", "淄博", "枣庄", "东营", "烟台", "潍坊", "济宁", "泰安", "威海", "日照", "临沂", "德州", "聊城", "滨州", "菏泽",
	"福州", "厦门", "莆田", "三明", "泉州", "漳州", "南平", "龙岩", "宁德",
	"合肥", "芜湖", "蚌埠", "淮南", "马鞍山", "安庆", "黄山", "滁州", "阜阳", "宿州", "六安", "宣城",
	"沈阳", "大连", "鞍山", "抚顺", "本溪", "丹东", "锦州", "营口", "盘锦",
	"长春", "吉林", "延边",
	"哈尔滨", "齐齐哈尔", "大庆", "牡丹江", "佳木斯",
	"石家庄", "唐山", "秦皇岛", "邯郸", "邢台", "保定", "张家口", "承德", "沧州", "廊坊", "衡水",
	"太原", "大同", "晋中", "运城", "临汾",
	"呼和浩特", "包头", "鄂尔多斯", "呼伦贝尔",
	"南昌", "九江", "景德镇", "萍乡", "新余", "赣州", "吉安", "宜春", "抚州", "上饶",
	"南宁", "柳州", "桂林", "梧州", "北海", "防城港", "钦州", "贵港", "玉林",
	"海口", "三亚", "万宁", "陵水",
	"贵阳", "遵义", "六盘水", "安顺", "毕节", "黔东南",
	"昆明", "曲靖", "玉溪", "保山", "丽江", "普洱", "大理", "西双版纳",
	"兰州", "天水", "酒泉", "张掖", "敦煌",
	"西宁", "银川", "乌鲁木齐", "喀什", "伊犁", "拉萨",
	"香港", "澳门", "台北",
}

// ClassifyInput 零 AI 识别用户输入或剪贴板内容属于：高德 POI 链接 / 纯中文地址 / 门店关键词 / 无关文本。
func ClassifyInput(ctx context.Context, raw string) ParsedInput {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedInput{Kind: InputRejected, Reason: "输入内容为空"}
	}
	if utf8.RuneCountInString(trimmed) > 200 {
		return ParsedInput{Kind: InputRejected, Reason: "内容过长，请直接输入店名或精简地址"}
	}
	if looksLikeNoiseContent(trimmed) {
		return ParsedInput{Kind: InputRejected, Reason: "未识别到门店或地址信息，可直接输入店名搜索"}
	}

	rawURL := findURL(trimmed)
	if rawURL != "" && isAmapURL(rawURL) {
		poiID, poiName := resolveAmapLink(ctx, rawURL)
		if poiID != "" {
			return ParsedInput{
				Kind:      InputAmapPOI,
				AmapPOIID: poiID,
				Keyword:   poiName,
			}
		}
		if poiName != "" {
			return ParsedInput{
				Kind:    InputShopQuery,
				City:    extractCity(trimmed),
				Keyword: poiName,
			}
		}
	}

	// 文本里直接包含高德 POI ID
	if m := amapPOIIDRegex.FindStringSubmatch(trimmed); len(m) >= 2 {
		return ParsedInput{Kind: InputAmapPOI, AmapPOIID: m[1]}
	}

	cleaned := cleanShareNoise(trimmed)
	if cleaned == "" {
		return ParsedInput{Kind: InputRejected, Reason: "未提取到有效店名或地址，请直接输入店名搜索"}
	}

	city := extractCity(cleaned)
	bracketShop := extractBracketShop(cleaned)
	if bracketShop != "" {
		return ParsedInput{
			Kind:    InputShopQuery,
			City:    city,
			Keyword: bracketShop,
		}
	}

	// 判断是否更接近纯门牌地址（含城市/区县 + 路/街/号/楼等地址词缀，且不含“(xx店)”分店标识）
	if isLikelyPureAddress(cleaned, city) {
		return ParsedInput{
			Kind:    InputAddress,
			City:    city,
			Address: cleaned,
			Keyword: cleaned,
		}
	}

	return ParsedInput{
		Kind:    InputShopQuery,
		City:    city,
		Keyword: cleaned,
	}
}

func looksLikeNoiseContent(text string) bool {
	if pureDigitsRegex.MatchString(text) {
		return true
	}
	if taobaoTokenRegex.MatchString(text) {
		return true
	}
	for _, kw := range otpKeywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

func findURL(text string) string {
	m := urlRegex.FindString(text)
	return strings.TrimRight(m, ".,;:!?）)】」")
}

func isAmapURL(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "amap.com" || strings.HasSuffix(host, ".amap.com")
}

// resolveAmapLink 仅针对高德官方链接（SSRF 安全）提取 poiid=B0... 或 poiname。
func resolveAmapLink(ctx context.Context, rawURL string) (string, string) {
	if id, name := extractAmapParams(rawURL); id != "" || name != "" {
		return id, name
	}

	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "s.amap.com" && host != "surl.amap.com" {
		return "", ""
	}

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	client := newSafeAmapRedirectClient()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148")

	resp, err := client.Do(req)
	if err != nil {
		return "", ""
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.Request != nil && resp.Request.URL != nil {
		return extractAmapParams(resp.Request.URL.String())
	}
	return "", ""
}

func extractAmapParams(rawURL string) (string, string) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", ""
	}
	q := parsed.Query()
	poiID := strings.TrimSpace(q.Get("poiid"))
	if poiID == "" {
		poiID = strings.TrimSpace(q.Get("id"))
	}
	if poiID == "" {
		if m := amapPOIIDRegex.FindStringSubmatch(rawURL); len(m) >= 2 {
			poiID = m[1]
		}
	}
	name := ""
	for _, key := range []string{"poiname", "name", "keywords", "q"} {
		if v := strings.TrimSpace(q.Get(key)); v != "" {
			name = v
			break
		}
	}
	return poiID, name
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 || (ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127) {
			return false
		}
	}
	return true
}

func newSafeAmapRedirectClient() *http.Client {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if isPublicIP(ipAddr.IP) {
					return dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				}
			}
			return nil, errors.New("目标地址非公网 IP")
		},
	}

	return &http.Client{
		Transport: transport,
		Timeout:   3 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			if !isAmapURL(req.URL.String()) {
				return errors.New("仅允许高德官方域名跳转")
			}
			return nil
		},
	}
}

func cleanShareNoise(text string) string {
	cleaned := urlRegex.ReplaceAllString(text, " ")
	cleaned = phoneRegex.ReplaceAllString(cleaned, " ")
	cleaned = hashtagRegex.ReplaceAllString(cleaned, " ")
	for _, phrase := range noisePhrases {
		cleaned = strings.ReplaceAll(cleaned, phrase, " ")
	}
	cleaned = strings.Trim(cleaned, " ，。！？、；：,.:;!?|~")
	cleaned = spaceRegex.ReplaceAllString(cleaned, " ")
	return strings.TrimSpace(cleaned)
}

func extractBracketShop(text string) string {
	matches := bracketRegex.FindAllStringSubmatch(text, -1)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		candidate := strings.TrimSpace(m[1])
		if isGenericTag(candidate) {
			continue
		}
		return candidate
	}
	return ""
}

func isGenericTag(s string) bool {
	generics := []string{"大众点评", "美团", "小红书", "抖音", "高德地图", "地址", "推荐", "分享", "口味", "环境", "服务"}
	for _, g := range generics {
		if s == g {
			return true
		}
	}
	return false
}

func extractCity(text string) string {
	for _, city := range chinaCities {
		if strings.Contains(text, city) {
			return city
		}
	}
	return ""
}

func isLikelyPureAddress(cleaned, city string) bool {
	if branchRegex.MatchString(cleaned) {
		return false
	}
	matches := addrSuffixRegex.FindAllString(cleaned, -1)
	if len(matches) >= 2 {
		return true
	}
	if city != "" && len(matches) >= 1 && (strings.Contains(cleaned, "区") || strings.Contains(cleaned, "县") || strings.Contains(cleaned, "号")) {
		return true
	}
	return false
}
