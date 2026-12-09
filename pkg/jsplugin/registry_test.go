package jsplugin

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistryOverrideTakesPrecedenceOverFactory(t *testing.T) {
	registry := NewRegistry()
	require.NoError(t, registerTestPlugin(registry, "1.0.0-factory", true))
	require.NoError(t, registerTestPlugin(registry, "1.0.0-override", false))

	plugin, ok := registry.Get("test")
	require.True(t, ok)
	assert.Equal(t, "1.0.0-override", plugin.Meta.Version)
}

func TestRegistryUnregisterFallsBackToFactory(t *testing.T) {
	registry := NewRegistry()
	require.NoError(t, registerTestPlugin(registry, "1.0.0-factory", true))
	require.NoError(t, registerTestPlugin(registry, "1.0.0-override", false))

	registry.Unregister("test")

	plugin, ok := registry.Get("test")
	require.True(t, ok)
	assert.Equal(t, "1.0.0-factory", plugin.Meta.Version)
}

func TestRegistrySnapshotSeparatesLayersWithoutExposingEntries(t *testing.T) {
	registry := NewRegistry()
	require.NoError(t, registerTestPlugin(registry, "1.0.0-factory", true))
	require.NoError(t, registerTestPlugin(registry, "1.0.0-override", false))

	snapshot := registry.Snapshot()

	require.Len(t, snapshot.Factory, 1)
	require.Len(t, snapshot.Override, 1)
	assert.Equal(t, "1.0.0-factory", snapshot.Factory[0].Version)
	assert.Equal(t, "1.0.0-override", snapshot.Override[0].Version)
	snapshot.Override[0].Version = "changed"
	plugin, ok := registry.Get("test")
	require.True(t, ok)
	assert.Equal(t, "1.0.0-override", plugin.Meta.Version)
}

func TestRegistryRejectsPluginKeyLongerThanTaskPlatformColumn(t *testing.T) {
	source := `export const meta = {apiVersion: 1, key: "1234567890123456789012345678901", name: "Long", version: "1", author: {name: "Test"}};`
	_, err := NewRegistry().Register(source, Options{})
	require.ErrorContains(t, err, "must not exceed 30 characters")
}

func TestRegistryDecodesAndValidatesIcon(t *testing.T) {
	absent, err := CompilePlugin(routingTestPluginSource("icon-absent", 0, `["model"]`, "", ""), Options{})
	require.NoError(t, err)
	assert.Empty(t, absent.Meta.Icon)

	accepted, err := CompilePlugin(routingTestPluginSource("icon-ok", 0, `["model"]`, `icon: "Sora.Color",`, ""), Options{})
	require.NoError(t, err)
	assert.Equal(t, "Sora.Color", accepted.Meta.Icon)

	_, err = NewRegistry().Register(routingTestPluginSource("icon-long", 0, `["model"]`, `icon: "`+strings.Repeat("a", 129)+`",`, ""), Options{})
	require.ErrorContains(t, err, "must not exceed 128 characters")

	_, err = NewRegistry().Register(`
export const meta = {
	apiVersion: 1, key: "icon-type", name: "Icon", version: "1.0.0", author: {name: "Test"},
	models: ["model"], fetchMode: "per_task", icon: 1
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
`, Options{})
	require.ErrorContains(t, err, "must be a string")

	_, err = NewRegistry().Register(routingTestPluginSource("icon-control", 0, `["model"]`, "icon: \"Sora\\u0000.Color\",", ""), Options{})
	require.ErrorContains(t, err, "must not contain control characters")
}

func TestRegistryRejectsRemovedNativeRoutingFields(t *testing.T) {
	for _, field := range []string{"submitPaths", "actions"} {
		t.Run(field, func(t *testing.T) {
			source := `
export const meta = {
		apiVersion: 1, key: "removed-field", name: "Removed", version: "1.0.0", author: {name: "Test"},
	models: ["model"], fetchMode: "per_task", ` + field + `: []
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
`
			_, err := NewRegistry().Register(source, Options{})
			require.ErrorContains(t, err, "declare routes instead")
		})
	}
}

