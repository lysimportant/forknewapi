// Klong AI Official Downstream Video Plugin for New API (API v1)
// 小恐龙 API（https://api.klong.lat）官方视频下游对接插件
//
// 快速安装（下游 New API 站长仅需 3 步）：
// 1. 在 New API 管理后台「任务插件」上传本文件并点击「启用」。
// 2. 在「渠道」新建渠道 -> 类型选「任务插件」，绑定「小恐龙视频官方插件」：
//    - 接口地址（Base URL）：https://api.klong.lat
//    - 密钥（API Key）：填入你在 https://api.klong.lat 创建的「视频分组」令牌
//    - 模型：使用渠道的「获取上游模型」选择模型并保存
// 3. 在「模型定价」中为各模型设置你的对外售价即可开卖（自动支持本地文件直传、Base64、按秒/一口价/参考视频实测补差计费、失败自动退费与后台制品预览）。

const DEFAULT_BASE_URL = "https://api.klong.lat";

const MAX_IMAGE_BYTES = 30 * 1024 * 1024;
const MAX_VIDEO_BYTES = 200 * 1024 * 1024;
const MAX_AUDIO_BYTES = 20 * 1024 * 1024;
const MAX_TOTAL_UPLOAD_BYTES = 200 * 1024 * 1024;
const MAX_INPUT_MEDIA = 128;
const MAX_SECONDS = 3600; // pluginkit.MaxUsageSeconds
const BILLING_RESOLUTIONS = ["360P", "480P", "720P", "768P", "1080P", "2K", "4K"];
const VIDEO_UPSCALE_MODEL = "视频超分";
const VIDEO_UPSCALE_BILLING = "per_second_only"; // Also used by previously submitted tasks.
const VIDEO_UPSCALE_FILE_FIELDS = new Set(["video", "file", "input_reference", "input_video"]);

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
  "seedance2.6": {
    billing: "per_second_video_ref",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["720p", "1080p", "4k"],
    defaultResolution: "720p",
  },
  "seedance2.6-flash": {
    billing: "per_second_video_ref",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 30,
    resolutions: ["720p", "1080p"],
    defaultResolution: "720p",
  },
  "kling-4.5": {
    billing: "per_second",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 45,
    resolutions: ["480p", "1080p"],
    defaultResolution: "1080p",
  },
  "pixverse-v7": {
    billing: "per_second_plus_ref",
    defaultSeconds: 5,
    minSeconds: 4,
    maxSeconds: 60,
    resolutions: ["480p", "720p", "1080p", "2k"],
    defaultResolution: "480p",
  },
  "gemini-omni-1.2-flash": {
    billing: "per_second",
    defaultSeconds: 5,
    minSeconds: 3,
    maxSeconds: 15,
    resolutions: ["360p", "720p", "1080p", "4k"],
    defaultResolution: "720p",
  },
};

// Only use case folding for known defaults and bounds, never for the wire ID.
const CHANNEL_MODEL_SPEC = {
  billing: "channel",
  defaultSeconds: 0,
  minSeconds: 1,
  maxSeconds: MAX_SECONDS,
  resolutions: ["360p", "480p", "720p", "768p", "1080p", "1088p", "1440p", "2k", "2160p", "4k"],
  defaultResolution: "480p",
};

const ALLOWED_FIELDS = new Set([
  "model", "prompt", "content", "negative_prompt", "seconds", "duration", "size", "resolution", "ratio", "aspect_ratio", "orientation", "n",
  "enable_audio", "generate_audio", "generateAudio", "camera_fixed", "fps", "extra_parameters", "watermark",
  "draft", "draft_task_id", "return_last_frame", "omni_reference_task_type",
  "task_mode", "mode", "video_url",
  "input_reference", "image", "image_url", "reference_image",
  "first_frame", "firstFrame", "start_image_url", "first_image",
  "last_frame", "lastFrame", "end_image_url", "last_image",
  "images", "image_urls", "reference_images", "referenceImages", "reference_image_urls",
  "video", "videos", "reference_videos", "referenceVideos", "file", "input_video", "idempotency_key",
  "audio", "audios", "reference_audios", "referenceAudios",
  "references", "filePaths", "file_paths",
  "seed", "style", "extra", "metadata",
]);

