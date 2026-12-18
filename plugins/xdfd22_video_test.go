package plugins_test

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const xdfd22BaseURL = "https://xdfd22.top"

func loadXDFD22VideoPlugin(t *testing.T) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source("xdfd22-video")
	require.NoError(t, err)
	plugin, err := jsplugin.NewRegistry().RegisterFactory(source, jsplugin.Options{Key: "xdfd22-video"})
	require.NoError(t, err)
	return plugin
}

func xdfd22CallObject(t *testing.T, plugin *jsplugin.LoadedPlugin, name string, args ...any) map[string]any {
	t.Helper()
	value, err := plugin.Engine.Call(t.Context(), name, args...)
	require.NoError(t, err)
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, common.Unmarshal(encoded, &out))
	return out
}

func TestXDFD22VideoPluginUnifiedSchemaAndBilling(t *testing.T) {
	plugin := loadXDFD22VideoPlugin(t)
	assert.Equal(t, "1.1.1", plugin.Meta.Version)
	assert.Equal(t, []string{"xdfd22.top:443", "video.xdfd22.top:443"}, plugin.Meta.AllowedHosts)
	assert.NoError(t, jsplugin.ValidateRequestURL(
		"https://video.xdfd22.top/v1/tasks/task_vq_1/artifacts/video/content?ticket=abc",
		xdfd22BaseURL,
		plugin.Meta.AllowedHosts,
	))
	assert.Equal(t, "channel", plugin.Meta.ModelRouting)
	assert.Equal(t, "Video generation unit price", plugin.Meta.UsageSchema["count"].Description["en"])
	assert.Equal(t, "视频生成单价", plugin.Meta.UsageSchema["seconds"].Description["zh"])
	assert.Equal(t, "条", plugin.Meta.UsageSchema["count"].UnitLabel["zh"])
	assert.Equal(t, []string{"480P", "720P", "768P", "1080P", "2K", "4K"}, plugin.Meta.UsageSchema["resolution"].Enum)
	assert.Equal(t, "Input image unit price", plugin.Meta.UsageSchema["input_images"].Description["en"])
	assert.Equal(t, "Input video unit price", plugin.Meta.UsageSchema["input_videos"].Description["en"])
	assert.Equal(t, "second", plugin.Meta.UsageSchema["input_video_seconds"].Unit)
	assert.Equal(t, "Input audio unit price", plugin.Meta.UsageSchema["input_audios"].Description["en"])
	_, hasLegacyResolution := plugin.Meta.UsageSchema["video_resolution"]
	assert.False(t, hasLegacyResolution)

	require.Len(t, plugin.Meta.UsageExamples, 6)
	for _, example := range plugin.Meta.UsageExamples {
		assert.Len(t, example.Facts, len(plugin.Meta.UsageSchema))
	}

	submit := xdfd22CallObject(t, plugin, "buildSubmitRequest", map[string]any{
		"model":        "LL- 2.5 满参（满血）",
		"upstreamModel": "LL- 2.5 满参（满血）",
		"baseUrl":      xdfd22BaseURL,
		"apiKey":       "fixture-only",
		"publicTaskId": "pub-xdfd-1",
		"requestBody": map[string]any{
			"model":      "LL- 2.5 满参（满血）",
			"prompt":     "a cinematic shot",
			"resolution": "2k",
			"seconds":    10,
			"images":     []string{"https://cdn.example/1.png", "https://cdn.example/2.png"},
		},
	})
	body := submit["body"].(map[string]any)
	assert.Equal(t, "2k", body["resolution"])

	usage := xdfd22CallObject(t, plugin, "extractUsage", map[string]any{
		"model":        "LL- 2.5 满参（满血）",
		"upstreamModel": "LL- 2.5 满参（满血）",
		"requestBody": map[string]any{
			"model":      "LL- 2.5 满参（满血）",
			"prompt":     "a cinematic shot",
			"resolution": "2k",
			"seconds":    10,
			"images":     []string{"https://cdn.example/1.png", "https://cdn.example/2.png"},
		},
	})
	assert.Equal(t, float64(1), usage["count"])
	assert.Equal(t, float64(10), usage["seconds"])
	assert.Equal(t, "2K", usage["resolution"])
	assert.Equal(t, float64(2), usage["input_images"])
	assert.Equal(t, float64(0), usage["input_videos"])
	assert.Equal(t, float64(0), usage["input_audios"])
	assert.Equal(t, float64(0), usage["input_video_seconds"])
}