func TestUsageUnitLabelContract(t *testing.T) {
	source := routingTestPluginSource("unit-label", 0, `["model"]`, `usageSchema: {
		images: {type: "number", unit: "count", unitLabel: {EN: " image ", zh: "张"}},
		items: {type: "number", unit: "count", unitLabel: "item"},
		legacy: {type: "number", unit: "count"}
	},`, "")
	registry := NewRegistry()
	plugin, err := registry.Register(source, Options{})
	require.NoError(t, err)
	assert.Equal(t, LocalizedText{"en": "image", "zh": "张"}, plugin.Meta.UsageSchema["images"].UnitLabel)
	assert.Equal(t, LocalizedText{"en": "item"}, plugin.Meta.UsageSchema["items"].UnitLabel)
	assert.Nil(t, plugin.Meta.UsageSchema["legacy"].UnitLabel)
	wire, err := common.Marshal(plugin.Meta.UsageSchema)
	require.NoError(t, err)
	assert.JSONEq(t, `{"images":{"type":"number","unit":"count","unitLabel":{"en":"image","zh":"张"}},"items":{"type":"number","unit":"count","unitLabel":{"en":"item"}},"legacy":{"type":"number","unit":"count"}}`, string(wire))
	snapshot := registry.Snapshot()
	snapshot.Override[0].UsageSchema["images"].UnitLabel["en"] = "Changed"
	assert.Equal(t, "image", registry.Snapshot().Override[0].UsageSchema["images"].UnitLabel["en"])

	for _, tc := range []struct{ name, field, message string }{
		{"seconds", `{type:"number",unit:"second",unitLabel:"image"}`, "unitLabel requires a number field with count unit"},
		{"tokens", `{type:"number",unit:"token",unitLabel:"image"}`, "unitLabel requires a number field with count unit"},
		{"credits", `{type:"number",unit:"credit",unitLabel:"image"}`, "unitLabel requires a number field with count unit"},
		{"boolean", `{type:"boolean",unitLabel:"image"}`, "unitLabel requires a number field with count unit"},
		{"enum", `{enum:["a"],unitLabel:"image"}`, "unitLabel requires a number field with count unit"},
		{"missing English", `{type:"number",unit:"count",unitLabel:{zh:"张"}}`, `must include a non-empty "en"`},
		{"null", `{type:"number",unit:"count",unitLabel:null}`, "must be a string or object"},
		{"empty", `{type:"number",unit:"count",unitLabel:" "}`, "non-empty string"},
		{"invalid locale", `{type:"number",unit:"count",unitLabel:{en:"image",zh_CN:"张"}}`, "invalid locale"},
		{"too long", `{type:"number",unit:"count",unitLabel:"` + strings.Repeat("x", 257) + `"}`, "must not exceed 256 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompilePlugin(routingTestPluginSource("invalid-unit-label", 0, `["model"]`, "usageSchema: {value: "+tc.field+"},", ""), Options{})
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestUsageEnumLabelsContract(t *testing.T) {
	source := routingTestPluginSource("enum-labels", 0, `["model"]`, `usageSchema: {
		mode: {enum: ["none", "video", "other"], enumLabels: {none: "No video", video: {EN: " With video ", zh: "有参考视频"}}}
	},`, "")
	registry := NewRegistry()
	plugin, err := registry.Register(source, Options{})
	require.NoError(t, err)
	labels := plugin.Meta.UsageSchema["mode"].EnumLabels
	assert.Equal(t, LocalizedText{"en": "No video"}, labels["none"])
	assert.Equal(t, LocalizedText{"en": "With video", "zh": "有参考视频"}, labels["video"])
	assert.NotContains(t, labels, "other")

	wire, err := common.Marshal(plugin.Meta.UsageSchema)
	require.NoError(t, err)
	assert.JSONEq(t, `{"mode":{"enum":["none","video","other"],"enumLabels":{"none":{"en":"No video"},"video":{"en":"With video","zh":"有参考视频"}}}}`, string(wire))
	snapshot := registry.Snapshot()
	require.Len(t, snapshot.Override, 1)
	snapshot.Override[0].UsageSchema["mode"].EnumLabels["video"]["en"] = "Changed"
	delete(snapshot.Override[0].UsageSchema["mode"].EnumLabels, "none")
	current := registry.Snapshot().Override[0].UsageSchema["mode"].EnumLabels
	assert.Equal(t, "With video", current["video"]["en"])
	assert.Contains(t, current, "none")

	for _, tc := range []struct{ name, field, message string }{
		{"unknown enum value", `{enum:["a"],enumLabels:{b:"B"}}`, "undeclared enum value"},
		{"numeric field", `{type:"number",unit:"count",enumLabels:{}}`, "enumLabels requires enum"},
		{"boolean field", `{type:"boolean",enumLabels:{true:"Yes"}}`, "enumLabels requires enum"},
		{"missing English", `{enum:["a"],enumLabels:{a:{zh:"中文"}}}`, `must include a non-empty "en"`},
		{"null map", `{enum:["a"],enumLabels:null}`, "enumLabels must be an object"},
		{"null label", `{enum:["a"],enumLabels:{a:null}}`, "must be a string or object"},
		{"empty label", `{enum:["a"],enumLabels:{a:" "}}`, "non-empty string"},
		{"invalid locale", `{enum:["a"],enumLabels:{a:{en:"A",zh_CN:"甲"}}}`, "invalid locale"},
		{"too long", `{enum:["a"],enumLabels:{a:"` + strings.Repeat("x", 257) + `"}}`, "must not exceed 256 characters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompilePlugin(routingTestPluginSource("invalid-labels", 0, `["model"]`, "usageSchema: {mode: "+tc.field+"},", ""), Options{})
			require.ErrorContains(t, err, tc.message)
		})
	}
}

func TestRegistryFindsEffectivePluginByBuiltInChannelType(t *testing.T) {
	registry := NewRegistry()
	_, err := registry.RegisterFactory(`
export const meta = {apiVersion:1,key:"test",name:"Test",version:"1.0.0",author:{name:"Test"},channelTypes:[1001],models:["test-model"],fetchMode:"per_task"};
export function buildSubmitRequest(){return {}} export function parseSubmitResponse(){return {}} export function buildQueryRequest(){return {}} export function parseTaskResult(){return {}}
`, Options{})
	require.NoError(t, err)
	plugins := registry.PluginsByChannelType(1001)
	require.Len(t, plugins, 1)
	assert.Equal(t, "test", plugins[0].Meta.Key)
}

func TestTaskPluginRoutingDebugReasonDoesNotExposeRawFailure(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		message  string
		expected string
	}{
		{name: "endpoint", message: `endpoint https://secret.invalid/?key=hidden conflicts`, expected: "endpoint_conflict"},
		{name: "inner router", message: "inner Gin registration panic: private route", expected: "inner_router_build_failed"},
		{name: "route", message: `route /private/path conflicts`, expected: "route_conflict"},
		{name: "fallback", message: `database https://secret.invalid/?key=hidden`, expected: "generation_rebuild_failed"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			reason := taskPluginRoutingDebugReason(testCase.message)
			assert.Equal(t, testCase.expected, reason)
			assert.NotContains(t, reason, "secret")
			assert.NotContains(t, reason, "hidden")
		})
	}
}

func registerTestPlugin(registry *Registry, version string, factory bool) error {
	source := `
export const meta = {apiVersion: 1, key: "test", name: "Test", version: "` + version + `", author: {name: "Test"}, models: ["test-model"], fetchMode: "per_task"};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
`
	if factory {
		_, err := registry.RegisterFactory(source, Options{})
		return err
	}
	_, err := registry.Register(source, Options{})
	return err
}

