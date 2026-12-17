package controller

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

type canvasPricingTier struct {
	Label string `json:"label"`
	Price string `json:"price"`
}

type canvasPricingSummary struct {
	BillingMode string              `json:"billing_mode"`
	Headline    string              `json:"headline"`
	Compact     string              `json:"compact"`
	Tiers       []canvasPricingTier `json:"tiers,omitempty"`
	Note        string              `json:"note,omitempty"`
}

const canvasCreditsPerCNY = 100.0

const canvasImageCountUnitPrice = `u\s*\(\s*"image_count"\s*\)\s*\*\s*(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`

var canvasMidjourneyUnitPrice = regexp.MustCompile(`^\s*(?:` + canvasImageCountUnitPrice + `|tier\s*\(\s*"[^"\\]*"\s*,\s*` + canvasImageCountUnitPrice + `\s*\))\s*$`)

func formatCanvasCreditNumber(cnyAmount float64) string {
	credits := cnyAmount * canvasCreditsPerCNY
	if math.IsNaN(credits) || math.IsInf(credits, 0) || credits <= 0 {
		return "0"
	}
	precision := 2
	if credits < 0.01 {
		precision = 4
	}
	formatted := strconv.FormatFloat(credits, 'f', precision, 64)
	if strings.Contains(formatted, ".") {
		formatted = strings.TrimRight(formatted, "0")
		formatted = strings.TrimRight(formatted, ".")
	}
	return formatted
}

func formatCanvasCredits(cnyAmount float64) string {
	return formatCanvasCreditNumber(cnyAmount) + " 积分"
}

func formatCanvasRange(minVal, maxVal float64, unit string) (string, string) {
	if math.Abs(maxVal-minVal) < 1e-9 {
		n := formatCanvasCreditNumber(minVal)
		return fmt.Sprintf("%s 积分 / %s", n, unit), fmt.Sprintf("%s积分/%s", n, unit)
	}
	nMin := formatCanvasCreditNumber(minVal)
	nMax := formatCanvasCreditNumber(maxVal)
	return fmt.Sprintf("%s – %s 积分 / %s", nMin, nMax, unit), fmt.Sprintf("%s–%s积分/%s", nMin, nMax, unit)
}

func truncateCanvasNote(text string) string {
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= 120 {
		return cleaned
	}
	return string(runes[:120]) + "…"
}

func candidatePricingScale(userGroup, candidateGroup string) float64 {
	groupRatio, special := ratio_setting.GetGroupGroupRatio(userGroup, candidateGroup)
	if !special {
		groupRatio = ratio_setting.GetGroupRatio(candidateGroup)
	}
	if groupRatio < 0 || math.IsNaN(groupRatio) || math.IsInf(groupRatio, 0) {
		groupRatio = 1
	}
	usdToCNY := operation_setting.USDExchangeRate
	if usdToCNY <= 0 || math.IsNaN(usdToCNY) || math.IsInf(usdToCNY, 0) {
		usdToCNY = 1
	}
	return groupRatio * usdToCNY
}

// Midjourney Imagine reports one image grid per request. Only an unconditional
// image_count unit price can be displayed without the actual request context.
func summarizeMidjourneyTaskExpr(expression string, scale float64, note string) *canvasPricingSummary {
	_, body := billingexpr.ParseExprVersion(expression)
	if !canvasMidjourneyUnitPrice.MatchString(body) {
		return nil
	}
	cost, _, err := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{}, billingexpr.RequestInput{
		Usage: map[string]any{"image_count": 1.0},
	})
	cny := cost * scale
	if err != nil || cny < 0 || math.IsNaN(cny) || math.IsInf(cny*canvasCreditsPerCNY, 0) {
		return nil
	}
	headline, compact := formatCanvasRange(cny, cny, "次")
	return &canvasPricingSummary{BillingMode: "按次计费", Headline: headline, Compact: compact, Note: note}
}

func summarizeTaskExpr(expression string, schema map[string]jsplugin.UsageFieldSchema, scale float64, note string) *canvasPricingSummary {
	return summarizeTaskExprWithOptions(expression, schema, scale, note, false)
}

