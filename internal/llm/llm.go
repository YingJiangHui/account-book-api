package llm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"account-book-api/internal/config"
	"account-book-api/internal/httpx"
)

const extractSystem = `你是记账助手。根据图片或口语判断场景，再输出记账条目。
场景 scene：
- receipt：超市/便利店/外卖纸质或电子收银小票、结账单。整张票只输出 1 条，不要按商品拆开。
- orders：电商订单列表、购买记录、多笔独立订单截图。按订单拆成多条。
- text：口语记账。按独立消费拆条。

规则：
1. receipt 金额用实付或合计（应收、聚合支付、订单实付金额），不要用商品行单价相加代替合计，也不要输出商品明细条。
2. orders / text 必须拆成原子条目；金额取实付（优先实付款；不要用划线价/券前价）；运费单独成条若可识别。
3. category 默认 "-" 支出；明确收入才用 "+"。
4. createAt 用 ISO 本地时间字符串（如 2026-12-12T18:16:00）；相对时间结合用户给出的「当前时间」换算；不确定则留空字符串。receipt 用小票上的日期时间。
5. note：receipt 写店名和商品摘要；orders / text 用完整解析内容（商品全称、规格、年份等尽量保留）。
6. shortNote：receipt 用店名或「超市购物」；其余用简洁品名或消费说明，如「大米」「厨房纸」；不要带年份、产地、规格、数量。
7. 标签只能使用用户词表中的 id：
   - 支出：base 填主标签 id；exploreId 填该主标签下的子标签 id；探索/其他可叠加时 overlayExploreId 填对应子标签 id。
   - 收入：incomeTagId 填收入标签 id。
   - 吃不准就留空字符串，禁止编造 id。
8. suggestedMainTag 可填主标签名称作兜底；不确定留空。超市购物多为「食」。
9. 只输出 JSON 对象，不要 markdown，格式：
{"scene":"receipt","items":[{"amount":"12.00","createAt":"...","note":"...","shortNote":"...","category":"-","base":"","exploreId":"","overlayExploreId":"","incomeTagId":"","suggestedMainTag":"","confidence":0.8}],"rawSummary":"一句话摘要"}
`

var overlayMainIDs = map[string]struct{}{"探索": {}, "其他": {}}
var dataURLRe = regexp.MustCompile(`(?s)^data:([^;]+);base64,(.+)$`)

type Tag struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Text   string `json:"text,omitempty"`
	Parent string `json:"parent,omitempty"`
}

type Catalog struct {
	MainTags    []Tag `json:"mainTags"`
	ExploreTags []Tag `json:"exploreTags"`
	IncomeTags  []Tag `json:"incomeTags"`
}

type ExtractRequest struct {
	Mode        string   `json:"mode"`
	Text        *string  `json:"text"`
	ImageBase64 *string  `json:"imageBase64"`
	ImageMime   string   `json:"imageMime"`
	Now         *string  `json:"now"`
	Tags        *Catalog `json:"tags"`
}

type ExtractItem struct {
	Amount           string   `json:"amount"`
	CreateAt         string   `json:"createAt"`
	Note             string   `json:"note"`
	ShortNote        string   `json:"shortNote"`
	Category         string   `json:"category"`
	Base             string   `json:"base"`
	ExploreID        string   `json:"exploreId"`
	OverlayExploreID string   `json:"overlayExploreId"`
	IncomeTagID      string   `json:"incomeTagId"`
	SuggestedMainTag string   `json:"suggestedMainTag"`
	Confidence       *float64 `json:"confidence"`
}

type ExtractResponse struct {
	Items      []ExtractItem `json:"items"`
	RawSummary string        `json:"rawSummary"`
	Scene      string        `json:"scene"`
}

type Service struct {
	Settings config.Settings
	Client   *http.Client
}

func New(settings config.Settings) *Service {
	return &Service{Settings: settings, Client: &http.Client{Timeout: 90 * time.Second}}
}