func TestLocalizedTextContract(t *testing.T) {
	validMeta := func() Meta {
		return Meta{
			APIVersion: 1,
			Key:        "localized-text",
			Name:       "Localized Text",
			Version:    "1.0.0",
			Author:     AuthorMeta{Name: "Test"},
			Models:     []string{"model"},
			FetchMode:  "per_task",
		}
	}

	t.Run("bare string meta description normalizes to en", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource("localized-text", 0, `["model"]`, `description: "Video generation via the vendor API",`, ""),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, LocalizedText{"en": "Video generation via the vendor API"}, plugin.Meta.Description)
	})

	t.Run("bare string usage field description normalizes to en", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource(
				"localized-text",
				0,
				`["model"]`,
				`usageSchema: {seconds: {type: "number", unit: "second", description: "Generated media duration."}},`,
				"",
			),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, LocalizedText{"en": "Generated media duration."}, plugin.Meta.UsageSchema["seconds"].Description)
	})

	t.Run("map form is accepted when en is present", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource(
				"localized-text",
				0,
				`["model"]`,
				`description: {en: "Video generation via the vendor API", zh: "通过厂商接口生成视频"},
				usageSchema: {seconds: {type: "number", unit: "second", description: {en: "Generated media duration.", "zh-TW": "產生的媒體時長"}}},`,
				"",
			),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, LocalizedText{"en": "Video generation via the vendor API", "zh": "通过厂商接口生成视频"}, plugin.Meta.Description)
		assert.Equal(t, LocalizedText{"en": "Generated media duration.", "zh-TW": "產生的媒體時長"}, plugin.Meta.UsageSchema["seconds"].Description)
	})

	t.Run("object name keeps its locales and reads en as the name", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource("localized-text", 0, `["model"]`, `name: {en: " Localized Text ", "zh-cn": "多语言名称"},`, ""),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, "Localized Text", plugin.Meta.Name)
		assert.Equal(t, LocalizedText{"en": "Localized Text", "zh-CN": "多语言名称"}, plugin.Meta.NameI18n)
		encoded, err := common.Marshal(plugin.Meta)
		require.NoError(t, err)
		assert.Contains(t, string(encoded), `"name":"Localized Text","name_i18n":{"en":"Localized Text","zh-CN":"多语言名称"}`)
	})

	t.Run("string name has no name_i18n", func(t *testing.T) {
		plugin, err := CompilePlugin(routingTestPluginSource("localized-text", 0, `["model"]`, "", ""), Options{})
		require.NoError(t, err)
		assert.Equal(t, "localized-text", plugin.Meta.Name)
		assert.Nil(t, plugin.Meta.NameI18n)
		encoded, err := common.Marshal(plugin.Meta)
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "name_i18n")
	})

	t.Run("trim is written back", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource("localized-text", 0, `["model"]`, `description: "  Video generation via the vendor API  ",`, ""),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, LocalizedText{"en": "Video generation via the vendor API"}, plugin.Meta.Description)
	})

	t.Run("locale tags are canonicalized to BCP-47 casing", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource(
				"localized-text",
				0,
				`["model"]`,
				`description: {EN: "Video generation via the vendor API", "zh-tw": "透過廠商介面產生影片", "zh-hans": "通过厂商接口生成视频"},`,
				"",
			),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, LocalizedText{
			"en":      "Video generation via the vendor API",
			"zh-TW":   "透過廠商介面產生影片",
			"zh-Hans": "通过厂商接口生成视频",
		}, plugin.Meta.Description)
	})

	for _, testCase := range []struct {
		name          string
		metaFields    string
		expectedError string
	}{
		{
			name:          "map missing en",
			metaFields:    `description: {zh: "通过厂商接口生成视频"},`,
			expectedError: `must include a non-empty "en" value`,
		},
		{
			name:          "name map missing en",
			metaFields:    `name: {zh: "多语言名称"},`,
			expectedError: `plugin meta name must include a non-empty "en" value`,
		},
		{
			name:          "name exceeds 128 runes",
			metaFields:    `name: {en: "` + strings.Repeat("x", 129) + `"},`,
			expectedError: "name must not exceed 128 characters",
		},
		{
			name:          "en is whitespace",
			metaFields:    `description: {en: "   ", zh: "通过厂商接口生成视频"},`,
			expectedError: `value for "en" must be a non-empty string`,
		},
		{
			name:          "chinese locale key",
			metaFields:    `description: {en: "Video generation via the vendor API", "英文": "通过厂商接口生成视频"},`,
			expectedError: `invalid locale "英文"`,
		},
		{
			name:          "empty locale key",
			metaFields:    `description: {en: "Video generation via the vendor API", "": "through the vendor API"},`,
			expectedError: `invalid locale ""`,
		},
		{
			name:          "oversized locale key",
			metaFields:    `description: {en: "Video generation via the vendor API", toolonglocalekey123456: "through the vendor API"},`,
			expectedError: `invalid locale "toolonglocalekey123456"`,
		},
		{
			name:          "case-variant duplicate locale",
			metaFields:    `description: {en: "Video generation via the vendor API", EN: "duplicate"},`,
			expectedError: `duplicate locale "en"`,
		},
		{
			name:          "meta description exceeds 512 runes",
			metaFields:    `description: "` + strings.Repeat("x", 513) + `",`,
			expectedError: "description must not exceed 512 characters",
		},
		{
			name:          "usage field description exceeds 256 runes",
			metaFields:    `usageSchema: {seconds: {type: "number", unit: "second", description: "` + strings.Repeat("x", 257) + `"}},`,
			expectedError: "description must not exceed 256 characters",
		},
		{
			name:          "control character",
			metaFields:    `description: "Video\u0000 generation via the vendor API",`,
			expectedError: "must not contain control characters",
		},
		{
			name:          "more than 16 locales",
			metaFields:    `description: {en:"a",aa:"a",ab:"a",af:"a",ak:"a",am:"a",an:"a",ar:"a",as:"a",av:"a",ay:"a",az:"a",ba:"a",be:"a",bg:"a",bh:"a",bi:"a"},`,
			expectedError: "must not exceed 16 locales",
		},
		{
			name:          "description number",
			metaFields:    `description: 1,`,
			expectedError: "description must be a string or object",
		},
		{
			name:          "description array",
			metaFields:    `description: ["Video generation via the vendor API"],`,
			expectedError: "description must be a string or object",
		},
		{
			name:          "unknown meta field is still rejected",
			metaFields:    `description: "Video generation via the vendor API", extra: true,`,
			expectedError: `unknown field "extra"`,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := CompilePlugin(
				routingTestPluginSource("localized-text", 0, `["model"]`, testCase.metaFields, ""),
				Options{},
			)
			require.ErrorContains(t, err, testCase.expectedError)
		})
	}

	t.Run("boundary rune lengths and 16 locales are accepted", func(t *testing.T) {
		plugin, err := CompilePlugin(
			routingTestPluginSource(
				"localized-text",
				0,
				`["model"]`,
				`description: {en:"a",aa:"a",ab:"a",af:"a",ak:"a",am:"a",an:"a",ar:"a",as:"a",av:"a",ay:"a",az:"a",ba:"a",be:"a",bg:"a",bh:"a"},
				usageSchema: {seconds: {type: "number", unit: "second", description: "`+strings.Repeat("x", 256)+`"}},`,
				"",
			),
			Options{},
		)
		require.NoError(t, err)
		assert.Len(t, plugin.Meta.Description, 16)
		assert.Equal(t, 256, len([]rune(plugin.Meta.UsageSchema["seconds"].Description["en"])))

		plugin, err = CompilePlugin(
			routingTestPluginSource("localized-text-max", 0, `["model"]`, `description: "`+strings.Repeat("x", 512)+`",`, ""),
			Options{},
		)
		require.NoError(t, err)
		assert.Equal(t, 512, len([]rune(plugin.Meta.Description["en"])))
	})

	for _, testCase := range []struct {
		name          string
		mutate        func(*Meta)
		expectedError string
	}{
		{
			name: "ValidateV1Meta map missing en",
			mutate: func(meta *Meta) {
				meta.Description = LocalizedText{"zh": "通过厂商接口生成视频"}
			},
			expectedError: `must include a non-empty "en" value`,
		},
		{
			name: "ValidateV1Meta blank en",
			mutate: func(meta *Meta) {
				meta.Description = LocalizedText{"en": "  "}
			},
			expectedError: `value for "en" must be a non-empty string`,
		},
		{
			name: "ValidateV1Meta invalid locale",
			mutate: func(meta *Meta) {
				meta.Description = LocalizedText{"en": "Video generation via the vendor API", "英文": "通过厂商接口生成视频"}
			},
			expectedError: `invalid locale "英文"`,
		},
		{
			name: "ValidateV1Meta usage field too long",
			mutate: func(meta *Meta) {
				meta.UsageSchema = map[string]UsageFieldSchema{
					"seconds": {Type: "number", Unit: "second", Description: LocalizedText{"en": strings.Repeat("x", 257)}},
				}
			},
			expectedError: "description must not exceed 256 characters",
		},
		{
			name: "ValidateV1Meta name map missing en",
			mutate: func(meta *Meta) {
				meta.NameI18n = LocalizedText{"zh": "多语言名称"}
			},
			expectedError: `plugin meta name must include a non-empty "en" value`,
		},
		{
			name: "ValidateV1Meta control character",
			mutate: func(meta *Meta) {
				meta.Description = LocalizedText{"en": "Video\u0000 generation via the vendor API"}
			},
			expectedError: "must not contain control characters",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			meta := validMeta()
			testCase.mutate(&meta)
			require.ErrorContains(t, ValidateV1Meta(meta), testCase.expectedError)
		})
	}

	t.Run("MarshalJSON of Meta description is an object", func(t *testing.T) {
		meta := validMeta()
		meta.Description = LocalizedText{"en": "Video generation via the vendor API", "zh": "通过厂商接口生成视频"}
		encoded, err := common.Marshal(meta)
		require.NoError(t, err)
		var raw map[string]any
		require.NoError(t, common.Unmarshal(encoded, &raw))
		object, ok := raw["description"].(map[string]any)
		require.True(t, ok, "API description must be an object, got %T", raw["description"])
		assert.Equal(t, "Video generation via the vendor API", object["en"])
		assert.Equal(t, "通过厂商接口生成视频", object["zh"])
	})

	t.Run("UnmarshalJSON accepts string and object", func(t *testing.T) {
		var fromString LocalizedText
		require.NoError(t, common.Unmarshal([]byte(`"Video generation via the vendor API"`), &fromString))
		assert.Equal(t, LocalizedText{"en": "Video generation via the vendor API"}, fromString)

		var fromObject LocalizedText
		require.NoError(t, common.Unmarshal([]byte(`{"en":"Video generation via the vendor API","zh":"通过厂商接口生成视频"}`), &fromObject))
		assert.Equal(t, LocalizedText{"en": "Video generation via the vendor API", "zh": "通过厂商接口生成视频"}, fromObject)

		encoded, err := common.Marshal(fromString)
		require.NoError(t, err)
		assert.Equal(t, `{"en":"Video generation via the vendor API"}`, string(encoded))
	})

	t.Run("cloneMeta deep-copies localized text", func(t *testing.T) {
		registry := NewRegistry()
		_, err := registry.Register(
			routingTestPluginSource(
				"localized-text",
				0,
				`["model"]`,
				`description: {en: "Video generation via the vendor API", zh: "通过厂商接口生成视频"},
				usageSchema: {seconds: {type: "number", unit: "second", description: {en: "Generated media duration."}}},`,
				"",
			),
			Options{},
		)
		require.NoError(t, err)
		snapshot := registry.Snapshot()
		require.Len(t, snapshot.Override, 1)
		snapshot.Override[0].Description["en"] = "changed"
		snapshot.Override[0].UsageSchema["seconds"].Description["en"] = "changed"
		plugin, ok := registry.Get("localized-text")
		require.True(t, ok)
		assert.Equal(t, "Video generation via the vendor API", plugin.Meta.Description["en"])
		assert.Equal(t, "Generated media duration.", plugin.Meta.UsageSchema["seconds"].Description["en"])
	})
}

