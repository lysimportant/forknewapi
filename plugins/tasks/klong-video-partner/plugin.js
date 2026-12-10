// Klong AI Official Downstream Video Plugin for New API (API v1)
// 小恐龙 API（https://api.klong.lat）官方全系视频下游对接插件 v1.2.0
//
// 快速安装（下游 New API 站长仅需 3 步）：
// 1. 在 New API 管理后台「任务插件」上传本文件并点击「启用」。
// 2. 在「渠道」新建渠道 -> 类型选「任务插件」，绑定「小恐龙视频官方插件」：
//    - 接口地址（Base URL）：https://api.klong.lat
//    - 密钥（API Key）：填入你在 https://api.klong.lat 创建的「视频分组」令牌
//    - 模型：一键填入全部 16 款模型并保存
// 3. 在「模型定价」中为各模型设置你的对外售价即可开卖（自动支持本地文件直传、Base64、按秒/一口价/参考视频实测补差计费、失败自动退费与后台制品预览）。

const DEFAULT_BASE_URL = "https://api.klong.lat";

const MAX_IMAGE_BYTES = 30 * 1024 * 1024;
const MAX_VIDEO_BYTES = 80 * 1024 * 1024;
const MAX_AUDIO_BYTES = 20 * 1024 * 1024;
const MAX_TOTAL_UPLOAD_BYTES = 100 * 1024 * 1024;
const MAX_INPUT_MEDIA = 128;
const BILLING_RESOLUTIONS = ["480P", "720P", "768P", "1080P", "2K", "4K"];

const MODEL_SPECS = {
  "grok-imagine-video-1.5": {
    billing: "per_second",
    defaultSeconds: 6,
    minSeconds: 1,
    maxSeconds: 15,
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "480p",
  },
  "minimax-h3": {
    billing: "per_second",
    defaultSeconds: 5,
    minSeconds: 3,
    maxSeconds: 15,
    resolutions: ["480p", "768p", "1088p", "1440p"],
    defaultResolution: "480p",
  },
  "seedance2.0-mini": {
    billing: "per_second",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 15,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
  },
  "seedance2.0-fast": {
    billing: "per_second",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 15,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
  },
  "seedance2.0-fast-fixed": {
    billing: "flat_plus_ref",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 15,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
  },
  "wan-3.0": {
    billing: "per_second",
    defaultSeconds: 5,
    minSeconds: 2,
    maxSeconds: 30,
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "480p",
  },
  "happywan": {
    billing: "per_second_plus_ref",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 45,
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "480p",
  },
  "happywan-fixed": {
    billing: "flat_plus_ref",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 45,
    resolutions: ["480p", "720p", "1080p"],
    defaultResolution: "480p",
  },
  "seedance2.0": {
    billing: "per_second",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 15,
    resolutions: ["480p", "720p", "1080p", "4k"],
    defaultResolution: "480p",
  },
  "seedance2.0-fixed": {
    billing: "flat_plus_ref",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 15,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
  },
  "seedance2.5-flash": {
    billing: "per_second",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["480p", "720p"],
    defaultResolution: "480p",
  },
  "seedance2.5": {
    billing: "per_second",
    defaultSeconds: 4,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["480p", "720p", "1080p", "4k"],
    defaultResolution: "480p",
  },
  "muse-video": {
    billing: "per_request",
    defaultSeconds: 6,
    minSeconds: 1,
    maxSeconds: 30,
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
  },
  "seedance2.5-flash-fixed": {
    billing: "per_request",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["720p"],
    defaultResolution: "720p",
  },
  "seedance2.5-fixed": {
    billing: "per_request",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["720p"],
    defaultResolution: "720p",
  },
  "magi2": {
    billing: "per_request",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["1080p"],
    defaultResolution: "1080p",
  },
};

const ALL_MODELS = Object.keys(MODEL_SPECS);
const MODEL_CASES = new Map(ALL_MODELS.map((m) => [m.toLowerCase(), m]));

const ALLOWED_FIELDS = new Set([
  "model", "prompt", "seconds", "duration", "size", "resolution", "ratio", "aspect_ratio", "orientation", "n",
  "enable_audio", "extra_parameters", "watermark",
  "task_mode", "mode", "video_url",
  "input_reference", "image", "image_url", "reference_image",
  "first_frame", "firstFrame", "start_image_url",
  "last_frame", "lastFrame", "end_image_url",
  "images", "reference_images", "referenceImages", "reference_image_urls",
  "video", "videos", "reference_videos", "referenceVideos",
  "audio", "audios", "reference_audios", "referenceAudios",
  "references", "filePaths", "file_paths",
  "seed", "style", "extra", "metadata",
]);

