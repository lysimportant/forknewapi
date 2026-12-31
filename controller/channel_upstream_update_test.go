package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// registerModelDiscoveryTestPlugin 注册独立插件，测试结束时恢复注册表。
func registerModelDiscoveryTestPlugin(t *testing.T, manifestFields string) string {
	t.Helper()
	const key = "model-discovery-test"
	source := fmt.Sprintf(`
export const meta = {apiVersion: 1, key: %q, name: "Discovery", version: "1.0.0", author: {name: "Test"}, models: ["wan3.0-video", "discovery-case-video", "seedance-2-0-official"], fetchMode: "per_task"%s};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
`, key, manifestFields)
	_, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = jsplugin.DefaultRegistry.Unregister(key) })
	return key
}

// registerChannelRoutedModelDiscoveryTestPlugin 注册仅由渠道模型授权的统一视频插件。
// 测试目录获取不能修改静态模型清单、全局模型路由或已保存的渠道配置。
func registerChannelRoutedModelDiscoveryTestPlugin(t *testing.T) string {
	return registerChannelRoutedModelDiscoveryTestPluginWithDiscovery(t, `{protocol: "openai", path: "/v1/models"}`)
}

func registerChannelRoutedModelDiscoveryTestPluginWithDiscovery(t *testing.T, discovery string) string {
	t.Helper()
	const key = "channel-discovery-test"
	source := fmt.Sprintf(`
export const meta = {
  apiVersion: 1, key: "channel-discovery-test", name: "Channel Discovery", version: "1.0.0", author: {name: "Test"},
  models: [], modelRouting: "channel", fetchMode: "per_task", protocols: ["openai_video"],
  modelDiscovery: %s,
  usageSchema: {videos: {type: "number", unit: "count", description: {en: "Video generation unit price", zh: "视频生成单价"}}},
};
export const protocols = {openai_video: {decodeRequest() { return {}; }, render() { return {}; }}};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
export function listArtifacts() { return []; }
export function buildContentRequest() { return {}; }
`, discovery)
	_, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = jsplugin.DefaultRegistry.Unregister(key) })
	return key
}

func TestFetchChannelRoutedTaskPluginNativeCatalogAliases(t *testing.T) {
	for _, test := range []struct {
		protocol string
		path     string
		bodies   []string
	}{
		{
			protocol: "gemini", path: "/v1beta/models",
			bodies: []string{
				`{"models":[{"name":"models/Known-ID"}],"nextPageToken":"next-page"}`,
				`{"models":[{"name":"models/Future-ID"}]}`,
			},
		},
		{
			protocol: "bailian", path: "/api/v1/models",
			bodies: []string{
				`{"success":true,"output":{"total":2,"page_no":1,"page_size":20,"models":[{"model":"Known-ID"}]}}`,
				`{"success":true,"output":{"total":2,"page_no":2,"page_size":20,"models":[{"model":"Future-ID"}]}}`,
			},
		},
	} {
		t.Run(test.protocol, func(t *testing.T) {
			key := registerChannelRoutedModelDiscoveryTestPluginWithDiscovery(t, fmt.Sprintf(
				`{protocol: %q, path: %q, aliasPrefix: "Native-", aliases: {"Friendly-Known": "Known-ID", "Absent-Alias": "absent"}}`, test.protocol, test.path,
			))
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				index := int(requests.Add(1)) - 1
				assert.Equal(t, test.path, r.URL.Path)
				if index == 1 && test.protocol == "gemini" {
					assert.Equal(t, "next-page", r.URL.Query().Get("pageToken"))
				}
				if test.protocol == "bailian" {
					assert.Equal(t, fmt.Sprint(index+1), r.URL.Query().Get("page_no"))
				}
				_, _ = w.Write([]byte(test.bodies[min(index, len(test.bodies)-1)]))
			}))
			defer server.Close()
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
				"base_url": server.URL, "key": "synthetic-native-key",
			})
			require.True(t, response.Success, response.Message)
			assert.Equal(t, []string{"Friendly-Known", "Native-Future-ID"}, response.Data)
			assert.Equal(t, map[string]string{"Friendly-Known": "Known-ID", "Native-Future-ID": "Future-ID"}, response.ModelMapping)
			assert.Empty(t, response.UnsupportedModels)
			assert.Equal(t, int32(2), requests.Load())
		})
	}
}

func registerTypedChannelModelDiscoveryTestPlugin(t *testing.T, rawIDs ...bool) string {
	t.Helper()
	const key = "typed-channel-discovery-test"
	source := `
export const meta = {
  apiVersion: 1, key: "typed-channel-discovery-test", name: "Typed Channel Discovery", version: "1.0.0", author: {name: "Test"},
  models: [], modelRouting: "channel", fetchMode: "per_task", protocols: ["openai_video"],
  modelDiscovery: {protocol: "openai", path: "/v1/models", modelTypes: ["image", "video"], typePrefixes: {image: "Test-Image-", video: "Test-Video-"}},
  usageSchema: {videos: {type: "number", unit: "count", description: {en: "Video generation unit price", zh: "视频生成单价"}}},
};
export const protocols = {openai_video: {decodeRequest() { return {}; }, render() { return {}; }}};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
export function listArtifacts() { return []; }
export function buildContentRequest() { return {}; }
`
	if len(rawIDs) > 0 && rawIDs[0] {
		source = strings.Replace(source, `, typePrefixes: {image: "Test-Image-", video: "Test-Video-"}`, "", 1)
	}
	_, err := jsplugin.DefaultRegistry.Register(source, jsplugin.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = jsplugin.DefaultRegistry.Unregister(key) })
	return key
}

// taskPluginDiscoveryResponse 保留模型来源和未适配模型，便于验证公开接口合同。
type taskPluginDiscoveryResponse struct {
	Success           bool              `json:"success"`
	Message           string            `json:"message"`
	Data              []string          `json:"data"`
	Source            string            `json:"source"`
	UnsupportedModels []string          `json:"unsupported_models"`
	ModelMapping      map[string]string `json:"model_mapping"`
	ModelTypes        map[string]string `json:"model_types"`
}

// previewTaskPluginModels 调用渠道草稿的模型获取入口，不保存渠道或执行付费请求。
func previewTaskPluginModels(t *testing.T, request map[string]any) taskPluginDiscoveryResponse {
	t.Helper()
	body, err := common.Marshal(request)
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	FetchModels(ctx)
	var response taskPluginDiscoveryResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	return response
}

func TestFetchTaskPluginModelsUsesDeclaredCatalogWithoutDiscovery(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, "")
	response := previewTaskPluginModels(t, map[string]any{"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "plugin", response.Source)
	assert.Equal(t, []string{"wan3.0-video", "discovery-case-video", "seedance-2-0-official"}, response.Data)
	assert.Empty(t, response.UnsupportedModels)

	unknown := previewTaskPluginModels(t, map[string]any{"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "unknown-plugin"})
	assert.False(t, unknown.Success)
	assert.Contains(t, unknown.Message, "not registered")
}

func TestFetchTypedTaskPluginModelsFiltersAndPrefixesByMetadataType(t *testing.T) {
	key := registerTypedChannelModelDiscoveryTestPlugin(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		_, _ = w.Write([]byte(`{"data":[
      {"id":"img-alpha","metadata":{"type":"image"}},
      {"id":"vid-beta","metadata":{"type":"video"}},
      {"id":"txt-gamma","metadata":{"type":"text"}},
      {"id":"missing-type"}
    ]}`))
	}))
	defer server.Close()
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL, "key": "fixture-key",
	})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, []string{"Test-Image-img-alpha", "Test-Video-vid-beta"}, response.Data)
	assert.Equal(t, []string{"txt-gamma", "missing-type"}, response.UnsupportedModels)
	assert.Equal(t, map[string]string{
		"Test-Image-img-alpha": "img-alpha",
		"Test-Video-vid-beta":  "vid-beta",
	}, response.ModelMapping)
	assert.Equal(t, map[string]string{"img-alpha": "image", "vid-beta": "video"}, response.ModelTypes)
}

func TestFetchTypedTaskPluginModelsKeepsTypedUpstreamIDsWithoutMapping(t *testing.T) {
	registerTypedChannelModelDiscoveryTestPlugin(t, true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[
      {"id":"new-image-model-v3","metadata":{"type":"image"}},
      {"id":"new-video-model-v2","metadata":{"type":"video"}},
      {"id":"sample-image-pro","metadata":{"type":"image"}},
      {"id":"sample-image-2k","metadata":{"type":"image"}},
      {"id":"text-chat-model","metadata":{"type":"text"}},
      {"id":"untyped-model"}
    ]}`))
	}))
	defer server.Close()
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "typed-channel-discovery-test",
		"base_url": server.URL + "/v1", "key": "fixture-key",
	})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "upstream", response.Source)
	assert.Equal(t, []string{"new-image-model-v3", "new-video-model-v2", "sample-image-pro", "sample-image-2k"}, response.Data)
	assert.Equal(t, []string{"text-chat-model", "untyped-model"}, response.UnsupportedModels)
	assert.Empty(t, response.ModelMapping)
	assert.Equal(t, map[string]string{
		"new-image-model-v3": "image", "new-video-model-v2": "video",
		"sample-image-pro": "image", "sample-image-2k": "image",
	}, response.ModelTypes)
}

func TestTypedTaskPluginModelUpdatePersistsTypesAndRefreshesTypeChanges(t *testing.T) {
	registerTypedChannelModelDiscoveryTestPlugin(t, true)
	db := setupModelListControllerTestDB(t)
	var changedType atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		mediaType := "image"
		if changedType.Load() {
			mediaType = "video"
		}
		_, _ = fmt.Fprintf(w, `{"data":[{"id":"sample-image-pro","metadata":{"type":"image"}},{"id":"future-model","metadata":{"type":%q}}]}`, mediaType)
	}))
	defer server.Close()
	setting := `{"task_plugin_key":"typed-channel-discovery-test","preserved_setting":{"enabled":true},"task_plugin_model_types":{"legacy-model":"video"}}`
	channel := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "typed typed-channel-discovery-test sync", Key: "synthetic-sync-key",
		BaseURL: &server.URL, Models: "sample-image-pro", Setting: &setting,
	}
	settings := dto.ChannelOtherSettings{UpstreamModelUpdateCheckEnabled: true, UpstreamModelUpdateAutoSyncEnabled: true}
	channel.SetOtherSettings(settings)
	require.NoError(t, db.Create(channel).Error)

	changed, added, err := checkAndPersistChannelUpstreamModelUpdates(channel, &settings, true, true)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, 1, added)
	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "sample-image-pro,future-model", reloaded.Models)
	assert.Equal(t, map[string]string{"sample-image-pro": "image", "future-model": "image", "legacy-model": "video"}, reloaded.GetSetting().TaskPluginModelTypes)
	var saved map[string]any
	require.NoError(t, common.UnmarshalJsonStr(*reloaded.Setting, &saved))
	assert.Equal(t, map[string]any{"enabled": true}, saved["preserved_setting"])

	changedType.Store(true)
	changed, added, err = checkAndPersistChannelUpstreamModelUpdates(reloaded, &settings, true, true)
	require.NoError(t, err)
	assert.True(t, changed, "a type-only change must refresh the runtime cache")
	assert.Zero(t, added)
	reloaded, err = model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "sample-image-pro,future-model", reloaded.Models)
	assert.Equal(t, "video", reloaded.GetSetting().TaskPluginModelTypes["future-model"])
	changed, added, err = checkAndPersistChannelUpstreamModelUpdates(reloaded, &settings, true, true)
	require.NoError(t, err)
	assert.False(t, changed, "an unchanged catalog is idempotent")
	assert.Zero(t, added)
}

func TestTypedTaskPluginModelPreviewAndFailedSyncPreserveSavedTypes(t *testing.T) {
	for _, responseBody := range []string{`{"data":[{"id":"future-image","metadata":{"type":"image"}}]}`, `{"data":[{"id":"text-only","metadata":{"type":"text"}}]}`, `{"data":[]}`, `{"data":[{"id":"invalid,model","metadata":{"type":"image"}}]}`} {
		t.Run(responseBody, func(t *testing.T) {
			registerTypedChannelModelDiscoveryTestPlugin(t, true)
			db := setupModelListControllerTestDB(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(responseBody))
			}))
			defer server.Close()
			setting := `{"task_plugin_key":"typed-channel-discovery-test","task_plugin_model_types":{"sample-image-pro":"image"}}`
			channel := &model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: "typed preview", Key: "synthetic-preview-key", BaseURL: &server.URL, Models: "sample-image-pro", Setting: &setting}
			require.NoError(t, db.Create(channel).Error)
			preview := previewTaskPluginModels(t, map[string]any{"type": constant.ChannelTypeTaskPlugin, "channel_id": channel.Id, "task_plugin_key": "typed-channel-discovery-test", "base_url": server.URL})
			assert.Equal(t, strings.Contains(responseBody, "future-image") || strings.Contains(responseBody, "text-only"), preview.Success, preview.Message)
			reloaded, err := model.GetChannelById(channel.Id, true)
			require.NoError(t, err)
			assert.Equal(t, setting, *reloaded.Setting, "preview must not save discovered types")
			assert.Equal(t, "sample-image-pro", reloaded.Models)
			if !strings.Contains(responseBody, "future-image") {
				settings := dto.ChannelOtherSettings{UpstreamModelUpdateAutoSyncEnabled: true}
				changed, added, err := checkAndPersistChannelUpstreamModelUpdates(reloaded, &settings, true, true)
				require.Error(t, err)
				assert.False(t, changed)
				assert.Zero(t, added)
				reloaded, err = model.GetChannelById(channel.Id, true)
				require.NoError(t, err)
				assert.Equal(t, setting, *reloaded.Setting)
				assert.Equal(t, "sample-image-pro", reloaded.Models)
				assert.Empty(t, reloaded.GetOtherSettings().UpstreamModelUpdateLastRemovedModels)
			}
		})
	}
}

func TestTaskPluginDiscoveryTypePrefixAliasConflict(t *testing.T) {
	_, err := taskPluginDiscoveryAliasesForCatalogWithReserved([]taskPluginCatalogModel{
		{ID: "x", Type: "image"},
		{ID: "Ax", Type: "video"},
	}, jsplugin.ModelDiscovery{TypePrefixes: map[string]string{
		"image": "A",
		"video": "B",
	}}, []string{"x", "Ax"})
	require.ErrorContains(t, err, "conflicts with an exact upstream ID")
}

// TestFetchTaskPluginModelAliases 只为本次实时目录中已适配模型提供映射，内部更新检测仍使用上游 ID。
func TestFetchTaskPluginModelAliases(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol:"openai", path:"/openapi/v1/models"}, modelAliases: {"Yuan-Wan":"wan3.0-video", "Yuan-Seedance":"seedance-2-0-official"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/openapi/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[{"id":"wan3.0-video"},{"id":"discovery-case-video"},{"id":"unknown-new-model"}]}`))
	}))
	defer server.Close()
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL + "/openapi/v1", "key": "fixture-key",
	})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, []string{"Yuan-Wan", "discovery-case-video"}, response.Data)
	assert.Equal(t, map[string]string{"Yuan-Wan": "wan3.0-video"}, response.ModelMapping)
	assert.Equal(t, []string{"unknown-new-model"}, response.UnsupportedModels)
	baseURL := server.URL + "/openapi/v1"
	setting := fmt.Sprintf(`{"task_plugin_key":%q}`, key)
	channel := &model.Channel{Type: constant.ChannelTypeTaskPlugin, Key: "fixture-key", BaseURL: &baseURL, Setting: &setting}
	ids, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	assert.Equal(t, []string{"wan3.0-video", "discovery-case-video"}, ids)

	db := setupModelListControllerTestDB(t)
	existingMapping := `{"custom":"wan3.0-video"}`
	channel.ModelMapping, channel.Models = &existingMapping, "custom"
	channel.Name = "saved aliases"
	require.NoError(t, db.Create(channel).Error)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(channel.Id)}}
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/fetch_models/"+fmt.Sprint(channel.Id), nil)
	FetchUpstreamModels(ctx)
	var savedResponse taskPluginDiscoveryResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &savedResponse))
	require.True(t, savedResponse.Success, savedResponse.Message)
	assert.Equal(t, response.Data, savedResponse.Data)
	assert.Equal(t, response.ModelMapping, savedResponse.ModelMapping)
	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, "custom", reloaded.Models)
	require.NotNil(t, reloaded.ModelMapping)
	assert.Equal(t, existingMapping, *reloaded.ModelMapping)
}

