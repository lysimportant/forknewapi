package plugins_test

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMoonAdditionalModelsContracts 在本地 JS 运行时校验新增模型的路由、请求与用量，不调用 Moon 上游。
func TestMoonAdditionalModelsContracts(t *testing.T) {
	source, err := plugins.Source("moon")
	require.NoError(t, err)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.RegisterFactory(source, jsplugin.Options{})
	require.NoError(t, err)

	callObject := func(t *testing.T, hook string, args ...any) map[string]any {
		t.Helper()
		value, callErr := plugin.Engine.Call(t.Context(), hook, args...)
		require.NoError(t, callErr)
		encoded, marshalErr := common.Marshal(value)
		require.NoError(t, marshalErr)
		var result map[string]any
		require.NoError(t, common.Unmarshal(encoded, &result))
		return result
	}
	submit := func(t *testing.T, model string, body map[string]any) map[string]any {
		t.Helper()
		return callObject(t, "buildSubmitRequest", map[string]any{
			"baseUrl": "https://moon.example/proxy/v1/", "apiKey": "fixture", "publicTaskId": "task-additional",
			"model": "local-alias", "upstreamModel": model, "requestBody": body,
		})
	}

	models := []struct {
		id, billing, resolution string
		seconds                 int
	}{
		{"seedance-2-5-official", "token", "1080p", 30},
		{"seedance2.0-9-3-3-PT", "second", "480p", 15},
		{"seedance2.5-30-10-10-PT", "second", "720p", 30},
		{"seedance2.0-fast-PT", "second", "720p", 15},
		{"sd2mini", "count", "480p", 15},
		{"sd2-930-face", "count", "720p", 30},
		{"sd2.5-30-10-face", "count", "720p", 30},
		{"sd2-930-fast", "second", "720p", 15},
		{"sd2.5-30-10-10-480", "second", "480p", 30},
		{"sd2.5-30-10-10", "second", "720p", 30},
		{"sd2-930-no-face", "count", "720p", 15},
		{"sd2.5-30-10-10-per-request", "count", "720p", 30},
	}
	t.Run("十二个已知ID沿用Moon计费且不注册全局路由", func(t *testing.T) {
		require.Len(t, models, 12)
		require.NotNil(t, plugin.Meta.ModelDiscovery)
		assert.Equal(t, "/v1/models", plugin.Meta.ModelDiscovery.Path)
		for _, tc := range models {
			t.Run(tc.id, func(t *testing.T) {
				_, found := registry.Generation().CanonicalModel(tc.id)
				assert.False(t, found)
				for _, path := range []string{"/v1/videos", "/v1/responses"} {
					assert.Empty(t, registry.Generation().LookupEndpointCandidates("POST", path, tc.id))
				}
				schema, _ := plugin.Meta.UsageForModel(tc.id)
				require.Contains(t, schema, "resolution")
				assert.Equal(t, []string{"360P", "480P", "720P", "768P", "1080P", "2K", "4K"}, schema["resolution"].Enum)
				assert.Equal(t, "count", schema["count"].Unit)
				assert.Equal(t, "second", schema["seconds"].Unit)
				for _, field := range []string{"input_images", "input_videos", "input_audios"} {
					assert.Equal(t, "count", schema[field].Unit)
					assert.NotEmpty(t, schema[field].Description["en"])
					assert.NotEmpty(t, schema[field].Description["zh"])
				}
				assert.Equal(t, "second", schema["input_video_seconds"].Unit)
			})
		}
	})

	t.Run("新模型按渠道映射或原样发送且保留计费身份", func(t *testing.T) {
		for _, protocol := range []string{"openai_video", "openai_responses"} {
			for _, tc := range []struct{ client, mapped, want string }{
				{"Future-MiXeD", "", "Future-MiXeD"},
				{"Video-Alias", "UpStream-MiX-v2", "UpStream-MiX-v2"},
				{"seedance2.0-fast-pt", "", "seedance2.0-fast-pt"},
			} {
				t.Run(protocol+"/"+tc.client, func(t *testing.T) {
					body := map[string]any{"model": tc.client, "seconds": 18, "resolution": "768P"}
					if protocol == "openai_video" {
						body["prompt"] = "ocean"
					} else {
						body["input"] = "ocean"
					}
					ctx := map[string]any{"model": tc.client, "body": map[string]any{"kind": "json", "value": body}}
					if tc.mapped != "" {
						ctx["upstreamModel"] = tc.mapped
					}
					value, err := plugin.Engine.CallPath(t.Context(), "protocols", []string{protocol, "decodeRequest"}, ctx)
					require.NoError(t, err)
					encoded, err := common.Marshal(value)
					require.NoError(t, err)
					var intent struct {
						Model       string
						RequestBody map[string]any
					}
					require.NoError(t, common.Unmarshal(encoded, &intent))
					assert.Equal(t, tc.client, intent.Model)
					assert.Equal(t, tc.client, intent.RequestBody["model"])
					ctx["requestBody"] = intent.RequestBody
					ctx["baseUrl"] = "https://moon.example/v1"
					ctx["publicTaskId"] = "channel-task"
					ctx["usagePurpose"] = "facts"
					request := callObject(t, "buildSubmitRequest", ctx)
					assert.Equal(t, "https://moon.example/v1/videos", request["url"])
					assert.Equal(t, map[string]any{"model": tc.want, "prompt": "ocean", "seconds": float64(18), "resolution": "768p"}, request["body"])
					assert.Equal(t, map[string]any{
						"count": float64(1), "seconds": float64(18), "resolution": "768P",
						"input_images": float64(0), "input_videos": float64(0), "input_audios": float64(0), "input_video_seconds": float64(0),
					}, callObject(t, "extractUsage", ctx))
				})
			}
		}
	})

	t.Run("新模型排除帧并仅采纳有界实测用量", func(t *testing.T) {
		task := map[string]any{"model": "Future-MiXeD"}
		facts := callObject(t, "extractUsage", map[string]any{
			"model": task["model"], "usagePurpose": "facts", "requestBody": map[string]any{
				"prompt": "ocean", "reference_images": []any{
					map[string]any{"role": "first_frame", "url": "https://cdn.example/start.jpg"},
					map[string]any{"role": "last_frame", "url": "https://cdn.example/end.jpg"},
				},
			},
		})
		assert.Equal(t, float64(0), facts["input_images"])
		success := map[string]any{"status": "SUCCESS"}
		actual := callObject(t, "extractUsageOnComplete", task, success, map[string]any{
			"usage": map[string]any{"seconds": 7, "reference_video_seconds": 3.5, "resolution": "2k"},
		})
		assert.Equal(t, map[string]any{"seconds": float64(7), "input_video_seconds": 3.5, "resolution": "2K"}, actual)
		invalid, err := plugin.Engine.Call(t.Context(), "extractUsageOnComplete", task, success, map[string]any{
			"usage": map[string]any{"seconds": 3601, "input_seconds": -2, "resolution": "8k"},
		})
		require.NoError(t, err)
		assert.Nil(t, invalid)
	})

	t.Run("新模型拒绝无法安全计费的输入", func(t *testing.T) {
		for _, body := range []map[string]any{
			{"seconds": 3601}, {"duration": -1}, {"duration": 0}, {"duration": 5, "seconds": 6},
			{"resolution": "8K"}, {"size": "720p", "resolution": "4K"}, {"n": 2}, {"metadata": map[string]any{"seconds": 9999}},
		} {
			body["prompt"] = "ocean"
			for _, hook := range []string{"buildSubmitRequest", "extractUsage"} {
				_, err := plugin.Engine.Call(t.Context(), hook, map[string]any{
					"model": "Future-MiXeD", "requestBody": body, "usagePurpose": "facts",
					"baseUrl": "https://moon.example/v1", "publicTaskId": "channel-task",
				})
				require.Error(t, err, "%s %v", hook, body)
			}
		}
	})

	t.Run("十二个模型解码并提交原样模型ID", func(t *testing.T) {
		for _, tc := range models {
			t.Run(tc.id, func(t *testing.T) {
				body := map[string]any{"model": tc.id, "prompt": "ocean", "resolution": tc.resolution, "ratio": "16:9"}
				if strings.HasPrefix(tc.id, "sd2") {
					body["seconds"] = tc.seconds
				} else {
					body["duration"] = tc.seconds
				}
				value, callErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
					"model": tc.id, "body": map[string]any{"kind": "json", "value": body},
				})
				require.NoError(t, callErr)
				encoded, marshalErr := common.Marshal(value)
				require.NoError(t, marshalErr)
				var decoded struct {
					Action      string         `json:"action"`
					RequestBody map[string]any `json:"requestBody"`
				}
				require.NoError(t, common.Unmarshal(encoded, &decoded))
				assert.Equal(t, "text_to_video", decoded.Action)
				request := submit(t, tc.id, decoded.RequestBody)
				assert.Equal(t, "POST", request["method"])
				assert.Equal(t, "https://moon.example/proxy/v1/videos", request["url"])
				assert.Equal(t, true, request["noRetry"])
				headers, ok := request["headers"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, "task-additional", headers["Idempotency-Key"])
				assert.Equal(t, "application/json", headers["Content-Type"])
				upstreamBody, ok := request["body"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, tc.id, upstreamBody["model"])
				assert.Equal(t, "ocean", upstreamBody["prompt"])
				assert.Equal(t, tc.resolution, upstreamBody["resolution"])
				assert.Equal(t, "16:9", upstreamBody["ratio"])
				seconds := upstreamBody["duration"]
				if seconds == nil {
					seconds = upstreamBody["seconds"]
				}
				assert.Equal(t, float64(tc.seconds), seconds)
				assert.NotContains(t, upstreamBody, "price")
				assert.NotContains(t, upstreamBody, "api_key")
			})
		}
		query := callObject(t, "buildQueryRequest", map[string]any{
			"baseUrl": "https://moon.example/proxy/v1", "apiKey": "fixture", "taskId": "task/a?b",
		})
		assert.Equal(t, "GET", query["method"])
		assert.Equal(t, "https://moon.example/proxy/v1/videos/task%2Fa%3Fb", query["url"])
	})

	t.Run("统一七字段计费事实不采信上游积分", func(t *testing.T) {
		for _, tc := range models {
			t.Run(tc.id, func(t *testing.T) {
				body := map[string]any{"prompt": "ocean", "duration": tc.seconds, "resolution": tc.resolution}
				facts := callObject(t, "extractUsage", map[string]any{
					"upstreamModel": tc.id, "usagePurpose": "facts", "requestBody": body,
				})
				assert.Equal(t, strings.ToUpper(tc.resolution), facts["resolution"])
				assert.Equal(t, float64(1), facts["count"])
				assert.Equal(t, float64(tc.seconds), facts["seconds"])
				assert.NotContains(t, facts, "credits")
				assert.NotContains(t, facts, "tokens")
				ratios, callErr := plugin.Engine.Call(t.Context(), "extractUsage", map[string]any{
					"upstreamModel": tc.id, "usagePurpose": "billing_ratios", "requestBody": body,
				})
				require.NoError(t, callErr)
				assert.Nil(t, ratios)
			})
		}
		actual := callObject(t, "extractUsageOnComplete", map[string]any{"upstreamModel": "seedance-2-5-official"},
			map[string]any{"status": "SUCCESS"}, map[string]any{"seconds": 12, "usage": map[string]any{"total_tokens": 321}, "status": "completed"})
		assert.Equal(t, map[string]any{"seconds": float64(12)}, actual)
		pending := callObject(t, "parseTaskResult", map[string]any{"upstreamModel": "seedance-2-5-official"},
			map[string]any{"status": "completed"})
		assert.Equal(t, "IN_PROGRESS", pending["status"])
	})

	t.Run("官转视频参考只计输出秒数且Fast禁视频", func(t *testing.T) {
		body := map[string]any{"prompt": "@Video1 camera move", "duration": 5, "resolution": "720p",
			"reference_videos": []any{map[string]any{"url": "https://cdn.example/clip.mp4", "durationSeconds": 5}},
		}
		request := submit(t, "seedance2.5-30-10-10-PT", body)
		upstreamBody, ok := request["body"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "seedance2.5-30-10-10-PT", upstreamBody["model"])
		assert.Equal(t, []any{map[string]any{"url": "https://cdn.example/clip.mp4", "durationSeconds": float64(5)}}, upstreamBody["reference_videos"])
		facts := callObject(t, "extractUsage", map[string]any{
			"upstreamModel": "seedance2.5-30-10-10-PT", "usagePurpose": "facts", "requestBody": body,
		})
		assert.Equal(t, float64(5), facts["seconds"])
		_, err := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"upstreamModel": "seedance2.0-fast-PT", "baseUrl": "https://moon.example/v1", "apiKey": "fixture",
			"publicTaskId": "task-fast", "requestBody": body,
		})
		require.Error(t, err)
	})

	t.Run("PT content 视频时长原样转发且只计输出秒数", func(t *testing.T) {
		firstText := " @Video1 " + strings.Repeat("move ", 1200)
		lastText := strings.Repeat("scene ", 900) + "镜头\n"
		content := []any{
			map[string]any{"type": "text", "text": firstText},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/scene.jpg"}, "role": "reference_image"},
			map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/clip.mp4"}, "role": "reference_video", "durationSeconds": float64(5)},
			map[string]any{"type": "text", "text": lastText},
		}
		body := map[string]any{"content": content, "duration": 5, "resolution": "720p"}
		value, callErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{"openai_video", "decodeRequest"}, map[string]any{
			"model": "seedance2.5-30-10-10-PT", "body": map[string]any{"kind": "json", "value": body},
		})
		require.NoError(t, callErr)
		encoded, marshalErr := common.Marshal(value)
		require.NoError(t, marshalErr)
		var decoded struct {
			Action      string         `json:"action"`
			RequestBody map[string]any `json:"requestBody"`
		}
		require.NoError(t, common.Unmarshal(encoded, &decoded))
		assert.Equal(t, "reference_to_video", decoded.Action)
		request := submit(t, "seedance2.5-30-10-10-PT", decoded.RequestBody)
		upstreamBody, ok := request["body"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "seedance2.5-30-10-10-PT", upstreamBody["model"])
		items, ok := upstreamBody["content"].([]any)
		require.True(t, ok)
		require.Len(t, items, 4)
		assert.Equal(t, content, items)
		video, ok := items[2].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "reference_video", video["role"])
		assert.Equal(t, float64(5), video["durationSeconds"])
		facts := callObject(t, "extractUsage", map[string]any{
			"upstreamModel": "seedance2.5-30-10-10-PT", "usagePurpose": "facts", "requestBody": decoded.RequestBody,
		})
		assert.Equal(t, float64(5), facts["seconds"])
		_, callErr = plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
			"upstreamModel": "seedance2.0-fast-PT", "baseUrl": "https://moon.example/v1", "apiKey": "fixture",
			"publicTaskId": "task-fast-content", "requestBody": body,
		})
		require.Error(t, callErr)
	})

	t.Run("底价允许的素材按原顺序转发", func(t *testing.T) {
		images := []any{"https://cdn.example/first.jpg", "https://cdn.example/second.jpg"}
		body := map[string]any{"prompt": "@图片1 @图片2", "seconds": 4, "resolution": "480p",
			"images": images,
		}
		request := submit(t, "sd2.5-30-10-10-480", body)
		upstreamBody, ok := request["body"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, []any{images[0], images[1]}, upstreamBody["images"])
		assert.Equal(t, "reference_to_video", request["action"])
	})

	t.Run("底价协议入口最终只发送有序图片URL", func(t *testing.T) {
		images := []any{"https://cdn.example/first.jpg?X-Amz-Signature=fixture%2Fvalue&X-Amz-Expires=600", "https://cdn.example/second.jpg"}
		firstText := " @图片1 " + strings.Repeat("move ", 1000)
		lastText := "@图片2  "
		prompt := firstText + "\n" + lastText
		for _, tc := range []struct {
			name, protocol string
			body           map[string]any
		}{
			{
				name: "Canvas", protocol: "openai_video",
				body: map[string]any{
					"model": "sd2-930-fast", "prompt": prompt, "seconds": 5,
					"metadata": map[string]any{
						"resolution": "720p", "ratio": "16:9",
						"content": []any{
							map[string]any{"type": "text", "text": prompt},
							map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": images[0]}},
							map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": images[1]}},
						},
					},
				},
			},
			{
				name: "Responses", protocol: "openai_responses",
				body: map[string]any{
					"model": "sd2-930-fast", "seconds": 5, "resolution": "720p", "ratio": "16:9",
					"input": []any{map[string]any{"role": "user", "content": []any{
						map[string]any{"type": "input_text", "text": firstText},
						map[string]any{"type": "input_image", "image_url": images[0]},
						map[string]any{"type": "input_image", "image_url": images[1]},
						map[string]any{"type": "input_text", "text": lastText},
					}}},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				value, callErr := plugin.Engine.CallPath(t.Context(), "protocols", []string{tc.protocol, "decodeRequest"}, map[string]any{
					"model": "sd2-930-fast", "body": map[string]any{"kind": "json", "value": tc.body},
				})
				require.NoError(t, callErr)
				encoded, marshalErr := common.Marshal(value)
				require.NoError(t, marshalErr)
				var decoded struct {
					Action      string         `json:"action"`
					RequestBody map[string]any `json:"requestBody"`
				}
				require.NoError(t, common.Unmarshal(encoded, &decoded))
				assert.Equal(t, "reference_to_video", decoded.Action)

				request := submit(t, "sd2-930-fast", decoded.RequestBody)
				assert.Equal(t, "POST", request["method"])
				assert.Equal(t, "https://moon.example/proxy/v1/videos", request["url"])
				assert.Equal(t, true, request["noRetry"])
				headers, ok := request["headers"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, "task-additional", headers["Idempotency-Key"])
				upstreamBody, ok := request["body"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, prompt, upstreamBody["prompt"])
				assert.Equal(t, images, upstreamBody["images"])

				facts := callObject(t, "extractUsage", map[string]any{
					"upstreamModel": "sd2-930-fast", "usagePurpose": "facts", "requestBody": decoded.RequestBody,
				})
				assert.Equal(t, float64(2), facts["input_images"])
				assert.Equal(t, float64(0), facts["input_videos"])
			})
		}
	})

	t.Run("底价首尾帧不降级为普通参考图", func(t *testing.T) {
		for _, role := range []string{"first_frame", "last_frame"} {
			t.Run(role, func(t *testing.T) {
				_, callErr := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"upstreamModel": "sd2-930-fast", "baseUrl": "https://moon.example/v1", "apiKey": "fixture", "publicTaskId": "task-frame",
					"requestBody": map[string]any{
						"prompt": "frame", "seconds": 5, "resolution": "720p",
						"images": []any{map[string]any{"url": "https://cdn.example/frame.jpg", "role": role}},
					},
				})
				require.ErrorContains(t, callErr, "Moon budget plugin does not support first_frame or last_frame roles")
			})
		}
	})

	t.Run("Seedance下界、自动时长与纯音频可提交", func(t *testing.T) {
		for _, tc := range []struct {
			model      string
			body       map[string]any
			wantAmount float64
			usageField string
		}{
			{"seedance-2-5-official", map[string]any{"prompt": "ocean", "duration": 4, "resolution": "720p"}, 4, "seconds"},
			{"seedance-2-5-official", map[string]any{"prompt": "ocean", "duration": 30, "resolution": "1080p"}, 30, "seconds"},
			{"seedance2.0-fast-PT", map[string]any{"prompt": "ocean", "duration": 5, "resolution": "480p"}, 5, "seconds"},
			{"seedance2.5-30-10-10-PT", map[string]any{"prompt": "ocean", "duration": 5, "resolution": "480p"}, 5, "seconds"},
		} {
			t.Run(tc.model, func(t *testing.T) {
				request := submit(t, tc.model, tc.body)
				upstreamBody, ok := request["body"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, tc.model, upstreamBody["model"])
				facts := callObject(t, "extractUsage", map[string]any{
					"upstreamModel": tc.model, "usagePurpose": "facts", "requestBody": tc.body,
				})
				assert.Equal(t, tc.wantAmount, facts[tc.usageField])
			})
		}
		autoDurationBody := map[string]any{
			"prompt": "ocean", "duration": -1, "resolution": "720p",
			"audios": []any{map[string]any{"url": "https://cdn.example/voice.mp3", "role": "reference_audio"}},
		}
		request := submit(t, "seedance-2-5-official", autoDurationBody)
		assert.Equal(t, "reference_to_video", request["action"])
		upstreamBody, ok := request["body"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, float64(-1), upstreamBody["duration"])
		assert.Equal(t, autoDurationBody["audios"], upstreamBody["audios"])
		assert.NotContains(t, upstreamBody, "videos")
		facts := callObject(t, "extractUsage", map[string]any{
			"upstreamModel": "seedance-2-5-official", "usagePurpose": "facts",
			"requestBody": autoDurationBody,
		})
		assert.Equal(t, float64(30), facts["seconds"])
		assert.Equal(t, "720P", facts["resolution"])
		assert.Equal(t, float64(1), facts["input_audios"])
	})

	t.Run("八款底价模型分辨率和时长分档", func(t *testing.T) {
		cases := []struct {
			model, resolution, usageField string
			minSeconds, maxSeconds        int
		}{
			{"sd2mini", "480p", "video_count", 5, 15},
			{"sd2mini", "720p", "video_count", 5, 12},
			{"sd2-930-face", "720p", "video_count", 4, 30},
			{"sd2.5-30-10-face", "720p", "video_count", 4, 30},
			{"sd2-930-fast", "720p", "seconds", 5, 15},
			{"sd2.5-30-10-10-480", "480p", "seconds", 4, 30},
			{"sd2.5-30-10-10", "720p", "seconds", 4, 30},
			{"sd2-930-no-face", "720p", "video_count", 4, 15},
			{"sd2.5-30-10-10-per-request", "720p", "video_count", 5, 30},
		}
		for _, tc := range cases {
			t.Run(tc.model+"/"+tc.resolution, func(t *testing.T) {
				for _, seconds := range []int{tc.minSeconds, tc.maxSeconds} {
					body := map[string]any{"prompt": "ocean", "seconds": seconds, "resolution": tc.resolution}
					request := submit(t, tc.model, body)
					upstreamBody, ok := request["body"].(map[string]any)
					require.True(t, ok)
					assert.Equal(t, float64(seconds), upstreamBody["seconds"])
					facts := callObject(t, "extractUsage", map[string]any{
						"upstreamModel": tc.model, "usagePurpose": "facts", "requestBody": body,
					})
					want := float64(seconds)
					field := tc.usageField
					if field == "video_count" {
						want = 1
						field = "count"
					}
					assert.Equal(t, want, facts[field])
					assert.Equal(t, strings.ToUpper(tc.resolution), facts["resolution"])
				}
				for _, seconds := range []int{tc.minSeconds - 1, tc.maxSeconds + 1} {
					_, callErr := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
						"upstreamModel": tc.model, "baseUrl": "https://moon.example/v1", "apiKey": "fixture", "publicTaskId": "task-invalid",
						"requestBody": map[string]any{"prompt": "ocean", "seconds": seconds, "resolution": tc.resolution},
					})
					require.Error(t, callErr, "%s %s %d seconds", tc.model, tc.resolution, seconds)
				}
				if tc.model == "sd2mini" {
					return
				}
				otherResolution := "480p"
				if tc.resolution == "480p" {
					otherResolution = "720p"
				}
				_, callErr := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"upstreamModel": tc.model, "baseUrl": "https://moon.example/v1", "apiKey": "fixture", "publicTaskId": "task-invalid",
					"requestBody": map[string]any{"prompt": "ocean", "seconds": tc.minSeconds, "resolution": otherResolution},
				})
				require.Error(t, callErr, "%s does not support %s", tc.model, otherResolution)
			})
		}
	})

	t.Run("长提示词和分段文本完整转发", func(t *testing.T) {
		firstText := " " + strings.Repeat("ocean ", 1800)
		lastText := "海面 " + strings.Repeat("motion ", 1500) + "\n"
		const imageURL = "https://cdn.example/scene.jpg"
		content := []any{
			map[string]any{"type": "text", "text": firstText},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": imageURL}, "role": "reference_image"},
			map[string]any{"type": "text", "text": lastText},
		}
		for _, tc := range []struct {
			model  string
			fields map[string]any
		}{
			{"seedance-2-5-official", map[string]any{"content": content}},
			{"wan3.0-video", map[string]any{"prompt": firstText + lastText, "reference_images": []any{map[string]any{"url": imageURL}}}},
			{"seedance2.0-fast-PT", map[string]any{"prompt": " " + strings.Repeat("x", 4001) + "\n", "reference_images": []any{imageURL}}},
		} {
			t.Run(tc.model, func(t *testing.T) {
				request := submit(t, tc.model, tc.fields)
				assert.Equal(t, "reference_to_video", request["action"])
				upstreamBody, ok := request["body"].(map[string]any)
				require.True(t, ok)
				for field, value := range tc.fields {
					assert.Equal(t, value, upstreamBody[field], field)
				}
			})
		}
	})

	t.Run("关键输入越界必须本地拒绝", func(t *testing.T) {
		cases := []struct {
			name, model string
			body        map[string]any
		}{
			{"2.5 Token不支持480p", "seedance-2-5-official", map[string]any{"resolution": "480p"}},
			{"2.5 Token最多30秒", "seedance-2-5-official", map[string]any{"duration": 31}},
			{"PT不接受4秒", "seedance2.0-9-3-3-PT", map[string]any{"duration": 4}},
			{"2.0 PT最多15秒", "seedance2.0-9-3-3-PT", map[string]any{"duration": 16}},
			{"2.5 PT最多30秒", "seedance2.5-30-10-10-PT", map[string]any{"duration": 31}},
			{"PT只支持480p与720p", "seedance2.5-30-10-10-PT", map[string]any{"resolution": "1080p"}},
			{"PT参考视频必须有时长", "seedance2.0-9-3-3-PT", map[string]any{"reference_videos": []any{map[string]any{"url": "https://cdn.example/clip.mp4"}}}},
			{"Fast PT禁视频参考", "seedance2.0-fast-PT", map[string]any{"reference_videos": []any{map[string]any{"url": "https://cdn.example/clip.mp4", "durationSeconds": 5}}}},
			{"Face不接受视频", "sd2-930-face", map[string]any{"videos": []any{"https://cdn.example/clip.mp4"}}},
			{"2.5 Face不接受视频", "sd2.5-30-10-face", map[string]any{"videos": []any{"https://cdn.example/clip.mp4"}}},
			{"底价不支持21比9", "sd2.5-30-10-10", map[string]any{"ratio": "21:9"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				body := map[string]any{"prompt": "ocean", "duration": 5, "resolution": "720p"}
				if tc.model == "sd2.5-30-10-10-480" {
					body["resolution"] = "480p"
				}
				for key, value := range tc.body {
					body[key] = value
				}
				_, callErr := plugin.Engine.Call(t.Context(), "buildSubmitRequest", map[string]any{
					"upstreamModel": tc.model, "baseUrl": "https://moon.example/v1", "apiKey": "fixture",
					"publicTaskId": "task-invalid", "requestBody": body,
				})
				require.Error(t, callErr)
			})
		}
	})

	t.Run("既有模型基础计费事实", func(t *testing.T) {
		for _, tc := range []struct {
			model string
			body  map[string]any
			want  map[string]any
		}{
			{"seedance-2-0-mini-official", map[string]any{"prompt": "ocean", "duration": 5}, map[string]any{"count": float64(1), "seconds": float64(5), "resolution": "720P", "input_images": float64(0), "input_videos": float64(0), "input_video_seconds": float64(0), "input_audios": float64(0)}},
			{"wan3.0-video", map[string]any{"prompt": "ocean", "duration": 5}, map[string]any{"count": float64(1), "seconds": float64(5), "input_video_seconds": float64(0), "resolution": "720P", "input_images": float64(0), "input_videos": float64(0), "input_audios": float64(0)}},
			{"grok-v1.5-video", map[string]any{"prompt": "ocean", "seconds": 6}, map[string]any{"count": float64(1), "seconds": float64(6), "resolution": "720P", "input_images": float64(0), "input_videos": float64(0), "input_video_seconds": float64(0), "input_audios": float64(0)}},
			{"minimax-h3", map[string]any{"prompt": "ocean", "workflow_id": "text-to-video", "seconds": 5, "size": "1376x768"}, map[string]any{"count": float64(1), "seconds": float64(5), "resolution": "768P", "input_images": float64(0), "input_videos": float64(0), "input_video_seconds": float64(0), "input_audios": float64(0)}},
		} {
			t.Run(tc.model, func(t *testing.T) {
				assert.Equal(t, tc.want, callObject(t, "extractUsage", map[string]any{
					"upstreamModel": tc.model, "usagePurpose": "facts", "requestBody": tc.body,
				}))
			})
		}
	})

	t.Run("引用素材按请求条目直接计数", func(t *testing.T) {
		image := "https://cdn.example/ref.jpg"
		video := "https://cdn.example/ref.mp4"
		for _, tc := range []struct {
			name, model string
			body        map[string]any
			images      float64
			videos      float64
		}{
			{"Seedance content", "seedance-2-5-official", map[string]any{"content": []any{
				map[string]any{"type": "text", "text": "ocean"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": image}, "role": "reference_image"},
				map[string]any{"type": "video_url", "video_url": map[string]any{"url": video}, "role": "reference_video"},
			}}, 1, 1},
			{"Seedance 首尾帧", "seedance-2-5-official", map[string]any{"prompt": "ocean", "ratio": "adaptive", "first_frame": image, "last_frame": image}, 2, 0},
			{"Wan 文件 ID 和文档", "wan3.0-video", map[string]any{
				"prompt": "ocean", "reference_images": []any{map[string]any{"file_id": "file-fixture"}, map[string]any{"url": image}},
				"reference_videos": []any{map[string]any{"url": video, "duration": 3}},
				"input":            map[string]any{"media": []any{map[string]any{"type": "link", "url": "https://example.com/article"}}},
			}, 2, 1},
			{"PT content", "seedance2.5-30-10-10-PT", map[string]any{"content": []any{
				map[string]any{"type": "text", "text": "ocean"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": image}, "role": "reference_image"},
				map[string]any{"type": "video_url", "video_url": map[string]any{"url": video}, "role": "reference_video", "durationSeconds": 5},
			}}, 1, 1},
			{"PT materials", "seedance2.0-9-3-3-PT", map[string]any{"prompt": "ocean", "materials": []any{
				map[string]any{"type": "image", "url": image},
				map[string]any{"type": "video", "url": video, "durationSeconds": 5},
			}}, 1, 1},
			{"底价别名重复引用不去重", "sd2.5-30-10-10", map[string]any{"prompt": "ocean", "images": []any{image}, "image_refs": []any{image}, "videos": []any{video}, "video_refs": []any{video}}, 2, 2},
			{"H3 单数和复数素材", "minimax-h3", map[string]any{"prompt": "ocean", "workflow_id": "multi-reference", "seconds": 5, "size": "1376x768", "images": []any{image, image}, "input_reference": image, "reference_video": video}, 3, 1},
			{"Grok 仅图片", "grok-v1.5-video", map[string]any{"prompt": "ocean", "reference_images": []any{map[string]any{"url": image}, map[string]any{"url": image}}}, 2, 0},
			{"纯文生视频零输入", "sd2-930-fast", map[string]any{"prompt": "ocean"}, 0, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				schema, _ := plugin.Meta.UsageForModel(tc.model)
				assert.Equal(t, "count", schema["input_images"].Unit)
				assert.Equal(t, "count", schema["input_videos"].Unit)
				facts := callObject(t, "extractUsage", map[string]any{
					"upstreamModel": tc.model, "usagePurpose": "facts", "requestBody": tc.body,
				})
				assert.Equal(t, tc.images, facts["input_images"])
				assert.Equal(t, tc.videos, facts["input_videos"])
			})
		}
	})

	t.Run("图片和视频单价仅在价格表达式启用时叠加", func(t *testing.T) {
		facts := callObject(t, "extractUsage", map[string]any{
			"upstreamModel": "sd2.5-30-10-10", "usagePurpose": "facts", "requestBody": map[string]any{
				"prompt": "ocean", "seconds": 5,
				"images": []any{"https://cdn.example/a.jpg", "https://cdn.example/b.jpg"},
				"videos": []any{"https://cdn.example/a.mp4", "https://cdn.example/b.mp4"},
			},
		})
		for _, tc := range []struct {
			expression string
			quota      int
		}{
			{`tier("base", u("seconds") * 0.02)`, 50000},
			{`tier("base", u("seconds") * 0.02 + u("input_images") * 0.10 + u("input_videos") * 0.30)`, 450000},
		} {
			snapshot := &billingexpr.BillingSnapshot{
				ExprString: tc.expression, ExprHash: billingexpr.ExprHashString(tc.expression),
				GroupRatio: 1, QuotaPerUnit: 500000, ExprVersion: 1, TaskUsageBilling: true, UsageFacts: facts,
			}
			reserved, _, err := service.EvaluateTaskCompletionUsage(snapshot, nil)
			require.NoError(t, err)
			completed, callErr := plugin.Engine.Call(t.Context(), "extractUsageOnComplete",
				map[string]any{"upstreamModel": "sd2.5-30-10-10"}, map[string]any{"status": "SUCCESS"},
				map[string]any{"billing": map[string]any{"seconds": 999, "charged_credits": 999}})
			require.NoError(t, callErr)
			assert.Nil(t, completed)
			settled, finalFacts, err := service.EvaluateTaskCompletionUsage(snapshot, nil)
			require.NoError(t, err)
			assert.Equal(t, tc.quota, reserved.ActualQuotaAfterGroup)
			assert.Equal(t, tc.quota, settled.ActualQuotaAfterGroup)
			assert.Equal(t, facts, finalFacts)
		}
	})

	t.Run("实际秒数结算保留请求素材数", func(t *testing.T) {
		facts := callObject(t, "extractUsage", map[string]any{
			"upstreamModel": "seedance-2-5-official", "usagePurpose": "facts", "requestBody": map[string]any{
				"prompt": "ocean", "duration": 5,
				"images": []any{map[string]any{"url": "https://cdn.example/ref.jpg", "role": "reference_image"}},
				"videos": []any{map[string]any{"url": "https://cdn.example/ref.mp4", "role": "reference_video"}},
			},
		})
		assert.Equal(t, float64(5), facts["seconds"])
		expression := `tier("base", u("seconds") * 0.02 + u("input_images") * 0.10 + u("input_videos") * 0.30)`
		snapshot := &billingexpr.BillingSnapshot{
			ExprString: expression, ExprHash: billingexpr.ExprHashString(expression),
			GroupRatio: 1, QuotaPerUnit: 500000, ExprVersion: 1, TaskUsageBilling: true, UsageFacts: facts,
		}
		reserved, _, err := service.EvaluateTaskCompletionUsage(snapshot, nil)
		require.NoError(t, err)
		assert.Equal(t, 250000, reserved.ActualQuotaAfterGroup)
		actual := callObject(t, "extractUsageOnComplete", map[string]any{"upstreamModel": "seedance-2-5-official"},
			map[string]any{"status": "SUCCESS"}, map[string]any{"seconds": 10, "usage": map[string]any{"total_tokens": 100000}})
		settled, finalFacts, err := service.EvaluateTaskCompletionUsage(snapshot, actual)
		require.NoError(t, err)
		assert.Equal(t, 300000, settled.ActualQuotaAfterGroup)
		assert.Equal(t, float64(10), finalFacts["seconds"])
		assert.Equal(t, float64(1), finalFacts["input_images"])
		assert.Equal(t, float64(1), finalFacts["input_videos"])
		assert.Equal(t, float64(5), snapshot.UsageFacts["seconds"])
	})
}