const ARRAY_FORM_FIELDS = new Set([
  "images", "reference_images", "referenceImages", "reference_image_urls",
  "videos", "reference_videos", "referenceVideos",
  "audios", "reference_audios", "referenceAudios",
  "filePaths", "file_paths",
]);

const JSON_FORM_FIELDS = new Set([
  "references", "extra", "extra_parameters", "metadata",
  "images", "reference_images", "referenceImages", "reference_image_urls",
  "videos", "reference_videos", "referenceVideos",
  "audios", "reference_audios", "referenceAudios",
  "filePaths", "file_paths",
]);

const SINGLE_FILE_FIELDS = new Set([
  "input_reference", "image", "reference_image",
  "first_frame", "firstFrame", "start_image_url",
  "last_frame", "lastFrame", "end_image_url",
  "video", "video_url", "audio",
]);

const MULTI_FILE_FIELDS = new Set([
  "images", "reference_images", "referenceImages",
  "videos", "reference_videos", "referenceVideos",
  "audios", "reference_audios", "referenceAudios",
]);

function billingResolution(raw) {
  const key = typeof raw === "string" ? raw.trim().toLowerCase() : "";
  switch (key) {
    case "480p":
      return "480P";
    case "720p":
      return "720P";
    case "768p":
      return "768P";
    case "1080p":
    case "1088p":
      return "1080P";
    case "2k":
    case "1440p":
      return "2K";
    case "4k":
    case "2160p":
      return "4K";
    default:
      return "480P";
  }
}