const ARRAY_FORM_FIELDS = new Set([
  "images", "image_urls", "reference_images", "referenceImages", "reference_image_urls",
  "videos", "reference_videos", "referenceVideos",
  "audios", "reference_audios", "referenceAudios",
  "filePaths", "file_paths",
]);

const JSON_FORM_FIELDS = new Set([
  "content", "references", "extra", "extra_parameters", "metadata",
  "images", "image_urls", "reference_images", "referenceImages", "reference_image_urls",
  "videos", "reference_videos", "referenceVideos",
  "audios", "reference_audios", "referenceAudios",
  "filePaths", "file_paths",
]);

const SINGLE_FILE_FIELDS = new Set([
  "input_reference", "image", "reference_image",
  "first_frame", "firstFrame", "start_image_url", "first_image",
  "last_frame", "lastFrame", "end_image_url", "last_image",
  "video", "video_url", "file", "input_video", "audio",
]);

const MULTI_FILE_FIELDS = new Set([
  "images", "image_urls", "reference_images", "referenceImages",
  "videos", "reference_videos", "referenceVideos",
  "audios", "reference_audios", "referenceAudios",
]);

function billingResolution(raw) {
  const key = typeof raw === "string" ? raw.trim().toLowerCase() : "";
  switch (key) {
    case "360p":
      return "360P";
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
      return undefined;
  }
}

