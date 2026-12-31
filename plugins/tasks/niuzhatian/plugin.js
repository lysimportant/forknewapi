/**
 * 牛炸天（niuzhatian.com）统一视频与图片异步任务插件（API v1）。
 *
 * 接口约定（依据 https://www.niuzhatian.com/docs）：
 *   模型目录：GET  /v1/models（顶层 type 为 "video" 或 "image"）
 *   上传素材：POST /v1/media?type={image|audio|video}&name={filename}（原始二进制）
 *   创建任务：POST /v1/generations（支持 Idempotency-Key）
 *   查询任务：GET  /v1/generations/{id}
 *   获取产物：GET  /v1/generations/{id}/content（需 Bearer 鉴权）
 *
 * 视频通过 __mediaUpload 占位符在宿主 BuildRequestBody 阶段将 URL、multipart 文件或
 * data URL 转为 /v1/media 上传并替换为 {id, type}；图片通过 __urlRef / __fileRef 将
 * 非 yk: 模型的参考图转换为 data URL（yk: 模型直传 HTTPS URL）。
 * 模型通过 channel + /v1/models 动态发现，不维护静态白名单，保留精确大小写。
 */

const DEFAULT_BASE_URL = "https://niuzhatian.com";
const MIN_DURATION = 1;
const MAX_DURATION = 3600;
const DEFAULT_BILLING_SECONDS = 5;
const MAX_MEDIA_ITEMS = 60;

const MAX_VIDEO_IMAGE_BYTES = 20 * 1024 * 1024;
const MAX_VIDEO_AUDIO_BYTES = 15 * 1024 * 1024;
const MAX_VIDEO_VIDEO_BYTES = 50 * 1024 * 1024;
const MAX_IMAGE_REF_BYTES = 5 * 1024 * 1024;

const BILLING_RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];

const VIDEO_PIXEL_SIZES = {
  "1280x720": { resolution: "720p", ratio: "16:9" },
  "720x1280": { resolution: "720p", ratio: "9:16" },
  "1920x1080": { resolution: "1080p", ratio: "16:9" },
  "1080x1920": { resolution: "1080p", ratio: "9:16" },
};

const RESOLUTION_LABELS = {
  "360P": { en: "360P", zh: "360P" },
  "480P": { en: "480P", zh: "480P" },
  "720P": { en: "720P", zh: "720P" },
  "768P": { en: "768P", zh: "768P" },
  "1080P": { en: "1080P", zh: "1080P" },
  "2K": { en: "2K", zh: "2K" },
  "4K": { en: "4K", zh: "4K" },
};

const VIDEO_USAGE_SCHEMA = {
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
    enum: BILLING_RESOLUTIONS,
    enumLabels: RESOLUTION_LABELS,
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
  input_video_seconds: {
    type: "number",
    unit: "second",
    description: { en: "Input video unit price", zh: "输入视频单价" },
  },
  input_audios: {
    type: "number",
    unit: "count",
    unitLabel: { en: "audio", zh: "段" },
    description: { en: "Input audio unit price", zh: "输入音频单价" },
  },
};