export const meta = {
  apiVersion: 1,
  key: "klong-video-partner",
  name: "小恐龙视频官方插件",
  description: {
    en: "Official Klong API downstream video plugin supporting all 16 models, direct file uploads, Base64, and measured reference-video billing.",
    zh: "小恐龙 API（api.klong.lat）官方全系视频下游对接插件，一键支持全部 16 款模型、本地文件直传、Base64、阶梯/参考视频结算与制品预览。",
  },
  version: "1.3.0",
  author: {name: "Klong AI"},
  baseUrl: DEFAULT_BASE_URL,
  upstreams: ["vendor", "new_api"],
  models: ALL_MODELS,
  fetchMode: "per_task",
  protocols: ["openai_video"],
  auth: "api_key",
  usageSchema: {
    count: {
      type: "number",
      unit: "count",
      unitLabel: {en: "video", zh: "条"},
      description: {en: "Video generation unit price", zh: "视频生成单价"},
    },
    seconds: {
      type: "number",
      unit: "second",
      description: {en: "Video generation unit price", zh: "视频生成单价"},
    },
    resolution: {
      enum: BILLING_RESOLUTIONS,
      enumLabels: {
        "480P": {en: "480P", zh: "480P"},
        "720P": {en: "720P", zh: "720P"},
        "768P": {en: "768P", zh: "768P"},
        "1080P": {en: "1080P", zh: "1080P"},
        "2K": {en: "2K", zh: "2K"},
        "4K": {en: "4K", zh: "4K"},
      },
      description: {en: "Output video resolution", zh: "输出视频分辨率"},
    },
    input_images: {
      type: "number",
      unit: "count",
      unitLabel: {en: "image", zh: "张"},
      description: {en: "Input image unit price", zh: "输入图片单价"},
    },
    input_videos: {
      type: "number",
      unit: "count",
      unitLabel: {en: "video", zh: "段"},
      description: {en: "Input video unit price", zh: "输入视频单价"},
    },
    input_video_seconds: {
      type: "number",
      unit: "second",
      description: {en: "Input video unit price", zh: "输入视频单价"},
    },
    input_audios: {
      type: "number",
      unit: "count",
      unitLabel: {en: "audio", zh: "段"},
      description: {en: "Input audio unit price", zh: "输入音频单价"},
    },
  },
  usageExamples: [
    {label: "480P · 5s", facts: {count: 1, seconds: 5, resolution: "480P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
    {label: "720P · 5s", facts: {count: 1, seconds: 5, resolution: "720P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
    {label: "768P · 5s", facts: {count: 1, seconds: 5, resolution: "768P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
    {label: "1080P · 5s", facts: {count: 1, seconds: 5, resolution: "1080P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
    {label: "2K · 5s", facts: {count: 1, seconds: 5, resolution: "2K", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
    {label: "4K · 5s", facts: {count: 1, seconds: 5, resolution: "4K", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
  ],
};

function isObject(v) {
  return v !== null && typeof v === "object" && !Array.isArray(v);
}

function requiredString(v, name) {
  if (typeof v !== "string" || !v.trim()) throw new Error(name + " must be a non-empty string");
  return v.trim();
}

function canonicalModel(v) {
  const raw = requiredString(v, "model");
  const hit = MODEL_CASES.get(raw.toLowerCase());
  if (!hit) throw new Error("Unsupported video model: " + raw);
  return hit;
}

function parsePositiveInt(v, name) {
  if (typeof v !== "number" && !(typeof v === "string" && /^\d+$/.test(v.trim()))) {
    throw new Error(name + " must be a positive integer");
  }
  const n = Number(v);
  if (!Number.isSafeInteger(n) || n <= 0) throw new Error(name + " must be a positive integer");
  return n;
}

function inferFileCategoryAndMime(file) {
  const field = typeof file.field === "string" ? file.field.replace(/\[\]$/, "") : "";
  const rawMime = typeof file.mimeType === "string" ? file.mimeType.split(";")[0].trim().toLowerCase() : "";
  const fname = typeof file.filename === "string" ? file.filename.toLowerCase() : "";

  if (field === "video" || field === "video_url" || field === "videos" || field === "reference_videos" || field === "referenceVideos") {
    const mime = rawMime.startsWith("video/") ? rawMime : (fname.endsWith(".mov") ? "video/quicktime" : (fname.endsWith(".webm") ? "video/webm" : "video/mp4"));
    return {category: "video", mime, limit: MAX_VIDEO_BYTES};
  }
  if (field === "audio" || field === "audios" || field === "reference_audios" || field === "referenceAudios") {
    const mime = rawMime.startsWith("audio/") ? rawMime : (fname.endsWith(".wav") ? "audio/wav" : (fname.endsWith(".m4a") ? "audio/mp4" : "audio/mpeg"));
    return {category: "audio", mime, limit: MAX_AUDIO_BYTES};
  }
  if (rawMime.startsWith("video/") || /\.(mp4|mov|webm|avi|mpeg|mpg)$/.test(fname)) {
    const mime = rawMime.startsWith("video/") ? rawMime : (fname.endsWith(".mov") ? "video/quicktime" : "video/mp4");
    return {category: "video", mime, limit: MAX_VIDEO_BYTES};
  }
  if (rawMime.startsWith("audio/") || /\.(mp3|wav|m4a|aac|ogg|flac)$/.test(fname)) {
    const mime = rawMime.startsWith("audio/") ? rawMime : (fname.endsWith(".wav") ? "audio/wav" : "audio/mpeg");
    return {category: "audio", mime, limit: MAX_AUDIO_BYTES};
  }
  let imgMime = rawMime.startsWith("image/") ? rawMime : "image/jpeg";
  if (!rawMime.startsWith("image/")) {
    if (fname.endsWith(".png")) imgMime = "image/png";
    else if (fname.endsWith(".webp")) imgMime = "image/webp";
    else if (fname.endsWith(".gif")) imgMime = "image/gif";
  }
  return {category: "image", mime: imgMime, limit: MAX_IMAGE_BYTES};
}

function deriveResolutionFromSize(rawSize, spec) {
  if (typeof rawSize !== "string" || !rawSize.trim()) return undefined;
  const s = rawSize.trim().toLowerCase();
  if (spec.resolutions.includes(s)) return s;
  const adaptiveMatch = /^adaptive-(\d{3,4}p)$/.exec(s);
  if (adaptiveMatch && spec.resolutions.includes(adaptiveMatch[1])) return adaptiveMatch[1];
  const m = /^(\d{2,5})x(\d{2,5})$/.exec(s);
  if (!m) return undefined;
  const shortEdge = Math.min(Number(m[1]), Number(m[2]));
  if (shortEdge >= 2000 && spec.resolutions.includes("4k")) return "4k";
  if (shortEdge >= 1400 && spec.resolutions.includes("1440p")) return "1440p";
  if (shortEdge >= 1084 && spec.resolutions.includes("1088p")) return "1088p";
  if (shortEdge >= 1000 && spec.resolutions.includes("1080p")) return "1080p";
  if (shortEdge >= 750 && spec.resolutions.includes("768p")) return "768p";
  if (shortEdge >= 700 && spec.resolutions.includes("720p")) return "720p";
  return spec.defaultResolution;
}

function decodeBody(body) {
  if (!body) throw new Error("Request body is required");
  if (body.kind === "json") {
    if (!isObject(body.value)) throw new Error("JSON object body is required");
    return body.value;
  }
  if (body.kind !== "form" && body.kind !== "multipart") {
    throw new Error("A JSON or multipart/form-data body is required");
  }
  if (!isObject(body.fields)) throw new Error("Form fields are required");

  const out = {};
  for (const [rawKey, values] of Object.entries(body.fields)) {
    const key = rawKey.replace(/\[\]$/, "");
    if (!ALLOWED_FIELDS.has(key)) throw new Error("Unsupported field: " + rawKey);
    if (!Array.isArray(values) || !values.length || values.some((v) => typeof v !== "string")) {
      throw new Error("Invalid form field: " + rawKey);
    }
    if (JSON_FORM_FIELDS.has(key)) {
      if (values.length === 1) {
        const trimmed = values[0].trim();
        if (trimmed.startsWith("[") || trimmed.startsWith("{")) {
          try {
            out[key] = JSON.parse(trimmed);
            continue;
          } catch {
            throw new Error(key + " contains invalid JSON");
          }
        }
      }
      if (ARRAY_FORM_FIELDS.has(key)) {
        out[key] = values;
      } else {
        throw new Error(key + " must be JSON encoded in form requests");
      }
    } else {
      if (values.length !== 1) throw new Error("Each scalar form field must occur once: " + key);
      if (key === "enable_audio") {
        const low = values[0].trim().toLowerCase();
        out[key] = low === "false" || low === "0" ? false : true;
      } else {
        out[key] = values[0];
      }
    }
  }

  const uploadedFiles = body.kind === "multipart" && Array.isArray(body.files) ? body.files : [];
  if (uploadedFiles.length) {
    let totalBytes = 0;
    for (const file of uploadedFiles) {
      const cleanField = file && typeof file.field === "string" ? file.field.replace(/\[\]$/, "") : "";
      if (!isObject(file) || (!SINGLE_FILE_FIELDS.has(cleanField) && !MULTI_FILE_FIELDS.has(cleanField)) || typeof file.ref !== "string" || !file.ref.trim()) {
        throw new Error("Unsupported uploaded file field: " + (cleanField || "unknown"));
      }
      const info = inferFileCategoryAndMime(file);
      if (!Number.isSafeInteger(file.size) || file.size <= 0 || file.size > info.limit) {
        throw new Error("Uploaded " + info.category + " exceeds size limit (" + Math.round(info.limit / (1024 * 1024)) + " MiB)");
      }
      totalBytes += file.size;
      if (totalBytes > MAX_TOTAL_UPLOAD_BYTES) {
        throw new Error("Total uploaded media size exceeds 100 MiB");
      }
      const placeholder = {
        __fileRef: file.ref,
        encoding: "dataUrl",
        mimeType: info.mime,
        maxBytes: info.limit,
      };

      if (SINGLE_FILE_FIELDS.has(cleanField)) {
        if (cleanField === "input_reference" && out.input_reference !== undefined) {
          const prev = out.input_reference;
          delete out.input_reference;
          out.reference_images = (Array.isArray(out.reference_images) ? out.reference_images : []).concat([prev, placeholder]);
        } else if (out[cleanField] !== undefined) {
          throw new Error("Multiple files uploaded for scalar field: " + cleanField);
        } else {
          out[cleanField] = placeholder;
        }
      } else {
        const targetArrKey = info.category === "video"
          ? "reference_videos"
          : (info.category === "audio" ? "reference_audios" : "reference_images");
        out[targetArrKey] = (Array.isArray(out[targetArrKey]) ? out[targetArrKey] : []).concat([placeholder]);
      }
    }
  }
  return out;
}

function sanitizeAndNormalizeRequest(rawBody, modelValue) {
  if (!isObject(rawBody)) throw new Error("JSON object or multipart/form-data body is required");
  for (const key of Object.keys(rawBody)) {
    if (!ALLOWED_FIELDS.has(key)) throw new Error("Unsupported field: " + key);
  }
  const model = canonicalModel(modelValue || rawBody.model);
  const spec = MODEL_SPECS[model];

  const payload = {};
  for (const [k, v] of Object.entries(rawBody)) {
    if (v !== undefined) payload[k] = v;
  }
  payload.model = model;

  if (payload.seconds !== undefined && payload.duration !== undefined && Number(payload.seconds) !== Number(payload.duration)) {
    throw new Error("seconds conflicts with duration");
  }
  const rawSec = payload.seconds !== undefined ? payload.seconds : payload.duration;
  if (rawSec !== undefined) {
    const sec = parsePositiveInt(rawSec, "seconds");
    if (sec < spec.minSeconds || sec > spec.maxSeconds) {
      throw new Error("seconds must be between " + spec.minSeconds + " and " + spec.maxSeconds + " for " + model);
    }
    payload.seconds = sec;
  }
  if (payload.n !== undefined && parsePositiveInt(payload.n, "n") !== 1) {
    throw new Error("Only n=1 is supported");
  }
  return payload;
}

function countRefMedia(rawBody) {
  if (!isObject(rawBody)) {
    return {input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0};
  }
  let inputImages = 0;
  let inputVideos = 0;
  let inputAudios = 0;
  let inputVideoSeconds = 0;

  for (const k of ["input_reference", "image", "image_url", "reference_image"]) {
    if (rawBody[k] !== undefined && rawBody[k] !== null && rawBody[k] !== "") inputImages += 1;
  }
  for (const k of ["images", "reference_images", "referenceImages", "reference_image_urls"]) {
    if (Array.isArray(rawBody[k])) inputImages += rawBody[k].length;
  }
  if (rawBody.video !== undefined && rawBody.video !== null && rawBody.video !== "") inputVideos += 1;
  for (const k of ["reference_videos", "referenceVideos", "videos"]) {
    if (!Array.isArray(rawBody[k])) continue;
    inputVideos += rawBody[k].length;
    for (const item of rawBody[k]) {
      if (!isObject(item)) continue;
      const dur = Number(item.duration_seconds !== undefined ? item.duration_seconds : item.durationSeconds !== undefined ? item.durationSeconds : item.duration);
      if (Number.isFinite(dur) && dur > 0) inputVideoSeconds += dur;
    }
  }
  if (rawBody.audio !== undefined && rawBody.audio !== null && rawBody.audio !== "") inputAudios += 1;
  for (const k of ["reference_audios", "referenceAudios", "audios"]) {
    if (Array.isArray(rawBody[k])) inputAudios += rawBody[k].length;
  }
  if (Array.isArray(rawBody.references)) {
    for (const item of rawBody.references) {
      if (!isObject(item)) continue;
      if (item.type === "video") {
        inputVideos += 1;
        const dur = Number(item.duration_seconds !== undefined ? item.duration_seconds : item.durationSeconds !== undefined ? item.durationSeconds : item.duration);
        if (Number.isFinite(dur) && dur > 0) inputVideoSeconds += dur;
      } else if (item.type === "audio") {
        inputAudios += 1;
      } else if (!item.type || item.type === "image") {
        inputImages += 1;
      }
    }
  }
  return {
    input_images: Math.min(inputImages, MAX_INPUT_MEDIA),
    input_videos: Math.min(inputVideos, MAX_INPUT_MEDIA),
    input_video_seconds: inputVideoSeconds,
    input_audios: Math.min(inputAudios, MAX_INPUT_MEDIA),
  };
}

function computeUsageFacts(rawBody, modelValue) {
  const model = canonicalModel(modelValue || (rawBody && rawBody.model));
  const spec = MODEL_SPECS[model];
  const media = countRefMedia(rawBody);
  const rawSec = rawBody && (rawBody.seconds !== undefined ? rawBody.seconds : rawBody.duration);
  const seconds = rawSec !== undefined ? parsePositiveInt(rawSec, "seconds") : spec.defaultSeconds;

  let rawRes = rawBody && typeof rawBody.resolution === "string" && rawBody.resolution.trim()
    ? rawBody.resolution.trim().toLowerCase()
    : undefined;
  if (!rawRes && rawBody && rawBody.size !== undefined) {
    rawRes = deriveResolutionFromSize(String(rawBody.size), spec);
  }
  const upstreamRes = rawRes && spec.resolutions.includes(rawRes) ? rawRes : spec.defaultResolution;
  const normalizedBillingRes = billingResolution(rawRes || upstreamRes);

  return {
    billing: spec.billing,
    count: 1,
    seconds,
    resolution: upstreamRes,
    billingResolution: normalizedBillingRes,
    input_images: media.input_images,
    input_videos: media.input_videos,
    input_video_seconds: media.input_video_seconds,
    input_audios: media.input_audios,
    refVideoCount: media.input_videos,
  };
}

function endpoint(ctx, path) {
  const rawBase = requiredString((ctx && ctx.baseUrl) || DEFAULT_BASE_URL, "baseUrl");
  const cleaned = rawBase.replace(/\/+$/, "").replace(/\/v1$/i, "");
  if (!/^https?:\/\/[^/?#@\s]+$/i.test(cleaned)) {
    throw new Error("Channel baseUrl must be a valid root URL such as https://api.klong.lat");
  }
  return cleaned + path;
}

function authHeaders(ctx) {
  const apiKey = ctx && typeof ctx.apiKey === "string" ? ctx.apiKey.trim() : "";
  const authHeader = ctx && typeof ctx.authHeader === "string" ? ctx.authHeader.trim() : "";
  const key = (apiKey || authHeader).replace(/^Bearer(?:\s+|$)/i, "").trim();
  if (!key) throw new Error("Klong API key is required in channel settings");
  return {Authorization: "Bearer " + key};
}

function checkHTTP(status) {
  if (status === undefined || status === null) return;
  if (!Number.isInteger(status) || status < 200 || status >= 300) {
    throw new Error("Upstream video gateway returned HTTP " + status);
  }
}

function unwrapBody(raw) {
  if (isObject(raw) && isObject(raw.data) && (raw.data.id || raw.data.task_id)) {
    return raw.data;
  }
  return raw;
}

function responseObject(raw, expectedId) {
  const body = unwrapBody(raw);
  if (!isObject(body)) throw new Error("Invalid video task response");
  const id = body.id || body.task_id;
  if (typeof id !== "string" || !id.trim()) throw new Error("Video response is missing a task id");
  if (expectedId && id !== expectedId) throw new Error("Video task id mismatch");
  return body;
}

function statusName(value) {
  if (typeof value !== "string") return "QUEUED";
  const s = value.trim().toLowerCase();
  const map = {
    queued: "QUEUED",
    pending: "QUEUED",
    submitted: "QUEUED",
    not_start: "QUEUED",
    in_progress: "IN_PROGRESS",
    processing: "IN_PROGRESS",
    running: "IN_PROGRESS",
    delivering: "IN_PROGRESS",
    completed: "SUCCESS",
    succeeded: "SUCCESS",
    success: "SUCCESS",
    failed: "FAILURE",
    error: "FAILURE",
    cancelled: "FAILURE",
    canceled: "FAILURE",
  };
  return Object.prototype.hasOwnProperty.call(map, s) ? map[s] : "UNKNOWN";
}

function progressPercent(body, status) {
  if (status === "SUCCESS" || status === "FAILURE") return "100%";
  if (typeof body.progress === "string" && /^\d{1,3}%$/.test(body.progress)) {
    return Math.min(99, Number(body.progress.slice(0, -1))) + "%";
  }
  if (typeof body.progress === "number" && Number.isFinite(body.progress)) {
    return Math.min(99, Math.max(0, Math.round(body.progress))) + "%";
  }
  return status === "QUEUED" ? "0%" : undefined;
}

function failureMessage(body) {
  if (isObject(body.error) && typeof body.error.message === "string" && body.error.message.trim()) {
    return body.error.message.trim().slice(0, 600);
  }
  if (typeof body.fail_reason === "string" && body.fail_reason.trim()) {
    return body.fail_reason.trim().slice(0, 600);
  }
  if (typeof body.error === "string" && body.error.trim()) {
    return body.error.trim().slice(0, 600);
  }
  if (typeof body.message === "string" && body.message.trim()) {
    return body.message.trim().slice(0, 600);
  }
  return "Video generation failed";
}

function inferAction(payload) {
  if (payload.task_mode === "edit" || payload.mode === "edit") return "video_edit";
  if (payload.task_mode === "extend" || payload.mode === "extend") return "video_extend";
  if (payload.reference_videos || payload.referenceVideos || payload.videos || payload.reference_audios || payload.referenceAudios || payload.audios || payload.reference_images || payload.referenceImages || payload.images || payload.references) {
    return "reference_to_video";
  }
  if (payload.input_reference || payload.image || payload.image_url || payload.first_frame || payload.start_image_url) {
    return "image_to_video";
  }
  return "text_to_video";
}

function extractMeasuredRefVideoSeconds(savedUsage, body) {
  if (isObject(body) && isObject(body.usage)) {
    const st = typeof body.usage.state === "string" ? body.usage.state.toLowerCase() : "";
    if (st === "provisional") return null;
    if (st === "final" && typeof body.usage.reference_video_seconds === "number" && Number.isFinite(body.usage.reference_video_seconds) && body.usage.reference_video_seconds >= 0) {
      const rawRef = body.usage.reference_video_seconds;
      return rawRef > 0 ? Math.max(1, Math.round(rawRef)) : 0;
    }
  }
  if (savedUsage && savedUsage.refVideoCount > 0) {
    return null;
  }
  return 0;
}

export function buildSubmitRequest(ctx) {
  const model = canonicalModel(ctx.upstreamModel || ctx.model);
  const body = sanitizeAndNormalizeRequest(ctx.requestBody || {}, model);
  const headers = {
    ...authHeaders(ctx),
    "Content-Type": "application/json",
  };
  if (ctx && typeof ctx.publicTaskId === "string" && /^[A-Za-z0-9_-]{1,150}$/.test(ctx.publicTaskId)) {
    headers["Idempotency-Key"] = "klong-partner-" + ctx.publicTaskId;
  }
  return {
    url: endpoint(ctx, "/v1/videos"),
    method: "POST",
    headers,
    body,
  };
}

export function parseSubmitResponse(ctx, response) {
  if (isObject(response)) {
    checkHTTP(response.statusCode !== undefined ? response.statusCode : response.status);
  }
  const rawBody = isObject(response) && isObject(response.body) ? response.body : response;
  const body = responseObject(rawBody);
  const usage = computeUsageFacts(ctx.requestBody || {}, ctx.upstreamModel || ctx.model);
  return {
    taskId: body.id || body.task_id,
    taskData: body,
    state: {klong_partner: {usage}},
  };
}

export function buildQueryRequest(ctx) {
  const taskId = requiredString(ctx.taskId, "taskId");
  return {
    url: endpoint(ctx, "/v1/videos/" + encodeURIComponent(taskId)),
    method: "GET",
    headers: authHeaders(ctx),
  };
}

export function parseTaskResult(ctx, value, response) {
  if (isObject(response)) {
    checkHTTP(response.status !== undefined ? response.status : response.statusCode);
  }
  const body = responseObject(value, requiredString(ctx.taskId, "taskId"));
  const status = statusName(body.status);
  const saved = isObject(ctx.state) && isObject(ctx.state.klong_partner) ? ctx.state.klong_partner.usage : null;

  if (status === "SUCCESS" && saved && (saved.billing === "flat_plus_ref" || saved.billing === "per_second_plus_ref")) {
    const refSec = extractMeasuredRefVideoSeconds(saved, body);
    if (refSec === null) {
      return {
        status: "IN_PROGRESS",
        progress: "99%",
        taskData: body,
        state: ctx.state,
      };
    }
  }

  const result = {
    status,
    taskData: body,
    state: ctx.state,
  };
  const pct = progressPercent(body, status);
  if (pct !== undefined) result.progress = pct;
  if (status === "FAILURE") result.reason = failureMessage(body);
  if (status === "UNKNOWN") result.reason = "Unrecognized task status; keep polling";
  return result;
}

export function extractUsage(ctx) {
  const u = computeUsageFacts(ctx.requestBody || {}, ctx.upstreamModel || ctx.model);
  return {
    count: u.count,
    seconds: u.seconds,
    resolution: u.billingResolution,
    input_images: u.input_images,
    input_videos: u.input_videos,
    input_video_seconds: u.input_video_seconds,
    input_audios: u.input_audios,
  };
}

export function extractUsageOnComplete(task, result, data) {
  if (!result || result.status !== "SUCCESS") return {};
  const saved = isObject(task) && isObject(task.state) && isObject(task.state.klong_partner)
    ? task.state.klong_partner.usage
    : null;

  const body = unwrapBody(data || (task && task.data));
  const baseRes = saved && (saved.billingResolution || saved.resolution) ? (saved.billingResolution || billingResolution(saved.resolution)) : "480P";
  let finalSeconds = saved && Number.isFinite(Number(saved.seconds)) ? Number(saved.seconds) : 5;
  let finalRes = baseRes;
  if (isObject(body)) {
    const repSec = isObject(body.usage) && Number.isFinite(Number(body.usage.seconds))
      ? Number(body.usage.seconds)
      : Number(body.seconds);
    if (Number.isFinite(repSec) && repSec > 0 && repSec <= 60) {
      finalSeconds = repSec;
    }
    if (typeof body.resolution === "string" && body.resolution.trim()) {
      finalRes = billingResolution(body.resolution);
    }
  }

  let inputVideoSeconds = saved && Number.isFinite(Number(saved.input_video_seconds)) ? Number(saved.input_video_seconds) : 0;
  if (saved && (saved.billing === "flat_plus_ref" || saved.billing === "per_second_plus_ref")) {
    const refSec = extractMeasuredRefVideoSeconds(saved, body);
    if (refSec !== null) {
      inputVideoSeconds = refSec;
    }
  }

  return {
    count: saved && Number.isFinite(Number(saved.count)) ? Number(saved.count) : 1,
    seconds: finalSeconds,
    resolution: finalRes,
    input_images: saved && Number.isFinite(Number(saved.input_images)) ? Number(saved.input_images) : 0,
    input_videos: saved && Number.isFinite(Number(saved.input_videos)) ? Number(saved.input_videos) : 0,
    input_video_seconds: inputVideoSeconds,
    input_audios: saved && Number.isFinite(Number(saved.input_audios)) ? Number(saved.input_audios) : 0,
  };
}

export function listArtifacts(task) {
  if (!task || task.status !== "SUCCESS") return [];
  return [{key: "video", type: "video", mimeType: "video/mp4"}];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  const method = String((ctx.clientRequest && ctx.clientRequest.method) || "GET").toUpperCase();
  if (method !== "GET" && method !== "HEAD") throw new Error("Content method must be GET or HEAD");
  const upstreamId = requiredString(ctx.upstreamTaskId, "upstreamTaskId");
  const headers = {...authHeaders(ctx)};
  const incoming = (ctx.clientRequest && ctx.clientRequest.headers) || {};
  const passthrough = {
    range: "Range",
    "if-range": "If-Range",
    "if-none-match": "If-None-Match",
    "if-modified-since": "If-Modified-Since",
  };
  for (const key of Object.keys(incoming)) {
    const target = passthrough[key.toLowerCase()];
    if (target && typeof incoming[key] === "string") {
      headers[target] = incoming[key];
    }
  }
  return {
    url: endpoint(ctx, "/v1/videos/" + encodeURIComponent(upstreamId) + "/content"),
    method,
    headers,
  };
}

export const protocols = {
  openai_video: {
    decodeRequest(ctx) {
      if (ctx.operation !== "create" || ctx.stream) {
        throw new Error("Only asynchronous video creation is supported");
      }
      const decoded = decodeBody(ctx.body);
      const model = canonicalModel(ctx.upstreamModel || ctx.model || decoded.model);
      const normalized = sanitizeAndNormalizeRequest(decoded, model);
      return {
        kind: "submit",
        model: ctx.model,
        action: inferAction(normalized),
        requestBody: normalized,
      };
    },
    render(ctx, task) {
      const statuses = {
        NOT_START: "queued",
        SUBMITTED: "queued",
        QUEUED: "queued",
        IN_PROGRESS: "in_progress",
        SUCCESS: "completed",
        FAILURE: "failed",
      };
      const data = unwrapBody(isObject(task && task.data) ? task.data : {});
      const result = {
        id: task.task_id,
        object: "video",
        model: ctx.model,
        status: statuses[task.status] || "queued",
      };
      for (const field of ["created_at", "completed_at", "progress", "resolution", "aspect_ratio", "size", "usage"]) {
        if (data[field] !== undefined) result[field] = data[field];
      }
      if (data.seconds !== undefined) result.seconds = String(data.seconds);
      if (task.status === "SUCCESS") {
        const origin = ctx && typeof ctx.serverAddress === "string" && /^https?:\/\//i.test(ctx.serverAddress.trim())
          ? ctx.serverAddress.trim().replace(/\/+$/, "")
          : "";
        const contentUrl = origin + "/v1/videos/" + encodeURIComponent(task.task_id) + "/content";
        result.url = contentUrl;
        result.video_url = contentUrl;
      }
      if (task.status === "FAILURE") {
        result.error = {
          code: "video_generation_failed",
          message: task.fail_reason || failureMessage(data),
        };
      }
      return result;
    },
  },
};