// TestFetchYuanliuModelNamesDistinguishesMissingModelsFromInvalidCatalog 验证完整目录缺少目标模型时仍可确定状态。
func TestFetchYuanliuModelNamesDistinguishesMissingModelsFromInvalidCatalog(t *testing.T) {
	plugin, ok := jsplugin.DefaultRegistry.Get("yuanliu")
	require.True(t, ok)
	require.Equal(t, "channel", plugin.Meta.ModelRouting)
	const upstreamID = "future-yuan-model"
	for _, test := range []struct {
		name       string
		statusCode int
		body       string
		wantNames  map[string]string
		wantError  bool
	}{
		{name: "listed and named", body: fmt.Sprintf(`{"data":[{"id":%q,"name":"今日售罄"}]}`, upstreamID), wantNames: map[string]string{upstreamID: "今日售罄"}},
		{name: "new exact IDs", body: `{"data":[{"id":"New-Yuan-v3","name":"Available"}]}`, wantNames: map[string]string{"New-Yuan-v3": "Available"}},
		{name: "blank name remains unknown", body: fmt.Sprintf(`{"data":[{"id":%q}]}`, upstreamID), wantNames: map[string]string{upstreamID: ""}},
		{name: "empty catalog", body: `{"data":[]}`, wantError: true},
		{name: "missing data", body: `{}`, wantError: true},
		{name: "duplicate ID", body: fmt.Sprintf(`{"data":[{"id":%q},{"id":%q}]}`, upstreamID, upstreamID), wantError: true},
		{name: "upstream failure", statusCode: http.StatusBadGateway, body: `{"secret":"upstream-private"}`, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/openapi/v1/models", r.URL.Path)
				assert.Equal(t, "Bearer fixture-private-key", r.Header.Get("Authorization"))
				if test.statusCode != 0 {
					w.WriteHeader(test.statusCode)
				}
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			baseURL := server.URL + "/openapi/v1"
			setting := `{"task_plugin_key":"yuanliu"}`
			channel := &model.Channel{Key: "fixture-private-key", BaseURL: &baseURL, Setting: &setting}
			names, err := fetchYuanliuModelNames(channel)
			if test.wantError {
				require.Error(t, err)
				assert.NotContains(t, err.Error(), "fixture-private-key")
				assert.NotContains(t, err.Error(), "upstream-private")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.wantNames, names)
		})
	}
}

// TestAggregateYuanliuAvailability 验证多渠道优先级和不确定结果的时间戳合同。
func TestAggregateYuanliuAvailability(t *testing.T) {
	checkedAt := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	available := yuanliuCatalogSnapshot{names: map[string]string{"target": "Available"}, checkedAt: checkedAt}
	soldOut := yuanliuCatalogSnapshot{names: map[string]string{"target": "今日售罄"}, checkedAt: checkedAt}
	missing := yuanliuCatalogSnapshot{names: map[string]string{"other": "Available"}, checkedAt: checkedAt}
	unnamed := yuanliuCatalogSnapshot{names: map[string]string{"target": " "}, checkedAt: checkedAt}
	multiKeySoldOut := soldOut
	multiKeySoldOut.multipleEnabledKeys = true
	multiKeyMissing := missing
	multiKeyMissing.multipleEnabledKeys = true
	multiKeyAvailable := available
	multiKeyAvailable.multipleEnabledKeys = true
	for _, test := range []struct {
		name      string
		snapshots map[int]yuanliuCatalogSnapshot
		want      string
		checked   bool
	}{
		{name: "available wins over sold out and failure", snapshots: map[int]yuanliuCatalogSnapshot{1: soldOut, 2: available, 3: {}}, want: "available", checked: true},
		{name: "sold out", snapshots: map[int]yuanliuCatalogSnapshot{1: soldOut}, want: "sold_out", checked: true},
		{name: "missing target", snapshots: map[int]yuanliuCatalogSnapshot{1: missing}, want: "disabled", checked: true},
		{name: "blank name", snapshots: map[int]yuanliuCatalogSnapshot{1: unnamed}, want: "unknown"},
		{name: "multiple keys sampled sold out", snapshots: map[int]yuanliuCatalogSnapshot{1: multiKeySoldOut}, want: "unknown"},
		{name: "multiple keys sampled missing", snapshots: map[int]yuanliuCatalogSnapshot{1: multiKeyMissing}, want: "unknown"},
		{name: "multiple keys sampled available", snapshots: map[int]yuanliuCatalogSnapshot{1: multiKeyAvailable}, want: "available", checked: true},
		{name: "failed channel prevents sold out conclusion", snapshots: map[int]yuanliuCatalogSnapshot{1: soldOut, 3: {}}, want: "unknown"},
		{name: "failed channel prevents disabled conclusion", snapshots: map[int]yuanliuCatalogSnapshot{1: missing, 3: {}}, want: "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			targets := make(map[int]string, len(test.snapshots))
			for id := range test.snapshots {
				targets[id] = "target"
			}
			got := aggregateYuanliuAvailability(targets, test.snapshots)
			assert.Equal(t, test.want, got.Status)
			if test.checked {
				require.NotNil(t, got.CheckedAt)
				assert.Equal(t, checkedAt.Format(time.RFC3339), *got.CheckedAt)
			} else {
				assert.Nil(t, got.CheckedAt)
			}
		})
	}
}

// TestYuanliuCatalogCache 合并并发刷新，并在配置变化或失败缓存到期后重新读取目录。
func TestYuanliuCatalogCache(t *testing.T) {
	cache := yuanliuCatalogCache{entries: make(map[int]yuanliuCatalogSnapshot)}
	channel := &model.Channel{Id: 9201, Key: "first-key"}
	plugin := jsplugin.Meta{Version: "1.0.0"}
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	fetch := func(*model.Channel) (map[string]string, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return map[string]string{"target": "Available"}, nil
	}
	var wait sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wait.Go(func() {
			<-start
			result := cache.get(context.Background(), channel, plugin, fetch)
			assert.Equal(t, "Available", result.names["target"])
		})
	}
	close(start)
	<-entered
	close(release)
	wait.Wait()
	assert.Equal(t, int32(1), calls.Load())

	changed := *channel
	changed.Key = "second-key"
	result := cache.get(context.Background(), &changed, plugin, fetch)
	assert.Equal(t, "Available", result.names["target"])
	assert.Equal(t, int32(2), calls.Load())
	changed.ChannelInfo.MultiKeyPollingIndex = 1
	_ = cache.get(context.Background(), &changed, plugin, fetch)
	assert.Equal(t, int32(2), calls.Load())

	changed.Key = "failed-key"
	failingFetch := func(*model.Channel) (map[string]string, error) {
		calls.Add(1)
		return nil, errors.New("secret upstream failure")
	}
	result = cache.get(context.Background(), &changed, plugin, failingFetch)
	assert.True(t, result.checkedAt.IsZero())
	_ = cache.get(context.Background(), &changed, plugin, failingFetch)
	assert.Equal(t, int32(3), calls.Load())
	cache.Lock()
	expired := cache.entries[channel.Id]
	expired.expiresAt = time.Now().Add(-time.Second)
	cache.entries[channel.Id] = expired
	cache.Unlock()
	result = cache.get(context.Background(), &changed, plugin, fetch)
	assert.False(t, result.checkedAt.IsZero())
	assert.Equal(t, int32(4), calls.Load())

	changed.Key = "pending-key"
	enteredPending := make(chan struct{})
	releasePending := make(chan struct{})
	var pendingCalls atomic.Int32
	pendingFetch := func(*model.Channel) (map[string]string, error) {
		pendingCalls.Add(1)
		close(enteredPending)
		<-releasePending
		return map[string]string{"target": "Available"}, nil
	}
	requestCtx, cancel := context.WithCancel(context.Background())
	timedOut := make(chan yuanliuCatalogSnapshot, 1)
	go func() { timedOut <- cache.get(requestCtx, &changed, plugin, pendingFetch) }()
	<-enteredPending
	cancel()
	first := <-timedOut
	assert.Equal(t, "unknown", aggregateYuanliuAvailability(map[int]string{channel.Id: "target"}, map[int]yuanliuCatalogSnapshot{channel.Id: first}).Status)
	refreshed := make(chan yuanliuCatalogSnapshot, 1)
	go func() { refreshed <- cache.get(context.Background(), &changed, plugin, pendingFetch) }()
	close(releasePending)
	second := <-refreshed
	assert.Equal(t, "available", aggregateYuanliuAvailability(map[int]string{channel.Id: "target"}, map[int]yuanliuCatalogSnapshot{channel.Id: second}).Status)
	assert.Equal(t, int32(1), pendingCalls.Load())

	multiKeyChannel := &model.Channel{Id: channel.Id + 1, Key: "first-key\nsecond-key", ChannelInfo: model.ChannelInfo{IsMultiKey: true}}
	multiKeySnapshot := cache.get(context.Background(), multiKeyChannel, plugin, fetch)
	assert.True(t, multiKeySnapshot.multipleEnabledKeys)
	multiKeyChannel.ChannelInfo.MultiKeyStatusList = map[int]int{1: common.ChannelStatusManuallyDisabled}
	singleKeySnapshot := cache.get(context.Background(), multiKeyChannel, plugin, fetch)
	assert.False(t, singleKeySnapshot.multipleEnabledKeys)
}

