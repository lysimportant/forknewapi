const DEFAULT_BASE_URL = "https://api.pro666.top";
const MAX_SECONDS = 3600;
const MAX_REFERENCE_COUNT = 128;
const TASK_ID = /^[A-Za-z0-9_-]{1,200}$/;
const RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];

const IMAGE_FIELDS = ["images", "reference_images", "reference_image_urls", "image_urls", "imageUrls", "image_refs", "input_reference", "image", "image_url"];
const VIDEO_FIELDS = ["videos", "reference_videos", "video_urls", "videoUrls", "video_refs", "reference_video", "video_url"];
const AUDIO_FIELDS = ["audios", "reference_audios", "audio_urls", "audioUrls", "audio_refs", "reference_audio", "audio_url"];
const FIRST_FRAME_FIELDS = [
  "first_image",
  "first_frame",
  "first_frame_url",
  "firstFrameUrl",
  "first_frame_image",
  "firstFrame",
  "start_frame",
  "start_frame_url",
];
const LAST_FRAME_FIELDS = ["last_image", "last_frame", "last_frame_url", "lastFrameUrl", "last_frame_image", "lastFrame", "end_frame", "end_frame_url"];
const MEDIA_FIELDS = new Set([...IMAGE_FIELDS, ...VIDEO_FIELDS, ...AUDIO_FIELDS]);
const CONTROL_AUDIO_ROLES = new Set(["control", "control_audio", "audio_control"]);

// Exact mapped IDs provide defaults or fixed values for the documented variants.
// The prose and request examples for sd2.5-720p agree that its duration is variable.
const MODEL_SETTINGS = new Map([
  ["happywan", { defaultResolution: "480P" }],
  ["happywan-count", { defaultResolution: "480P" }],
  ["sd2-903-720p", { durationRange: [15, 15], fixedResolution: "720P" }],
  ["sd2-933-720p", { fixedResolution: "720P" }],
  ["sd2-fast-903-720p", { fixedResolution: "720P" }],
  ["sd2.0-903-v1", { fixedResolution: "720P" }],
  ["sd2.5-720p", { durationRange: [4, 30], fixedResolution: "720P" }],
  ["sd2.5-720p-2", { fixedResolution: "720P" }],
  ["sd2.5-720p-4", { fixedResolution: "720P" }],
  ["sd2.6-720p-30参", { fixedResolution: "720P" }],
  ["seedance-2.5-gz", { defaultResolution: "480P" }],
  ["seedance-2.6", { fixedResolution: "720P" }],
  ["seedance-2.6-count", { fixedResolution: "720P" }],
  ["seedance-2.6-flash", { defaultResolution: "480P" }],
  ["seedance-2.6-flash-tj", { fixedResolution: "720P" }],
]);