func summarizeTaskExprWithOptions(expression string, schema map[string]jsplugin.UsageFieldSchema, scale float64, note string, probeImageCount bool) *canvasPricingSummary {
	expression = billing_setting.NormalizeLegacyVideoTaskExpr(expression, schema)
	var enumKey string
	var enumValues []string
	for _, preferred := range []string{"video_resolution", "resolution"} {
		if field, ok := schema[preferred]; ok && len(field.Enum) > 0 {
			enumKey = preferred
			enumValues = field.Enum
			break
		}
	}
	if enumKey == "" {
		keys := make([]string, 0, len(schema))
		for k := range schema {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if len(schema[k].Enum) > 0 {
				enumKey = k
				enumValues = schema[k].Enum
				break
			}
		}
	}

	numericKeys := make([]string, 0, len(schema))
	for k, field := range schema {
		if len(field.Enum) == 0 && (field.Type == "" || field.Type == "number") {
			numericKeys = append(numericKeys, k)
		}
	}
	slices.Sort(numericKeys)

	evalUsage := func(enumVal string, activeKey string) (float64, bool) {
		usage := make(map[string]any, len(numericKeys)+1)
		for _, k := range numericKeys {
			usage[k] = 0.0
		}
		if enumKey != "" {
			usage[enumKey] = enumVal
		}
		if activeKey != "" {
			usage[activeKey] = 1.0
		}
		cost, _, err := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: usage})
		if err != nil || math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
			return 0, false
		}
		return cost * scale, true
	}

	candidateKeys := []string{"count", "requests", "videos", "images"}
	if probeImageCount {
		candidateKeys = []string{"count", "requests", "image_count", "videos", "images"}
	}
	countKey := ""
	for _, candidateKey := range candidateKeys {
		if _, ok := schema[candidateKey]; ok {
			countKey = candidateKey
			break
		}
	}
	countUnit := "条"
	if countKey != "" {
		if label := strings.TrimSpace(schema[countKey].UnitLabel["zh"]); label != "" {
			countUnit = label
		}
	}
	hasSeconds := false
	if _, ok := schema["seconds"]; ok {
		hasSeconds = true
	}
	refVideoKey := ""
	for _, candidateKey := range []string{"video_ref_seconds", "input_video_seconds"} {
		if _, ok := schema[candidateKey]; ok {
			refVideoKey = candidateKey
			break
		}
	}

	probeValues := enumValues
	if len(probeValues) == 0 {
		probeValues = []string{""}
	}

	type tierPrice struct {
		label string
		price float64
	}
	var clipPrices []tierPrice
	var secPrices []tierPrice
	var refMin, refMax float64
	hasRef := false

	for _, ev := range probeValues {
		label := ev
		if label == "" {
			label = "标准"
		}
		if countKey != "" {
			if p, ok := evalUsage(ev, countKey); ok && p > 0 {
				clipPrices = append(clipPrices, tierPrice{label: label, price: p})
			}
		}
		if hasSeconds {
			if p, ok := evalUsage(ev, "seconds"); ok && p > 0 {
				secPrices = append(secPrices, tierPrice{label: label, price: p})
			}
		}
		if refVideoKey != "" {
			if p, ok := evalUsage(ev, refVideoKey); ok && p > 0 {
				if !hasRef || p < refMin {
					refMin = p
				}
				if !hasRef || p > refMax {
					refMax = p
				}
				hasRef = true
			}
		}
	}

	tiers := make([]canvasPricingTier, 0, len(clipPrices)+len(secPrices)+1)
	if len(clipPrices) > 0 && len(secPrices) == 0 {
		minP, maxP := clipPrices[0].price, clipPrices[0].price
		for _, item := range clipPrices {
			if item.price < minP {
				minP = item.price
			}
			if item.price > maxP {
				maxP = item.price
			}
			if len(enumValues) > 0 {
				tiers = append(tiers, canvasPricingTier{
					Label: item.label + " 一口价",
					Price: formatCanvasCredits(item.price) + " / " + countUnit,
				})
			}
		}
		if hasRef {
			refHead, _ := formatCanvasRange(refMin, refMax, "秒")
			tiers = append(tiers, canvasPricingTier{Label: "参考视频附加", Price: "+" + refHead})
		}
		headline, compact := formatCanvasRange(minP, maxP, countUnit)
		billingMode := "任务按条计费"
		if countUnit == "次" {
			billingMode = "按次计费"
		} else if countUnit == "张" {
			billingMode = "按张计费"
		}
		return &canvasPricingSummary{
			BillingMode: billingMode,
			Headline:    headline,
			Compact:     compact,
			Tiers:       tiers,
			Note:        note,
		}
	}

	if len(secPrices) > 0 && len(clipPrices) == 0 {
		minP, maxP := secPrices[0].price, secPrices[0].price
		for _, item := range secPrices {
			if item.price < minP {
				minP = item.price
			}
			if item.price > maxP {
				maxP = item.price
			}
			if len(enumValues) > 0 {
				tiers = append(tiers, canvasPricingTier{
					Label: item.label + " 单价",
					Price: formatCanvasCredits(item.price) + " / 秒",
				})
			}
		}
		if hasRef {
			refHead, _ := formatCanvasRange(refMin, refMax, "秒")
			tiers = append(tiers, canvasPricingTier{Label: "参考视频附加", Price: "+" + refHead})
		}
		headline, compact := formatCanvasRange(minP, maxP, "秒")
		return &canvasPricingSummary{
			BillingMode: "任务按秒计费",
			Headline:    headline,
			Compact:     compact,
			Tiers:       tiers,
			Note:        note,
		}
	}

	if len(clipPrices) > 0 || len(secPrices) > 0 {
		for _, item := range clipPrices {
			tiers = append(tiers, canvasPricingTier{
				Label: item.label + " 按" + countUnit,
				Price: formatCanvasCredits(item.price) + " / " + countUnit,
			})
		}
		for _, item := range secPrices {
			tiers = append(tiers, canvasPricingTier{
				Label: item.label + " 按秒",
				Price: formatCanvasCredits(item.price) + " / 秒",
			})
		}
		if hasRef {
			refHead, _ := formatCanvasRange(refMin, refMax, "秒")
			tiers = append(tiers, canvasPricingTier{Label: "参考视频附加", Price: "+" + refHead})
		}
		first := tiers[0].Price
		return &canvasPricingSummary{
			BillingMode: "任务计费",
			Headline:    first,
			Compact:     strings.ReplaceAll(first, " ", ""),
			Tiers:       tiers,
			Note:        note,
		}
	}

	return &canvasPricingSummary{
		BillingMode: "动态计费",
		Headline:    "动态计费",
		Compact:     "动态计费",
		Note:        note,
	}
}