// TestGetYuanliuAvailabilityKeepsVisibleMappedModels 验证定价页只公开可见且可路由的模型状态。
func TestGetYuanliuAvailabilityKeepsVisibleMappedModels(t *testing.T) {
	db, userIDs := setupGroupVisibilityControllerTest(t)
	plugin, ok := jsplugin.DefaultRegistry.Get("yuanliu")
	require.True(t, ok)
	require.Equal(t, "channel", plugin.Meta.ModelRouting)
	ids := []string{"future-active", "future-multi-channel", "future-missing", "future-unnamed", "future-mapped", "future-indeterminate", "future-sold", "future-secret"}

	primaryBody, err := common.Marshal(map[string]any{"data": []map[string]string{
		{"id": ids[0], "name": "可用"},
		{"id": ids[1], "name": "今日售罄"},
		{"id": ids[3], "name": ""},
		{"id": ids[4], "name": "可用"},
		{"id": ids[5], "name": "告罄"},
		{"id": ids[6], "name": "告罄"},
	}})
	require.NoError(t, err)
	var primaryCalls, availableCalls, failedCalls, secretCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		assert.Equal(t, "/openapi/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer primary-private-key", r.Header.Get("Authorization"))
		_, _ = w.Write(primaryBody)
	}))
	defer primary.Close()
	available := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		availableCalls.Add(1)
		assert.Equal(t, "Bearer available-private-key", r.Header.Get("Authorization"))
		_, _ = fmt.Fprintf(w, `{"data":[{"id":%q,"name":"可用"}]}`, ids[1])
	}))
	defer available.Close()
	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failedCalls.Add(1)
		assert.Equal(t, "Bearer failed-private-key", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"secret":"upstream-private"}`))
	}))
	defer failed.Close()
	secret := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secretCalls.Add(1)
		assert.Equal(t, "Bearer secret-private-key", r.Header.Get("Authorization"))
		_, _ = fmt.Fprintf(w, `{"data":[{"id":%q,"name":"可用"}]}`, ids[7])
	}))
	defer secret.Close()

	setting := `{"task_plugin_key":"yuanliu"}`
	primaryBaseURL := primary.URL + "/openapi/v1"
	availableBaseURL := available.URL + "/openapi/v1"
	failedBaseURL := failed.URL + "/openapi/v1"
	secretBaseURL := secret.URL + "/openapi/v1"
	primaryMapping, err := common.Marshal(map[string]string{
		"Yuan-active": ids[0], "Yuan-sold-plus-active": ids[1], "Yuan-disabled": ids[2],
		"Yuan-name-missing": ids[3], "Yuan-chain": "Yuan-bridge", "Yuan-bridge": ids[4],
		"Yuan-indeterminate": ids[5], "Yuan-sold-only": ids[6],
	})
	require.NoError(t, err)
	availableMapping, err := common.Marshal(map[string]string{"Yuan-sold-plus-active": ids[1]})
	require.NoError(t, err)
	failedMapping, err := common.Marshal(map[string]string{"Yuan-indeterminate": ids[5]})
	require.NoError(t, err)
	secretMapping, err := common.Marshal(map[string]string{"Yuan-secret": ids[7]})
	require.NoError(t, err)
	primaryMappingString := string(primaryMapping)
	availableMappingString := string(availableMapping)
	failedMappingString := string(failedMapping)
	secretMappingString := string(secretMapping)
	channels := []model.Channel{
		{Id: 9301, Type: constant.ChannelTypeTaskPlugin, Key: "primary-private-key", Status: common.ChannelStatusEnabled, Name: "primary", Group: "default", Models: "Yuan-active,Yuan-sold-plus-active,Yuan-disabled,Yuan-name-missing,Yuan-chain,Yuan-indeterminate,Yuan-sold-only,Yuan-unmapped", BaseURL: &primaryBaseURL, Setting: &setting, ModelMapping: &primaryMappingString},
		{Id: 9302, Type: constant.ChannelTypeTaskPlugin, Key: "available-private-key", Status: common.ChannelStatusEnabled, Name: "available", Group: "default", Models: "Yuan-sold-plus-active", BaseURL: &availableBaseURL, Setting: &setting, ModelMapping: &availableMappingString},
		{Id: 9303, Type: constant.ChannelTypeTaskPlugin, Key: "failed-private-key", Status: common.ChannelStatusEnabled, Name: "failed", Group: "default", Models: "Yuan-indeterminate", BaseURL: &failedBaseURL, Setting: &setting, ModelMapping: &failedMappingString},
		{Id: 9304, Type: constant.ChannelTypeTaskPlugin, Key: "secret-private-key", Status: common.ChannelStatusEnabled, Name: "secret", Group: groupVisibilitySecretGroup, Models: "Yuan-secret", BaseURL: &secretBaseURL, Setting: &setting, ModelMapping: &secretMappingString},
	}
	require.NoError(t, db.Create(&channels).Error)
	var abilities []model.Ability
	for _, name := range strings.Split(channels[0].Models, ",") {
		abilities = append(abilities, model.Ability{Group: "default", Model: name, ChannelId: channels[0].Id, Enabled: true})
	}
	abilities = append(abilities,
		model.Ability{Group: "default", Model: "Yuan-sold-plus-active", ChannelId: channels[1].Id, Enabled: true},
		model.Ability{Group: "default", Model: "Yuan-indeterminate", ChannelId: channels[2].Id, Enabled: true},
		model.Ability{Group: groupVisibilitySecretGroup, Model: "Yuan-secret", ChannelId: channels[3].Id, Enabled: true},
	)
	require.NoError(t, db.Create(&abilities).Error)
	model.InvalidatePricingCache()

	type availabilityResponse struct {
		Success bool `json:"success"`
		Data    struct {
			Models map[string]yuanliuAvailability `json:"models"`
		} `json:"data"`
	}
	commonRecorder := groupVisibilityRequest(t, "/api/pricing/yuanliu-availability", common.RoleCommonUser, userIDs[common.RoleCommonUser], GetYuanliuAvailability)
	var commonResponse availabilityResponse
	require.NoError(t, common.Unmarshal(commonRecorder.Body.Bytes(), &commonResponse))
	require.True(t, commonResponse.Success)
	statuses := make(map[string]string, len(commonResponse.Data.Models))
	for name, item := range commonResponse.Data.Models {
		statuses[name] = item.Status
	}
	assert.Equal(t, map[string]string{
		"Yuan-active": "available", "Yuan-sold-plus-active": "available", "Yuan-disabled": "disabled",
		"Yuan-name-missing": "unknown", "Yuan-chain": "available", "Yuan-indeterminate": "unknown",
		"Yuan-sold-only": "sold_out", "Yuan-unmapped": "disabled",
	}, statuses)
	assert.Nil(t, commonResponse.Data.Models["Yuan-name-missing"].CheckedAt)
	assert.Nil(t, commonResponse.Data.Models["Yuan-indeterminate"].CheckedAt)
	for _, name := range []string{"Yuan-active", "Yuan-disabled", "Yuan-sold-only"} {
		require.NotNil(t, commonResponse.Data.Models[name].CheckedAt)
		_, err := time.Parse(time.RFC3339, *commonResponse.Data.Models[name].CheckedAt)
		assert.NoError(t, err)
	}
	assert.Equal(t, int32(0), secretCalls.Load())
	for _, value := range []string{"primary-private-key", "available-private-key", "failed-private-key", "upstream-private", primary.URL} {
		assert.NotContains(t, commonRecorder.Body.String(), value)
	}

	adminRecorder := groupVisibilityRequest(t, "/api/pricing/yuanliu-availability", common.RoleAdminUser, userIDs[common.RoleAdminUser], GetYuanliuAvailability)
	var adminResponse availabilityResponse
	require.NoError(t, common.Unmarshal(adminRecorder.Body.Bytes(), &adminResponse))
	require.True(t, adminResponse.Success)
	assert.Equal(t, "available", adminResponse.Data.Models["Yuan-secret"].Status)
	assert.Equal(t, int32(1), primaryCalls.Load())
	assert.Equal(t, int32(1), availableCalls.Load())
	assert.Equal(t, int32(1), failedCalls.Load())
	assert.Equal(t, int32(1), secretCalls.Load())
}

// TestFetchYuanliuModelsSuggestsAliasesAndKeepsSavedMapping 验证新型号自动加前缀，获取操作不改写已有配置。
func TestFetchYuanliuModelsSuggestsAliasesAndKeepsSavedMapping(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/openapi/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer synthetic-yuan-key", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[{"id":"Future-Yuan-V3"},{"id":"future-yuan-v3"},{"id":"yl_lwaigc_mf_sd2_5_v2"}]}`))
	}))
	defer server.Close()
	baseURL := server.URL + "/openapi/v1"
	mapping := `{"Yuan-Seedance-2.5-LW":"administrator-target"}`
	channel := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "Yuan dynamic discovery fixture", BaseURL: &baseURL,
		Key: "synthetic-yuan-key", Models: "Yuan-Seedance-2.5-LW", ModelMapping: &mapping,
	}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "yuanliu"})
	require.NoError(t, db.Create(channel).Error)
	for _, saved := range []bool{false, true} {
		var response taskPluginDiscoveryResponse
		if saved {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(channel.Id)}}
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/fetch_models/"+fmt.Sprint(channel.Id), nil)
			FetchUpstreamModels(ctx)
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		} else {
			response = previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "yuanliu", "base_url": baseURL, "key": channel.Key,
			})
		}
		require.True(t, response.Success, response.Message)
		assert.Equal(t, "upstream", response.Source)
		assert.Equal(t, []string{"Yuan-Future-Yuan-V3", "Yuan-future-yuan-v3", "Yuan-Seedance-2.5-LW"}, response.Data)
		assert.Empty(t, response.UnsupportedModels)
		assert.Equal(t, map[string]string{
			"Yuan-Future-Yuan-V3": "Future-Yuan-V3", "Yuan-future-yuan-v3": "future-yuan-v3",
			"Yuan-Seedance-2.5-LW": "yl_lwaigc_mf_sd2_5_v2",
		}, response.ModelMapping)
	}
	ids, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	assert.Equal(t, []string{"Future-Yuan-V3", "future-yuan-v3", "yl_lwaigc_mf_sd2_5_v2"}, ids, "自动更新检测仍使用精确上游 ID")
	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, channel.Models, reloaded.Models)
	assert.Equal(t, channel.ModelMapping, reloaded.ModelMapping)
	assert.Equal(t, channel.Key, reloaded.Key)
	assert.Equal(t, int32(3), requests.Load())
}

// TestFetchYuanliuModelAliasBoundaries 避免无效名称、重名或映射链变成可保存的建议。
func TestFetchYuanliuModelAliasBoundaries(t *testing.T) {
	for _, test := range []struct {
		name  string
		ids   []string
		valid bool
	}{
		{"新型号不带入未发现的旧别名", []string{"future-model"}, true},
		{"名称字节上限", []string{strings.Repeat("a", 195)}, true},
		{"名称超长", []string{strings.Repeat("a", 196)}, false},
		{"名称按UTF8字节限制", []string{strings.Repeat("源", 66)}, false},
		{"逗号", []string{"invalid,model"}, false},
		{"控制字符", []string{"invalid\nmodel"}, false},
		{"自动名称重名", []string{"yl_lwaigc_mf_sd2_5_v2", "Seedance-2.5-LW"}, false},
		{"自动名称成为其他目标", []string{"future", "Yuan-future"}, false},
		{"旧名称成为其他目标", []string{"yl_lwaigc_mf_sd2_5_v2", "Yuan-Seedance-2.5-LW"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			items := make([]map[string]string, len(test.ids))
			for index, id := range test.ids {
				items[index] = map[string]string{"id": id}
			}
			body, err := common.Marshal(map[string]any{"data": items})
			require.NoError(t, err)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(body)
			}))
			defer server.Close()
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "yuanliu", "base_url": server.URL, "key": "synthetic-yuan-key",
			})
			if test.valid {
				require.True(t, response.Success, response.Message)
				assert.Equal(t, []string{"Yuan-" + test.ids[0]}, response.Data)
				assert.Equal(t, map[string]string{"Yuan-" + test.ids[0]: test.ids[0]}, response.ModelMapping)
			} else {
				assert.False(t, response.Success)
				assert.Contains(t, response.Message, "model discovery alias")
				assert.Empty(t, response.Data)
				assert.Empty(t, response.ModelMapping)
			}
		})
	}
}