export const meta = {
  apiVersion: 1,
  key: "pro666-video",
  name: { en: "Pro666 Video", zh: "晚风视频" },
  description: {
    en: "Pro666 video generation from text, keyframes and media references",
    zh: "晚风文生视频、首尾帧和多模态参考视频生成",
  },
  version: "1.0.0",
  author: { name: "new-api contributors" },
  website: "https://www.pro666.top",
  baseUrl: DEFAULT_BASE_URL,
  models: [],
  modelRouting: "channel",
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  fetchMode: "per_task",
  requiredCapabilities: ["task-submit-no-retry@1"],
  protocols: ["openai_video"],
  usageSchema: {
    count: {
      type: "number",
      unit: "count",
      unitLabel: { en: "video", zh: "条" },
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
    seconds: {
      type: "number",
      unit: "second",
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
    resolution: {
      enum: RESOLUTIONS,
      enumLabels: {
        "360P": { en: "360P", zh: "360P" },
        "480P": { en: "480P", zh: "480P" },
        "720P": { en: "720P", zh: "720P" },
        "768P": { en: "768P", zh: "768P" },
        "1080P": { en: "1080P", zh: "1080P" },
        "2K": { en: "2K", zh: "2K" },
        "4K": { en: "4K", zh: "4K" },
      },
      description: { en: "Output video resolution", zh: "输出视频分辨率" },
    },
    input_images: {
      type: "number",
      unit: "count",
      unitLabel: { en: "image", zh: "张" },
      description: { en: "Input image unit price", zh: "输入图片单价" },
    },
    input_videos: {
      type: "number",
      unit: "count",
      unitLabel: { en: "video", zh: "段" },
      description: { en: "Input video unit price", zh: "输入视频单价" },
    },
    input_audios: {
      type: "number",
      unit: "count",
      unitLabel: { en: "audio", zh: "段" },
      description: { en: "Input audio unit price", zh: "输入音频单价" },
    },
    input_video_seconds: {
      type: "number",
      unit: "second",
      description: { en: "Input video unit price", zh: "输入视频单价" },
    },
  },
  usageExamples: RESOLUTIONS.map((resolution) => ({
    label: resolution,
    facts: { count: 1, seconds: 5, resolution, input_images: 0, input_videos: 0, input_audios: 0, input_video_seconds: 0 },
  })),
};

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function boundedNumber(value, minimum, maximum, integer = false) {
  if (typeof value === "string" && /^\d+(?:\.\d+)?$/.test(value.trim())) value = Number(value);
  if (typeof value === "number" && Number.isFinite(value) && value >= minimum && value <= maximum && (!integer || Number.isInteger(value))) {
    return value;
  }
  return undefined;
}

function billingResolution(value) {
  if (typeof value !== "string" && typeof value !== "number") return undefined;
  const name = String(value).trim().toUpperCase();
  const pixels = name.replace(/P$/, "");
  if (pixels === "1088") return "1080P";
  if (pixels === "1440") return "2K";
  if (pixels === "2160") return "4K";
  if (RESOLUTIONS.includes(name)) return name;
  if (RESOLUTIONS.includes(name + "P")) return name + "P";
  return undefined;
}

function mediaURL(value, field) {
  if (isObject(value)) {
    const nested = value.url ?? value.image_url ?? value.video_url ?? value.audio_url;
    value = isObject(nested) ? nested.url : nested;
  }
  const message = field + " must contain a readable HTTP or HTTPS URL";
  if (typeof value !== "string") throw new Error(message);
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index);
    if (code < 32 || code === 127) throw new Error(message);
  }
  const url = value.trim();
  if (!/^https?:\/\/[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?(?::\d{1,5})?(?:[/?][^\s\\#]*)?$/i.test(url)) throw new Error(message);
  return url;
}

function mergeReferences(current, incoming, field) {
  // Preserve repeated positions within one list for @Image1, @Image2, etc.
  // The same references expressed through aliases or Canvas are sent once.
  const existing = new Map();
  for (const url of current) existing.set(url, (existing.get(url) || 0) + 1);
  for (const url of incoming) {
    const count = existing.get(url) || 0;
    if (count > 0) {
      existing.set(url, count - 1);
    } else {
      if (current.length >= MAX_REFERENCE_COUNT) throw new Error(field + " has too many references");
      current.push(url);
    }
  }
}

function setFrame(body, field, url) {
  if (body[field] !== undefined && body[field] !== url) throw new Error("conflicting values for " + field);
  body[field] = url;
}

function normalizeRequest(input) {
  if (!isObject(input)) throw new Error("video request must be an object");
  const metadata = input.metadata ?? {};
  if (!isObject(metadata)) throw new Error("metadata must be an object");
  if (input.stream === true) throw new Error("Video generation is asynchronous");
  const body = { images: [], videos: [], audios: [] };
  const mediaGroups = [
    ["images", IMAGE_FIELDS],
    ["videos", VIDEO_FIELDS],
    ["audios", AUDIO_FIELDS],
  ];

  for (const source of [input, metadata]) {
    for (const [field, aliases] of mediaGroups) {
      for (const alias of aliases) {
        const value = source[alias];
        if (value === undefined || value === null) continue;
        const items = Array.isArray(value) ? value : [value];
        const urls = [];
        for (const item of items) {
          if (field === "audios" && CONTROL_AUDIO_ROLES.has(item?.role)) continue;
          if (urls.length >= MAX_REFERENCE_COUNT) throw new Error(field + " has too many references");
          urls.push(mediaURL(item, field));
        }
        mergeReferences(body[field], urls, field);
      }
    }
    for (const alias of FIRST_FRAME_FIELDS) {
      if (source[alias] != null) setFrame(body, "first_image", mediaURL(source[alias], "first_image"));
    }
    for (const alias of LAST_FRAME_FIELDS) {
      if (source[alias] != null) setFrame(body, "last_image", mediaURL(source[alias], "last_image"));
    }
  }

  const canvas = { images: [], videos: [], audios: [] };
  const text = [];
  const content = metadata.content ?? [];
  if (!Array.isArray(content)) throw new Error("metadata.content must be an array");
  for (const item of content) {
    if (!isObject(item)) throw new Error("metadata.content must contain objects");
    const { type, role } = item;
    if (type === "text") {
      if (typeof item.text !== "string") throw new Error("metadata.content text must be a string");
      text.push(item.text);
      continue;
    }
    if (type === "audio_url" && CONTROL_AUDIO_ROLES.has(role)) continue;
    if (type === "image_url" && (role === "first_frame" || role === "last_frame")) {
      setFrame(body, role === "first_frame" ? "first_image" : "last_image", mediaURL(item[type], "metadata.content." + type));
      continue;
    }
    let field;
    if (type === "image_url" && (!role || role === "reference_image")) field = "images";
    if (type === "video_url" && (!role || role === "reference_video")) field = "videos";
    if (type === "audio_url" && (!role || role === "reference_audio")) field = "audios";
    if (!field) throw new Error("unsupported metadata.content media type or role");
    if (canvas[field].length >= MAX_REFERENCE_COUNT) throw new Error(field + " has too many references");
    canvas[field].push(mediaURL(item[type], "metadata.content." + type));
  }
  for (const [field] of mediaGroups) mergeReferences(body[field], canvas[field], field);

  const prompt = input.prompt ?? metadata.prompt ?? text.join("");
  if (typeof prompt !== "string" || !prompt.trim()) throw new Error("prompt is required");
  body.prompt = prompt;

  const duration = input.duration ?? input.seconds ?? metadata.duration ?? metadata.seconds;
  if (duration !== undefined) {
    body.duration = boundedNumber(duration, 1, MAX_SECONDS, true);
    if (body.duration === undefined) throw new Error("duration must be a whole number of seconds between 1 and " + MAX_SECONDS);
  }

  const resolution = input.resolution ?? metadata.resolution;
  if (resolution !== undefined) {
    const tier = billingResolution(resolution);
    if (!tier) throw new Error("unsupported video resolution");
    body.resolution = tier.toLowerCase();
  }

  const ratio = input.aspect_ratio ?? input.ratio ?? input.aspectRatio ?? metadata.aspect_ratio ?? metadata.ratio ?? metadata.aspectRatio;
  if (ratio !== undefined) {
    if (typeof ratio !== "string") throw new Error("aspect_ratio must be a string");
    const value = ratio.trim();
    if (value.toLowerCase() !== "adaptive") {
      if (!/^[1-9]\d{0,4}:[1-9]\d{0,4}$/.test(value)) throw new Error("aspect_ratio must have the form width:height");
      body.aspect_ratio = value;
    }
  }

  const generateAudio = input.generateAudio ?? input.generate_audio ?? metadata.generateAudio ?? metadata.generate_audio;
  if (generateAudio !== undefined) {
    if (typeof generateAudio !== "boolean") throw new Error("generateAudio must be a boolean");
    body.generateAudio = generateAudio;
  }

  const count = input.n ?? input.count ?? metadata.n ?? metadata.count;
  if (count !== undefined && boundedNumber(count, 1, 1, true) !== 1) throw new Error("Only one video can be generated per request");
  return body;
}

function validateModelOptions(body, settings) {
  if (settings?.durationRange && body.duration !== undefined) {
    const [minimum, maximum] = settings.durationRange;
    if (body.duration < minimum || body.duration > maximum) {
      if (minimum === maximum) throw new Error("This video model requires a duration of " + minimum + " seconds");
      throw new Error("This video model requires a duration between " + minimum + " and " + maximum + " seconds");
    }
  }
  if (settings?.fixedResolution && body.resolution && billingResolution(body.resolution) !== settings.fixedResolution) {
    throw new Error("This video model requires " + settings.fixedResolution + " resolution");
  }
}

function submissionBody(ctx) {
  const model = ctx.upstreamModel || ctx.model;
  if (typeof model !== "string" || !model.trim()) throw new Error("model is required");
  const body = normalizeRequest(ctx.requestBody);
  const settings = MODEL_SETTINGS.get(model);
  validateModelOptions(body, settings);
  body.model = model;
  body.duration = body.duration ?? Math.max(5, settings?.durationRange?.[0] ?? 1);
  body.resolution = (body.resolution ?? settings?.fixedResolution ?? settings?.defaultResolution ?? "720P").toLowerCase();
  return body;
}

function videosURL(ctx) {
  const base = (ctx.baseUrl || DEFAULT_BASE_URL).replace(/\/+$/, "").replace(/\/v1$/, "");
  return base + "/v1/videos";
}

function taskURL(ctx, id) {
  if (typeof id !== "string" || !TASK_ID.test(id)) throw new Error("invalid upstream video task ID");
  return videosURL(ctx) + "/" + id;
}

function authHeaders(ctx, accept) {
  return { Authorization: ctx.authHeader || "Bearer " + ctx.apiKey, Accept: accept };
}

function errorReason(ctx, source, fallback) {
  const error = source?.error;
  const errorMessage = isObject(error) ? error.message || error.detail || error.code : error;
  const raw = errorMessage || source?.fail_reason || source?.error_message || source?.reason || source?.message || source?.code;
  let reason = typeof raw === "string" || typeof raw === "number" ? String(raw) : "";
  if (ctx?.apiKey) reason = reason.split(ctx.apiKey).join("[REDACTED]");
  reason = reason
    .replace(/https?:\/\/[^\s"'<>）)\]}，。；！？、]+/gi, " ")
    .replace(/\bBearer\s+[^\s"'<>）)\]}，。；！？、]+/gi, "[REDACTED]")
    .replace(/\bsk-[A-Za-z0-9_-]+/gi, "[REDACTED]")
    .replace(/\(\s*\)|\[\s*\]|（\s*）/g, "")
    .replace(/\s+/g, " ")
    .replace(/\s+([,.;:!?，。；！？、])/g, "$1")
    .trim()
    .slice(0, 400);
  return reason || fallback;
}

export function buildSubmitRequest(ctx) {
  if (typeof ctx.publicTaskId !== "string" || !TASK_ID.test(ctx.publicTaskId)) throw new Error("public task ID is required for video submission");
  const body = submissionBody(ctx);
  for (const field of ["images", "videos", "audios"]) {
    if (!body[field].length) delete body[field];
  }
  return {
    url: videosURL(ctx),
    method: "POST",
    headers: {
      ...authHeaders(ctx, "application/json"),
      "Content-Type": "application/json; charset=utf-8",
      "Idempotency-Key": ctx.publicTaskId,
    },
    body,
    noRetry: true,
  };
}

export function parseSubmitResponse(ctx, response) {
  const body = response?.body;
  if (!Number.isInteger(response?.statusCode) || response.statusCode < 200 || response.statusCode >= 300 || !isObject(body)) {
    throw new Error(errorReason(ctx, body, "Upstream rejected video creation"));
  }
  // Poll and download with the creation ID, even when later replies display a different vendor task_id.
  const taskId = [body.id, body.task_id].find((id) => typeof id === "string" && TASK_ID.test(id));
  if (!taskId) {
    throw new Error(errorReason(ctx, body, "Upstream video creation response did not return a valid task ID"));
  }
  const result = parseTaskResult(ctx, body);
  if (result.status === "FAILURE") return { taskId, immediate: result };
  if (body.error && result.status === "UNKNOWN") throw new Error(errorReason(ctx, body, "Upstream rejected video creation"));
  let submittedSeconds;
  if (isObject(ctx?.requestBody)) {
    try {
      const u = extractUsage(ctx);
      if (typeof u?.seconds === "number" && Number.isFinite(u.seconds) && u.seconds > 0) {
        submittedSeconds = u.seconds;
      }
    } catch {}
  }
  const state = submittedSeconds !== undefined ? { submittedSeconds } : undefined;
  if (result.status !== "SUCCESS") return { taskId, ...(state ? { state } : {}) };
  const usage = completionFacts(body);
  const taskData = { usage };
  if (usage.seconds !== undefined) taskData.duration = usage.seconds;
  if (usage.resolution !== undefined) taskData.resolution = usage.resolution.toLowerCase();
  return { taskId, taskData, ...(state ? { state } : {}), immediate: result };
}

export function buildQueryRequest(ctx) {
  return { url: taskURL(ctx, ctx.taskId), method: "GET", headers: authHeaders(ctx, "application/json") };
}

export function parseTaskResult(ctx, body, response) {
  if (!isObject(body) || (response?.status && (response.status < 200 || response.status >= 300))) return { status: "UNKNOWN" };
  const progress = boundedNumber(body.progress, 0, 100);
  switch (typeof body.status === "string" ? body.status.toLowerCase() : "") {
    case "queued":
    case "pending":
      return { status: "QUEUED", progress: progress !== undefined ? progress + "%" : undefined };
    case "processing":
    case "in_progress":
      return { status: "IN_PROGRESS", progress: progress !== undefined ? progress + "%" : undefined };
    case "completed":
    case "succeeded":
      return body.error ? { status: "UNKNOWN" } : { status: "SUCCESS", progress: "100%" };
    case "failed":
    case "canceled":
    case "cancelled":
      return { status: "FAILURE", reason: errorReason(ctx, body, "Upstream video generation failed") };
    default:
      return { status: "UNKNOWN" };
  }
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return {};
  const body = submissionBody(ctx);
  return {
    count: 1,
    seconds: body.duration,
    resolution: billingResolution(body.resolution),
    input_images: body.images.length,
    input_videos: body.videos.length,
    input_audios: body.audios.length,
    // Reference URLs do not attest to media duration. Use an upstream measurement at settlement.
    input_video_seconds: 0,
  };
}

function completionFacts(body) {
  const usage = isObject(body.usage) ? body.usage : {};
  const facts = { count: 1 };
  const seconds = [usage.output_video_seconds, usage.generated_seconds, usage.seconds, body.duration, body.seconds, body.duration_seconds]
    .map((value) => boundedNumber(value, 1, MAX_SECONDS))
    .find((value) => value !== undefined);
  if (seconds !== undefined) facts.seconds = seconds;
  const resolution = billingResolution(usage.resolution) ?? billingResolution(body.resolution);
  if (resolution !== undefined) facts.resolution = resolution;
  for (const [field, measuredField] of [
    ["input_images", "reference_image_count"],
    ["input_videos", "reference_video_count"],
    ["input_audios", "reference_audio_count"],
  ]) {
    const count = boundedNumber(usage[measuredField], 0, MAX_REFERENCE_COUNT, true) ?? boundedNumber(usage[field], 0, MAX_REFERENCE_COUNT, true);
    if (count !== undefined) facts[field] = count;
  }
  const inputSeconds = [
    usage.reference_video_seconds,
    usage.input_video_seconds,
    usage.input_seconds,
    body.reference_video_seconds,
    body.input_video_seconds,
    body.input_seconds,
  ]
    .map((value) => boundedNumber(value, 0, MAX_SECONDS))
    .find((value) => value !== undefined);
  if (inputSeconds !== undefined) facts.input_video_seconds = inputSeconds;
  return facts;
}

export function extractUsageOnComplete(ctx, result, body) {
  if (result?.status !== "SUCCESS" || !isObject(body)) return null;
  const facts = completionFacts(body);
  const submittedSeconds = ctx?.state?.submittedSeconds;
  if (facts.seconds !== undefined && typeof submittedSeconds === "number" && Number.isFinite(submittedSeconds) && submittedSeconds > 0) {
    facts.seconds = Math.max(facts.seconds, submittedSeconds);
  }
  return facts;
}

export function listArtifacts(task) {
  return task.status === "SUCCESS" ? [{ key: "video", type: "video", mimeType: "video/mp4" }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  return {
    url: taskURL(ctx, ctx.upstreamTaskId) + "/content",
    method: ctx.clientRequest?.method === "HEAD" ? "HEAD" : "GET",
    headers: authHeaders(ctx, "video/mp4"),
  };
}

export const protocols = {
  openai_video: {
    decodeRequest(ctx) {
      if (ctx.stream) throw new Error("Video generation is asynchronous");
      const input = ctx.body;
      let request;
      if (input?.kind === "json") {
        request = input.value;
      } else if (input?.kind === "multipart") {
        if (input.files?.length) throw new Error("Upload media first and supply the returned media URLs");
        request = Object.create(null);
        for (const [field, values] of Object.entries(input.fields || {})) {
          if (MEDIA_FIELDS.has(field)) {
            const first = values.length === 1 ? values[0].trimStart()[0] : "";
            request[field] = first === "[" || first === "{" ? JSON.parse(values[0]) : values;
            continue;
          }
          if (values.length !== 1) throw new Error("multipart video fields must be provided once");
          const value = values[0];
          if (field === "metadata") {
            request[field] = JSON.parse(value);
          } else if (field === "generateAudio" || field === "generate_audio") {
            request[field] = value === "true" ? true : value === "false" ? false : value;
          } else {
            request[field] = value;
          }
        }
      } else {
        throw new Error("JSON or multipart body required");
      }
      const requestBody = normalizeRequest(request);
      if (ctx.upstreamModel) validateModelOptions(requestBody, MODEL_SETTINGS.get(ctx.upstreamModel));
      const referenceMode = ["reference", "omni_reference"].includes(request.metadata?.omni_reference_task_type);
      const reference =
        requestBody.videos.length || requestBody.audios.length || requestBody.images.length > 1 || (referenceMode && requestBody.images.length > 0);
      const picture = requestBody.first_image || requestBody.last_image || requestBody.images.length;
      const action = reference ? "reference_to_video" : picture ? "image_to_video" : "text_to_video";
      return { kind: "submit", model: ctx.model, action, requestBody };
    },
    render(ctx, task) {
      const output = { object: "video" };
      const seconds = boundedNumber(task.data?.duration ?? task.data?.seconds, 1, MAX_SECONDS);
      if (seconds !== undefined) output.seconds = String(seconds);
      const resolution = billingResolution(task.data?.resolution);
      if (resolution) output.resolution = resolution.toLowerCase();
      if (task.status === "SUCCESS") {
        const origin = typeof ctx.serverAddress === "string" ? ctx.serverAddress.replace(/\/+$/, "") : "";
        output.url = origin + "/v1/videos/" + encodeURIComponent(task.task_id) + "/content";
        output.video_url = output.url;
      }
      if (task.status === "FAILURE") {
        output.error = {
          code: "video_generation_failed",
          message: errorReason(null, task.fail_reason ? { message: task.fail_reason } : task.data, "Upstream video generation failed"),
        };
      }
      return output;
    },
  },
};
