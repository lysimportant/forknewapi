package plugins_test

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadKlongPartnerPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("klong-video-partner")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "klong-video-partner"})
	require.NoError(t, err)
	return plugin
}

func klongCallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, common.Unmarshal(encoded, &out))
	return out
}

func TestKlongPartnerPluginUnifiedSchemaAndBilling(t *testing.T) {
	plugin := loadKlongPartnerPlugin(t)
	assert.Equal(t, []string{"480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	assert.Equal(t, "条", plugin.Meta.UsageSchema["count"].UnitLabel["zh"])
	assert.Equal(t, "张", plugin.Meta.UsageSchema["input_images"].UnitLabel["zh"])
	assert.Equal(t, "段", plugin.Meta.UsageSchema["input_videos"].UnitLabel["zh"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["input_video_seconds"].Unit)
	assert.Equal(t, "段", plugin.Meta.UsageSchema["input_audios"].UnitLabel["zh"])
	assert.Empty(t, plugin.Meta.UsageProfiles)

	require.Len(t, plugin.Meta.UsageExamples, 6)
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, len(plugin.Meta.UsageSchema))
	}

	reqBody := map[string]any{
		"model":            "happywan-fixed",
		"prompt":           "a dog running",
		"resolution":       "1080p",
		"seconds":          8,
		"reference_images": []string{"https://cdn.example/a.png"},
		"reference_videos": []string{"https://cdn.example/b.mp4"},
	}

	usage := klongCallObject(t, plugin, "extractUsage", map[string]any{
		"model":         "happywan-fixed",
		"upstreamModel": "happywan-fixed",
		"requestBody":   reqBody,
	})
	assert.Equal(t, float64(1), usage["count"])
	assert.Equal(t, float64(8), usage["seconds"])
	assert.Equal(t, "1080P", usage["resolution"])
	assert.Equal(t, float64(1), usage["input_images"])
	assert.Equal(t, float64(1), usage["input_videos"])
	assert.Equal(t, float64(0), usage["input_video_seconds"])
	assert.Equal(t, float64(0), usage["input_audios"])

	submitted := klongCallObject(t, plugin, "parseSubmitResponse",
		map[string]any{
			"model":         "happywan-fixed",
			"upstreamModel": "happywan-fixed",
			"requestBody":   reqBody,
		},
		map[string]any{
			"statusCode": 200,
			"body":       map[string]any{"id": "task-kl-1", "status": "queued"},
		},
	)
	completed := klongCallObject(t, plugin, "extractUsageOnComplete",
		map[string]any{"state": submitted["state"]},
		map[string]any{"status": "SUCCESS"},
		map[string]any{"id": "task-kl-1", "status": "completed", "usage": map[string]any{"state": "final", "seconds": 8, "reference_video_seconds": 6.4}},
	)
	assert.Equal(t, float64(1), completed["count"])
	assert.Equal(t, float64(8), completed["seconds"])
	assert.Equal(t, "1080P", completed["resolution"])
	assert.Equal(t, float64(1), completed["input_images"])
	assert.Equal(t, float64(1), completed["input_videos"])
	assert.Equal(t, float64(6), completed["input_video_seconds"])
	assert.Equal(t, float64(0), completed["input_audios"])
}