func TestRegistryUsageProfilesReplaceDefaultsAndIsolateSnapshots(t *testing.T) {
	source := routingTestPluginSource("usage-profiles", 0, `["image", "video", "default", "empty"]`, `
usageSchema: {seconds: {type: "number", unit: "second"}},
usageExamples: [{label: "default", facts: {seconds: 1}}],
usageProfiles: [
  {models: ["image"], schema: {image_count: {type: "number", unit: "count", unitLabel: {en: "image", zh: "张"}}}},
  {models: ["video"], schema: {
    seconds: {type: "number", unit: "second", description: {en: "Duration"}},
    resolution: {enum: ["720P", "1080P"], enumLabels: {"720P": {en: "HD"}}}
  }, examples: [{label: "HD video", facts: {seconds: 5, resolution: "720P"}}]},
  {models: ["empty"], schema: {}}
],`, "")
	registry := NewRegistry()
	plugin, err := registry.Register(source, Options{})
	require.NoError(t, err)

	for _, model := range []string{"image", "IMAGE"} {
		schema, examples := plugin.Meta.UsageForModel(model)
		assert.Equal(t, map[string]UsageFieldSchema{"image_count": {Type: "number", Unit: "count", UnitLabel: LocalizedText{"en": "image", "zh": "张"}}}, schema)
		assert.Nil(t, examples, "profiles must not inherit unrelated default examples")
	}
	for _, model := range []string{"default", "unknown", ""} {
		schema, examples := plugin.Meta.UsageForModel(model)
		assert.Equal(t, plugin.Meta.UsageSchema, schema)
		assert.Equal(t, plugin.Meta.UsageExamples, examples)
	}
	schema, examples := plugin.Meta.UsageForModel("empty")
	assert.Empty(t, schema)
	assert.Nil(t, examples)

	// A channel mapping may send a declared model to an undeclared endpoint ID:
	// the first profiled candidate wins, otherwise the defaults apply.
	schema, examples = plugin.Meta.UsageForModels("ep-endpoint", "image")
	assert.Equal(t, plugin.Meta.UsageProfiles[0].Schema, schema)
	assert.Nil(t, examples)
	schema, _ = plugin.Meta.UsageForModels("video", "image")
	assert.Equal(t, plugin.Meta.UsageProfiles[1].Schema, schema)
	schema, examples = plugin.Meta.UsageForModels("ep-endpoint", "default")
	assert.Equal(t, plugin.Meta.UsageSchema, schema)
	assert.Equal(t, plugin.Meta.UsageExamples, examples)

	snapshot := registry.Snapshot()
	require.Len(t, snapshot.Override, 1)
	profile := &snapshot.Override[0].UsageProfiles[1]
	snapshot.Override[0].UsageProfiles[0].Schema["image_count"].UnitLabel["en"] = "Changed"
	imageSchema, _ := registry.Snapshot().Override[0].UsageForModel("image")
	assert.Equal(t, "image", imageSchema["image_count"].UnitLabel["en"])
	profile.Models[0] = "changed"
	profile.Schema["seconds"].Description["en"] = "Changed"
	profile.Schema["resolution"].Enum[0] = "changed"
	profile.Schema["resolution"].EnumLabels["720P"]["en"] = "Changed"
	profile.Examples[0].Label = "Changed"
	profile.Examples[0].Facts["seconds"] = 99
	delete(profile.Schema, "seconds")

	schema, examples = registry.Snapshot().Override[0].UsageForModel("video")
	assert.Equal(t, "Duration", schema["seconds"].Description["en"])
	assert.Equal(t, []string{"720P", "1080P"}, schema["resolution"].Enum)
	assert.Equal(t, "HD", schema["resolution"].EnumLabels["720P"]["en"])
	require.Len(t, examples, 1)
	assert.Equal(t, "HD video", examples[0].Label)
	assert.EqualValues(t, 5, examples[0].Facts["seconds"])

	legacy, err := CompilePlugin(routingTestPluginSource("legacy-usage", 0, `["image"]`,
		`usageSchema: {seconds: {type: "number", unit: "second"}},`, ""), Options{})
	require.NoError(t, err)
	schema, examples = legacy.Meta.UsageForModel("image")
	assert.Equal(t, legacy.Meta.UsageSchema, schema)
	assert.Nil(t, examples)
}

