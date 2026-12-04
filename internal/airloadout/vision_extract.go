package airloadout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"wt-tactical-map/internal/aihub"
)

var ErrVisionNotConfigured = errors.New("多模态识图槽位未启用或未配置，请先在「AI 模型中心」配置支持识图的模型")

// ExtractFromScreenshot uses the API Hub Vision slot (BYOK) to parse WT aircraft/missile card screenshots.
func ExtractFromScreenshot(ctx context.Context, hub *aihub.Hub, imageDataURL, fallbackModelKey string) (VisionExtractResult, error) {
	if hub == nil || !hub.IsVisionReady() {
		return VisionExtractResult{}, ErrVisionNotConfigured
	}
	if !strings.HasPrefix(strings.TrimSpace(imageDataURL), "data:image/") {
		return VisionExtractResult{}, errors.New("无效的截图数据，请上传或粘贴 PNG/JPG 截图")
	}

	prompt := "你是《战争雷霆》(War Thunder) 空战武器数据解析助手。请识别这张游戏内飞机属性卡或导弹挂载卡截图，提取并返回严格 JSON 对象（不要输出 Markdown 代码块以外的多余文字）：\n" +
		`{"model_key": "英文代号如f_16c", "display_name": "显示名称", "preset_name": "挂载组合名如AIM-120+AIM-9M", "inner_label": "近距弹NEZ", "outer_label": "中距弹名", "inner_radius_m": 3800, "outer_radius_m": 32000, "confidence": "high|medium|low", "note": "简短说明"}` + "\n" +
		"规则：\n" +
		"1. 所有距离必须统一换算为整数米（1 km = 1000 m），范围 100~150000；outer_radius_m 必须 >= inner_radius_m。\n" +
		"2. inner_radius_m 对应红外格斗弹不可逃逸区(NEZ)或近距格斗有效射程（通常 2000~5000m）；outer_radius_m 对应中距/半主动/主动雷达弹实战有效射程（通常 15000~45000m，纯格斗弹约 3500~6000m）。\n" +
		"3. 若截图中未明确写出飞机型号，可留空 model_key，并尽量识别导弹型号与射程。"

	res, err := hub.ChatVision(ctx, aihub.VisionChatRequest{
		SystemPrompt: "只输出合法 JSON 对象，不要包含解释性废话。",
		UserPrompt:   prompt,
		ImageDataURL: imageDataURL,
		Detail:       "high",
		Temperature:  0.1,
		MaxTokens:    512,
	})
	if err != nil {
		slot := hub.ResolveVisionSlot()
		return VisionExtractResult{}, fmt.Errorf("多模态识图调用失败: %s", aihub.SanitizeError(err.Error(), slot.APIKey))
	}

	content := strings.TrimSpace(res.Content)
	if idx := strings.Index(content, "{"); idx >= 0 {
		if end := strings.LastIndex(content, "}"); end > idx {
			content = content[idx : end+1]
		}
	}

	var out VisionExtractResult
	if err := json.Unmarshal([]byte(content), &out); err != nil {
		return VisionExtractResult{}, fmt.Errorf("AI 返回格式无法解析为 JSON: %w", err)
	}

	out.RawModel = res.Model
	if strings.TrimSpace(out.ModelKey) == "" && strings.TrimSpace(fallbackModelKey) != "" {
		out.ModelKey = NormalizeModelKey(fallbackModelKey)
	} else {
		out.ModelKey = NormalizeModelKey(out.ModelKey)
	}
	if strings.TrimSpace(out.DisplayName) == "" {
		out.DisplayName = out.ModelKey
	}
	if strings.TrimSpace(out.PresetName) == "" {
		out.PresetName = "AI 识别挂载"
	}
	if out.InnerRadiusM <= 0 {
		out.InnerRadiusM = 3000
	}
	if out.OuterRadiusM <= 0 {
		out.OuterRadiusM = 18000
	}
	out.InnerRadiusM = clampRadius(out.InnerRadiusM, 100, 150000)
	out.OuterRadiusM = clampRadius(out.OuterRadiusM, out.InnerRadiusM, 150000)
	return out, nil
}