// TestTaskPluginDiscoveryAliasOptions 验证可选前缀和固定别名独立声明时的导入合同。
func TestTaskPluginDiscoveryAliasOptions(t *testing.T) {
	ids := []string{"known", "Future"}
	for _, test := range []struct {
		name      string
		discovery jsplugin.ModelDiscovery
		models    []string
		mapping   map[string]string
	}{
		{"默认保持原始ID", jsplugin.ModelDiscovery{}, ids, nil},
		{"仅前缀", jsplugin.ModelDiscovery{AliasPrefix: "Yuan-"}, []string{"Yuan-known", "Yuan-Future"}, map[string]string{"Yuan-known": "known", "Yuan-Future": "Future"}},
		{"仅固定别名", jsplugin.ModelDiscovery{Aliases: map[string]string{"Yuan-Friendly": "known", "Yuan-Absent": "absent"}}, []string{"Yuan-Friendly", "Future"}, map[string]string{"Yuan-Friendly": "known"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			aliases, err := taskPluginDiscoveryAliases(ids, test.discovery)
			require.NoError(t, err)
			response := (channelUpstreamModelCatalog{Models: ids, ModelAliases: aliases}).discoveryResponse()
			assert.Equal(t, test.models, response["data"])
			if test.mapping == nil {
				assert.NotContains(t, response, "model_mapping")
			} else {
				assert.Equal(t, test.mapping, response["model_mapping"])
			}
			assert.Equal(t, []string{"known", "Future"}, ids)
		})
	}
}

func TestFetchTaskPluginModelsCreatePreviewFiltersCatalogAndJoinsBasePath(t *testing.T) {
	for _, basePath := range []string{"", "/v1", "/proxy/v1"} {
		t.Run("base="+basePath, func(t *testing.T) {
			key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
			received := make(chan *http.Request, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received <- r.Clone(r.Context())
				_, _ = w.Write([]byte(`{"data":[{"id":"wan3.0-video"},{"id":"seedance-2.5"},{"id":"discovery-case-video"},{"id":"Discovery-Case-Video"},{"id":"wan3.0-video"},{"id":""}]}`))
			}))
			defer server.Close()
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
				"base_url": server.URL + basePath, "key": "preview-key\nunused-key",
				"header_override": `{"Authorization":"Token {api_key}","X-Discovery":"preview","Host":"models.example.test"}`,
			})
			require.True(t, response.Success, response.Message)
			require.Equal(t, "upstream", response.Source)
			assert.Equal(t, []string{"wan3.0-video", "discovery-case-video"}, response.Data)
			assert.Equal(t, []string{"seedance-2.5", "Discovery-Case-Video"}, response.UnsupportedModels)
			request := <-received
			wantPath := "/v1/models"
			if basePath == "/proxy/v1" {
				wantPath = "/proxy/v1/models"
			}
			assert.Equal(t, wantPath, request.URL.Path)
			assert.Equal(t, "Token preview-key", request.Header.Get("Authorization"))
			assert.Equal(t, "preview", request.Header.Get("X-Discovery"))
			assert.Equal(t, "models.example.test", request.Host)
		})
	}
}

func TestChannelPluginDiscoveryOnCreateAndEdit(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	for _, key := range []string{"zhiyingai-video", "klong-image-partner", "klong-video-partner", "midjourney-image", "moon", "grok-video", "minimax-h3-video", "image2pro-video", "manju", "lingdong-video", "megaviews-video", "nskeven-video", "seedance-video", "v6k-video", "xdfd22-video", "xiaoxiao-video", "pro666-video"} {
		t.Run(key, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "/v1/models", r.URL.Path)
				assert.Equal(t, "Bearer synthetic-discovery", r.Header.Get("Authorization"))
				_, _ = w.Write([]byte(`{"data":[{"id":"happywan-rush"},{"id":"Future-MiXeD"},{"id":"other-ID","type":"text"},{"id":"Other-ID","type":"image"},{"id":"future-Video","type":"video"},{"id":"mj_imagine"}]}`))
			}))
			defer server.Close()
			channel := &model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: key + " discovery", Key: "synthetic-discovery", BaseURL: &server.URL, Models: "before"}
			channel.SetSetting(dto.ChannelSettings{TaskPluginKey: key})
			require.NoError(t, db.Create(channel).Error)
			for _, request := range []map[string]any{
				{"type": channel.Type, "task_plugin_key": key, "base_url": server.URL + "/v1", "key": channel.Key},
				{"type": channel.Type, "task_plugin_key": key, "base_url": server.URL, "channel_id": channel.Id},
			} {
				response := previewTaskPluginModels(t, request)
				require.True(t, response.Success, response.Message)
				assert.Equal(t, "upstream", response.Source)
				assert.Equal(t, []string{"happywan-rush", "Future-MiXeD", "other-ID", "Other-ID", "future-Video", "mj_imagine"}, response.Data)
				assert.Empty(t, response.UnsupportedModels)
			}
		})
	}
}

func TestFetchTaskPluginManjuModelsPreservesUpstreamCatalog(t *testing.T) {
	const key = "manju"
	db := setupModelListControllerTestDB(t)
	require.True(t, jsplugin.DefaultRegistry.Generation().FactoryKey(key))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v1/models", r.URL.Path)
		_, _ = w.Write([]byte(`{"data":[
			{"id":"seedance-2.5"},{"id":"Manju-Video-X"},{"id":"manju-video-x"},
			{"id":"Studio-V3"},{"id":"Motion-Plus"},{"id":"deployment-42"}
		]}`))
	}))
	defer server.Close()

	checkCatalog := func(t *testing.T, response taskPluginDiscoveryResponse) {
		t.Helper()
		require.True(t, response.Success, response.Message)
		assert.Equal(t, "upstream", response.Source)
		assert.ElementsMatch(t, []string{
			"seedance-2.5", "Manju-Video-X", "manju-video-x", "Studio-V3", "Motion-Plus", "deployment-42",
		}, response.Data)
		assert.Empty(t, response.UnsupportedModels)
	}
	t.Run("create preview", func(t *testing.T) {
		checkCatalog(t, previewTaskPluginModels(t, map[string]any{
			"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
			"base_url": server.URL + "/v1", "key": "synthetic-preview",
		}))
	})
	t.Run("saved channel", func(t *testing.T) {
		channel := &model.Channel{
			Type: constant.ChannelTypeTaskPlugin, Name: "Manju discovery", BaseURL: &server.URL,
			Key: "synthetic-saved", Models: "seedance-2.5",
		}
		channel.SetSetting(dto.ChannelSettings{TaskPluginKey: key})
		require.NoError(t, db.Create(channel).Error)
		id := fmt.Sprint(channel.Id)
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Params = gin.Params{{Key: "id", Value: id}}
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/fetch_models/"+id, nil)
		FetchUpstreamModels(ctx)
		var response taskPluginDiscoveryResponse
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		checkCatalog(t, response)
	})
}

func TestFetchTaskPluginImage2ProModelsUsesUpstreamCatalog(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer synthetic-image2pro-key", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"data":[
			{"id":"Seedance2.0","metadata":{"type":"video"}},
			{"id":"Nano-banana-2","metadata":{"type":"image"}},
			{"id":"无限制-MAX-Video","metadata":{"type":"video"}},
			{"id":"Veo-3.1-lite-1080P","metadata":{"type":"video"}},
			{"id":"Omni-1.2-flash","metadata":{"type":"video"}},
			{"id":"Opaque-Video-X","metadata":{"type":"video"}},
			{"id":"opaque-video-x","metadata":{"type":"video"}},
			{"id":"Grok-4.5","metadata":{"type":"text"}}
		]}`))
	}))
	defer server.Close()

	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "image2pro-video",
		"base_url": server.URL + "/v1", "key": "synthetic-image2pro-key",
	})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "upstream", response.Source)
	assert.Equal(t, []string{
		"Seedance2.0", "Nano-banana-2", "无限制-MAX-Video", "Veo-3.1-lite-1080P",
		"Omni-1.2-flash", "Opaque-Video-X", "opaque-video-x", "Grok-4.5",
	}, response.Data)
	assert.Empty(t, response.UnsupportedModels)
	assert.Equal(t, map[string]string{
		"Seedance2.0": "video", "Nano-banana-2": "image", "无限制-MAX-Video": "video",
		"Veo-3.1-lite-1080P": "video", "Omni-1.2-flash": "video",
		"Opaque-Video-X": "video", "opaque-video-x": "video",
	}, response.ModelTypes)
	assert.Equal(t, int32(1), requests.Load())
}

// TestFetchChannelRoutedTaskPluginModelsPreviewsExactCatalog 验证新建、已保存及编辑入口均只读取目录。
func TestFetchChannelRoutedTaskPluginModelsPreviewsExactCatalog(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	key := registerChannelRoutedModelDiscoveryTestPlugin(t)
	received := make(chan http.Header, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Contains(t, []string{"/v1/models", "/proxy/v1/models"}, r.URL.Path)
		received <- r.Header.Clone()
		_, _ = w.Write([]byte(`{"data":[{"id":"Opaque-V3"},{"id":"opaque-v3"},{"id":"deployment-29"}]}`))
	}))
	defer server.Close()
	baseURL := server.URL + "/v1"
	mapping := `{"saved-alias":"configured-upstream"}`
	channel := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "channel-scoped discovery", BaseURL: &baseURL,
		Key: "disabled-fixture-key\nsaved-fixture-key", Models: "saved-alias", ModelMapping: &mapping,
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeyMode: constant.MultiKeyModePolling, MultiKeyPollingIndex: 1, MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled, 1: common.ChannelStatusEnabled,
		}},
	}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: key})
	require.NoError(t, db.Create(channel).Error)
	for _, test := range []struct {
		name          string
		saved         bool
		request       map[string]any
		authorization string
	}{
		{name: "create preview", request: map[string]any{
			"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key, "base_url": baseURL, "key": "create-fixture-key",
		}, authorization: "Bearer create-fixture-key"},
		{name: "saved channel", saved: true, authorization: "Bearer saved-fixture-key"},
		{name: "edit preview", request: map[string]any{
			"type": constant.ChannelTypeTaskPlugin, "channel_id": channel.Id, "task_plugin_key": key,
			"base_url": server.URL + "/proxy/v1", "key": "draft-fixture-key",
			"header_override": `{"Authorization":"Token {api_key}"}`,
		}, authorization: "Token draft-fixture-key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var response taskPluginDiscoveryResponse
			if test.saved {
				recorder := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(recorder)
				ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(channel.Id)}}
				ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/fetch_models/"+fmt.Sprint(channel.Id), nil)
				FetchUpstreamModels(ctx)
				require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
				assert.NotContains(t, recorder.Body.String(), "fixture-key")
			} else {
				response = previewTaskPluginModels(t, test.request)
			}
			require.True(t, response.Success, response.Message)
			assert.Equal(t, "upstream", response.Source)
			assert.Equal(t, []string{"Opaque-V3", "opaque-v3", "deployment-29"}, response.Data)
			assert.Empty(t, response.UnsupportedModels)
			assert.Empty(t, response.ModelMapping)
			assert.Equal(t, test.authorization, (<-received).Get("Authorization"))
			for _, name := range response.Data {
				assert.Empty(t, jsplugin.DefaultRegistry.Generation().LookupEndpointCandidates(http.MethodPost, "/v1/videos", name))
			}
		})
	}
	plugin, ok := jsplugin.DefaultRegistry.Get(key)
	require.True(t, ok)
	assert.Empty(t, plugin.Meta.Models)
	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, channel.Models, reloaded.Models)
	assert.Equal(t, channel.ModelMapping, reloaded.ModelMapping)
	assert.Equal(t, channel.Key, reloaded.Key)
	assert.Equal(t, channel.Setting, reloaded.Setting)
	assert.Equal(t, channel.GetBaseURL(), reloaded.GetBaseURL())
	assert.Equal(t, channel.ChannelInfo, reloaded.ChannelInfo)
	var channelCount int64
	require.NoError(t, db.Model(&model.Channel{}).Count(&channelCount).Error)
	assert.Equal(t, int64(1), channelCount)
}

// TestFetchChannelRoutedTaskPluginModelsPreservesSelectionOnFailure 验证失败和空目录不清空已保存选择或映射。
func TestFetchChannelRoutedTaskPluginModelsPreservesSelectionOnFailure(t *testing.T) {
	for _, test := range []struct {
		name      string
		status    int
		body      string
		wantError string
	}{
		{name: "upstream failure", status: http.StatusUnauthorized, body: `{"message":"fixture-private-key custom-header-secret"}`, wantError: "status code: 401"},
		{name: "empty catalog", status: http.StatusOK, body: `{"data":[]}`, wantError: "no valid model IDs"},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			key := registerChannelRoutedModelDiscoveryTestPlugin(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Equal(t, "Bearer fixture-private-key", r.Header.Get("Authorization"))
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			mapping := `{"saved-alias":"configured-upstream"}`
			channel := &model.Channel{
				Type: constant.ChannelTypeTaskPlugin, Name: test.name, BaseURL: &server.URL,
				Key: "fixture-private-key", Models: "saved-alias", ModelMapping: &mapping,
			}
			channel.SetSetting(dto.ChannelSettings{TaskPluginKey: key})
			require.NoError(t, db.Create(channel).Error)
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "channel_id": channel.Id,
				"header_override": `{"X-Discovery":"custom-header-secret"}`,
			})
			assert.False(t, response.Success)
			assert.Contains(t, response.Message, test.wantError)
			assert.Empty(t, response.Data)
			assert.NotContains(t, response.Message, "fixture-private-key")
			assert.NotContains(t, response.Message, "custom-header-secret")
			reloaded, err := model.GetChannelById(channel.Id, true)
			require.NoError(t, err)
			assert.Equal(t, channel.Models, reloaded.Models)
			assert.Equal(t, channel.ModelMapping, reloaded.ModelMapping)
			assert.Equal(t, channel.Setting, reloaded.Setting)
		})
	}
}

func TestFetchTaskPluginModelsUsesDefaultBaseURLAndProxy(t *testing.T) {
	requests := make(chan *http.Request, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Clone(r.Context())
		_, _ = w.Write([]byte(`{"data":[{"id":"wan3.0-video"}]}`))
	}))
	defer proxy.Close()
	key := registerModelDiscoveryTestPlugin(t, `, baseUrl: "http://models.example.test/api/v3", modelDiscovery: {protocol: "openai", path: "/api/v3/models"}`)
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"key": "proxy-key", "proxy": proxy.URL,
	})
	require.True(t, response.Success, response.Message)
	request := <-requests
	assert.Equal(t, "http://models.example.test/api/v3/models", request.URL.String())
	assert.Equal(t, "Bearer proxy-key", request.Header.Get("Authorization"))
}

func TestFetchTaskPluginModelsSavedChannelUsesEnabledKey(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
	receivedKey := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedKey <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"wan3.0-video"},{"id":"seedance-2.5"}]}`))
	}))
	defer server.Close()
	channel := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "saved discovery", BaseURL: &server.URL,
		Key: "disabled-key\nenabled-saved-key", Models: "wan3.0-video",
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeyMode: constant.MultiKeyModePolling, MultiKeyPollingIndex: 1, MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled, 1: common.ChannelStatusEnabled,
		}},
	}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: key})
	require.NoError(t, db.Create(channel).Error)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(channel.Id)}}
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/fetch_models/"+fmt.Sprint(channel.Id), nil)
	FetchUpstreamModels(ctx)
	var response taskPluginDiscoveryResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "upstream", response.Source)
	assert.Equal(t, []string{"wan3.0-video"}, response.Data)
	assert.Equal(t, []string{"seedance-2.5"}, response.UnsupportedModels)
	assert.Equal(t, "Bearer enabled-saved-key", <-receivedKey)
	assert.NotContains(t, recorder.Body.String(), "saved-key")
	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, channel.ChannelInfo, reloaded.ChannelInfo)
}