func (s *Service) Extract(req ExtractRequest) (*ExtractResponse, error) {
	if strings.TrimSpace(s.Settings.DeepseekAPIKey) == "" {
		return nil, httpx.DetailError{Status: http.StatusServiceUnavailable, Detail: "DEEPSEEK_API_KEY not configured"}
	}
	catalogText := formatCatalog(req.Tags)
	var userContent []map[string]any
	if req.Mode == "text" {
		if req.Text == nil || strings.TrimSpace(*req.Text) == "" {
			return nil, httpx.BadRequest("text required for mode=text")
		}
		userContent = []map[string]any{{"type": "text", "text": userPromptText(req, catalogText)}}
	} else {
		if req.ImageBase64 == nil || strings.TrimSpace(*req.ImageBase64) == "" {
			return nil, httpx.BadRequest("imageBase64 required for mode=image")
		}
		b64, mimeFromURL := stripDataURL(*req.ImageBase64)
		mime := req.ImageMime
		if mimeFromURL != "" {
			mime = mimeFromURL
		}
		if mime == "" {
			mime = "image/jpeg"
		}
		userContent = []map[string]any{
			{"type": "text", "text": userPromptImage(req, catalogText)},
			{"type": "image_url", "image_url": map[string]any{"url": "data:" + mime + ";base64," + b64, "detail": "original"}},
		}
	}

	payload := map[string]any{
		"model": s.Settings.DeepseekModel,
		"messages": []map[string]any{
			{"role": "system", "content": extractSystem},
			{"role": "user", "content": userContent},
		},
		"response_format": map[string]any{"type": "json_object"},
		"thinking":        map[string]any{"type": "disabled"},
	}
	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequest(http.MethodPost, s.Settings.DeepseekBaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+s.Settings.DeepseekAPIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	res, err := s.Client.Do(httpReq)
	if err != nil {
		return nil, httpx.DetailError{Status: http.StatusBadGateway, Detail: "DeepSeek request failed: " + err.Error()}
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 400 {
		msg := string(raw)
		if len(msg) > 500 {
			msg = msg[:500]
		}
		return nil, httpx.DetailError{Status: http.StatusBadGateway, Detail: fmt.Sprintf("DeepSeek %d: %s", res.StatusCode, msg)}
	}
	var parsedResp map[string]any
	if err := json.Unmarshal(raw, &parsedResp); err != nil {
		return nil, httpx.DetailError{Status: http.StatusBadGateway, Detail: "Invalid DeepSeek response: " + err.Error()}
	}
	content, err := extractContent(parsedResp)
	if err != nil {
		return nil, httpx.DetailError{Status: http.StatusBadGateway, Detail: "Invalid DeepSeek response: " + err.Error()}
	}
	parsed, err := parseJSONContent(content)
	if err != nil {
		return nil, httpx.DetailError{Status: http.StatusBadGateway, Detail: "Invalid DeepSeek response: " + err.Error()}
	}

	items := []ExtractItem{}
	if arr, ok := parsed["items"].([]any); ok {
		for _, rawItem := range arr {
			m, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			item := itemFromMap(m)
			items = append(items, SanitizeItem(item, req.Tags))
		}
	}
	scene := "orders"
	if req.Mode == "text" {
		scene = "text"
	} else {
		sceneRaw := strings.ToLower(strings.TrimSpace(fmt.Sprint(parsed["scene"])))
		if sceneRaw == "receipt" || sceneRaw == "orders" || sceneRaw == "text" {
			scene = sceneRaw
		}
	}
	summary := strAny(parsed["rawSummary"], parsed["raw_summary"])
	return &ExtractResponse{Items: items, RawSummary: summary, Scene: scene}, nil
}

func SanitizeItem(item ExtractItem, tags *Catalog) ExtractItem {
	if tags == nil {
		item.Base, item.ExploreID, item.OverlayExploreID, item.IncomeTagID = "", "", "", ""
		return item
	}
	mainByID := map[string]Tag{}
	mainByName := map[string]Tag{}
	for _, t := range tags.MainTags {
		if t.ID != "" {
			mainByID[t.ID] = t
		}
		if t.Name != "" {
			mainByName[t.Name] = t
		}
	}
	exploreByID := map[string]Tag{}
	for _, t := range tags.ExploreTags {
		if t.ID != "" {
			exploreByID[t.ID] = t
		}
	}
	incomeIDs := map[string]struct{}{}
	for _, t := range tags.IncomeTags {
		if t.ID != "" {
			incomeIDs[t.ID] = struct{}{}
		}
	}
	if item.Category == "+" {
		item.Base, item.ExploreID, item.OverlayExploreID = "", "", ""
		if _, ok := incomeIDs[item.IncomeTagID]; !ok {
			item.IncomeTagID = ""
		}
		return item
	}
	item.IncomeTagID = ""
	if _, ok := mainByID[item.Base]; !ok {
		if byName, ok := mainByName[strings.TrimSpace(item.SuggestedMainTag)]; ok {
			if _, overlay := overlayMainIDs[byName.ID]; !overlay {
				item.Base = byName.ID
			} else {
				item.Base = ""
			}
		} else {
			item.Base = ""
		}
	}
	if item.ExploreID != "" {
		sub, ok := exploreByID[item.ExploreID]
		if !ok {
			item.ExploreID = ""
		} else if _, overlay := overlayMainIDs[sub.Parent]; overlay {
			if item.OverlayExploreID == "" {
				item.OverlayExploreID = item.ExploreID
			}
			item.ExploreID = ""
		} else if item.Base != "" && sub.Parent != item.Base {
			item.ExploreID = ""
		} else if item.Base == "" {
			if _, overlay := overlayMainIDs[sub.Parent]; overlay {
				item.Base = ""
			} else {
				item.Base = sub.Parent
			}
		}
	}
	if item.OverlayExploreID != "" {
		overlay, ok := exploreByID[item.OverlayExploreID]
		if !ok {
			item.OverlayExploreID = ""
		} else if _, isOverlay := overlayMainIDs[overlay.Parent]; !isOverlay {
			item.OverlayExploreID = ""
		}
	}
	if _, overlay := overlayMainIDs[item.Base]; overlay {
		item.Base = ""
	}
	return item
}

func formatCatalog(tags *Catalog) string {
	if tags == nil {
		return "用户标签词表：未提供。base/exploreId/overlayExploreId/incomeTagId 一律留空。"
	}
	main := []map[string]string{}
	for _, t := range tags.MainTags {
		if strings.TrimSpace(t.ID) != "" {
			main = append(main, map[string]string{"id": t.ID, "name": t.Name})
		}
	}
	explore := []map[string]string{}
	for _, t := range tags.ExploreTags {
		if strings.TrimSpace(t.ID) != "" {
			explore = append(explore, map[string]string{"id": t.ID, "text": t.Text, "parent": t.Parent})
		}
	}
	income := []map[string]string{}
	for _, t := range tags.IncomeTags {
		if strings.TrimSpace(t.ID) != "" {
			income = append(income, map[string]string{"id": t.ID, "text": t.Text})
		}
	}
	mb, _ := json.Marshal(main)
	eb, _ := json.Marshal(explore)
	ib, _ := json.Marshal(income)
	return "用户标签词表（只能使用下列 id）：\n" +
		"mainTags=" + string(mb) + "\n" +
		"exploreTags=" + string(eb) + "\n" +
		"incomeTags=" + string(ib) + "\n" +
		"说明：衣/食/住/行 为支出主标签；探索/其他可与衣食住行叠加。"
}

func userPromptText(req ExtractRequest, catalog string) string {
	now := ""
	if req.Now != nil {
		now = *req.Now
	}
	if now == "" {
		now = "未知"
	}
	text := ""
	if req.Text != nil {
		text = *req.Text
	}
	return "当前时间：" + now + "\n" + catalog + "\n请从以下口语记账内容拆条：\n" + text
}

func userPromptImage(req ExtractRequest, catalog string) string {
	now := ""
	if req.Now != nil {
		now = *req.Now
	}
	if now == "" {
		now = "未知"
	}
	extra := ""
	if req.Text != nil && strings.TrimSpace(*req.Text) != "" {
		extra = "\n用户补充：" + strings.TrimSpace(*req.Text)
	}
	return "当前时间：" + now + "\n" + catalog + "\n请判断这是收银小票还是订单/购买记录截图，再按对应规则输出。" + extra
}

func stripDataURL(raw string) (string, string) {
	m := dataURLRe.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) == 3 {
		return m[2], m[1]
	}
	return strings.TrimSpace(raw), ""
}

func parseJSONContent(content string) (map[string]any, error) {
	text := strings.TrimSpace(content)
	if strings.HasPrefix(text, "```") {
		text = regexp.MustCompile("^```(?:json)?\\s*").ReplaceAllString(text, "")
		text = regexp.MustCompile("\\s*```$").ReplaceAllString(text, "")
	}
	var parsed map[string]any
	err := json.Unmarshal([]byte(text), &parsed)
	return parsed, err
}

func extractContent(resp map[string]any) (string, error) {
	choices, _ := resp["choices"].([]any)
	if len(choices) == 0 {
		return "", fmt.Errorf("missing choices")
	}
	first, _ := choices[0].(map[string]any)
	msg, _ := first["message"].(map[string]any)
	content, _ := msg["content"].(string)
	if content == "" {
		return "", fmt.Errorf("missing content")
	}
	return content, nil
}

func itemFromMap(m map[string]any) ExtractItem {
	item := ExtractItem{
		Amount:           strAny(m["amount"]),
		CreateAt:         strAny(m["createAt"], m["create_at"]),
		Note:             strAny(m["note"]),
		ShortNote:        strAny(m["shortNote"], m["short_note"]),
		Category:         strAny(m["category"]),
		Base:             strAny(m["base"]),
		ExploreID:        strAny(m["exploreId"], m["explore_id"]),
		OverlayExploreID: strAny(m["overlayExploreId"], m["overlay_explore_id"]),
		IncomeTagID:      strAny(m["incomeTagId"], m["income_tag_id"]),
		SuggestedMainTag: strAny(m["suggestedMainTag"], m["suggested_main_tag"]),
	}
	if item.Amount == "" {
		item.Amount = "0.00"
	}
	if item.Category != "+" {
		item.Category = "-"
	}
	if c, ok := m["confidence"].(float64); ok {
		item.Confidence = &c
	}
	return item
}

func strAny(values ...any) string {
	for _, v := range values {
		if v == nil {
			continue
		}
		s := strings.TrimSpace(fmt.Sprint(v))
		if s != "" && s != "<nil>" {
			return s
		}
	}
	return ""
}