func summarizeTokenOrFixedExpr(expression string, mediaType string, scale float64, note string) *canvasPricingSummary {
	oneImage := 1
	zeroCost, _, zeroErr := billingexpr.RunExprWithRequest(
		expression,
		billingexpr.TokenParams{},
		billingexpr.RequestInput{ImageCount: &oneImage},
	)
	if zeroErr == nil && zeroCost > 0 && !math.IsNaN(zeroCost) && !math.IsInf(zeroCost, 0) {
		unit := "次"
		if mediaType == "image" {
			unit = "张"
		}
		cny := (zeroCost / 1_000_000.0) * scale
		n := formatCanvasCreditNumber(cny)
		return &canvasPricingSummary{
			BillingMode: "按次计费",
			Headline:    fmt.Sprintf("%s 积分 / %s", n, unit),
			Compact:     fmt.Sprintf("%s积分/%s", n, unit),
			Note:        note,
		}
	}

	pCost, _, pErr := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{P: 1, Len: 1}, billingexpr.RequestInput{})
	cCost, _, cErr := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{C: 1}, billingexpr.RequestInput{})
	crCost, _, crErr := billingexpr.RunExprWithRequest(expression, billingexpr.TokenParams{CR: 1}, billingexpr.RequestInput{})
	if pErr == nil && cErr == nil && (pCost > 0 || cCost > 0) {
		inCNY := pCost * scale
		outCNY := cCost * scale
		tiers := []canvasPricingTier{
			{Label: "输入 / 1M", Price: formatCanvasCredits(inCNY)},
			{Label: "输出 / 1M", Price: formatCanvasCredits(outCNY)},
		}
		if crErr == nil && crCost > 0 {
			tiers = append(tiers, canvasPricingTier{Label: "缓存读取 / 1M", Price: formatCanvasCredits(crCost * scale)})
		}
		return &canvasPricingSummary{
			BillingMode: "按量计费",
			Headline:    fmt.Sprintf("输入 %s · 输出 %s / 1M", formatCanvasCredits(inCNY), formatCanvasCredits(outCNY)),
			Compact:     fmt.Sprintf("%s积分/1M", formatCanvasCreditNumber(inCNY)),
			Tiers:       tiers,
			Note:        note,
		}
	}

	return &canvasPricingSummary{
		BillingMode: "动态计费",
		Headline:    "动态计费",
		Compact:     "动态计费",
		Note:        note,
	}
}