func TestFetchTaskPluginModelsEditPreviewDoesNotPersistDraft(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
	received := make(chan http.Header, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Clone()
		_, _ = w.Write([]byte(`{"data":[{"id":"wan3.0-video"}]}`))
	}))
	defer server.Close()
	savedBase := "http://127.0.0.1:1"
	savedHeaders := `{"X-Saved":"saved-header"}`
	channel := &model.Channel{
		Type: constant.ChannelTypeTaskPlugin, Name: "saved preview", Key: "disabled-key\nenabled-saved-key",
		BaseURL: &savedBase, HeaderOverride: &savedHeaders, Models: "local-model",
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeyMode: constant.MultiKeyModePolling, MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled, 1: common.ChannelStatusEnabled,
		}},
	}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "previous-plugin", Proxy: "http://127.0.0.1:1"})
	require.NoError(t, db.Create(channel).Error)
	request := map[string]any{
		"channel_id": channel.Id, "type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL, "header_override": "", "proxy": "",
	}
	response := previewTaskPluginModels(t, request)
	require.True(t, response.Success, response.Message)
	assert.Equal(t, []string{"wan3.0-video"}, response.Data)
	headers := <-received
	assert.Equal(t, "Bearer enabled-saved-key", headers.Get("Authorization"))
	assert.Empty(t, headers.Get("X-Saved"))

	request["key"] = "draft-key\nunused-key"
	request["header_override"] = `{"Authorization":"Token {api_key}"}`
	response = previewTaskPluginModels(t, request)
	require.True(t, response.Success, response.Message)
	assert.Equal(t, "Token draft-key", (<-received).Get("Authorization"))
	assert.NotContains(t, response.Message, "key")
	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, channel.Key, reloaded.Key)
	assert.Equal(t, channel.GetBaseURL(), reloaded.GetBaseURL())
	assert.Equal(t, channel.Setting, reloaded.Setting)
	assert.Equal(t, channel.HeaderOverride, reloaded.HeaderOverride)
	assert.Equal(t, channel.ChannelInfo, reloaded.ChannelInfo)
	assert.Equal(t, channel.Models, reloaded.Models)

	channel.ChannelInfo.MultiKeyStatusList[1] = common.ChannelStatusManuallyDisabled
	require.NoError(t, db.Model(channel).Update("channel_info", channel.ChannelInfo).Error)
	delete(request, "key")
	response = previewTaskPluginModels(t, request)
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "no enabled keys")
	assert.Empty(t, received)

	ordinary := &model.Channel{Type: constant.ChannelTypeOpenAI, Name: "ordinary channel", Key: "ordinary-secret"}
	require.NoError(t, db.Create(ordinary).Error)
	request["channel_id"] = ordinary.Id
	response = previewTaskPluginModels(t, request)
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "not a task plugin channel")
	assert.Empty(t, received)
}

func TestFailedTaskPluginDetectionPreservesChannelModels(t *testing.T) {
	for _, test := range []struct {
		name      string
		body      string
		wantError string
	}{
		{name: "empty upstream catalog", body: `{"data":[]}`, wantError: "no valid model IDs"},
		{name: "no supported models", body: `{"data":[{"id":"future-model"}]}`, wantError: "no supported model IDs"},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupModelListControllerTestDB(t)
			key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			channel := &model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: test.name, Key: "sync-key", BaseURL: &server.URL, Models: "wan3.0-video,discovery-case-video"}
			channel.SetSetting(dto.ChannelSettings{TaskPluginKey: key})
			settings := dto.ChannelOtherSettings{UpstreamModelUpdateCheckEnabled: true, UpstreamModelUpdateAutoSyncEnabled: true}
			channel.SetOtherSettings(settings)
			require.NoError(t, db.Create(channel).Error)
			modelsChanged, autoAdded, err := checkAndPersistChannelUpstreamModelUpdates(channel, &settings, true, true)
			require.ErrorContains(t, err, test.wantError)
			assert.False(t, modelsChanged)
			assert.Zero(t, autoAdded)
			reloaded, err := model.GetChannelById(channel.Id, true)
			require.NoError(t, err)
			assert.Equal(t, "wan3.0-video,discovery-case-video", reloaded.Models)
			assert.Empty(t, reloaded.GetOtherSettings().UpstreamModelUpdateLastDetectedModels)
			assert.Empty(t, reloaded.GetOtherSettings().UpstreamModelUpdateLastRemovedModels)
			if test.name == "no supported models" {
				response := previewTaskPluginModels(t, map[string]any{"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key, "key": "preview-key", "base_url": server.URL})
				require.True(t, response.Success, response.Message)
				assert.Equal(t, "upstream", response.Source)
				assert.Empty(t, response.Data)
				assert.Equal(t, []string{"future-model"}, response.UnsupportedModels)
			}
		})
	}
}

func TestFetchTaskPluginModelsRejectsInvalidUpstreamWithoutFallback(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantError string
	}{
		{name: "HTTP error", status: http.StatusUnauthorized, body: `{"data":[{"id":"wan3.0-video"}]}`, wantError: "status code: 401"},
		{name: "missing data", body: `{"error":"denied"}`, wantError: "data is required"},
		{name: "null data", body: `{"data":null}`, wantError: "data is required"},
		{name: "wrong type", body: `{"data":{}}`, wantError: "invalid OpenAI Models response"},
		{name: "malformed", body: `{"data":`, wantError: "invalid OpenAI Models response"},
		{name: "oversized", body: strings.Repeat(" ", (1<<20)+1), wantError: "1 MiB"},
		{name: "empty catalog", body: `{"data":[]}`, wantError: "no valid model IDs"},
		{name: "blank IDs", body: `{"data":[{"id":" "}]}`, wantError: "no valid model IDs"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if test.status != 0 {
					w.WriteHeader(test.status)
				}
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
				"base_url": server.URL, "key": "upstream-key",
			})
			if test.wantError != "" {
				assert.False(t, response.Success)
				assert.Contains(t, response.Message, test.wantError)
				assert.Empty(t, response.Data)
				return
			}
			require.True(t, response.Success, response.Message)
			assert.Equal(t, "upstream", response.Source)
			assert.Equal(t, []string{}, response.Data)
		})
	}
}