// TestRegistryChannelModelRouting 验证渠道模型路由限制和空模型列表的管理接口序列化。
func TestRegistryChannelModelRouting(t *testing.T) {
	for _, tc := range []struct {
		name, models, fields, wantError string
	}{
		{"旧插件", `["candidate"]`, `protocols: ["openai_video"],`, ""},
		{"空模型列表", `[]`, `modelRouting: "channel", protocols: ["openai_video"],`, ""},
		{"建议模型列表", `["candidate"]`, `modelRouting: "channel", protocols: ["openai_video"],`, ""},
		{"空的禁用字段", `[]`, `modelRouting: "channel", protocols: [{name: "openai_video"}], channelTypes: [], routes: [], usageProfiles: [], modelAliases: {},`, ""},
		{"旧模式仍要求模型", `[]`, `protocols: ["openai_video"],`, "models must contain at least one model"},
		{"模式类型错误", `[]`, `modelRouting: true, protocols: ["openai_video"],`, "modelRouting must be a string"},
		{"模式不能为空值", `[]`, `modelRouting: null, protocols: ["openai_video"],`, "modelRouting must be a string"},
		{"模式不能为空字符串", `[]`, `modelRouting: "", protocols: ["openai_video"],`, "modelRouting must be channel"},
		{"未知模式", `[]`, `modelRouting: "global", protocols: ["openai_video"],`, "modelRouting must be channel"},
		{"禁止旧渠道类型", `[]`, `modelRouting: "channel", protocols: ["openai_video"], channelTypes: [1],`, "must not declare channelTypes"},
		{"禁止原生路由", `[]`, `modelRouting: "channel", protocols: ["openai_video"], routes: [{method: "POST", path: "/jobs", type: "submit", decode: "create", render: "created"}],`, "must not declare routes"},
		{"允许建议模型计量分组", `["candidate"]`, `modelRouting: "channel", protocols: ["openai_video"], usageProfiles: [{models: ["candidate"], schema: {}}],`, ""},
		{"禁止建议别名", `["candidate"]`, `modelRouting: "channel", protocols: ["openai_video"], modelAliases: {public: "candidate"},`, "must not declare modelAliases"},
		{"必须声明协议", `[]`, `modelRouting: "channel",`, "at least one supported protocol"},
		{"禁止协议模型限定", `["candidate"]`, `modelRouting: "channel", protocols: [{name: "openai_video", models: ["candidate"]}],`, "without protocol models"},
		{"建议模型仍须规范", `[" candidate"]`, `modelRouting: "channel", protocols: ["openai_video"],`, "non-empty canonical names"},
		{"模型不能为null", `null`, `modelRouting: "channel", protocols: ["openai_video"],`, "models must be an array"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := NewRegistry()
			plugin, err := registry.Register(routingTestPluginSource("channel-models", 0, tc.models, tc.fields, routingProtocolExport("openai_video")), Options{})
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			snapshot := registry.Snapshot()
			require.Len(t, snapshot.Override, 1)
			assert.Equal(t, plugin.Meta.ModelRouting, snapshot.Override[0].ModelRouting)
			if tc.models != `[]` {
				return
			}
			require.NotNil(t, snapshot.Override[0].Models)
			encoded, err := common.Marshal(snapshot.Override[0])
			require.NoError(t, err)
			var metadata map[string]any
			require.NoError(t, common.Unmarshal(encoded, &metadata))
			assert.Equal(t, []any{}, metadata["models"])
		})
	}

	source := strings.Replace(routingTestPluginSource("channel-models", 0, `[]`, `modelRouting: "channel", protocols: ["openai_video"],`, routingProtocolExport("openai_video")), "models: [],", "", 1)
	_, err := CompilePlugin(source, Options{})
	require.ErrorContains(t, err, "models is required")

	meta := Meta{APIVersion: 1, Key: "channel-models", Name: "Channel models", Version: "1.0.0", Author: AuthorMeta{Name: "Test"}, FetchMode: "per_task", ModelRouting: "channel", Protocols: []ProtocolClaim{{Name: "openai_video", Models: []string{}}}}
	require.ErrorContains(t, ValidateV1Meta(meta), "without protocol models")
}

func TestRegistryChannelModelRoutingAllowsMultipleProtocols(t *testing.T) {
	source := routingTestPluginSource("channel-multi-protocol", 0, `[]`,
		`modelRouting: "channel", protocols: ["openai_video", {name: "openai_responses", supports: ["sync"]}, {name: "openai_image"}],`,
		`export const protocols = {
		openai_video: {decodeRequest: function(ctx) { return ctx; }, render: function(ctx, task) { return task; }},
		openai_responses: {decodeRequest: function(ctx) { return ctx; }, renderFinal: function(ctx, task) { return task; }},
		openai_image: {decodeRequest: function(ctx) { return ctx; }, render: function(ctx, task) { return task; }}
	};
	 export function listArtifacts() { return []; }
	 export function buildContentRequest() { return {}; }`)
	plugin, err := CompilePlugin(source, Options{})
	require.NoError(t, err)
	assert.Equal(t, []string{"openai_video", "openai_responses", "openai_image"}, []string{plugin.Meta.Protocols[0].Name, plugin.Meta.Protocols[1].Name, plugin.Meta.Protocols[2].Name})
}

// TestRegistryModelDiscovery 校验目录协议及路径边界，防止元信息指定外部地址或夹带凭据。
func TestRegistryModelDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields string
		valid  bool
	}{
		{"legacy", "", true},
		{"openai", `modelDiscovery: {protocol: "openai", path: "/v1/models"},`, true},
		{"gemini", `modelDiscovery: {protocol: "gemini", path: "/v1beta/models"},`, true},
		{"bailian", `modelDiscovery: {protocol: "bailian", path: "/api/v1/models"},`, true},
		{"globalstore", `modelDiscovery: {protocol: "globalstore", path: "/api-reference/model-center"},`, true},
		{"globalstore arbitrary path rejected", `modelDiscovery: {protocol: "globalstore", path: "/models"},`, false},
		{"null", `modelDiscovery: null,`, false},
		{"unknown protocol", `modelDiscovery: {protocol: "unknown", path: "/models"},`, false},
		{"unknown property", `modelDiscovery: {protocol: "openai", path: "/models", key: "value"},`, false},
		{"absolute URL", `modelDiscovery: {protocol: "openai", path: "https://other.example/models"},`, false},
		{"protocol relative URL", `modelDiscovery: {protocol: "openai", path: "//other.example/models"},`, false},
		{"query", `modelDiscovery: {protocol: "openai", path: "/models?key=value"},`, false},
		{"fragment", `modelDiscovery: {protocol: "openai", path: "/models#fragment"},`, false},
		{"parent segment", `modelDiscovery: {protocol: "openai", path: "/v1/../models"},`, false},
		{"encoded parent", `modelDiscovery: {protocol: "openai", path: "/v1/%2e%2e/models"},`, false},
		{"numeric path", `modelDiscovery: {protocol: "openai", path: 1},`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompilePlugin(routingTestPluginSource("discovery", 0, `["model"]`, tc.fields, ""), Options{})
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "modelDiscovery")
			}
		})
	}
}