const VIDEO_USAGE_EXAMPLES = [
  { label: "360P · 5s", facts: { count: 1, seconds: 5, resolution: "360P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 } },
  { label: "720P · 5s", facts: { count: 1, seconds: 5, resolution: "720P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0 } },
  { label: "720P · 5s · 参考素材", facts: { count: 1, seconds: 5, resolution: "720P", input_images: 1, input_videos: 1, input_video_seconds: 0, input_audios: 1 } },
];

const IMAGE_USAGE_SCHEMA = {
  count: {
    type: "number",
    unit: "count",
    unitLabel: { en: "image", zh: "张" },
    description: { en: "Image generation unit price", zh: "图片生成单价" },
  },
  resolution_tier: {
    enum: ["1K", "2K", "4K"],
    enumLabels: {
      "1K": { en: "1K", zh: "1K" },
      "2K": { en: "2K", zh: "2K" },
      "4K": { en: "4K", zh: "4K" },
    },
    description: { en: "Output image resolution tier", zh: "输出图片分辨率档位" },
  },
};

const IMAGE_USAGE_EXAMPLES = [
  { label: "1K · 1张", facts: { count: 1, resolution_tier: "1K" } },
  { label: "2K · 1张", facts: { count: 1, resolution_tier: "2K" } },
  { label: "4K · 1张", facts: { count: 1, resolution_tier: "4K" } },
];

export const meta = {
  apiVersion: 1,
  key: "niuzhatian",
  name: { en: "Niuzhatian", zh: "牛炸天" },
  icon: "NZT",
  description: {
    en: "Niuzhatian unified video and image generation through OpenAI-compatible APIs",
    zh: "通过 OpenAI 兼容接口接入牛炸天视频与图片生成服务",
  },
  version: "1.0.0",
  author: { name: "new-api contributors" },
  website: "https://www.niuzhatian.com/docs",
  baseUrl: DEFAULT_BASE_URL,
  allowedHosts: ["niuzhatian.com", "www.niuzhatian.com"],
  auth: "api_key",
  modelRouting: "channel",
  models: [],
  modelDiscovery: { protocol: "openai", path: "/v1/models" },
  fetchMode: "per_task",
  requiredCapabilities: ["task-submit-no-retry@1"],
  protocols: ["openai_image", "openai_video"],
  usageSchema: VIDEO_USAGE_SCHEMA,
  usageExamples: VIDEO_USAGE_EXAMPLES,
  usageProfiles: [
    {
      modelTypes: ["image"],
      schema: IMAGE_USAGE_SCHEMA,
      examples: IMAGE_USAGE_EXAMPLES,
    },
    {
      modelTypes: ["video"],
      schema: VIDEO_USAGE_SCHEMA,
      examples: VIDEO_USAGE_EXAMPLES,
    },
  ],
};

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function trimmed(value) {
  return typeof value === "string" ? value.trim() : value === undefined || value === null ? "" : String(value).trim();
}

function isHTTPURL(value) {
  return typeof value === "string" && /^https?:\/\/[^\s/?#@]+(?:[/?][^\s]*)?$/i.test(value.trim());
}

function isDataURL(value) {
  return typeof value === "string" && /^data:[^;,]+;base64,[A-Za-z0-9+/=\s]+$/i.test(value.trim());
}

function apiBase(ctx) {
  const raw = trimmed((ctx && ctx.baseUrl) || DEFAULT_BASE_URL).replace(/\/+$/, "");
  if (!/^https?:\/\/[^\s/?#@]+(?:\/[^\s?#]*)?$/.test(raw)) {
    throw new Error("channel base URL must be an HTTP(S) API base without credentials, query or fragment");
  }
  return raw.replace(/\/v1$/i, "");
}

function hostOf(urlStr) {
  const match = String(urlStr || "").trim().match(/^https?:\/\/([^/?#@\s]+)/i);
  return match ? match[1].toLowerCase().replace(/:(80|443)$/, "") : "";
}

function authHeaders(ctx) {
  const apiKey = ctx && typeof ctx.apiKey === "string" ? ctx.apiKey.trim() : "";
  const authHeader = ctx && typeof ctx.authHeader === "string" ? ctx.authHeader.trim() : "";
  const key = (apiKey || authHeader).replace(/^Bearer(?:\s+|$)/i, "").trim();
  if (!key) throw new Error("Niuzhatian API key is required in channel settings");
  return { Authorization: "Bearer " + key };
}

function sanitizeError(value, apiKey) {
  let message = "";
  if (typeof value === "string") {
    message = value;
  } else if (isObject(value)) {
    if (typeof value.message === "string") message = value.message;
    else if (isObject(value.error) && typeof value.error.message === "string") message = value.error.message;
    else if (typeof value.error === "string") message = value.error;
    else if (typeof value.detail === "string") message = value.detail;
    else if (typeof value.code === "string") message = value.code;
  }
  message = trimmed(message);
  if (!message) return "";
  if (apiKey && trimmed(apiKey)) {
    message = message.split(trimmed(apiKey)).join("[redacted]");
  }
  return message
    .replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, "[url]")
    .replace(/Bearer\s+\S+/gi, "Bearer [redacted]")
    .replace(/\bnzt-[A-Za-z0-9_-]{3,}/gi, "[redacted]")
    .replace(/\bsk-[A-Za-z0-9_-]{4,}/gi, "[redacted]")
    .replace(/\s{2,}/g, " ")
    .trim();
}

function asInteger(value, field) {
  if (typeof value === "number") {
    if (!Number.isSafeInteger(value)) throw new Error(field + " must be an integer");
    return value;
  }
  if (typeof value === "string" && /^-?\d+$/.test(value.trim())) return Number(value.trim());
  throw new Error(field + " must be an integer");
}

function normalizeDurationAlias(value) {
  if (typeof value === "string" && /^-?\d+$/.test(value.trim())) return Number(value.trim());
  return value;
}

function requestMetadata(request) {
  let metadata = request.metadata;
  if (metadata === undefined || metadata === null || metadata === "") return {};
  if (typeof metadata === "string") {
    try {
      metadata = JSON.parse(metadata);
    } catch {
      throw new Error("metadata must be a JSON object string");
    }
  }
  if (!isObject(metadata)) throw new Error("metadata must be a JSON object");
  return metadata;
}

function parameter(request, metadata, key) {
  const hasReq = request[key] !== undefined;
  const hasMeta = metadata[key] !== undefined;
  if (hasReq && hasMeta && JSON.stringify(request[key]) !== JSON.stringify(metadata[key])) {
    throw new Error(key + " conflicts with metadata." + key);
  }
  return hasReq ? request[key] : metadata[key];
}

function aliasValue(candidates) {
  let chosen;
  for (const candidate of candidates) {
    if (candidate.value === undefined) continue;
    if (chosen !== undefined && JSON.stringify(chosen) !== JSON.stringify(candidate.value)) {
      throw new Error(candidate.name + " conflicts with " + candidate.conflict);
    }
    if (chosen === undefined) chosen = candidate.value;
  }
  return chosen;
}

function decodedBody(body) {
  if (!body || !["json", "form", "multipart"].includes(body.kind)) {
    throw new Error("JSON, form, or multipart body required");
  }
  if (body.kind === "json") {
    if (!isObject(body.value)) throw new Error("JSON object required");
    return Object.assign({}, body.value);
  }
  const request = {};
  const fields = isObject(body.fields) ? body.fields : {};
  for (const key of Object.keys(fields)) {
    const cleanKey = key.replace(/\[\]$/, "");
    const values = Array.isArray(fields[key]) ? fields[key] : [fields[key]];
    if (values.length > 1 || key.endsWith("[]")) {
      request[cleanKey] = (Array.isArray(request[cleanKey]) ? request[cleanKey] : []).concat(values);
    } else if (values[0] !== undefined) {
      request[cleanKey] = values[0];
    }
  }
  if (Array.isArray(body.files) && body.files.length > 0) {
    request.__uploadedFiles = body.files.filter((f) => isObject(f) && trimmed(f.ref));
  }
  return request;
}

function extractMediaEntry(value, mediaType) {
  if (isObject(value)) {
    const directId = trimmed(value.id);
    if (directId && !value.url && !value.image_url && !value.video_url && !value.audio_url) {
      const entryType = trimmed(value.type).toLowerCase() || mediaType;
      if (!["image", "audio", "video"].includes(entryType)) {
        throw new Error("media type must be image, audio, or video");
      }
      return { kind: "id", id: directId, type: entryType };
    }
    if (trimmed(value.__fileRef)) {
      return { kind: "file", fileRef: trimmed(value.__fileRef), type: mediaType, filename: trimmed(value.filename) };
    }
    const fieldKey = mediaType === "image" ? "image_url" : mediaType === "video" ? "video_url" : "audio_url";
    let rawUrl = value[fieldKey] !== undefined ? value[fieldKey] : value.url;
    if (isObject(rawUrl)) rawUrl = rawUrl.url;
    return extractMediaEntry(rawUrl, mediaType);
  }
  if (typeof value === "string") {
    const s = value.trim();
    if (!s) throw new Error(mediaType + " media entry must not be empty");
    if (isHTTPURL(s)) return { kind: "url", url: s, type: mediaType };
    if (isDataURL(s)) return { kind: "dataUrl", dataUrl: s, type: mediaType };
    throw new Error(mediaType + " media items must be HTTP(S) URLs, base64 data URLs, or uploaded media IDs");
  }
  throw new Error("unsupported " + mediaType + " media entry");
}

function mediaEntries(value, mediaType) {
  if (value === undefined || value === null || value === "") return [];
  let source = value;
  if (typeof source === "string" && source.trim().startsWith("[")) {
    try {
      source = JSON.parse(source);
    } catch {
      throw new Error(mediaType + " media list must be a JSON array");
    }
  }
  const items = Array.isArray(source) ? source : [source];
  if (items.length > MAX_MEDIA_ITEMS) throw new Error(mediaType + " media list has too many items");
  return items.map((item) => extractMediaEntry(item, mediaType));
}

function classifyUploadedFile(file) {
  const field = trimmed(file.field).toLowerCase();
  const mime = trimmed(file.mimeType).toLowerCase();
  if (mime.startsWith("audio/") || field.includes("audio")) return "audio";
  if (mime.startsWith("video/") || field.includes("video")) return "video";
  return "image";
}

function contentInputs(request, metadata) {
  let supplied = parameter(request, metadata, "content");
  if (typeof supplied === "string") {
    try {
      supplied = JSON.parse(supplied);
    } catch {
      throw new Error("content must be a JSON array");
    }
  }
  if (supplied === undefined || supplied === null) return [];
  if (!Array.isArray(supplied)) throw new Error("content must be an array");
  if (supplied.length > MAX_MEDIA_ITEMS) throw new Error("content has too many items");
  return supplied.map((item) => {
    if (typeof item === "string") return { type: "text", text: item };
    if (!isObject(item)) throw new Error("invalid content item");
    if (["text", "input_text"].includes(item.type) && typeof item.text === "string") {
      return { type: "text", text: item.text };
    }
    const normalizedType = { input_image: "image_url", input_video: "video_url", input_audio: "audio_url" }[item.type] || item.type;
    const roleMap = {
      image_url: { mediaType: "image", roles: ["first_frame", "last_frame", "reference_image"] },
      video_url: { mediaType: "video", roles: ["reference_video"] },
      audio_url: { mediaType: "audio", roles: ["reference_audio"] },
    };
    const spec = roleMap[normalizedType];
    if (!spec) throw new Error("unsupported content item type: " + item.type);
    const role = item.role === undefined ? spec.roles[spec.roles.length - 1] : trimmed(item.role);
    if (!spec.roles.includes(role)) throw new Error("unsupported " + normalizedType + " role: " + role);
    const rawSource = item[normalizedType] !== undefined ? item[normalizedType] : item.url;
    return { type: normalizedType, role: role, entry: extractMediaEntry(rawSource, spec.mediaType) };
  });
}

function collectInputs(request, metadata) {
  const content = contentInputs(request, metadata);
  const texts = [];
  for (const item of content) {
    if (item.type === "text" && trimmed(item.text)) texts.push(trimmed(item.text));
  }
  if (!texts.length) {
    const promptVal = parameter(request, metadata, "prompt");
    const fallback = trimmed(promptVal === undefined ? request.input : promptVal);
    if (fallback) texts.push(fallback);
  }

  const first = [];
  const singleImages = [];
  const last = [];
  const images = [];
  const videos = [];
  const audios = [];
  const directMedia = [];

  for (const item of content) {
    if (item.type === "image_url") {
      if (item.role === "first_frame") first.push(item.entry);
      else if (item.role === "last_frame") last.push(item.entry);
      else images.push(item.entry);
    } else if (item.type === "video_url") {
      videos.push(item.entry);
    } else if (item.type === "audio_url") {
      audios.push(item.entry);
    }
  }

  const firstRaw = aliasValue([
    { name: "first_frame_image", value: parameter(request, metadata, "first_frame_image"), conflict: "first_image" },
    { name: "first_frame", value: parameter(request, metadata, "first_frame"), conflict: "first_image" },
    { name: "first_image", value: parameter(request, metadata, "first_image"), conflict: "first_frame" },
  ]);
  for (const entry of mediaEntries(firstRaw, "image")) first.push(entry);

  const lastRaw = aliasValue([
    { name: "last_frame_image", value: parameter(request, metadata, "last_frame_image"), conflict: "last_image" },
    { name: "last_frame", value: parameter(request, metadata, "last_frame"), conflict: "last_image" },
    { name: "last_image", value: parameter(request, metadata, "last_image"), conflict: "last_frame" },
  ]);
  for (const entry of mediaEntries(lastRaw, "image")) last.push(entry);

  const imgListRaw = aliasValue([
    { name: "reference_images", value: parameter(request, metadata, "reference_images"), conflict: "images" },
    { name: "images", value: parameter(request, metadata, "images"), conflict: "reference_images" },
  ]);
  for (const entry of mediaEntries(imgListRaw, "image")) images.push(entry);
  for (const entry of mediaEntries(parameter(request, metadata, "input_reference"), "image")) singleImages.push(entry);
  for (const entry of mediaEntries(parameter(request, metadata, "image"), "image")) singleImages.push(entry);

  const vidListRaw = aliasValue([
    { name: "reference_videos", value: parameter(request, metadata, "reference_videos"), conflict: "videos" },
    { name: "videos", value: parameter(request, metadata, "videos"), conflict: "reference_videos" },
  ]);
  for (const entry of mediaEntries(vidListRaw, "video")) videos.push(entry);
  const vidSingleRaw = aliasValue([
    { name: "reference_video", value: parameter(request, metadata, "reference_video"), conflict: "video" },
    { name: "video", value: parameter(request, metadata, "video"), conflict: "reference_video" },
  ]);
  for (const entry of mediaEntries(vidSingleRaw, "video")) videos.push(entry);

  const audListRaw = aliasValue([
    { name: "reference_audios", value: parameter(request, metadata, "reference_audios"), conflict: "audios" },
    { name: "audios", value: parameter(request, metadata, "audios"), conflict: "reference_audios" },
  ]);
  for (const entry of mediaEntries(audListRaw, "audio")) audios.push(entry);
  const audSingleRaw = aliasValue([
    { name: "reference_audio", value: parameter(request, metadata, "reference_audio"), conflict: "audio" },
    { name: "audio", value: parameter(request, metadata, "audio"), conflict: "reference_audio" },
  ]);
  for (const entry of mediaEntries(audSingleRaw, "audio")) audios.push(entry);

  const rawMedia = parameter(request, metadata, "media");
  if (rawMedia !== undefined && rawMedia !== null && rawMedia !== "") {
    if (!Array.isArray(rawMedia)) throw new Error("media must be an array");
    for (const item of rawMedia) {
      if (!isObject(item) || !trimmed(item.id)) throw new Error("media items must include a non-empty id");
      const type = trimmed(item.type).toLowerCase();
      if (!["image", "audio", "video"].includes(type)) throw new Error("media items type must be image, audio, or video");
      directMedia.push({ kind: "id", id: trimmed(item.id), type: type });
    }
  }

  const uploadedFiles = Array.isArray(request.__uploadedFiles) ? request.__uploadedFiles : [];
  for (const file of uploadedFiles) {
    const type = classifyUploadedFile(file);
    const field = trimmed(file.field).toLowerCase();
    const entry = { kind: "file", fileRef: trimmed(file.ref), type: type, filename: trimmed(file.filename) };
    if (type === "video") videos.push(entry);
    else if (type === "audio") audios.push(entry);
    else if (field.includes("first")) first.push(entry);
    else if (field.includes("last")) last.push(entry);
    else images.push(entry);
  }

  return { texts, first, singleImages, last, images, videos, audios, directMedia };
}

function billingResolutionFromString(value) {
  const raw = trimmed(value).toUpperCase();
  if (BILLING_RESOLUTIONS.includes(raw)) return raw;
  return "";
}

function imageTierFromSize(value) {
  const s = trimmed(value).toLowerCase();
  if (!s) return "";
  if (s === "4k" || s === "4096") return "4K";
  if (s === "2k" || s === "2048") return "2K";
  if (s === "1k" || s === "1024") return "1K";
  const match = s.match(/^(\d+)\s*x\s*(\d+)$/);
  if (match) {
    const w = Number(match[1]);
    const h = Number(match[2]);
    if (w > 0 && h > 0) {
      const area = w * h;
      const longSide = Math.max(w, h);
      if (area >= 9000000 || longSide >= 3840) return "4K";
      if (area >= 2500000 || longSide >= 1920) return "2K";
      return "1K";
    }
  }
  return "";
}

function isImageAction(action) {
  const s = trimmed(action).toLowerCase();
  return s === "image_generation" || s === "image_edit" || s.includes("image");
}

function isVideoAction(action) {
  const s = trimmed(action).toLowerCase();
  return s === "text_to_video" || s === "image_to_video" || s === "reference_to_video" || s.includes("video");
}

function requestKind(ctx) {
  const action = trimmed(ctx && ctx.action);
  if (isImageAction(action) && !isVideoAction(action)) return "image";
  if (isVideoAction(action)) return "video";
  return "video";
}

function normalizeImageRequest(request, metadata, modelId) {
  const inputs = collectInputs(request, metadata);
  if (!inputs.texts.length) throw new Error("prompt is required");
  if (inputs.videos.length || inputs.audios.length) {
    throw new Error("image models accept image references only");
  }
  const nRaw = parameter(request, metadata, "n");
  if (nRaw !== undefined && asInteger(nRaw, "n") !== 1) {
    throw new Error("n greater than 1 is not supported");
  }
  const rawSize = trimmed(parameter(request, metadata, "size"));
  const rawRes = trimmed(parameter(request, metadata, "resolution"));
  const rawImgSize = trimmed(parameter(request, metadata, "image_size"));
  const sizeCandidates = [
    { name: "size", value: rawSize },
    { name: "resolution", value: rawRes },
    { name: "image_size", value: rawImgSize },
  ].filter((item) => item.value !== "");

  let resolvedTier = "";
  let firstCandidate = "";
  let firstName = "";
  for (const candidate of sizeCandidates) {
    const tier = imageTierFromSize(candidate.value);
    if (!firstCandidate) {
      firstCandidate = candidate.value;
      firstName = candidate.name;
    }
    if (tier) {
      if (resolvedTier && resolvedTier !== tier) {
        throw new Error(firstName + " conflicts with " + candidate.name);
      }
      resolvedTier = tier;
    } else if (!resolvedTier && candidate.value.toLowerCase() !== firstCandidate.toLowerCase()) {
      throw new Error(firstName + " conflicts with " + candidate.name);
    }
  }
  const size = resolvedTier || firstCandidate;
  const references = inputs.first.concat(inputs.singleImages, inputs.last, inputs.images);
  return {
    kind: "image",
    model: modelId,
    prompt: inputs.texts.join("\n"),
    size: size,
    resolutionTier: resolvedTier || "1K",
    references: references,
  };
}

function normalizeVideoRequest(request, metadata, modelId) {
  const inputs = collectInputs(request, metadata);
  if (!inputs.texts.length) throw new Error("prompt is required");
  const prompt = inputs.texts.join("\n");

  const durationRaw = aliasValue([
    { name: "seconds", value: normalizeDurationAlias(parameter(request, metadata, "seconds")), conflict: "duration" },
    { name: "duration", value: normalizeDurationAlias(parameter(request, metadata, "duration")), conflict: "seconds" },
    { name: "duration_seconds", value: normalizeDurationAlias(parameter(request, metadata, "duration_seconds")), conflict: "seconds" },
  ]);
  let duration;
  if (durationRaw !== undefined && durationRaw !== null && durationRaw !== "") {
    duration = asInteger(durationRaw, "duration");
    if (duration < MIN_DURATION || duration > MAX_DURATION) {
      throw new Error("duration must be between " + MIN_DURATION + " and " + MAX_DURATION + " seconds");
    }
  }

  const rawSize = trimmed(parameter(request, metadata, "size"));
  const rawResolution = trimmed(parameter(request, metadata, "resolution"));
  let aspectRatio = trimmed(aliasValue([
    { name: "aspect_ratio", value: parameter(request, metadata, "aspect_ratio"), conflict: "ratio" },
    { name: "ratio", value: parameter(request, metadata, "ratio"), conflict: "aspect_ratio" },
  ]));
  let resolution = "";
  if (rawSize && rawResolution) {
    const mapped = VIDEO_PIXEL_SIZES[rawSize.toLowerCase()];
    if (mapped && mapped.resolution === rawResolution.toLowerCase()) {
      resolution = mapped.resolution;
      if (!aspectRatio) aspectRatio = mapped.ratio;
    } else if (rawSize.toLowerCase() === rawResolution.toLowerCase()) {
      resolution = rawResolution.toLowerCase();
    } else {
      throw new Error("size conflicts with resolution");
    }
  } else if (rawSize) {
    const mapped = VIDEO_PIXEL_SIZES[rawSize.toLowerCase()];
    if (mapped) {
      resolution = mapped.resolution;
      if (!aspectRatio) aspectRatio = mapped.ratio;
    } else {
      resolution = rawSize.toLowerCase();
    }
  } else if (rawResolution) {
    resolution = rawResolution.toLowerCase();
  }

  let generationMode = trimmed(parameter(request, metadata, "generation_mode")).toLowerCase();
  if (generationMode && !["reference", "first_frame", "first_last_frame"].includes(generationMode)) {
    throw new Error("generation_mode must be reference, first_frame, or first_last_frame");
  }
  const hasOtherRefs = inputs.images.length > 0 || inputs.videos.length > 0 || inputs.audios.length > 0 || inputs.directMedia.length > 0;
  let orderedMedia;
  if (!generationMode) {
    if (inputs.first.length === 1 && inputs.last.length === 1 && inputs.singleImages.length === 0 && !hasOtherRefs) {
      generationMode = "first_last_frame";
      orderedMedia = [inputs.first[0], inputs.last[0]];
    } else if (inputs.first.length === 0 && inputs.singleImages.length === 1 && inputs.last.length === 1 && !hasOtherRefs) {
      generationMode = "first_last_frame";
      orderedMedia = [inputs.singleImages[0], inputs.last[0]];
    } else if (inputs.first.length === 1 && inputs.last.length === 0 && inputs.singleImages.length === 0 && !hasOtherRefs) {
      generationMode = "first_frame";
      orderedMedia = [inputs.first[0]];
    } else if (inputs.first.length === 0 && inputs.singleImages.length === 1 && inputs.last.length === 0 && !hasOtherRefs && !/@图片\d*/.test(prompt)) {
      generationMode = "first_frame";
      orderedMedia = [inputs.singleImages[0]];
    } else if (inputs.first.length || inputs.singleImages.length || inputs.last.length || hasOtherRefs) {
      generationMode = "reference";
      orderedMedia = inputs.first.concat(inputs.singleImages, inputs.last, inputs.images, inputs.videos, inputs.audios, inputs.directMedia);
    } else {
      orderedMedia = [];
    }
  } else {
    orderedMedia = inputs.first.concat(inputs.singleImages, inputs.last, inputs.images, inputs.videos, inputs.audios, inputs.directMedia);
  }

  let inputImages = inputs.first.length + inputs.singleImages.length + inputs.last.length + inputs.images.length;
  let inputVideos = inputs.videos.length;
  let inputAudios = inputs.audios.length;
  for (const item of inputs.directMedia) {
    if (item.type === "image") inputImages++;
    else if (item.type === "video") inputVideos++;
    else if (item.type === "audio") inputAudios++;
  }

  return {
    kind: "video",
    model: modelId,
    prompt: prompt,
    duration: duration,
    resolution: resolution,
    billingResolution: billingResolutionFromString(resolution),
    aspectRatio: aspectRatio,
    generationMode: generationMode,
    media: orderedMedia,
    inputImages: inputImages,
    inputVideos: inputVideos,
    inputAudios: inputAudios,
  };
}

function normalizeRequest(request, modelId, kind) {
  if (!isObject(request)) throw new Error("request body must be an object");
  const model = trimmed(modelId || request.model);
  if (!model) throw new Error("model is required");
  const metadata = requestMetadata(request);
  if (kind === "image") return normalizeImageRequest(request, metadata, model);
  return normalizeVideoRequest(request, metadata, model);
}

function mediaMaxBytes(type) {
  if (type === "audio") return MAX_VIDEO_AUDIO_BYTES;
  if (type === "video") return MAX_VIDEO_VIDEO_BYTES;
  return MAX_VIDEO_IMAGE_BYTES;
}

function defaultMediaFilename(type, index) {
  const ext = type === "audio" ? ".mp3" : type === "video" ? ".mp4" : ".jpg";
  return type + "-" + (index + 1) + ext;
}

function buildVideoMediaPlaceholder(entry, index, base, headers) {
  if (entry.kind === "id") {
    return { id: entry.id, type: entry.type };
  }
  const filename = entry.filename || defaultMediaFilename(entry.type, index);
  const uploadSpec = {
    uploadUrl: base + "/v1/media?type=" + encodeURIComponent(entry.type) + "&name=" + encodeURIComponent(filename),
    headers: headers,
    mediaType: entry.type,
    filename: filename,
    maxBytes: mediaMaxBytes(entry.type),
    responseIdField: "id",
    resultTemplate: { type: entry.type },
  };
  if (entry.kind === "url") uploadSpec.sourceUrl = entry.url;
  else if (entry.kind === "file") uploadSpec.fileRef = entry.fileRef;
  else if (entry.kind === "dataUrl") uploadSpec.dataUrl = entry.dataUrl;
  else throw new Error("unsupported media entry kind");
  return { __mediaUpload: uploadSpec };
}

function buildImageReference(entry, modelId) {
  if (entry.kind === "dataUrl") return entry.dataUrl;
  if (entry.kind === "file") return { __fileRef: entry.fileRef, encoding: "dataUrl" };
  if (entry.kind === "url") {
    if (trimmed(modelId).toLowerCase().startsWith("yk:")) {
      return entry.url;
    }
    return { __urlRef: entry.url, encoding: "dataUrl", maxBytes: MAX_IMAGE_REF_BYTES };
  }
  throw new Error("image reference must be a data URL, HTTP(S) URL, or uploaded image file");
}

function positiveSeconds(value) {
  if (value === undefined || value === null || value === "") return 0;
  const num = Number(value);
  return Number.isFinite(num) && num > 0 ? num : 0;
}

function taskKindFrom(ctx, body) {
  if (isObject(body)) {
    const t = trimmed(body.type).toLowerCase();
    if (t === "image" || t === "video") return t;
  }
  const state = ctx && ctx.state;
  if (isObject(state) && (state.kind === "image" || state.kind === "video")) return state.kind;
  const data = ctx && ctx.data;
  if (isObject(data)) {
    const t = trimmed(data.type).toLowerCase();
    if (t === "image" || t === "video") return t;
  }
  return requestKind(ctx);
}

function submittedSecondsFrom(ctx) {
  const state = ctx && ctx.state;
  if (isObject(state)) {
    const s = positiveSeconds(state.submittedSeconds);
    if (s > 0) return s;
  }
  const data = ctx && ctx.data;
  if (isObject(data)) {
    const s = positiveSeconds(data.duration || data.seconds);
    if (s > 0) return s;
  }
  return 0;
}

function extractUpstreamSeconds(body) {
  if (!isObject(body)) return 0;
  return (
    positiveSeconds(body.duration) ||
    positiveSeconds(body.duration_seconds) ||
    positiveSeconds(body.seconds) ||
    (isObject(body.usage) && positiveSeconds(body.usage.seconds || body.usage.duration)) ||
    0
  );
}

function buildContentURL(ctx, taskId) {
  const base = apiBase(ctx);
  const data = ctx && isObject(ctx.data) ? ctx.data : {};
  const resultUrl = trimmed(data.result_url);
  if (isHTTPURL(resultUrl)) {
    const resultHost = hostOf(resultUrl);
    const baseHost = hostOf(base);
    if (resultHost === baseHost || resultHost === "niuzhatian.com" || resultHost === "www.niuzhatian.com") {
      return resultUrl;
    }
  }
  return base + "/v1/generations/" + encodeURIComponent(taskId) + "/content";
}

function submitStatusOK(statusCode) {
  return statusCode === undefined || (statusCode >= 200 && statusCode < 300);
}

export function buildSubmitRequest(ctx) {
  const model = trimmed(ctx.upstreamModel || ctx.model);
  const kind = requestKind(ctx);
  const facts = normalizeRequest(ctx.requestBody, model, kind);
  const base = apiBase(ctx);
  const headers = Object.assign(
    { "Content-Type": "application/json", Accept: "application/json" },
    authHeaders(ctx),
  );
  const publicTaskId = trimmed(ctx.publicTaskId);
  if (publicTaskId) headers["Idempotency-Key"] = publicTaskId;

  const body = { model: facts.model, prompt: facts.prompt };
  if (facts.kind === "image") {
    if (facts.size) body.size = facts.size;
    if (facts.references.length > 0) {
      body.reference_images = facts.references.map((entry) => buildImageReference(entry, facts.model));
    }
  } else {
    if (facts.resolution) body.resolution = facts.resolution;
    if (facts.duration !== undefined) body.duration = facts.duration;
    if (facts.aspectRatio) body.aspect_ratio = facts.aspectRatio;
    if (facts.generationMode) body.generation_mode = facts.generationMode;
    if (facts.media.length > 0) {
      body.media = facts.media.map((entry, idx) => buildVideoMediaPlaceholder(entry, idx, base, authHeaders(ctx)));
    }
  }

  return {
    url: base + "/v1/generations",
    method: "POST",
    headers: headers,
    body: body,
    noRetry: true,
  };
}

export function parseSubmitResponse(ctx, response) {
  const statusCode = response && response.statusCode;
  const apiKey = ctx && ctx.apiKey;
  if (!submitStatusOK(statusCode)) {
    const reason = sanitizeError(response && response.body, apiKey);
    throw new Error("Niuzhatian submit failed (HTTP " + statusCode + ")" + (reason ? ": " + reason : ""));
  }
  const body = response && response.body;
  if (!isObject(body)) throw new Error("Niuzhatian submit response must be a JSON object");
  const failure = sanitizeError(body.error, apiKey);
  if (failure) throw new Error(failure);
  const taskId = trimmed(body.id);
  if (!taskId) throw new Error("Niuzhatian submit response missing task id");

  const kind = taskKindFrom(ctx, body);
  let submittedSeconds = 0;
  if (kind === "video" && ctx && isObject(ctx.requestBody)) {
    try {
      const facts = normalizeVideoRequest(ctx.requestBody, requestMetadata(ctx.requestBody), trimmed(ctx.upstreamModel || ctx.model));
      submittedSeconds = positiveSeconds(facts.duration);
    } catch {
      submittedSeconds = positiveSeconds(ctx.requestBody.seconds || ctx.requestBody.duration);
    }
  }
  const state = { kind: kind };
  if (submittedSeconds > 0) state.submittedSeconds = submittedSeconds;

  const result = { taskId: taskId, taskData: body, state: state };
  const rawStatus = trimmed(body.status).toLowerCase();
  if (rawStatus === "succeeded" || rawStatus === "completed") {
    result.immediate = {
      status: "SUCCESS",
      progress: "100%",
      url: isHTTPURL(body.result_url) ? trimmed(body.result_url) : buildContentURL({ baseUrl: ctx && ctx.baseUrl, data: body }, taskId),
    };
  } else if (rawStatus === "failed" || rawStatus === "canceled" || rawStatus === "cancelled") {
    result.immediate = {
      status: "FAILURE",
      reason: sanitizeError(body.error, apiKey) || "Niuzhatian task failed",
    };
  }
  return result;
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return {};
  const model = trimmed(ctx.upstreamModel || ctx.model);
  const kind = requestKind(ctx);
  const facts = normalizeRequest(ctx.requestBody, model, kind);
  if (facts.kind === "image") {
    const usage = { count: 1 };
    if (facts.resolutionTier) usage.resolution_tier = facts.resolutionTier;
    return usage;
  }
  const usage = {
    count: 1,
    seconds: facts.duration !== undefined ? facts.duration : DEFAULT_BILLING_SECONDS,
    input_images: facts.inputImages,
    input_videos: facts.inputVideos,
    input_video_seconds: 0,
    input_audios: facts.inputAudios,
  };
  if (facts.billingResolution) usage.resolution = facts.billingResolution;
  return usage;
}

export function extractUsageOnComplete(ctx, result, body) {
  if (!result || result.status !== "SUCCESS") return null;
  const kind = taskKindFrom(ctx, body);
  if (kind === "image") return { count: 1 };
  const upstreamSeconds = extractUpstreamSeconds(body);
  const submittedSeconds = submittedSecondsFrom(ctx);
  if (upstreamSeconds > 0) {
    return { count: 1, seconds: Math.max(upstreamSeconds, submittedSeconds) };
  }
  if (submittedSeconds > 0) {
    return { count: 1, seconds: submittedSeconds };
  }
  return { count: 1 };
}

export function buildQueryRequest(ctx) {
  return {
    url: apiBase(ctx) + "/v1/generations/" + encodeURIComponent(trimmed(ctx.taskId)),
    method: "GET",
    headers: Object.assign({ Accept: "application/json" }, authHeaders(ctx)),
  };
}

export function parseTaskResult(ctx, body, response) {
  const statusCode = response && response.statusCode;
  const apiKey = ctx && ctx.apiKey;
  if (statusCode !== undefined && statusCode >= 400) {
    if (statusCode === 404 || statusCode === 410) {
      return { status: "FAILURE", reason: "upstream task was not found" };
    }
    const reason = sanitizeError(body, apiKey);
    throw new Error("Niuzhatian query failed (HTTP " + statusCode + ")" + (reason ? ": " + reason : ""));
  }
  if (!isObject(body)) return { status: "UNKNOWN", reason: "invalid task response" };

  const kind = taskKindFrom(ctx, body);
  const submittedSeconds = submittedSecondsFrom(ctx);
  const state = { kind: kind };
  if (submittedSeconds > 0) state.submittedSeconds = submittedSeconds;

  const rawStatus = trimmed(body.status).toLowerCase();
  const status = {
    queued: "QUEUED",
    pending: "QUEUED",
    processing: "IN_PROGRESS",
    in_progress: "IN_PROGRESS",
    succeeded: "SUCCESS",
    completed: "SUCCESS",
    failed: "FAILURE",
    canceled: "FAILURE",
    cancelled: "FAILURE",
  }[rawStatus];

  if (!status) {
    const failure = sanitizeError(body.error, apiKey);
    if (failure) return { status: "FAILURE", reason: failure, state: state };
    return { status: "UNKNOWN", reason: "unrecognized task status", state: state };
  }

  const out = { status: status, state: state };
  if (status === "FAILURE") {
    out.reason = sanitizeError(body.error, apiKey) || "upstream task failed";
    return out;
  }
  if (status === "SUCCESS") {
    const taskId = trimmed(body.id || (ctx && ctx.taskId));
    out.url = isHTTPURL(body.result_url) ? trimmed(body.result_url) : buildContentURL({ baseUrl: ctx && ctx.baseUrl, data: body }, taskId);
    out.progress = "100%";
    return out;
  }
  const progress = Number(body.progress);
  if (body.progress !== null && body.progress !== undefined && Number.isFinite(progress) && progress >= 0 && progress < 100) {
    out.progress = Math.floor(progress) + "%";
  }
  return out;
}

export function listArtifacts(task) {
  if (!task || task.status !== "SUCCESS") return [];
  const kind = taskKindFrom(task, task.data);
  if (kind === "image") return [{ key: "image", type: "image" }];
  return [{ key: "video", type: "video", mimeType: "video/mp4" }];
}

export function buildContentRequest(ctx) {
  const kind = taskKindFrom(ctx, ctx && ctx.data);
  if (ctx.artifactKey !== kind) throw new Error("artifact_not_found");
  const taskId = trimmed(ctx.upstreamTaskId || (ctx.data && ctx.data.id));
  if (!taskId && !isHTTPURL(ctx.data && ctx.data.result_url)) {
    throw new Error("artifact_not_found");
  }
  return {
    url: buildContentURL(ctx, taskId),
    method: (ctx.clientRequest && ctx.clientRequest.method) || "GET",
    headers: authHeaders(ctx),
  };
}

export const protocols = {
  openai_image: {
    decodeRequest: function (ctx) {
      const request = decodedBody(ctx.body);
      const model = trimmed(ctx.upstreamModel || ctx.model || request.model);
      normalizeRequest(request, model, "image");
      return {
        kind: "submit",
        model: ctx.model || request.model,
        action: ctx.operation === "edit" ? "image_edit" : "image_generation",
        requestBody: Object.assign({}, request, { model: model }),
      };
    },
    render: function (ctx) {
      const artifact = ctx && ctx.artifacts && ctx.artifacts.image;
      if (artifact && isHTTPURL(artifact.url)) {
        return { data: [{ url: artifact.url, artifact_key: "image" }] };
      }
      return { data: [{ artifact_key: "image" }] };
    },
  },
  openai_video: {
    decodeRequest: function (ctx) {
      const request = decodedBody(ctx.body);
      const model = trimmed(ctx.upstreamModel || ctx.model || request.model);
      const facts = normalizeRequest(request, model, "video");
      const action =
        facts.inputVideos > 0 || facts.inputAudios > 0 || facts.inputImages > 1
          ? "reference_to_video"
          : facts.inputImages > 0
            ? "image_to_video"
            : "text_to_video";
      return {
        kind: "submit",
        model: ctx.model || request.model,
        action: action,
        requestBody: Object.assign({}, request, { model: model }),
      };
    },
    render: function (_ctx, task) {
      const statuses = {
        NOT_START: "queued",
        SUBMITTED: "queued",
        QUEUED: "queued",
        IN_PROGRESS: "in_progress",
        SUCCESS: "completed",
        FAILURE: "failed",
      };
      const output = {
        id: task.task_id,
        object: "video",
        model: (task.properties || {}).origin_model_name || "",
        status: statuses[task.status] || "unknown",
        progress: Number(String(task.progress || "0").replace("%", "")) || 0,
        created_at: Number(task.created_at || 0),
      };
      const completedAt = Number(task.finished_at || task.updated_at || 0);
      if (completedAt > 0) output.completed_at = completedAt;
      if (task.status === "FAILURE") {
        const rawReason =
          task.fail_reason ||
          (isObject(task.data) && (task.data.error || task.data.fail_reason || task.data.message)) ||
          "";
        output.error = {
          code: "video_generation_failed",
          message: sanitizeError(rawReason) || "Niuzhatian video generation failed",
        };
      }
      // Deliberately omit auth-requiring upstream /v1/generations/{id}/content URL
      // so video_access remains { "mode": "proxy" } and clients use /v1/videos/:id/content.
      return output;
    },
  },
};