func TestFetchTaskPluginModelsRedactsInvalidAddressesAndUpstreamErrors(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"preview-secret custom-header-secret proxy-secret"}`))
	}))
	defer server.Close()
	for _, test := range []struct {
		name         string
		baseURL      string
		proxy        string
		wantError    string
		wantRequests int32
	}{
		{name: "base URL credentials", baseURL: "https://user:preview-secret@models.example.test", wantError: "Base URL"},
		{name: "base URL query", baseURL: server.URL + "/v1?api_key=preview-secret", wantError: "Base URL"},
		{name: "malformed base URL", baseURL: "https://models.example.test/%preview-secret", wantError: "Base URL"},
		{name: "malformed proxy", baseURL: server.URL, proxy: "http://user:proxy-secret@%", wantError: "代理配置无效"},
		{name: "upstream error body", baseURL: server.URL, wantError: "status code: 401", wantRequests: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests.Store(0)
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
				"base_url": test.baseURL, "key": "preview-secret", "proxy": test.proxy,
				"header_override": `{"X-Discovery":"custom-header-secret"}`,
			})
			assert.False(t, response.Success)
			assert.Contains(t, response.Message, test.wantError)
			assert.NotContains(t, response.Message, "preview-secret")
			assert.NotContains(t, response.Message, "custom-header-secret")
			assert.NotContains(t, response.Message, "proxy-secret")
			assert.Equal(t, test.wantRequests, requests.Load())
		})
	}
}

func TestFetchTaskPluginModelsRejectsRedirectWithoutLeakingHeaders(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "openai", path: "/v1/models"}`)
	var redirected atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"wan3.0-video"}]}`))
	}))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/models", http.StatusFound)
	}))
	defer server.Close()
	sharedClient, err := service.NewProxyHttpClient("")
	require.NoError(t, err)
	originalTimeout := sharedClient.Timeout
	originalRedirectPolicy := fmt.Sprintf("%p", sharedClient.CheckRedirect)
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL, "key": "must-stay-on-origin",
		"header_override": `{"X-Secret":"custom-header-secret"}`,
	})
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "status code: 302")
	assert.Zero(t, redirected.Load())
	assert.Equal(t, originalTimeout, sharedClient.Timeout)
	assert.Equal(t, originalRedirectPolicy, fmt.Sprintf("%p", sharedClient.CheckRedirect))
	assert.NotContains(t, response.Message, "must-stay-on-origin")
	assert.NotContains(t, response.Message, "custom-header-secret")
}

func TestFetchTaskPluginGeminiModelsPaginatesAndPreservesExactIDs(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "gemini", path: "/v1beta/models"}`)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "/v1beta/models", r.URL.Path)
		assert.Equal(t, "gemini-key", r.Header.Get("x-goog-api-key"))
		assert.Empty(t, r.Header.Get("Authorization"))
		assert.Empty(t, r.URL.Query().Get("key"))
		if r.URL.Query().Get("pageToken") == "next-page" {
			_, _ = w.Write([]byte(`{"nextPageToken":"last-page"}`))
			return
		}
		if r.URL.Query().Get("pageToken") == "last-page" {
			_, _ = w.Write([]byte(`{"models":[{"name":"models/discovery-case-video"}],"nextPageToken":"terminal-page"}`))
			return
		}
		if r.URL.Query().Get("pageToken") == "terminal-page" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"models":[{"name":"models/wan3.0-video"},{"name":"models/Discovery-Case-Video"}],"nextPageToken":"next-page"}`))
	}))
	defer server.Close()
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL + "/v1beta", "key": "gemini-key",
	})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, []string{"wan3.0-video", "discovery-case-video"}, response.Data)
	assert.Equal(t, []string{"Discovery-Case-Video"}, response.UnsupportedModels)
	assert.Equal(t, int32(4), requests.Load())
}

func TestFetchTaskPluginGeminiModelsRejectsIncompletePagination(t *testing.T) {
	tests := []struct {
		name      string
		bodies    []string
		wantError string
	}{
		{name: "invalid models type", bodies: []string{`{"models":{},"nextPageToken":"next"}`}, wantError: "invalid Gemini Models response"},
		{name: "empty catalog", bodies: []string{`{"models":[]}`}, wantError: "no valid model IDs"},
		{name: "repeated page token", bodies: []string{`{"models":[{"name":"models/wan3.0-video"}],"nextPageToken":"same"}`}, wantError: "repeated page token"},
		{name: "combined response size", bodies: []string{`{"models":[{"name":"models/wan3.0-video"}],"nextPageToken":"next"}` + strings.Repeat(" ", 1<<19)}, wantError: "1 MiB"},
		{name: "empty entire catalog through pages", bodies: []string{
			`{"models":[],"nextPageToken":"next"}`, `{"models":[]}`,
		}, wantError: "no valid model IDs"},
		{name: "repeated model on later page", bodies: []string{
			`{"models":[{"name":"models/wan3.0-video"}],"nextPageToken":"next"}`, `{"models":[{"name":"models/wan3.0-video"}]}`,
		}, wantError: "repeated model ID"},
		{name: "blank model name", bodies: []string{`{"models":[{"name":"models/"}]}`}, wantError: "empty or repeated model ID"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "gemini", path: "/v1beta/models"}`)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				index := min(int(requests.Add(1))-1, len(test.bodies)-1)
				_, _ = w.Write([]byte(test.bodies[index]))
			}))
			defer server.Close()
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
				"base_url": server.URL, "key": "gemini-key",
			})
			assert.False(t, response.Success)
			assert.Contains(t, response.Message, test.wantError)
			assert.Empty(t, response.Data)
		})
	}
}

func TestFetchTaskPluginGeminiModelsRejectsMoreThanHundredPages(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "gemini", path: "/v1beta/models"}`)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		page := requests.Add(1)
		_, _ = fmt.Fprintf(w, `{"models":[],"nextPageToken":"page-%d"}`, page)
	}))
	defer server.Close()
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL, "key": "gemini-key",
	})
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "100")
	assert.Empty(t, response.Data)
	assert.Equal(t, int32(100), requests.Load())
}

func TestFetchTaskPluginBailianModelsUsesNativePathAndPaginates(t *testing.T) {
	key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "bailian", path: "/api/v1/models"}`)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "/api/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer bailian-key", r.Header.Get("Authorization"))
		assert.Equal(t, "20", r.URL.Query().Get("page_size"))
		if r.URL.Query().Get("page_no") == "2" {
			_, _ = w.Write([]byte(`{"success":true,"output":{"total":21,"page_no":2,"page_size":20,"models":[{"model":"discovery-case-video"}]}}`))
			return
		}
		models := []map[string]string{{"model": "wan3.0-video"}}
		for i := range 19 {
			models = append(models, map[string]string{"model": fmt.Sprintf("new-model-%d", i)})
		}
		body, err := common.Marshal(map[string]any{
			"success": true,
			"output":  map[string]any{"total": 21, "page_no": 1, "page_size": 20, "models": models},
		})
		if assert.NoError(t, err) {
			_, _ = w.Write(body)
		}
	}))
	defer server.Close()
	response := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
		"base_url": server.URL + "/compatible-mode/v1", "key": "bailian-key",
	})
	require.True(t, response.Success, response.Message)
	assert.Equal(t, []string{"wan3.0-video", "discovery-case-video"}, response.Data)
	assert.Len(t, response.UnsupportedModels, 19)
	assert.Equal(t, int32(2), requests.Load())
}

func TestFetchTaskPluginBailianModelsValidatesResponse(t *testing.T) {
	tests := []struct {
		name      string
		bodies    []string
		wantError string
	}{
		{name: "empty catalog", bodies: []string{`{"success":true,"output":{"total":0,"page_no":1,"page_size":20,"models":[]}}`}, wantError: "no valid model IDs"},
		{name: "failed response", bodies: []string{`{"success":false,"output":{"total":0,"page_no":1,"page_size":20,"models":[]}}`}, wantError: "invalid Bailian Models response"},
		{name: "missing models", bodies: []string{`{"success":true,"output":{"total":0,"page_no":1,"page_size":20}}`}, wantError: "output.models"},
		{name: "missing total", bodies: []string{`{"success":true,"output":{"page_no":1,"page_size":20,"models":[]}}`}, wantError: "pagination"},
		{name: "early empty page", bodies: []string{`{"success":true,"output":{"total":3,"page_no":1,"page_size":20,"models":[]}}`}, wantError: "model count"},
		{name: "wrong page", bodies: []string{`{"success":true,"output":{"total":1,"page_no":2,"page_size":20,"models":[{"model":"wan3.0-video"}]}}`}, wantError: "pagination"},
		{name: "blank model", bodies: []string{`{"success":true,"output":{"total":1,"page_no":1,"page_size":20,"models":[{"model":" "}]}}`}, wantError: "empty or repeated model ID"},
		{name: "repeated model on later page", bodies: []string{
			`{"success":true,"output":{"total":2,"page_no":1,"page_size":20,"models":[{"model":"wan3.0-video"}]}}`,
			`{"success":true,"output":{"total":2,"page_no":2,"page_size":20,"models":[{"model":"wan3.0-video"}]}}`,
		}, wantError: "repeated model ID"},
		{name: "total changed", bodies: []string{
			`{"success":true,"output":{"total":2,"page_no":1,"page_size":20,"models":[{"model":"wan3.0-video"}]}}`,
			`{"success":true,"output":{"total":1,"page_no":2,"page_size":20,"models":[{"model":"discovery-case-video"}]}}`,
		}, wantError: "total changed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			key := registerModelDiscoveryTestPlugin(t, `, modelDiscovery: {protocol: "bailian", path: "/api/v1/models"}`)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				index := min(int(requests.Add(1))-1, len(test.bodies)-1)
				_, _ = w.Write([]byte(test.bodies[index]))
			}))
			defer server.Close()
			response := previewTaskPluginModels(t, map[string]any{
				"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": key,
				"base_url": server.URL, "key": "bailian-key",
			})
			assert.False(t, response.Success)
			assert.Contains(t, response.Message, test.wantError)
			assert.Empty(t, response.Data)
		})
	}
}

func newAdvancedCustomModelListChannel(baseURL string, key string, upstreamPath string, auth *dto.AdvancedCustomRouteAuth) *model.Channel {
	config := &dto.AdvancedCustomConfig{
		Routes: []dto.AdvancedCustomRoute{
			{
				IncomingPath: dto.AdvancedCustomModelListPath,
				UpstreamPath: upstreamPath,
				Converter:    "none",
				Auth:         auth,
			},
		},
	}
	channel := &model.Channel{
		Type:    constant.ChannelTypeAdvancedCustom,
		Key:     key,
		BaseURL: &baseURL,
	}
	channel.SetOtherSettings(dto.ChannelOtherSettings{AdvancedCustom: config})
	return channel
}

func TestParseOpenAIModelIDsStrictResponseContract(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		want      []string
		wantError string
	}{
		{name: "malformed JSON", body: `{"data":`, wantError: "invalid OpenAI Models response"},
		{name: "missing data", body: `{"object":"list"}`, wantError: "data is required"},
		{name: "null data", body: `{"data":null}`, wantError: "data is required"},
		{name: "empty data", body: `{"data":[]}`, wantError: "no valid model IDs"},
		{name: "all IDs empty", body: `{"data":[{"id":""},{"id":"   "}]}`, wantError: "no valid model IDs"},
		{
			name: "filters empty IDs and normalizes valid IDs",
			body: `{"data":[{"id":" gpt-4.1 "},{"id":""},{"id":"gpt-4.1"},{"id":"o3"}]}`,
			want: []string{"gpt-4.1", "o3"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			models, err := parseOpenAIModelIDs([]byte(test.body))
			if test.wantError != "" {
				require.ErrorContains(t, err, test.wantError)
				require.Nil(t, models)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, models)
		})
	}
}

func TestOpenAIModelCatalogTopLevelType(t *testing.T) {
	models, err := parseOpenAIModelCatalog([]byte(`{"data":[
		{"id":"m-3f8a1c92d4","type":"video"},
		{"id":"m-Img-Alpha-2K","type":"image"},
		{"id":"Meta-Model","metadata":{"type":"video"}},
		{"id":"Same-Type","type":"image","metadata":{"type":"image"}},
		{"id":"Untyped-01"}
	]}`))
	require.NoError(t, err)
	require.Equal(t, []taskPluginCatalogModel{
		{ID: "m-3f8a1c92d4", Type: "video"},
		{ID: "m-Img-Alpha-2K", Type: "image"},
		{ID: "Meta-Model", Type: "video"},
		{ID: "Same-Type", Type: "image"},
		{ID: "Untyped-01", Type: ""},
	}, models)

	_, err = parseOpenAIModelCatalog([]byte(`{"data":[{"id":"Conflict-ID","type":"video","metadata":{"type":"image"}}]}`))
	require.ErrorContains(t, err, "conflicting type and metadata.type")
}

func TestFetchNiuzhatianModelsPreservesCaseOrderAndTopLevelType(t *testing.T) {
	const secret = "nzt-discovery-secret-key"
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer "+secret, r.Header.Get("Authorization"))
		switch mode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"object":"list","data":[
				{"id":"m-3f8a1c92d4","type":"video"},
				{"id":"Niuzhatian-MiXeD-V1","type":"video"},
				{"id":"niuzhatian-mixed-v1","type":"video"},
				{"id":"m-Img-Alpha-2K","type":"image"},
				{"id":"yk:NanoBanana-Pro","type":"image"},
				{"id":"Future-Untyped-01"}
			]}`))
		case 1:
			_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid key ` + secret + `"}}`))
		}
	}))
	defer server.Close()

	// Draft (unsaved) channel preview
	draftResp := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "niuzhatian",
		"base_url": server.URL, "key": secret,
	})
	require.True(t, draftResp.Success, draftResp.Message)
	assert.Equal(t, "upstream", draftResp.Source)
	assert.Equal(t, []string{
		"m-3f8a1c92d4",
		"Niuzhatian-MiXeD-V1",
		"niuzhatian-mixed-v1",
		"m-Img-Alpha-2K",
		"yk:NanoBanana-Pro",
		"Future-Untyped-01",
	}, draftResp.Data)
	assert.Empty(t, draftResp.UnsupportedModels)
	assert.Equal(t, map[string]string{
		"m-3f8a1c92d4":        "video",
		"Niuzhatian-MiXeD-V1": "video",
		"niuzhatian-mixed-v1": "video",
		"m-Img-Alpha-2K":      "image",
		"yk:NanoBanana-Pro":   "image",
	}, draftResp.ModelTypes)

	// Saved channel catalog
	baseURL := server.URL
	saved := &model.Channel{Type: constant.ChannelTypeTaskPlugin, Key: secret, BaseURL: &baseURL}
	saved.SetSetting(dto.ChannelSettings{TaskPluginKey: "niuzhatian"})
	catalog, err := fetchChannelUpstreamModelCatalog(saved)
	require.NoError(t, err)
	assert.Equal(t, draftResp.Data, catalog.Models)
	assert.Empty(t, catalog.UnsupportedModels)
	assert.Equal(t, draftResp.ModelTypes, catalog.ModelTypes)

	// Empty result fails loudly
	mode.Store(1)
	emptyResp := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "niuzhatian",
		"base_url": server.URL, "key": secret,
	})
	assert.False(t, emptyResp.Success)
	assert.Contains(t, emptyResp.Message, "no valid model IDs")

	// Upstream error does not leak API key
	mode.Store(2)
	errResp := previewTaskPluginModels(t, map[string]any{
		"type": constant.ChannelTypeTaskPlugin, "task_plugin_key": "niuzhatian",
		"base_url": server.URL, "key": secret,
	})
	assert.False(t, errResp.Success)
	assert.Contains(t, errResp.Message, "401")
	assert.NotContains(t, errResp.Message, secret)
}