func buildCanvasPricingSummary(name string, profile canvasProfile, userGroup string, meta model.Model, candidates []canvasCandidate) *canvasPricingSummary {
	note := truncateCanvasNote(meta.Description)
	for _, candidate := range candidates {
		if !candidate.supports(name, profile) || !candidate.priced(name) {
			continue
		}
		scale := candidatePricingScale(userGroup, candidate.Group)
		if candidate.Plugin != nil {
			if expression, _, exists := billing_setting.ResolveTaskBillingExpr(candidate.Plugin.Meta.Key, name, candidate.UpstreamModel); exists {
				if candidate.Plugin.Meta.Key == "midjourney-image" && profile.Contract == "openai-images" {
					if summary := summarizeMidjourneyTaskExpr(expression, scale, note); summary != nil {
						return summary
					}
				}
				mediaType := model.TaskPluginModelType(candidate.Plugin, candidate.ChannelSetting, candidate.UpstreamModel)
				schema, _ := candidate.Plugin.Meta.UsageForModelType(candidate.UpstreamModel, mediaType)
				if !billing_setting.TaskExprCompatible(expression, schema) {
					schema = candidate.usageValidationSchema()
				}
				return summarizeTaskExprWithOptions(expression, schema, scale, note, candidate.Plugin.Meta.Key == "klong-image-partner")
			}
		}
		billingName := name
		if candidate.Plugin == nil {
			billingName = helper.ResolveBillingModelName(name)
		}
		if billing_setting.GetBillingMode(billingName) == billing_setting.BillingModeTieredExpr {
			if expression, exists := billing_setting.GetBillingExpr(billingName); exists && strings.TrimSpace(expression) != "" {
				return summarizeTokenOrFixedExpr(expression, profile.MediaType, scale, note)
			}
		}
		if modelPrice, configured := ratio_setting.GetModelPrice(billingName, false); configured && modelPrice >= 0 {
			unit := "次"
			if profile.MediaType == "image" {
				unit = "张"
			}
			n := formatCanvasCreditNumber(modelPrice * scale)
			return &canvasPricingSummary{
				BillingMode: "按次计费",
				Headline:    fmt.Sprintf("%s 积分 / %s", n, unit),
				Compact:     fmt.Sprintf("%s积分/%s", n, unit),
				Note:        note,
			}
		}
		if ratio_setting.HasConfiguredModelRatio(billingName) {
			modelRatio, _, _ := ratio_setting.GetModelRatio(billingName)
			completionRatio := ratio_setting.GetCompletionRatio(billingName)
			inCNY := modelRatio * 2 * scale
			outCNY := inCNY * completionRatio
			return &canvasPricingSummary{
				BillingMode: "按量计费",
				Headline:    fmt.Sprintf("输入 %s · 输出 %s / 1M", formatCanvasCredits(inCNY), formatCanvasCredits(outCNY)),
				Compact:     fmt.Sprintf("%s积分/1M", formatCanvasCreditNumber(inCNY)),
				Tiers: []canvasPricingTier{
					{Label: "输入 / 1M", Price: formatCanvasCredits(inCNY)},
					{Label: "输出 / 1M", Price: formatCanvasCredits(outCNY)},
				},
				Note: note,
			}
		}
	}
	return nil
}