// TestRegistryModelDiscoveryAliases 目录别名只用于渠道导入，不扩大模型生成权限。
func TestRegistryModelDiscoveryAliases(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"前缀和精确别名", `aliasPrefix: "Yuan-", aliases: {"Yuan-Video": "dynamic-exact-id"}`, true},
		{"仅前缀", `aliasPrefix: "源流-"`, true},
		{"仅别名", `aliases: {"Yuan-Video": "dynamic-exact-id"}`, true},
		{"空别名映射", `aliases: {}`, true},
		{"前缀字节上限", `aliasPrefix: "` + strings.Repeat("a", 50) + `"`, true},
		{"别名字节上限", `aliases: {"` + strings.Repeat("a", 200) + `": "dynamic-id"}`, true},
		{"前缀类型", `aliasPrefix: 1`, false},
		{"前缀空值", `aliasPrefix: null`, false},
		{"前缀空串", `aliasPrefix: ""`, false},
		{"前缀空白", `aliasPrefix: "Yuan -"`, false},
		{"前缀Unicode空白", `aliasPrefix: "Yuan\u00a0-"`, false},
		{"前缀控制字符", `aliasPrefix: "Yuan\u0000-"`, false},
		{"前缀逗号", `aliasPrefix: "Yuan,-"`, false},
		{"前缀超长", `aliasPrefix: "` + strings.Repeat("a", 51) + `"`, false},
		{"前缀按UTF8字节限制", `aliasPrefix: "` + strings.Repeat("源", 17) + `"`, false},
		{"别名类型", `aliases: 1`, false},
		{"别名空值", `aliases: null`, false},
		{"别名数组", `aliases: []`, false},
		{"别名目标类型", `aliases: {"Yuan-Video": 1}`, false},
		{"空别名", `aliases: {"": "dynamic-id"}`, false},
		{"别名前后空白", `aliases: {" Yuan-Video": "dynamic-id"}`, false},
		{"别名逗号", `aliases: {"Yuan,Video": "dynamic-id"}`, false},
		{"别名控制字符", `aliases: {"Yuan\u007fVideo": "dynamic-id"}`, false},
		{"别名超长", `aliases: {"` + strings.Repeat("a", 201) + `": "dynamic-id"}`, false},
		{"别名按UTF8字节限制", `aliases: {"` + strings.Repeat("源", 67) + `": "dynamic-id"}`, false},
		{"目标空串", `aliases: {"Yuan-Video": ""}`, false},
		{"目标全空白", `aliases: {"Yuan-Video": " "}`, false},
		{"目标前后空白", `aliases: {"Yuan-Video": " dynamic-id"}`, false},
		{"目标逗号", `aliases: {"Yuan-Video": "dynamic,id"}`, false},
		{"目标控制字符", `aliases: {"Yuan-Video": "dynamic\n-id"}`, false},
		{"大小写重复别名", `aliases: {"Yuan-Video": "id-one", "yuan-video": "id-two"}`, false},
		{"重复目标", `aliases: {"Yuan-One": "dynamic-id", "Yuan-Two": "dynamic-id"}`, false},
		{"未知属性", `aliasPrefix: "Yuan-", extra: true`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := `modelRouting: "channel", protocols: ["openai_video"], modelDiscovery: {protocol: "openai", path: "/v1/models", ` + tc.fields + `},`
			_, err := CompilePlugin(routingTestPluginSource("discovery-aliases", 0, `[]`, fields, routingProtocolExport("openai_video")), Options{})
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "modelDiscovery")
			}
		})
	}
	for _, fields := range []string{`aliasPrefix: "Yuan-"`, `aliases: {"Yuan-Video": "model"}`, `aliases: {}`} {
		t.Run("非渠道模式禁止"+fields, func(t *testing.T) {
			_, err := CompilePlugin(routingTestPluginSource("discovery-aliases", 0, `["model"]`,
				`modelDiscovery: {protocol: "openai", path: "/v1/models", `+fields+`},`, ""), Options{})
			require.ErrorContains(t, err, "modelDiscovery")
		})
	}

	registry := NewRegistry()
	loaded, err := registry.Register(routingTestPluginSource("discovery-aliases", 0, `["suggested"]`,
		`modelRouting: "channel", protocols: ["openai_video"], modelDiscovery: {protocol: "openai", path: "/v1/models", aliasPrefix: "Yuan-", aliases: {"Yuan-Video": "dynamic-exact-id"}},`,
		routingProtocolExport("openai_video")), Options{})
	require.NoError(t, err)
	encoded, err := common.Marshal(loaded.Meta.ModelDiscovery)
	require.NoError(t, err)
	assert.JSONEq(t, `{"protocol":"openai","path":"/v1/models","aliasPrefix":"Yuan-","aliases":{"Yuan-Video":"dynamic-exact-id"}}`, string(encoded))
	assert.Empty(t, loaded.Meta.ModelAliases, "目录别名不转换为顶层全局别名")
	for _, model := range []string{"suggested", "dynamic-exact-id", "Yuan-Video", "Yuan-dynamic-exact-id"} {
		_, globallyBound := registry.Generation().LookupEndpoint("POST", "/v1/videos", model)
		assert.False(t, globallyBound, model)
	}
	_, channelBound := registry.Generation().LookupPluginEndpoint("POST", "/v1/videos", "discovery-aliases")
	assert.True(t, channelBound)
	assert.Equal(t, "Yuan-", loaded.Meta.ModelDiscovery.AliasPrefix)
	assert.Equal(t, map[string]string{"Yuan-Video": "dynamic-exact-id"}, loaded.Meta.ModelDiscovery.Aliases)
	snapshot := registry.Snapshot()
	require.Len(t, snapshot.Override, 1)
	snapshot.Override[0].ModelDiscovery.AliasPrefix = "Changed-"
	snapshot.Override[0].ModelDiscovery.Aliases["Yuan-Video"] = "changed-id"
	assert.Equal(t, "Yuan-", loaded.Meta.ModelDiscovery.AliasPrefix)
	assert.Equal(t, "dynamic-exact-id", loaded.Meta.ModelDiscovery.Aliases["Yuan-Video"])
	assert.Equal(t, "dynamic-exact-id", registry.Snapshot().Override[0].ModelDiscovery.Aliases["Yuan-Video"])
}