func TestFetchAdvancedCustomModelsAppliesHeaderOverrideAfterRouteAuth(t *testing.T) {
	type receivedRequest struct {
		Headers http.Header
		Host    string
	}
	received := make(chan receivedRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- receivedRequest{Headers: r.Header.Clone(), Host: r.Host}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4.1"}]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "secret-key", "/provider/models", &dto.AdvancedCustomRouteAuth{
		Type:  dto.AdvancedCustomAuthTypeHeader,
		Name:  "X-Route-Key",
		Value: "route-{api_key}",
	})
	headerOverride := `{
		"X-Route-Key":"global-{api_key}",
		"X-Static":"static-value",
		"X-Client":"{client_header:X-Client}",
		"Host":"models.example.test",
		"*":""
	}`
	channel.HeaderOverride = &headerOverride

	models, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-4.1"}, models)

	request := <-received
	require.Equal(t, "global-secret-key", request.Headers.Get("X-Route-Key"))
	require.Equal(t, "static-value", request.Headers.Get("X-Static"))
	require.Empty(t, request.Headers.Get("X-Client"))
	require.Equal(t, "models.example.test", request.Host)
}

func TestFetchAdvancedCustomModelsUsesEnabledSavedMultiKey(t *testing.T) {
	authorization := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4.1-mini"}]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "disabled-key\nenabled-key", "/v1/models", nil)
	channel.ChannelInfo = model.ChannelInfo{
		IsMultiKey: true,
		MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled,
			1: common.ChannelStatusEnabled,
		},
	}

	models, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-4.1-mini"}, models)
	require.Equal(t, "Bearer enabled-key", <-authorization)
}

func TestFetchAdvancedCustomModelsRejectsNonOKResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"data":[{"id":"must-not-be-used"}]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "secret-key", "/v1/models", nil)
	models, err := fetchChannelUpstreamModelIDs(channel)
	require.ErrorContains(t, err, "status code: 502")
	require.Nil(t, models)
}

func TestFetchAdvancedCustomModelsRedactsQueryKeyFromTransportErrors(t *testing.T) {
	const secret = "secret key/+"
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	baseURL := server.URL
	server.Close()

	channel := newAdvancedCustomModelListChannel(baseURL, secret, "/v1/models", &dto.AdvancedCustomRouteAuth{
		Type:  dto.AdvancedCustomAuthTypeQuery,
		Name:  "custom-token",
		Value: "prefix-{api_key}",
	})

	_, err := fetchChannelUpstreamModelIDs(channel)
	require.Error(t, err)
	require.NotContains(t, err.Error(), secret)
	require.NotContains(t, err.Error(), "custom-token")
	require.NotContains(t, err.Error(), "prefix-")

	direct := sanitizeFetchModelsError(&url.Error{
		Op:  http.MethodGet,
		URL: baseURL + "/v1/models?custom-token=prefix-" + url.QueryEscape(secret),
		Err: errors.New("connection refused"),
	}, secret)
	require.EqualError(t, direct, "connection refused")

	queryValue := "prefix-" + secret
	queryError := sanitizeAdvancedCustomRequestError(
		errors.New("dial "+queryValue+": connection refused"),
		queryValue,
		baseURL+"/v1/models?custom-token="+url.QueryEscape(queryValue),
	)
	require.NotContains(t, queryError.Error(), queryValue)
	require.EqualError(t, queryError, "dial [REDACTED]: connection refused")
}

func TestFetchOrdinaryOpenAIModelsKeepsExistingEmptyDataBehavior(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list"}`))
	}))
	defer server.Close()

	baseURL := server.URL
	channel := &model.Channel{
		Type:    constant.ChannelTypeOpenAI,
		Key:     "ordinary-key",
		BaseURL: &baseURL,
	}
	models, err := fetchChannelUpstreamModelIDs(channel)
	require.NoError(t, err)
	require.Empty(t, models)
}

func TestFetchModelsAdvancedCustomCreatePreview(t *testing.T) {
	receivedAuthorization := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuthorization <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"preview-model"}]}`))
	}))
	defer server.Close()

	config := dto.AdvancedCustomConfig{Routes: []dto.AdvancedCustomRoute{{
		IncomingPath: dto.AdvancedCustomModelListPath,
		UpstreamPath: "/preview/models",
		Converter:    "none",
	}}}
	configBytes, err := common.Marshal(config)
	require.NoError(t, err)
	rawConfig := string(configBytes)
	baseURL := server.URL
	emptyProxy := ""
	req := fetchModelsRequest{
		BaseURL:        &baseURL,
		Type:           constant.ChannelTypeAdvancedCustom,
		Key:            "create-preview-key",
		AdvancedCustom: &rawConfig,
		Proxy:          &emptyProxy,
	}
	body, err := common.Marshal(req)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	FetchModels(ctx)

	var response struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    []string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	require.Equal(t, []string{"preview-model"}, response.Data)
	require.Equal(t, "Bearer create-preview-key", <-receivedAuthorization)
}

func TestFetchModelsAdvancedCustomEditPreviewUsesSavedKeyAndExplicitClears(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	receivedHeaders := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders <- r.Header.Clone()
		_, _ = w.Write([]byte(`{"data":[{"id":"edited-preview-model"}]}`))
	}))
	defer server.Close()

	savedChannel := newAdvancedCustomModelListChannel("http://127.0.0.1:1", "disabled-saved-key\nenabled-saved-key", "/saved/models", nil)
	savedChannel.Name = "saved advanced channel"
	savedChannel.Models = "old-model"
	savedChannel.ChannelInfo = model.ChannelInfo{
		IsMultiKey: true,
		MultiKeyStatusList: map[int]int{
			0: common.ChannelStatusManuallyDisabled,
			1: common.ChannelStatusEnabled,
		},
	}
	savedHeaderOverride := `{"X-Saved":"must-not-be-sent"}`
	savedChannel.HeaderOverride = &savedHeaderOverride
	savedChannel.SetSetting(dto.ChannelSettings{Proxy: "http://127.0.0.1:1"})
	require.NoError(t, db.Create(savedChannel).Error)

	preserved, err := buildAdvancedCustomModelPreviewChannel(fetchModelsRequest{ChannelID: savedChannel.Id})
	require.NoError(t, err)
	require.Equal(t, "http://127.0.0.1:1", preserved.GetBaseURL())
	require.Equal(t, savedHeaderOverride, *preserved.HeaderOverride)
	require.Equal(t, "http://127.0.0.1:1", preserved.GetSetting().Proxy)

	previewConfig := dto.AdvancedCustomConfig{Routes: []dto.AdvancedCustomRoute{{
		IncomingPath: dto.AdvancedCustomModelListPath,
		UpstreamPath: "/edited/models",
		Converter:    "none",
	}}}
	configBytes, err := common.Marshal(previewConfig)
	require.NoError(t, err)
	rawConfig := string(configBytes)
	baseURL := server.URL
	explicitEmpty := ""
	req := fetchModelsRequest{
		ChannelID:      savedChannel.Id,
		BaseURL:        &baseURL,
		Type:           constant.ChannelTypeAdvancedCustom,
		Key:            "request-key-must-be-ignored",
		AdvancedCustom: &rawConfig,
		HeaderOverride: &explicitEmpty,
		Proxy:          &explicitEmpty,
	}
	cleared, err := buildAdvancedCustomModelPreviewChannel(fetchModelsRequest{
		ChannelID:      savedChannel.Id,
		BaseURL:        &explicitEmpty,
		AdvancedCustom: &rawConfig,
		HeaderOverride: &explicitEmpty,
		Proxy:          &explicitEmpty,
	})
	require.NoError(t, err)
	require.NotNil(t, cleared.BaseURL)
	require.Empty(t, *cleared.BaseURL)
	require.NotNil(t, cleared.HeaderOverride)
	require.Empty(t, *cleared.HeaderOverride)
	require.Empty(t, cleared.GetSetting().Proxy)

	body, err := common.Marshal(req)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	FetchModels(ctx)

	var response struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    []string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success, response.Message)
	require.Equal(t, []string{"edited-preview-model"}, response.Data)
	require.NotContains(t, recorder.Body.String(), "enabled-saved-key")
	require.NotContains(t, recorder.Body.String(), "request-key-must-be-ignored")

	headers := <-receivedHeaders
	require.Equal(t, "Bearer enabled-saved-key", headers.Get("Authorization"))
	require.Empty(t, headers.Get("X-Saved"))
}

func TestFailedAdvancedCustomDetectionDoesNotStageFullRemoval(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	channel := newAdvancedCustomModelListChannel(server.URL, "secret-key", "/v1/models", nil)
	channel.Name = "empty discovery response"
	channel.Models = "gpt-4.1,o3"
	settings := channel.GetOtherSettings()
	settings.UpstreamModelUpdateCheckEnabled = true
	settings.UpstreamModelUpdateAutoSyncEnabled = true
	channel.SetOtherSettings(settings)
	require.NoError(t, db.Create(channel).Error)

	modelsChanged, autoAdded, err := checkAndPersistChannelUpstreamModelUpdates(channel, &settings, true, true)
	require.ErrorContains(t, err, "no valid model IDs")
	require.False(t, modelsChanged)
	require.Zero(t, autoAdded)
	require.Empty(t, settings.UpstreamModelUpdateLastDetectedModels)
	require.Empty(t, settings.UpstreamModelUpdateLastRemovedModels)

	reloaded, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	persistedSettings := reloaded.GetOtherSettings()
	require.Empty(t, persistedSettings.UpstreamModelUpdateLastDetectedModels)
	require.Empty(t, persistedSettings.UpstreamModelUpdateLastRemovedModels)
	require.Equal(t, "gpt-4.1,o3", reloaded.Models)
}

func TestFetchModelsUsesSharedChannelFetchBehavior(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "first-key" {
			t.Errorf("unexpected x-api-key header: %s", r.Header.Get("x-api-key"))
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":" claude-sonnet "},{"id":"claude-sonnet"}]}`))
	}))
	t.Cleanup(server.Close)

	body, err := common.Marshal(map[string]any{
		"base_url": server.URL,
		"type":     constant.ChannelTypeAnthropic,
		"key":      "first-key\nsecond-key",
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/fetch_models", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	FetchModels(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"success":true,"message":"","data":["claude-sonnet"]}`, recorder.Body.String())
}

func TestFetchNewAPIModelsUsesOpenAIContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer new-api-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"data":[{"id":"gpt-5"},{"id":" gpt-5-mini "}]}`))
		assert.NoError(t, err)
	}))
	t.Cleanup(server.Close)

	baseURL := server.URL
	channel := &model.Channel{
		Type:    constant.ChannelTypeNewAPI,
		Key:     "new-api-key",
		BaseURL: &baseURL,
	}

	models, err := fetchChannelUpstreamModelIDs(channel)

	require.NoError(t, err)
	require.Equal(t, []string{"gpt-5", "gpt-5-mini"}, models)
}

func TestNormalizeModelNames(t *testing.T) {
	result := normalizeModelNames([]string{
		" gpt-4o ",
		"",
		"gpt-4o",
		"gpt-4.1",
		"   ",
	})

	require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, result)
}

func TestMergeModelNames(t *testing.T) {
	result := mergeModelNames(
		[]string{"gpt-4o", "gpt-4.1"},
		[]string{"gpt-4.1", " gpt-4.1-mini ", "gpt-4o"},
	)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1", "gpt-4.1-mini"}, result)
}

func TestSubtractModelNames(t *testing.T) {
	result := subtractModelNames(
		[]string{"gpt-4o", "gpt-4.1", "gpt-4.1-mini"},
		[]string{"gpt-4.1", "not-exists"},
	)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1-mini"}, result)
}

func TestIntersectModelNames(t *testing.T) {
	result := intersectModelNames(
		[]string{"gpt-4o", "gpt-4.1", "gpt-4.1", "not-exists"},
		[]string{"gpt-4.1", "gpt-4o-mini", "gpt-4o"},
	)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, result)
}

func TestApplySelectedModelChanges(t *testing.T) {
	t.Run("add and remove together", func(t *testing.T) {
		result := applySelectedModelChanges(
			[]string{"gpt-4o", "gpt-4.1", "claude-3"},
			[]string{"gpt-4.1-mini"},
			[]string{"claude-3"},
		)

		require.Equal(t, []string{"gpt-4o", "gpt-4.1", "gpt-4.1-mini"}, result)
	})

	t.Run("add wins when conflict with remove", func(t *testing.T) {
		result := applySelectedModelChanges(
			[]string{"gpt-4o"},
			[]string{"gpt-4.1"},
			[]string{"gpt-4.1"},
		)

		require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, result)
	})
}

func TestCollectPendingApplyUpstreamModelChanges(t *testing.T) {
	settings := dto.ChannelOtherSettings{
		UpstreamModelUpdateLastDetectedModels: []string{" gpt-4o ", "gpt-4o", "gpt-4.1"},
		UpstreamModelUpdateLastRemovedModels:  []string{" old-model ", "", "old-model"},
	}

	pendingAddModels, pendingRemoveModels := collectPendingApplyUpstreamModelChanges(settings)

	require.Equal(t, []string{"gpt-4o", "gpt-4.1"}, pendingAddModels)
	require.Equal(t, []string{"old-model"}, pendingRemoveModels)
}

func TestNormalizeChannelModelMapping(t *testing.T) {
	modelMapping := `{
		" alias-model ": " upstream-model ",
		"": "invalid",
		"invalid-target": ""
	}`
	channel := &model.Channel{
		ModelMapping: &modelMapping,
	}

	result := normalizeChannelModelMapping(channel)
	require.Equal(t, map[string]string{
		"alias-model": "upstream-model",
	}, result)
}

func TestCollectPendingUpstreamModelChangesFromModels_WithModelMapping(t *testing.T) {
	pendingAddModels, pendingRemoveModels := collectPendingUpstreamModelChangesFromModels(
		[]string{"alias-model", "gpt-4o", "stale-model"},
		[]string{"gpt-4o", "gpt-4.1", "mapped-target"},
		[]string{"gpt-4.1"},
		map[string]string{
			"alias-model": "mapped-target",
		},
	)

	require.Equal(t, []string{}, pendingAddModels)
	require.Equal(t, []string{"stale-model"}, pendingRemoveModels)
}

func TestCollectPendingUpstreamModelChangesFromModels_WithIgnoredRegexPatterns(t *testing.T) {
	pendingAddModels, pendingRemoveModels := collectPendingUpstreamModelChangesFromModels(
		[]string{"gpt-4o"},
		[]string{"gpt-4o", "claude-3-5-sonnet", "sora-video", "gpt-4.1"},
		[]string{"regex:^sora-.*$", "gpt-4.1"},
		nil,
	)

	require.Equal(t, []string{"claude-3-5-sonnet"}, pendingAddModels)
	require.Equal(t, []string{}, pendingRemoveModels)
}

func TestBuildUpstreamModelUpdateTaskNotificationContent_OmitOverflowDetails(t *testing.T) {
	channelSummaries := make([]upstreamModelUpdateChannelSummary, 0, 12)
	for i := range 12 {
		channelSummaries = append(channelSummaries, upstreamModelUpdateChannelSummary{
			ChannelName: "channel-" + string(rune('A'+i)),
			AddCount:    i + 1,
			RemoveCount: i,
		})
	}

	require.NoError(t, i18n.Init())
	content := buildUpstreamModelUpdateTaskNotificationContent(
		i18n.LangEn,
		24,
		12,
		56,
		21,
		9,
		[]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
		channelSummaries,
		[]string{
			"gpt-4.1", "gpt-4.1-mini", "o3", "o4-mini", "gemini-2.5-pro", "claude-3.7-sonnet",
			"qwen-max", "deepseek-r1", "llama-3.3-70b", "mistral-large", "command-r-plus", "doubao-pro-32k",
			"hunyuan-large",
		},
		[]string{
			"gpt-3.5-turbo", "claude-2.1", "gemini-1.5-pro", "mixtral-8x7b", "qwen-plus", "glm-4",
			"yi-large", "moonshot-v1", "doubao-lite",
		},
	)

	require.Contains(t, content, i18n.Translate(i18n.LangEn, i18n.MsgChannelUpstreamUpdateMoreChannels, map[string]any{"Count": 4}))
	require.Contains(t, content, i18n.Translate(i18n.LangEn, i18n.MsgChannelUpstreamUpdateMoreOmitted, map[string]any{"Count": 1}))
	require.Contains(t, content, i18n.Translate(i18n.LangEn, i18n.MsgChannelUpstreamUpdateFailedChannels, map[string]any{
		"Shown": 10,
		"Total": 12,
		"Ids":   "1, 2, 3, 4, 5, 6, 7, 8, 9, 10",
	}))
	require.Contains(t, content, i18n.Translate(i18n.LangEn, i18n.MsgChannelUpstreamUpdateMoreOmitted, map[string]any{"Count": 2}))
}

func TestShouldSendUpstreamModelUpdateNotification(t *testing.T) {
	channelUpstreamModelUpdateNotifyState.Lock()
	channelUpstreamModelUpdateNotifyState.lastNotifiedAt = 0
	channelUpstreamModelUpdateNotifyState.lastChangedChannels = 0
	channelUpstreamModelUpdateNotifyState.lastFailedChannels = 0
	channelUpstreamModelUpdateNotifyState.Unlock()

	baseTime := int64(2000000)

	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime, 6, 0))
	require.False(t, shouldSendUpstreamModelUpdateNotification(baseTime+3600, 6, 0))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+3600, 7, 0))
	require.False(t, shouldSendUpstreamModelUpdateNotification(baseTime+7200, 7, 0))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+8000, 0, 3))
	require.False(t, shouldSendUpstreamModelUpdateNotification(baseTime+9000, 0, 3))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+10000, 0, 4))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+90000, 7, 0))
	require.True(t, shouldSendUpstreamModelUpdateNotification(baseTime+90001, 0, 0))
}

func TestDetectAllChannelUpstreamModelUpdatesRejectsExistingActiveTask(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.SystemTask{}, &model.SystemTaskLock{}))

	existing, err := model.CreateSystemTask(model.SystemTaskTypeModelUpdate, nil, nil)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/upstream-models/detect-all", nil)

	DetectAllChannelUpstreamModelUpdates(ctx)

	require.Equal(t, http.StatusConflict, recorder.Code)
	require.Contains(t, recorder.Body.String(), existing.TaskID)
	require.Contains(t, recorder.Body.String(), "A model update task is already running or queued")
}

func TestGlobalStoreModelDiscoveryParsesPublishedMediaTypesAndExactIDs(t *testing.T) {
	index := []byte(`<html><body><h2>已发布模型</h2><table><thead><tr><th>分组</th><th>服务类型</th><th>模型</th></tr></thead><tbody>