export const meta = {
  apiVersion: 1,
  key: "klong-video-partner",
  name: "小恐龙视频官方插件",
  description: {
    en: "Official Klong video plugin with channel model discovery and media uploads",
    zh: "小恐龙官方视频插件，支持渠道模型发现和素材上传",
  },
  version: "1.5.0",
  author: {name: "Klong AI"},
  baseUrl: DEFAULT_BASE_URL,
  upstreams: ["vendor", "new_api"],
  models: [],
  modelRouting: "channel",
  // TODO: 待核验小恐龙上游模型目录的实际路径和响应格式。
  modelDiscovery: {protocol: "openai", path: "/v1/models"},
  fetchMode: "per_task",
  requiredCapabilities: ["task-submit-no-retry@1"],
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
        "360P": {en: "360P", zh: "360P"},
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
    {label: "360P · 5s", facts: {count: 1, seconds: 5, resolution: "360P", input_images: 0, input_videos: 0, input_video_seconds: 0, input_audios: 0}},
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

function modelSpec(model) {
  const key = model.toLowerCase();
  return Object.prototype.hasOwnProperty.call(MODEL_SPECS, key) ? MODEL_SPECS[key] : CHANNEL_MODEL_SPEC;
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

  if (field === "video" || field === "video_url" || field === "file" || field === "input_video" || field === "videos" || field === "reference_videos" || field === "referenceVideos") {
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
  if (shortEdge >= 400 && spec.resolutions.includes("480p")) return "480p";
  if (shortEdge >= 320 && spec.resolutions.includes("360p")) return "360p";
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
        throw new Error("Total uploaded media size exceeds 200 MiB");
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

function upscaleVideoFile(files) {
  if (!Array.isArray(files) || files.length !== 1) {
    throw new Error("Video upscaling requires exactly one uploaded video file");
  }
  const file = files[0];
  const field = typeof file?.field === "string" ? file.field.replace(/\[\]$/, "") : "";
  if (!VIDEO_UPSCALE_FILE_FIELDS.has(field) || typeof file.ref !== "string" || !file.ref ||
      typeof file.filename !== "string" || !file.filename.trim()) {
    throw new Error("Upload a video file using video, file, input_reference, or input_video");
  }
  if (!Number.isSafeInteger(file.size) || file.size <= 0 || file.size > MAX_VIDEO_BYTES) {
    throw new Error("Uploaded video must be non-empty and at most 200 MiB");
  }
  const mime = typeof file.mimeType === "string" ? file.mimeType.split(";")[0].trim().toLowerCase() : "";
  const genericMime = !mime || mime === "application/octet-stream";
  if (!/^video\/[a-z0-9][a-z0-9+.-]*$/.test(mime) &&
      !(genericMime && /\.(mp4|mov|webm|avi|mpeg|mpg|mkv|m4v)$/i.test(file.filename))) {
    throw new Error("The uploaded file must be a video");
  }
  return file;
}

function extractMediaUrl(item, nestedKey) {
  if (typeof item === "string") return item.trim();
  if (!isObject(item)) return "";
  if (nestedKey && isObject(item[nestedKey]) && typeof item[nestedKey].url === "string") {
    return item[nestedKey].url.trim();
  }
  if (nestedKey && typeof item[nestedKey] === "string") {
    return item[nestedKey].trim();
  }
  if (typeof item.url === "string") return item.url.trim();
  return "";
}

function appendMediaItems(payload, key, items) {
  if (!Array.isArray(items) || items.length === 0) return;
  const existing = Array.isArray(payload[key]) ? payload[key].slice() : [];
  for (const item of items) {
    if (item !== undefined && item !== null && item !== "") {
      existing.push(item);
    }
  }
  if (existing.length > 0) payload[key] = existing;
}

function unpackMetadata(payload) {
  if (payload.metadata === undefined || payload.metadata === null) return;
  let metaObj = payload.metadata;
  if (typeof metaObj === "string") {
    const trimmed = metaObj.trim();
    if (!trimmed) {
      delete payload.metadata;
      return;
    }
    try {
      metaObj = JSON.parse(trimmed);
    } catch (_err) {
      throw new Error("metadata must be a JSON object");
    }
  }
  if (!isObject(metaObj)) {
    throw new Error("metadata must be a JSON object");
  }
  const metaCopy = { ...metaObj };

  if (Array.isArray(metaCopy.content)) {
    const textParts = [];
    for (const item of metaCopy.content) {
      if (!isObject(item)) continue;
      if (item.type === "text" && typeof item.text === "string" && item.text.trim()) {
        textParts.push(item.text.trim());
        continue;
      }
      const role = typeof item.role === "string" ? item.role.trim().toLowerCase() : "";
      if (item.type === "image_url") {
        const url = extractMediaUrl(item, "image_url");
        if (!url) continue;
        if (role === "first_frame" && !payload.first_frame && !payload.firstFrame && !payload.start_image_url) {
          payload.first_frame = url;
        } else if (role === "last_frame" && !payload.last_frame && !payload.lastFrame && !payload.end_image_url) {
          payload.last_frame = url;
        } else if (role === "first_frame" || role === "last_frame" || role === "control") {
          appendMediaItems(payload, "reference_images", [{ url, role }]);
        } else {
          appendMediaItems(payload, "reference_images", [url]);
        }
        continue;
      }
      if (item.type === "video_url") {
        const url = extractMediaUrl(item, "video_url");
        if (!url) continue;
        const vidObj = isObject(item.video_url) ? item.video_url : {};
        const dur = vidObj.duration_seconds ?? vidObj.durationSeconds ?? vidObj.duration ??
          item.duration_seconds ?? item.durationSeconds ?? item.duration;
        const entry = dur !== undefined && dur !== null
          ? { url, duration_seconds: dur, ...(role && role !== "reference_video" ? { role } : {}) }
          : (role && role !== "reference_video" ? { url, role } : url);
        appendMediaItems(payload, "reference_videos", [entry]);
        continue;
      }
      if (item.type === "audio_url") {
        const url = extractMediaUrl(item, "audio_url");
        if (!url) continue;
        const entry = ["control", "control_audio", "audio_control"].includes(role)
          ? { url, role }
          : url;
        appendMediaItems(payload, "reference_audios", [entry]);
      }
    }
    if (!payload.prompt && textParts.length > 0) {
      payload.prompt = textParts.join("\n");
    }
    delete metaCopy.content;
  }

  const metaRatio = typeof metaCopy.ratio === "string" && metaCopy.ratio.trim()
    ? metaCopy.ratio.trim()
    : (typeof metaCopy.aspect_ratio === "string" && metaCopy.aspect_ratio.trim() ? metaCopy.aspect_ratio.trim() : "");
  if (metaRatio && !payload.ratio && !payload.aspect_ratio) {
    payload.ratio = metaRatio;
  }
  delete metaCopy.ratio;
  delete metaCopy.aspect_ratio;

  if (typeof metaCopy.resolution === "string" && metaCopy.resolution.trim() && !payload.resolution) {
    payload.resolution = metaCopy.resolution.trim();
  }
  delete metaCopy.resolution;

  if (metaCopy.seconds !== undefined && metaCopy.duration !== undefined && Number(metaCopy.seconds) !== Number(metaCopy.duration)) {
    throw new Error("seconds conflicts with duration in metadata");
  }
  const metaSec = metaCopy.seconds !== undefined ? metaCopy.seconds : metaCopy.duration;
  if (metaSec !== undefined) {
    const topSec = payload.seconds !== undefined ? payload.seconds : payload.duration;
    if (topSec !== undefined && Number(topSec) !== Number(metaSec)) {
      throw new Error("seconds conflicts with metadata");
    }
    if (topSec === undefined) {
      payload.seconds = metaSec;
    }
  }
  delete metaCopy.seconds;
  delete metaCopy.duration;

  if (typeof metaCopy.omni_reference_task_type === "string") {
    const taskType = metaCopy.omni_reference_task_type.trim().toLowerCase();
    if ((taskType === "edit" || taskType === "extend") && !payload.task_mode && !payload.mode) {
      payload.task_mode = taskType;
    }
  }
  delete metaCopy.omni_reference_task_type;

  if (typeof metaCopy.generate_audio === "boolean" && payload.enable_audio === undefined) {
    payload.enable_audio = metaCopy.generate_audio;
  }
  delete metaCopy.generate_audio;

  if (metaCopy.first_frame && !payload.first_frame && !payload.firstFrame && !payload.start_image_url) {
    payload.first_frame = metaCopy.first_frame;
  }
  delete metaCopy.first_frame;

  if (metaCopy.last_frame && !payload.last_frame && !payload.lastFrame && !payload.end_image_url) {
    payload.last_frame = metaCopy.last_frame;
  }
  delete metaCopy.last_frame;

  for (const key of ["images", "image_urls", "reference_images"]) {
    if (Array.isArray(metaCopy[key])) appendMediaItems(payload, "reference_images", metaCopy[key]);
    delete metaCopy[key];
  }
  for (const key of ["videos", "reference_videos"]) {
    if (Array.isArray(metaCopy[key])) appendMediaItems(payload, "reference_videos", metaCopy[key]);
    delete metaCopy[key];
  }
  for (const key of ["audios", "reference_audios"]) {
    if (Array.isArray(metaCopy[key])) appendMediaItems(payload, "reference_audios", metaCopy[key]);
    delete metaCopy[key];
  }

  if (Object.keys(metaCopy).length === 0) {
    delete payload.metadata;
  } else {
    payload.metadata = metaCopy;
  }
}

function sanitizeAndNormalizeRequest(rawBody, modelValue) {
  if (!isObject(rawBody)) throw new Error("JSON object or multipart/form-data body is required");
  for (const key of Object.keys(rawBody)) {
    if (!ALLOWED_FIELDS.has(key)) throw new Error("Unsupported field: " + key);
  }
  const model = requiredString(modelValue || rawBody.model, "model");
  const spec = modelSpec(model);

  const payload = {};
  for (const [k, v] of Object.entries(rawBody)) {
    if (v !== undefined) payload[k] = v;
  }
  payload.model = model;
  unpackMetadata(payload);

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

function isReference(item) {
  if (item === undefined || item === null || item === "") return false;
  if (!isObject(item)) return true;
  return !["first_frame", "last_frame", "control", "control_audio", "audio_control"].includes(item.role);
}

function referenceDuration(item) {
  if (!isObject(item)) return 0;
  const raw = item.duration_seconds ?? item.durationSeconds ?? item.duration;
  if (raw === undefined || raw === null) return 0;
  const seconds = Number(raw);
  if (!Number.isFinite(seconds) || seconds < 0 || seconds > MAX_SECONDS) {
    throw new Error("Invalid reference video duration");
  }
  return seconds;
}

function countRefMedia(rawBody) {
  let inputImages = 0;
  let inputVideos = 0;
  let inputAudios = 0;
  let inputVideoSeconds = 0;

  for (const k of ["input_reference", "image", "image_url", "reference_image"]) {
    if (isReference(rawBody[k])) inputImages += 1;
  }
  for (const k of ["images", "image_urls", "reference_images", "referenceImages", "reference_image_urls"]) {
    if (Array.isArray(rawBody[k])) inputImages += rawBody[k].filter(isReference).length;
  }
  if (isReference(rawBody.video)) {
    inputVideos += 1;
    inputVideoSeconds += referenceDuration(rawBody.video);
  }
  for (const k of ["input_video", "file"]) {
    if (isReference(rawBody[k])) {
      inputVideos += 1;
      inputVideoSeconds += referenceDuration(rawBody[k]);
    }
  }
  for (const k of ["reference_videos", "referenceVideos", "videos"]) {
    if (!Array.isArray(rawBody[k])) continue;
    for (const item of rawBody[k]) {
      if (!isReference(item)) continue;
      inputVideos += 1;
      inputVideoSeconds += referenceDuration(item);
    }
  }
  if (isReference(rawBody.audio)) inputAudios += 1;
  for (const k of ["reference_audios", "referenceAudios", "audios"]) {
    if (Array.isArray(rawBody[k])) inputAudios += rawBody[k].filter(isReference).length;
  }
  if (Array.isArray(rawBody.references)) {
    for (const item of rawBody.references) {
      if (!isObject(item) || !isReference(item)) continue;
      if (item.type === "video") {
        inputVideos += 1;
        inputVideoSeconds += referenceDuration(item);
      } else if (item.type === "audio") {
        inputAudios += 1;
      } else if (!item.type || item.type === "image") {
        inputImages += 1;
      }
    }
  }
  if (inputVideoSeconds > MAX_SECONDS) throw new Error("Total reference video duration exceeds host limit");
  return {
    input_images: Math.min(inputImages, MAX_INPUT_MEDIA),
    input_videos: Math.min(inputVideos, MAX_INPUT_MEDIA),
    input_video_seconds: inputVideoSeconds,
    input_audios: Math.min(inputAudios, MAX_INPUT_MEDIA),
  };
}

function computeUsageFacts(rawBody, modelValue) {
  if ((modelValue || rawBody?.model) === VIDEO_UPSCALE_MODEL) {
    return {
      billing: VIDEO_UPSCALE_BILLING,
      count: 1,
      seconds: 1,
      input_images: 0,
      input_videos: 1,
      input_video_seconds: 0,
      input_audios: 0,
    };
  }
  rawBody = sanitizeAndNormalizeRequest(rawBody, modelValue);
  const spec = modelSpec(rawBody.model);
  const media = countRefMedia(rawBody);
  const seconds = rawBody.seconds !== undefined ? rawBody.seconds : spec.defaultSeconds;

  let rawRes = rawBody && typeof rawBody.resolution === "string" && rawBody.resolution.trim()
    ? rawBody.resolution.trim().toLowerCase()
    : undefined;
  if (!rawRes && rawBody && rawBody.size !== undefined) {
    rawRes = deriveResolutionFromSize(String(rawBody.size), spec);
  }
  const upstreamRes = rawRes && spec.resolutions.includes(rawRes) ? rawRes : spec.defaultResolution;
  const normalizedBillingRes = billingResolution(rawRes) || billingResolution(upstreamRes);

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
    expired: "FAILURE",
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
  const raw =
    (isObject(body.error) && typeof body.error.message === "string" && body.error.message) ||
    (typeof body.fail_reason === "string" && body.fail_reason) ||
    (typeof body.error === "string" && body.error) ||
    (typeof body.message === "string" && body.message) ||
    "";
  const cleaned = raw
    .replace(/https?:\/\/[^\s"'<>)\]}，。；！？、]+/gi, " ")
    .replace(/Bearer\s+\S+/gi, "Bearer [redacted]")
    .replace(/\bsk-[A-Za-z0-9_-]{4,}/g, "[redacted]")
    .replace(/\s{2,}/g, " ")
    .replace(/^[\s:：,;；，、\-—]+|[\s:：,;；，、\-—]+$/g, "")
    .trim();
  return cleaned ? cleaned.slice(0, 600) : "Video generation failed";
}

function hasMedia(v) {
  return Array.isArray(v) ? v.length > 0 : Boolean(v);
}

function inferAction(payload) {
  if (payload.task_mode === "edit" || payload.mode === "edit") return "video_edit";
  if (payload.task_mode === "extend" || payload.mode === "extend") return "video_extend";
  if (
    hasMedia(payload.reference_videos) || hasMedia(payload.referenceVideos) || hasMedia(payload.videos) ||
    hasMedia(payload.input_video) || hasMedia(payload.file) ||
    hasMedia(payload.reference_audios) || hasMedia(payload.referenceAudios) || hasMedia(payload.audios) ||
    hasMedia(payload.reference_images) || hasMedia(payload.referenceImages) || hasMedia(payload.images) ||
    hasMedia(payload.image_urls) || hasMedia(payload.references) || hasMedia(payload.content)
  ) {
    return "reference_to_video";
  }
  if (payload.input_reference || payload.image || payload.image_url || payload.first_frame || payload.last_frame || payload.first_image || payload.last_image || payload.start_image_url || payload.end_image_url) {
    return "image_to_video";
  }
  return "text_to_video";
}

export function buildSubmitRequest(ctx) {
  const model = ctx.upstreamModel || ctx.model || ctx.requestBody?.model;
  const upscale = model === VIDEO_UPSCALE_MODEL;
  const body = upscale ? null : sanitizeAndNormalizeRequest(ctx.requestBody || {}, model);
  const headers = authHeaders(ctx);
  if (ctx && typeof ctx.publicTaskId === "string" && /^[A-Za-z0-9_-]{1,150}$/.test(ctx.publicTaskId)) {
    headers["Idempotency-Key"] = "klong-partner-" + ctx.publicTaskId;
  }
  const request = {
    url: endpoint(ctx, "/v1/videos"),
    method: "POST",
    noRetry: true,
    headers,
  };
  if (upscale) {
    const file = upscaleVideoFile(ctx.files);
    const idempotencyKey = headers["Idempotency-Key"];
    if (!idempotencyKey) throw new Error("Video upscaling requires a stable task id");
    return {
      ...request,
      bodyType: "multipart",
      parts: [
        {name: "model", value: model},
        {name: "video", fileRef: file.ref},
        {name: "idempotency_key", value: idempotencyKey},
      ],
    };
  }
  headers["Content-Type"] = "application/json";
  return {...request, body};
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

  if (status === "SUCCESS" && saved && (saved.billing === "flat_plus_ref" || saved.billing === "per_second_plus_ref" || saved.billing === "per_second_video_ref")) {
    if (isObject(body.usage) && String(body.usage.state).toLowerCase() === "provisional") {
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
  if (status === "SUCCESS" && saved?.billing === VIDEO_UPSCALE_BILLING) {
    // The host does not pass the selected model to the video renderer.
    result.taskData = {...body, model: VIDEO_UPSCALE_MODEL};
  }
  const pct = progressPercent(body, status);
  if (pct !== undefined) result.progress = pct;
  if (status === "FAILURE") result.reason = failureMessage(body);
  if (status === "UNKNOWN") result.reason = "Unrecognized task status; keep polling";
  return result;
}

export function extractUsage(ctx) {
  const u = computeUsageFacts(ctx.requestBody || {}, ctx.upstreamModel || ctx.model);
  const out = {
    count: u.count,
    seconds: u.seconds,
    input_images: u.input_images,
    input_videos: u.input_videos,
    input_video_seconds: u.input_video_seconds,
    input_audios: u.input_audios,
  };
  if (u.billingResolution) out.resolution = u.billingResolution;
  return out;
}

function measuredUpscaleDuration(body) {
  const usage = isObject(body?.usage) && String(body.usage.state).toLowerCase() !== "provisional" ? body.usage : {};
  let exceedsLimit = false;
  for (const duration of [body?.duration_seconds, usage.duration_seconds]) {
    const seconds = typeof duration === "string" && /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?$/i.test(duration.trim())
      ? Number(duration) : duration;
    if (!Number.isFinite(seconds) || seconds <= 0) continue;
    if (seconds <= MAX_SECONDS) return {seconds, exceedsLimit: false};
    exceedsLimit = true;
  }
  return {exceedsLimit};
}

export function extractUsageOnComplete(task, result, data) {
  if (!result || result.status !== "SUCCESS") return {};
  const saved = isObject(task) && isObject(task.state) && isObject(task.state.klong_partner)
    ? task.state.klong_partner.usage
    : null;

  const body = unwrapBody(data || (task && task.data));
  if (saved?.billing === VIDEO_UPSCALE_BILLING) {
    const {seconds, exceedsLimit} = measuredUpscaleDuration(body);
    // Use a fixed invalid sentinel so the host logs the rejected fact and keeps
    // the frozen reservation without using the out-of-range upstream number.
    if (exceedsLimit) return {seconds: MAX_SECONDS + 1};
    return {seconds: seconds === undefined ? saved.seconds ?? 1 : Math.max(1, Math.round(seconds))};
  }
  const usage = isObject(body) && isObject(body.usage) && String(body.usage.state).toLowerCase() !== "provisional"
    ? body.usage : {};
  const rawSeconds = usage.seconds ?? body?.seconds;
  const seconds = typeof rawSeconds === "string" ? Number(rawSeconds) : rawSeconds;
  const limit = saved?.billing === "channel" ? MAX_SECONDS : 60;
  const measured = usage.reference_video_seconds ?? usage.input_video_seconds ?? usage.input_seconds;
  let inputVideoSeconds = saved?.input_video_seconds ?? 0;
  if (Number.isFinite(measured) && measured >= 0 && measured <= MAX_SECONDS) {
    inputVideoSeconds = measured > 0 ? Math.max(1, Math.round(measured)) : 0;
  }

  // Third-party upstreams can report a hardcoded shorter duration on completed
  // tasks (e.g. 4s for a 15s/30s request). Never settle concrete durations below
  // the submitted seconds; upscale billing is handled separately above.
  const submittedSeconds = Number.isFinite(saved?.seconds) && saved.seconds > 0 ? saved.seconds : undefined;
  const measuredSeconds = Number.isFinite(seconds) && seconds > 0 && seconds <= limit ? seconds : undefined;
  const settledSeconds = submittedSeconds !== undefined
    ? (measuredSeconds !== undefined ? Math.max(measuredSeconds, submittedSeconds) : submittedSeconds)
    : (measuredSeconds ?? 5);

  return {
    count: 1,
    seconds: settledSeconds,
    resolution: billingResolution(usage.resolution) || billingResolution(body?.resolution) ||
      saved?.billingResolution || billingResolution(saved?.resolution) || "480P",
    input_images: measuredCount(usage.input_images, saved?.input_images),
    input_videos: measuredCount(usage.input_videos, saved?.input_videos),
    input_video_seconds: inputVideoSeconds,
    input_audios: measuredCount(usage.input_audios, saved?.input_audios),
  };
}

function measuredCount(value, submitted) {
  return Number.isInteger(value) && value >= 0 && value <= MAX_INPUT_MEDIA ? value : submitted ?? 0;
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
      if ((ctx.upstreamModel || ctx.model) === VIDEO_UPSCALE_MODEL) {
        const body = ctx.body;
        if (body?.kind !== "multipart" || !isObject(body.fields)) {
          throw new Error("Video upscaling requires an uploaded video file in multipart/form-data");
        }
        upscaleVideoFile(body.files);
        for (const field of Object.keys(body.fields)) {
          const key = field.replace(/\[\]$/, "");
          if (VIDEO_UPSCALE_FILE_FIELDS.has(key) || ["video_url", "videos", "reference_videos", "referenceVideos"].includes(key)) {
            throw new Error("Video upscaling accepts one uploaded video and no video text fields");
          }
        }
        return {kind: "submit", model: ctx.model, action: "reference_to_video", requestBody: {model: VIDEO_UPSCALE_MODEL}};
      }
      const decoded = decodeBody(ctx.body);
      const normalized = sanitizeAndNormalizeRequest(decoded, ctx.upstreamModel || ctx.model);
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
        if (data.model === VIDEO_UPSCALE_MODEL) {
          const {seconds} = measuredUpscaleDuration(data);
          if (seconds !== undefined) result.duration_seconds = seconds;
        }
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
          message: failureMessage({ fail_reason: task.fail_reason, error: data.error, message: data.message }),
        };
      }
      return result;
    },
  },
};