func TestRegistryModelDiscoveryTypesAndPrefixes(t *testing.T) {
	base := `modelRouting: "channel", protocols: ["openai_video"], modelDiscovery: {protocol: "openai", path: "/v1/models", `
	valid := base + `modelTypes: ["image", "video"], typePrefixes: {image: "Example-Image-", video: "Example-Video-"}},`
	plugin, err := CompilePlugin(routingTestPluginSource("discovery-types", 0, `[]`, valid, routingProtocolExport("openai_video")), Options{})
	require.NoError(t, err)
	require.Equal(t, []string{"image", "video"}, plugin.Meta.ModelDiscovery.ModelTypes)
	assert.Equal(t, map[string]string{"image": "Example-Image-", "video": "Example-Video-"}, plugin.Meta.ModelDiscovery.TypePrefixes)

	for _, tc := range []struct {
		name, fields string
	}{
		{"unknown model type", `modelTypes: ["audio"]`},
		{"duplicate model type", `modelTypes: ["image", "image"]`},
		{"empty model types", `modelTypes: []`},
		{"prefix without model types", `typePrefixes: {image: "Image-"}`},
		{"unknown prefix type", `modelTypes: ["image"], typePrefixes: {audio: "Audio-"}`},
		{"empty prefixes", `modelTypes: ["image"], typePrefixes: {}`},
		{"empty prefix", `modelTypes: ["image"], typePrefixes: {image: ""}`},
		{"prefix whitespace", `modelTypes: ["image"], typePrefixes: {image: "Image -"}`},
		{"prefix comma", `modelTypes: ["image"], typePrefixes: {image: "Image-,"}`},
		{"duplicate prefixes", `modelTypes: ["image", "video"], typePrefixes: {image: "Media-", video: "Media-"}`},
		{"overlapping prefixes", `modelTypes: ["image", "video"], typePrefixes: {image: "Media-", video: "Media-Video-"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := CompilePlugin(routingTestPluginSource("discovery-types", 0, `[]`, base+tc.fields+`},`, routingProtocolExport("openai_video")), Options{})
			require.ErrorContains(t, err, "modelDiscovery")
		})
	}

	registry := NewRegistry()
	loaded, err := registry.Register(routingTestPluginSource("discovery-types-snapshot", 0, `[]`, valid, routingProtocolExport("openai_video")), Options{})
	require.NoError(t, err)
	snapshot := registry.Snapshot()
	snapshot.Override[0].ModelDiscovery.ModelTypes[0] = "video"
	snapshot.Override[0].ModelDiscovery.TypePrefixes["image"] = "changed-"
	assert.Equal(t, []string{"image", "video"}, loaded.Meta.ModelDiscovery.ModelTypes)
	assert.Equal(t, "Example-Image-", loaded.Meta.ModelDiscovery.TypePrefixes["image"])
}

// TestRegistryModelMediaTypes 仅允许为已声明的精确模型补充兼容媒体类型。
func TestRegistryModelMediaTypes(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		valid       bool
	}{
		{"旧插件", "", true},
		{"空对象", `modelMediaTypes: {},`, true},
		{"图片和视频", `modelMediaTypes: {"Image-ID": "image", "Video-ID": "video"},`, true},
		{"空值", `modelMediaTypes: null,`, false},
		{"数组", `modelMediaTypes: [],`, false},
		{"字符串", `modelMediaTypes: "image",`, false},
		{"非字符串类型", `modelMediaTypes: {"Image-ID": 1},`, false},
		{"未声明模型", `modelMediaTypes: {"Future-ID": "image"},`, false},
		{"模型大小写不一致", `modelMediaTypes: {"image-id": "image"},`, false},
		{"未知媒体类型", `modelMediaTypes: {"Image-ID": "audio"},`, false},
		{"媒体类型大小写", `modelMediaTypes: {"Image-ID": "Image"},`, false},
		{"空媒体类型", `modelMediaTypes: {"Image-ID": ""},`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded, err := CompilePlugin(routingTestPluginSource("media-types", 0, `["Image-ID", "Video-ID"]`, tc.field, ""), Options{})
			if !tc.valid {
				require.ErrorContains(t, err, "modelMediaTypes")
				return
			}
			require.NoError(t, err)
			if tc.name == "图片和视频" {
				assert.Equal(t, map[string]string{"Image-ID": "image", "Video-ID": "video"}, loaded.Meta.ModelMediaTypes)
			}
		})
	}

	registry := NewRegistry()
	loaded, err := registry.Register(routingTestPluginSource("media-types-snapshot", 0, `["Image-ID"]`, `modelMediaTypes: {"Image-ID": "image"},`, ""), Options{})
	require.NoError(t, err)
	snapshot := registry.Snapshot()
	snapshot.Override[0].ModelMediaTypes["Image-ID"] = "video"
	snapshot.Override[0].ModelMediaTypes["Future-ID"] = "image"
	want := map[string]string{"Image-ID": "image"}
	assert.Equal(t, want, loaded.Meta.ModelMediaTypes)
	assert.Equal(t, want, registry.Snapshot().Override[0].ModelMediaTypes)
}

// TestRegistryModelAliases 验证别名只指向已适配模型，拒绝歧义、链式和非法映射。
func TestRegistryModelAliases(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		valid       bool
	}{
		{"旧插件", "", true},
		{"建议别名", `modelAliases: {"Yuan-Video":"model"},`, true},
		{"空对象", `modelAliases: {},`, true},
		{"空值", `modelAliases: null,`, false},
		{"数组", `modelAliases: [],`, false},
		{"非字符串目标", `modelAliases: {"Yuan-Video":1},`, false},
		{"目标未适配", `modelAliases: {"Yuan-Video":"unadapted"},`, false},
		{"目标大小写不一致", `modelAliases: {"Yuan-Video":"MODEL"},`, false},
		{"空别名", `modelAliases: {"":"model"},`, false},
		{"别名前后空白", `modelAliases: {" Yuan-Video":"model"},`, false},
		{"列表分隔符", `modelAliases: {"Yuan,Video":"model"},`, false},
		{"别名大小写碰撞", `modelAliases: {"Yuan-Video":"model","yuan-video":"model"},`, false},
		{"控制字符", `modelAliases: {"Yuan\nVideo":"model"},`, false},
		{"别名碰撞上游", `modelAliases: {"MODEL":"model"},`, false},
		{"同目标多别名", `modelAliases: {"Yuan-One":"model","Yuan-Two":"model"},`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded, err := CompilePlugin(routingTestPluginSource("aliases", 0, `["model"]`, tc.field, ""), Options{})
			if !tc.valid {
				require.ErrorContains(t, err, "modelAliases")
				return
			}
			require.NoError(t, err)
			if tc.name == "建议别名" {
				assert.Equal(t, map[string]string{"Yuan-Video": "model"}, loaded.Meta.ModelAliases)
			}
		})
	}
}

func TestRegistryUsageProfilesByModelType(t *testing.T) {
	source := routingTestPluginSource("usage-types", 0, `["specific"]`, `
modelRouting: "channel", protocols: ["openai_video"],
usageSchema: {requests: {type: "number", unit: "count"}},
usageExamples: [{label: "default", facts: {requests: 1}}],
usageProfiles: [
  {modelTypes: ["image"], schema: {images: {type: "number", unit: "count", unitLabel: {en: "image", zh: "张"}}}},
  {models: ["specific"], schema: {tokens: {type: "number", unit: "token"}}, examples: [{label: "specific", facts: {tokens: 10}}]},
  {models: [], modelTypes: ["video"], schema: {seconds: {type: "number", unit: "second"}}, examples: [{label: "video", facts: {seconds: 5}}]}
],`, routingProtocolExport("openai_video"))
	registry := NewRegistry()
	plugin, err := registry.Register(source, Options{})
	require.NoError(t, err)
	for _, tc := range []struct {
		name, model, modelType, field, example string
	}{
		{"declared model wins over earlier type profile", "SPECIFIC", "image", "tokens", "specific"},
		{"declared model without type", "specific", "", "tokens", "specific"},
		{"dynamic image", "future-image", "image", "images", ""},
		{"dynamic video", "future-video", "video", "seconds", "video"},
		{"type not inferred from name", "image-future", "", "requests", "default"},
		{"unsupported type", "future-audio", "audio", "requests", "default"},
		{"type must be explicit and canonical", "future-image", "IMAGE", "requests", "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, examples := plugin.Meta.UsageForModelType(tc.model, tc.modelType)
			require.Len(t, schema, 1)
			assert.Contains(t, schema, tc.field)
			if tc.example == "" {
				assert.Empty(t, examples, "type profiles must not inherit default examples")
			} else {
				require.Len(t, examples, 1)
				assert.Equal(t, tc.example, examples[0].Label)
			}
		})
	}

	legacySchema, legacyExamples := plugin.Meta.UsageForModel("future-image")
	assert.Equal(t, plugin.Meta.UsageSchema, legacySchema, "the existing method must not apply type profiles")
	assert.Equal(t, plugin.Meta.UsageExamples, legacyExamples)
	withoutChannel := plugin.Meta
	withoutChannel.ModelRouting = ""
	schema, _ := withoutChannel.UsageForModelType("future-image", "image")
	assert.Equal(t, withoutChannel.UsageSchema, schema, "type fallback is channel-only")

	snapshot := registry.Snapshot()
	require.Len(t, snapshot.Override, 1)
	snapshot.Override[0].UsageProfiles[0].ModelTypes[0] = "video"
	snapshot.Override[0].UsageProfiles[0].Schema["images"].UnitLabel["zh"] = "changed"
	schema, _ = registry.Snapshot().Override[0].UsageForModelType("future-image", "image")
	require.Contains(t, schema, "images", "snapshot model type mutations must not change the registry")
	assert.Equal(t, "张", schema["images"].UnitLabel["zh"])
}

func TestRegistryUsageProfilesByModelContains(t *testing.T) {
	source := routingTestPluginSource("usage-contains", 0, `["SD2.5-H3"]`, `
modelRouting: "channel", protocols: ["openai_video"],
usageSchema: {requests: {type: "number", unit: "count"}},
usageExamples: [{label: "default", facts: {requests: 1}}],
usageProfiles: [
  {modelContains: ["minimax-h3", "h3"], schema: {h3_units: {type: "number", unit: "count"}}},
  {modelContains: ["sd2.5"], schema: {sd_units: {type: "number", unit: "second"}}},
  {models: ["SD2.5-H3"], schema: {exact_units: {type: "number", unit: "count"}}},
  {modelTypes: ["video"], schema: {video_units: {type: "number", unit: "second"}}}
],`, routingProtocolExport("openai_video"))
	registry := NewRegistry()
	plugin, err := registry.Register(source, Options{})
	require.NoError(t, err)
	for _, tc := range []struct {
		name, model, modelType, field string
	}{
		{"H3 matches both patterns in one profile", "MiniMax-H3", "", "h3_units"},
		{"punctuation-equivalent model", "even--sd2,5-pro", "", "sd_units"},
		{"exact model wins over ambiguous patterns", "sd2.5-h3", "video", "exact_units"},
		{"distinct pattern profiles are ambiguous", "sd2,5-h3-pro", "video", "requests"},
		{"type fallback follows patterns", "future-video", "video", "video_units"},
		{"unknown model uses defaults", "future-video", "", "requests"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, _ := plugin.Meta.UsageForModelType(tc.model, tc.modelType)
			require.Len(t, schema, 1)
			assert.Contains(t, schema, tc.field)
		})
	}

	schema, _ := plugin.Meta.UsageForModels("upstream-h3", "client-sd2.5")
	assert.Equal(t, plugin.Meta.UsageSchema, schema, "conflicting candidates must use defaults")
	schema, _ = plugin.Meta.UsageForModels("upstream-h3", "client-h3")
	assert.Contains(t, schema, "h3_units", "multiple hits on one profile remain unambiguous")
	schema, _ = plugin.Meta.UsageForModels("upstream-h3", "SD2.5-H3")
	assert.Contains(t, schema, "exact_units", "exact client model takes precedence over pattern upstream model")

	snapshot := registry.Snapshot()
	require.Len(t, snapshot.Override, 1)
	snapshot.Override[0].UsageProfiles[0].ModelContains[0] = "changed"
	snapshot.Override[0].UsageProfiles[0].ModelContains[1] = "changed-too"
	schema, _ = registry.Snapshot().Override[0].UsageForModel("MiniMax-H3")
	assert.Contains(t, schema, "h3_units", "snapshot pattern mutations must not change the registry")
}

func TestRegistryRejectsInvalidUsageProfileModelContains(t *testing.T) {
	for _, tc := range []struct {
		name, routing, profiles, errorText string
	}{
		{"nonchannel", "", `[{models:["known"], modelContains:["h3"], schema:{}}]`, "requires modelRouting channel"},
		{"nonchannel empty pattern list", "", `[{models:["known"], modelContains:[], schema:{}}]`, "modelContains must contain at least one pattern"},
		{"channel empty pattern list with model", "channel", `[{models:["known"], modelContains:[], schema:{}}]`, "modelContains must contain at least one pattern"},
		{"null pattern list", "channel", `[{modelContains:null, schema:{}}]`, "modelContains must be an array of strings"},
		{"nonarray pattern list", "channel", `[{modelContains:"h3", schema:{}}]`, "modelContains must be an array of strings"},
		{"nonstring pattern", "channel", `[{modelContains:[1], schema:{}}]`, "modelContains must be an array of strings"},
		{"empty selectors", "channel", `[{models:[], modelContains:[], modelTypes:[], schema:{}}]`, "at least one model"},
		{"empty pattern", "channel", `[{modelContains:[""], schema:{}}]`, "non-empty canonical"},
		{"outer whitespace", "channel", `[{modelContains:[" h3"], schema:{}}]`, "non-empty canonical"},
		{"inner whitespace", "channel", `[{modelContains:["h 3"], schema:{}}]`, "whitespace or control"},
		{"pure punctuation", "channel", `[{modelContains:[".,-_"], schema:{}}]`, "letter or digit"},
		{"duplicate normalized patterns", "channel", `[{modelContains:["SD2.5","sd2,5"], schema:{}}]`, "duplicated"},
		{"duplicate across profiles", "channel", `[{modelContains:["sd2.5"], schema:{}}, {modelContains:["SD2,5"], schema:{}}]`, "duplicated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := `protocols:["openai_video"], usageProfiles:` + tc.profiles + `,`
			if tc.routing != "" {
				fields = `modelRouting:"` + tc.routing + `",` + fields
			}
			_, err := CompilePlugin(routingTestPluginSource("invalid-contains", 0, `["known"]`, fields, routingProtocolExport("openai_video")), Options{})
			require.ErrorContains(t, err, tc.errorText)
		})
	}
}

func TestRegistryRejectsInvalidUsageProfileModelTypes(t *testing.T) {
	for _, tc := range []struct {
		name, routing, profiles, errorText string
	}{
		{"nonchannel", "", `[{models:["known"], modelTypes:["image"], schema:{}}]`, "require modelRouting channel"},
		{"nonchannel empty type list", "", `[{models:["known"], modelTypes:[], schema:{}}]`, "require modelRouting channel"},
		{"null type list", "channel", `[{modelTypes:null, schema:{}}]`, "modelTypes must be an array of strings"},
		{"nonarray type list", "channel", `[{modelTypes:"image", schema:{}}]`, "modelTypes must be an array of strings"},
		{"nonstring type", "channel", `[{modelTypes:[1], schema:{}}]`, "modelTypes must be an array of strings"},
		{"empty selectors", "channel", `[{models:[], modelTypes:[], schema:{}}]`, "at least one model or model type"},
		{"unsupported type", "channel", `[{modelTypes:["audio"], schema:{}}]`, "only image and video"},
		{"noncanonical type", "channel", `[{modelTypes:["Image"], schema:{}}]`, "only image and video"},
		{"duplicate type", "channel", `[{modelTypes:["image","image"], schema:{}}]`, "multiple profiles or is repeated"},
		{"overlapping types", "channel", `[{modelTypes:["image"], schema:{}}, {modelTypes:["image"], schema:{}}]`, "multiple profiles or is repeated"},
		{"type profile needs schema", "channel", `[{modelTypes:["image"]}]`, "must be an object"},
		{"type tokens need own examples", "channel", `[{modelTypes:["image"], schema:{tokens:{type:"number", unit:"token"}}}]`, "usageExamples is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := `protocols:["openai_video"], usageProfiles:` + tc.profiles + `,`
			if tc.routing != "" {
				fields = `modelRouting:"` + tc.routing + `",` + fields
			}
			_, err := CompilePlugin(routingTestPluginSource("invalid-usage-types", 0, `["known"]`, fields, routingProtocolExport("openai_video")), Options{})
			require.ErrorContains(t, err, tc.errorText)
		})
	}
}