<tr><td>banana</td><td>图片模型</td><td><a href="/api-reference/model-center/image-gen/banana-pro">banana Pro</a></td></tr>
<tr><td>grok</td><td>视频模型</td><td><a href="/api-reference/model-center/video-gen/grok">Grok Video</a></td></tr>
<tr><td>voice</td><td>语音模型</td><td><a href="/api-reference/model-center/tts/voice">语音展示名</a></td></tr>
</tbody></table></body></html>`)
	pages, err := parseGlobalStoreModelCenterIndex(index)
	require.NoError(t, err)
	require.Equal(t, []globalStoreModelPage{
		{Path: "/api-reference/model-center/image-gen/banana-pro", Type: "image"},
		{Path: "/api-reference/model-center/video-gen/grok", Type: "video"},
	}, pages)

	details := [][]byte{
		[]byte(`<article><h1>banana Pro</h1><pre><code>curl --request POST --data-raw '{"model":"bananapro","prompt":"x"}'</code></pre></article>`),
		[]byte(`<article><h1>Grok Video</h1><pre><code>curl --request POST --data '{"model":"grok_video","prompt":"x"}'</code></pre></article>`),
	}
	models, err := parseGlobalStoreModelDetails(pages, details)
	require.NoError(t, err)
	assert.Equal(t, []taskPluginCatalogModel{
		{ID: "bananapro", Type: "image"},
		{ID: "grok_video", Type: "video"},
	}, models)
}

func TestGlobalStoreModelDiscoveryRejectsEmptyMalformedAndIncompleteCatalogs(t *testing.T) {
	validIndex := []byte(`<table><thead><tr><th>分组</th><th>服务类型</th><th>模型</th></tr></thead><tbody><tr><td>image</td><td>图片模型</td><td><a href="/api-reference/model-center/image-gen/one">展示名</a></td></tr></tbody></table>`)
	tests := []struct {
		name      string
		index     []byte
		details   [][]byte
		wantError string
	}{
		{name: "empty supported catalog", index: []byte(`<table><thead><tr><th>分组</th><th>服务类型</th><th>模型</th></tr></thead><tbody><tr><td>voice</td><td>语音模型</td><td>音频</td></tr></tbody></table>`), wantError: "no supported"},
		{name: "damaged table", index: []byte(`<html><body>已发布模型</body></html>`), wantError: "table is missing"},
		{name: "missing exact model ID", index: validIndex, details: [][]byte{[]byte(`<article><h1>展示名</h1><pre><code>curl --data '{"prompt":"x"}'</code></pre></article>`)}, wantError: "no exact model field"},
		{name: "duplicate exact model ID", index: []byte(`<table><thead><tr><th>分组</th><th>服务类型</th><th>模型</th></tr></thead><tbody><tr><td>image</td><td>图片模型</td><td><a href="/api-reference/model-center/image-gen/one">一个</a>, <a href="/api-reference/model-center/image-gen/two">另一个</a></td></tr></tbody></table>`), details: [][]byte{
			[]byte(`<article><pre><code>curl --data '{"model":"same-id"}'</code></pre></article>`),
			[]byte(`<article><pre><code>curl --data '{"model":"same-id"}'</code></pre></article>`),
		}, wantError: "repeated exact model ID"},
		{name: "damaged detail page", index: validIndex, details: [][]byte{[]byte(`<html><body>not a model reference</body></html>`)}, wantError: "article is missing"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pages, err := parseGlobalStoreModelCenterIndex(test.index)
			if test.wantError == "no supported" || test.wantError == "table is missing" {
				require.ErrorContains(t, err, test.wantError)
				return
			}
			require.NoError(t, err)
			_, err = parseGlobalStoreModelDetails(pages, test.details)
			require.ErrorContains(t, err, test.wantError)
		})
	}
}

func TestAilinggModelDiscoveryParsesEnvelopeMediaTypesAndDuplicates(t *testing.T) {
	body := []byte(`{
		"code": 200,
		"message": "操作成功",
		"data": [
			{"model_id": 108, "model": "Seedance 2.6 特惠版", "type": 3, "type_name": "视频"},
			{"model_id": 109, "model": "Seedance 2.6 特惠版", "type": 3, "type_name": "视频"},
			{"model_id": 201, "model": "Future-MiXeD-v9", "type": 3, "type_name": "视频"},
			{"model_id": 13, "model": "Banana Pro", "type": 2, "type_name": "图片"}
		]
	}`)
	models, err := parseAilinggModelCatalog(body)
	require.NoError(t, err)
	assert.Equal(t, []taskPluginCatalogModel{
		{ID: "Seedance 2.6 特惠版", Type: "video"},
		{ID: "109", Type: "video"},
		{ID: "Future-MiXeD-v9", Type: "video"},
		{ID: "Banana Pro", Type: "image"},
	}, models)

	for _, bad := range []struct {
		name      string
		body      string
		wantError string
	}{
		{"envelope error code", `{"code":401,"message":"密钥无效","data":[]}`, "401"},
		{"missing data", `{"code":200,"message":"ok"}`, "data is required"},
		{"empty catalog", `{"code":200,"data":[]}`, "no valid model IDs"},
	} {
		t.Run(bad.name, func(t *testing.T) {
			_, err := parseAilinggModelCatalog([]byte(bad.body))
			require.ErrorContains(t, err, bad.wantError)
		})
	}
}
