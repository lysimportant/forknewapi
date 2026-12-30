package plugins_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
)

func loadTaskPluginByKey(t *testing.T, key string) *jsplugin.LoadedPlugin {
	t.Helper()
	source, err := plugins.Source(key)
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{Key: key})
	require.NoError(t, err)
	return plugin
}

func TestThirdPartyVideoPluginsFloorCompletedSecondsAtSubmittedDuration(t *testing.T) {
	cases := []struct {
		name           string
		key            string
		model          string
		submitBody     map[string]any
		submitResp     map[string]any
		completeBody   map[string]any
		wantMinSeconds float64
	}{
		{
			name:           "klong-video-partner",
			key:            "klong-video-partner",
			model:          "muse-video",
			submitBody:     map[string]any{"model": "muse-video", "prompt": "p", "seconds": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "task_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "task_1", "status": "completed", "seconds": "4", "usage": map[string]any{"seconds": 4, "state": "final"}},
			wantMinSeconds: 15,
		},
		{
			name:           "xiaoxiao-video",
			key:            "xiaoxiao-video",
			model:          "seedance-2.5",
			submitBody:     map[string]any{"model": "seedance-2.5", "prompt": "p", "seconds": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "xx_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "xx_1", "status": "completed", "seconds": 4, "usage": map[string]any{"seconds": 4}},
			wantMinSeconds: 15,
		},
		{
			name:           "ailingg-video",
			key:            "ailingg-video",
			model:          "Seedance 2.6",
			submitBody:     map[string]any{"model": "Seedance 2.6", "prompt": "p", "seconds": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"data": map[string]any{"task_id": "ag_1", "status": "queued"}}},
			completeBody:   map[string]any{"data": map[string]any{"task_id": "ag_1", "status": "completed", "seconds": 4, "usage": map[string]any{"seconds": 4}}},
			wantMinSeconds: 15,
		},
		{
			name:           "yuanliu",
			key:            "yuanliu",
			model:          "Yuan-Seedance-2.5-LJ-Full",
			submitBody:     map[string]any{"model": "Yuan-Seedance-2.5-LJ-Full", "prompt": "p", "seconds": 10, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "yl_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "yl_1", "status": "completed", "seconds": 5, "resolution": "720p"},
			wantMinSeconds: 10,
		},
		{
			name:           "manju",
			key:            "manju",
			model:          "seedance-2.5-official",
			submitBody:     map[string]any{"model": "seedance-2.5-official", "prompt": "p", "seconds": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mj_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "mj_1", "status": "completed", "seconds": 4, "usage": map[string]any{"seconds": 4}},
			wantMinSeconds: 15,
		},
		{
			name:           "pro666-video",
			key:            "pro666-video",
			model:          "sd2.5-720p-3",
			submitBody:     map[string]any{"model": "sd2.5-720p-3", "prompt": "p", "duration": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "p6_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "p6_1", "status": "completed", "duration": 4, "resolution": "720p"},
			wantMinSeconds: 15,
		},
		{
			name:           "zhiyingai-video",
			key:            "zhiyingai-video",
			model:          "seedance2.5-720",
			submitBody:     map[string]any{"model": "seedance2.5-720", "prompt": "p", "duration": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "zy_1"}},
			completeBody:   map[string]any{"id": "zy_1", "status": "completed", "duration": 4, "resolution": "720p"},
			wantMinSeconds: 15,
		},
		{
			name:           "megaviews-video",
			key:            "megaviews-video",
			model:          "T4-seedance-2.5",
			submitBody:     map[string]any{"model": "T4-seedance-2.5", "prompt": "p", "seconds": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mv_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "mv_1", "status": "completed", "generated_seconds": 4, "billing_seconds": 4},
			wantMinSeconds: 15,
		},
		{
			name:           "grok-video",
			key:            "grok-video",
			model:          "grok-imagine-video-1.5",
			submitBody:     map[string]any{"model": "grok-imagine-video-1.5", "prompt": "p", "seconds": 12, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "gk_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "gk_1", "status": "completed", "seconds": 4},
			wantMinSeconds: 12,
		},
		{
			name:           "minimax-h3-video",
			key:            "minimax-h3-video",
			model:          "minimax-h3",
			submitBody:     map[string]any{"model": "minimax-h3", "prompt": "p", "seconds": 12, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mh_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "mh_1", "status": "completed", "seconds": 4},
			wantMinSeconds: 12,
		},
		{
			name:           "metaso-h3-video",
			key:            "metaso-h3-video",
			model:          "mt-h3",
			submitBody:     map[string]any{"model": "mt-h3", "prompt": "p", "duration": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"task_id": "ms_1"}},
			completeBody:   map[string]any{"task": map[string]any{"task_id": "ms_1", "status": "completed", "duration": 5, "resolution": "720p", "usage": map[string]any{"output_seconds": 5}}},
			wantMinSeconds: 15,
		},
		{
			name:           "image2pro-video",
			key:            "image2pro-video",
			model:          "无限制-MAX-Video",
			submitBody:     map[string]any{"model": "无限制-MAX-Video", "prompt": "p", "duration": 12, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "0123456789abcdef", "status": "queued"}},
			completeBody:   map[string]any{"id": "0123456789abcdef", "status": "completed", "duration": 4},
			wantMinSeconds: 12,
		},
		{
			name:           "moon concrete duration",
			key:            "moon",
			model:          "seedance-2-5-official",
			submitBody:     map[string]any{"model": "seedance-2-5-official", "prompt": "p", "duration": 15, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mn_1", "status": "queued"}},
			completeBody:   map[string]any{"id": "mn_1", "status": "completed", "seconds": 4},
			wantMinSeconds: 15,
		},
		{
			name:           "moon auto_duration allows lower settlement",
			key:            "moon",
			model:          "seedance-2-5-official",
			submitBody:     map[string]any{"model": "seedance-2-5-official", "prompt": "p", "auto_duration": true, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mn_auto", "status": "queued"}},
			completeBody:   map[string]any{"id": "mn_auto", "status": "completed", "seconds": 5},
			wantMinSeconds: 5,
		},
		{
			name:           "moon duration sentinel allows lower settlement",
			key:            "moon",
			model:          "seedance-2-5-official",
			submitBody:     map[string]any{"model": "seedance-2-5-official", "prompt": "p", "duration": -1, "resolution": "720p"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mn_auto", "status": "queued"}},
			completeBody:   map[string]any{"id": "mn_auto", "status": "completed", "seconds": 5},
			wantMinSeconds: 5,
		},
		{
			name:           "moon H3 fixed duration floors a shorter measurement",
			key:            "moon",
			model:          "minimax-h3",
			submitBody:     map[string]any{"model": "minimax-h3", "prompt": "p", "seconds": 15, "workflow_id": "text-to-video", "size": "1376x768"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mn_h3", "status": "queued"}},
			completeBody:   map[string]any{"id": "mn_h3", "status": "completed", "billing": map[string]any{"seconds": 4, "resolution": "768p"}},
			wantMinSeconds: 15,
		},
		{
			name:           "moon H3 fixed duration keeps a longer measurement",
			key:            "moon",
			model:          "minimax-h3",
			submitBody:     map[string]any{"model": "minimax-h3", "prompt": "p", "seconds": 8, "workflow_id": "text-to-video", "size": "1376x768"},
			submitResp:     map[string]any{"statusCode": 200, "body": map[string]any{"id": "mn_h3", "status": "queued"}},
			completeBody:   map[string]any{"id": "mn_h3", "status": "completed", "billing": map[string]any{"seconds": 12, "resolution": "768p"}},
			wantMinSeconds: 12,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plugin := loadTaskPluginByKey(t, tc.key)
			ctx := map[string]any{
				"model":         tc.model,
				"upstreamModel": tc.model,
				"requestBody":   tc.submitBody,
			}
			submitRaw, err := plugin.Engine.Call(t.Context(), "parseSubmitResponse", ctx, tc.submitResp)
			require.NoError(t, err)
			submit, ok := submitRaw.(map[string]any)
			require.True(t, ok, "parseSubmitResponse must return object for %s", tc.key)

			task := map[string]any{
				"model":         tc.model,
				"upstreamModel": tc.model,
				"state":         submit["state"],
			}
			settledRaw, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete", task, map[string]any{"status": "SUCCESS"}, tc.completeBody)
			require.NoError(t, err)
			settled, ok := settledRaw.(map[string]any)
			require.True(t, ok, "extractUsageOnComplete must return object for %s", tc.key)
			assert.EqualValues(t, tc.wantMinSeconds, settled["seconds"])

			failed, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete", task, map[string]any{"status": "FAILURE"}, tc.completeBody)
			require.NoError(t, err)
			assert.Empty(t, failed, "a failed task does not report final usage")
		})
	}
}

func TestPro666ImmediateCompletionRendersMeasuredDurationAndSettlesSubmittedFloor(t *testing.T) {
	plugin := loadTaskPluginByKey(t, "pro666-video")
	const model = "sd2.5-720p-3"
	ctx := map[string]any{
		"model":         model,
		"upstreamModel": model,
		"requestBody":   map[string]any{"model": model, "prompt": "p", "duration": 15, "resolution": "720p"},
	}
	var submit map[string]any
	err := plugin.Engine.CallInto(t.Context(), &submit, "parseSubmitResponse", ctx, map[string]any{
		"statusCode": 200,
		"body":       map[string]any{"id": "p6_1", "status": "completed", "duration": 4, "resolution": "720p"},
	})
	require.NoError(t, err)
	result, ok := submit["immediate"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "SUCCESS", result["status"])

	var settled map[string]any
	err = plugin.Engine.CallInto(t.Context(), &settled, "extractUsageOnComplete",
		map[string]any{"state": submit["state"]}, result, submit["taskData"])
	require.NoError(t, err)
	assert.EqualValues(t, 15, settled["seconds"])

	var rendered map[string]any
	err = plugin.Engine.CallPathInto(t.Context(), &rendered, "protocols", []string{"openai_video", "render"},
		map[string]any{}, map[string]any{"task_id": "public_id", "status": "SUCCESS", "data": submit["taskData"]})
	require.NoError(t, err)
	assert.Equal(t, "4", rendered["seconds"])
}
